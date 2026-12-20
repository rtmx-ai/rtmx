// Package mcp provides an MCP (Model Context Protocol) server that exposes
// RTMX operations as tools for AI agent integration via JSON-RPC 2.0 over HTTP.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/docmodel/acverify"
	"github.com/rtmx-ai/rtmx/internal/graph"
	"github.com/rtmx-ai/rtmx/internal/orchestration"
)

// Server is an MCP server that exposes RTMX tools via JSON-RPC 2.0 over HTTP.
type Server struct {
	host       string
	port       int
	dbPath     string
	cfg        *config.Config
	claims     *orchestration.ClaimStore
	mu         sync.RWMutex
	server     *http.Server
	listener   net.Listener
	logger     *log.Logger
	quiet      bool
	acDocument *acverify.DocumentFile

	bind            *MCPBind
	rootsAdvertised bool
	stdio           *stdioSession
	listingRoots    bool
	boundRoot       string
	bindSource      string
}

// MCPBind is the startup context used to re-resolve the project (REQ-MONO-071a).
type MCPBind struct {
	Cwd         string
	ProjectFlag string
	EnvProject  string
}

type stdioSession struct {
	scanner *bufio.Scanner
	out     io.Writer
	next    int
}

// Option configures the Server.
type Option func(*Server)

// WithHost sets the bind address.
func WithHost(host string) Option {
	return func(s *Server) { s.host = host }
}

// WithPort sets the listen port.
func WithPort(port int) Option {
	return func(s *Server) { s.port = port }
}

// WithACDocument loads a requirement-document/v0 file so backlog/verify
// payloads include AC gaps and bindings. Narrative is never copied.
func WithACDocument(path string) Option {
	return func(s *Server) {
		doc, err := acverify.LoadDocumentFile(path)
		if err != nil {
			return
		}
		s.acDocument = doc
	}
}

// WithQuiet suppresses response size logging.
func WithQuiet(quiet bool) Option {
	return func(s *Server) { s.quiet = quiet }
}

// WithMCPBind records cwd and explicit project inputs so stdio can re-resolve
// from MCP roots on each request.
func WithMCPBind(bind MCPBind) Option {
	return func(s *Server) { s.bind = &bind }
}

// WithMCPBinding records the resolved project so health and diagnostics can
// report root, database path, and binding source (REQ-MONO-071b).
func WithMCPBinding(b *config.MCPProjectBinding) Option {
	return func(s *Server) {
		if b == nil {
			return
		}
		s.boundRoot = b.Root
		s.dbPath = b.DBPath
		s.cfg = b.Config
		s.bindSource = b.Source
	}
}

// WithLogger sets the logger for response size logging.
func WithLogger(l *log.Logger) Option {
	return func(s *Server) { s.logger = l }
}

// NewServer creates a new MCP server for the given project directory.
func NewServer(dbPath string, cfg *config.Config, opts ...Option) *Server {
	s := &Server{
		host:   "localhost",
		port:   3000,
		dbPath: dbPath,
		cfg:    cfg,
		logger: log.New(os.Stderr, "", 0),
	}
	for _, opt := range opts {
		opt(s)
	}
	// Initialize claims store alongside database
	claimsDir := filepath.Join(filepath.Dir(dbPath), "claims")
	s.claims, _ = orchestration.NewClaimStore(claimsDir)
	return s
}

// Addr returns the listen address once the server is started.
// Returns empty string if not yet started.
func (s *Server) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.listener != nil {
		return s.listener.Addr().String()
	}
	return ""
}

// Start starts the MCP server. It binds to the configured address and serves
// JSON-RPC 2.0 requests. The server can be stopped with Shutdown.
func (s *Server) Start() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", s.handleRPC)

	addr := fmt.Sprintf("%s:%d", s.host, s.port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}

	s.mu.Lock()
	s.listener = ln
	s.server = &http.Server{Handler: mux}
	s.mu.Unlock()

	return s.server.Serve(ln)
}

// Shutdown gracefully shuts down the server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.RLock()
	srv := s.server
	s.mu.RUnlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}

// ----- JSON-RPC 2.0 types -----

// rpcRequest is a JSON-RPC 2.0 request.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// rpcResponse is a JSON-RPC 2.0 response.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// rpcError is a JSON-RPC 2.0 error object.
type rpcError struct {
	Code    int         `json:"code"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

// Standard JSON-RPC error codes.
const (
	errParse      = -32700
	errInvalidReq = -32600
	errNoMethod   = -32601
	errInternal   = -32603
)

// ----- MCP protocol types -----

// toolDef describes an MCP tool for the tools/list response.
type toolDef struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema interface{} `json:"inputSchema"`
}

// toolCallParams contains the params for tools/call.
type toolCallParams struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments,omitempty"`
}

// toolResult is what tools/call returns.
type toolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError,omitempty"`
}

// toolContent is a single piece of content in a tool result.
type toolContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// StartStdio runs the MCP server over stdin/stdout using JSON-RPC 2.0
// newline-delimited messages. This is the standard transport for local
// MCP servers integrated with Claude Code, Cursor, and similar tools.
func (s *Server) StartStdio(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB max message
	s.stdio = &stdioSession{scanner: scanner, out: out}
	defer func() { s.stdio = nil }()
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		if len(line) == 0 {
			continue
		}
		resp := s.processRPC(line)
		if resp == nil {
			if err := s.failClosedIfUnbound(); err != nil {
				return err
			}
			continue // notification; no response
		}
		resp = append(resp, '\n')
		if _, err := out.Write(resp); err != nil {
			return fmt.Errorf("write error: %w", err)
		}
		if err := s.failClosedIfUnbound(); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return s.failClosedIfUnbound()
}

func (s *Server) failClosedIfUnbound() error {
	if s.bind == nil || s.explicitProjectBound() || s.ProjectBound() {
		return nil
	}
	if s.rootsAdvertised {
		return nil
	}
	return s.rebindFromHost()
}

// processRPC handles a single JSON-RPC 2.0 request and returns the response bytes.
func (s *Server) processRPC(input []byte) []byte {
	var req rpcRequest
	if err := json.Unmarshal(input, &req); err != nil {
		return marshalResponse(rpcResponse{
			JSONRPC: "2.0",
			Error:   &rpcError{Code: errParse, Message: "parse error"},
		})
	}

	if req.JSONRPC != "2.0" {
		return marshalResponse(rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: errInvalidReq, Message: "invalid jsonrpc version"},
		})
	}

	var result interface{}
	var rpcErr *rpcError

	switch req.Method {
	case "initialize":
		result = s.handleInitialize(req.Params)
	case "tools/list":
		result = s.handleToolsList()
	case "tools/call":
		if err := s.rebindFromHost(); err != nil {
			rpcErr = &rpcError{Code: errInternal, Message: err.Error()}
			break
		}
		if !s.ProjectBound() && s.bind != nil {
			rpcErr = &rpcError{Code: errInternal, Message: "no RTMX project resolved"}
			break
		}
		result, rpcErr = s.handleToolsCall(req.Params)
	case "notifications/initialized":
		// Client acknowledgment; no response needed per MCP spec.
		// Return empty to signal no-op to callers.
		return nil
	case "notifications/roots/list_changed":
		return nil
	default:
		rpcErr = &rpcError{Code: errNoMethod, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}

	resp := rpcResponse{
		JSONRPC: "2.0",
		ID:      req.ID,
	}
	if rpcErr != nil {
		resp.Error = rpcErr
	} else {
		resp.Result = result
	}

	return marshalResponse(resp)
}

func marshalResponse(resp rpcResponse) []byte {
	data, _ := json.Marshal(resp)
	return data
}

// ----- HTTP Handler -----

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	input, err := io.ReadAll(r.Body)
	if err != nil {
		writeRPCError(w, nil, errParse, "read error")
		return
	}

	resp := s.processRPC(input)
	if resp == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(resp)
}

func writeRPCError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(marshalResponse(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	}))
}

// ----- MCP method handlers -----

func (s *Server) handleInitialize(params json.RawMessage) interface{} {
	s.rootsAdvertised = clientAdvertisesRoots(params)
	return map[string]interface{}{
		"protocolVersion": "2024-11-05",
		"capabilities": map[string]interface{}{
			"tools": map[string]interface{}{},
		},
		"serverInfo": map[string]interface{}{
			"name":    "rtmx",
			"version": "1.0.0",
		},
	}
}

func clientAdvertisesRoots(params json.RawMessage) bool {
	if len(params) == 0 {
		return false
	}
	var p struct {
		Capabilities struct {
			Roots json.RawMessage `json:"roots"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return false
	}
	return len(p.Capabilities.Roots) > 0 && string(p.Capabilities.Roots) != "null"
}

// ProjectBound reports whether a database path has been resolved.
func (s *Server) ProjectBound() bool {
	return s.dbPath != ""
}

func (s *Server) explicitProjectBound() bool {
	return s.bind != nil && (strings.TrimSpace(s.bind.ProjectFlag) != "" || strings.TrimSpace(s.bind.EnvProject) != "")
}

func (s *Server) rebindFromHost() error {
	if s.bind == nil || s.explicitProjectBound() || s.listingRoots {
		return nil
	}
	in := config.MCPProjectInput{Cwd: s.bind.Cwd}
	if s.rootsAdvertised && s.stdio != nil {
		roots, err := s.fetchRoots()
		if err != nil {
			return err
		}
		in.Roots = roots
		in.RootsSet = true
	}
	binding, err := config.ResolveMCPProject(in)
	if err != nil {
		return err
	}
	s.applyBinding(binding)
	return nil
}

func (s *Server) applyBinding(b *config.MCPProjectBinding) {
	changed := s.boundRoot != b.Root || s.dbPath != b.DBPath || s.bindSource != b.Source
	s.dbPath = b.DBPath
	s.cfg = b.Config
	s.boundRoot = b.Root
	s.bindSource = b.Source
	claimsDir := filepath.Join(filepath.Dir(b.DBPath), "claims")
	s.claims, _ = orchestration.NewClaimStore(claimsDir)
	if changed {
		s.printBinding()
	}
}

func (s *Server) printBinding() {
	if s.dbPath == "" {
		return
	}
	line := config.FormatMCPBinding(&config.MCPProjectBinding{
		Root:   s.boundRoot,
		DBPath: s.dbPath,
		Source: s.bindSource,
	})
	_, _ = fmt.Fprintf(os.Stderr, "RTMX MCP server -- %s\n", line)
}

func (s *Server) fetchRoots() ([]string, error) {
	if s.stdio == nil {
		return nil, fmt.Errorf("MCP roots require stdio transport")
	}
	s.listingRoots = true
	defer func() { s.listingRoots = false }()

	s.stdio.next++
	id := fmt.Sprintf("rtmx-roots-%d", s.stdio.next)
	req, _ := json.Marshal(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "roots/list",
	})
	if _, err := s.stdio.out.Write(append(req, '\n')); err != nil {
		return nil, fmt.Errorf("write roots/list: %w", err)
	}

	for s.stdio.scanner.Scan() {
		line := append([]byte(nil), s.stdio.scanner.Bytes()...)
		if len(line) == 0 {
			continue
		}
		var raw map[string]interface{}
		if err := json.Unmarshal(line, &raw); err != nil {
			continue
		}
		if method, _ := raw["method"].(string); method != "" {
			resp := s.processRPC(line)
			if resp != nil {
				if _, err := s.stdio.out.Write(append(resp, '\n')); err != nil {
					return nil, fmt.Errorf("write error: %w", err)
				}
			}
			continue
		}
		if fmt.Sprint(raw["id"]) != id {
			continue
		}
		if raw["error"] != nil {
			return nil, fmt.Errorf("roots/list failed: %v", raw["error"])
		}
		return parseRootURIs(raw["result"]), nil
	}
	if err := s.stdio.scanner.Err(); err != nil {
		return nil, err
	}
	return nil, io.EOF
}

func parseRootURIs(result interface{}) []string {
	m, _ := result.(map[string]interface{})
	rawRoots, _ := m["roots"].([]interface{})
	var out []string
	for _, item := range rawRoots {
		root, _ := item.(map[string]interface{})
		uri, _ := root["uri"].(string)
		if uri != "" {
			out = append(out, uri)
		}
	}
	return out
}

func (s *Server) handleToolsList() interface{} {
	filterSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"category": map[string]interface{}{
				"type":        "string",
				"description": "Filter by category (e.g. CLI, MCP, ADAPT). Omit for all categories.",
			},
			"status": map[string]interface{}{
				"type":        "string",
				"description": "Filter by status: COMPLETE, PARTIAL, MISSING, or NOT_STARTED. Omit for all statuses.",
			},
			"limit": map[string]interface{}{
				"type":        "integer",
				"description": "Maximum number of items to return. Omit for all items.",
			},
		},
	}

	tools := []toolDef{
		{
			Name:        "status",
			Description: "RTM completion counts and percentages (~15 tokens/req, filterable by category/status)",
			InputSchema: filterSchema,
		},
		{
			Name:        "backlog",
			Description: "Prioritized incomplete requirements (~27 tokens/req, filterable by category/status)",
			InputSchema: filterSchema,
		},
		{
			Name:        "health",
			Description: "Health checks on the RTM database (~100 tokens fixed)",
			InputSchema: map[string]interface{}{"type": "object", "properties": map[string]interface{}{}},
		},
		{
			Name:        "deps",
			Description: "Dependency info: specific req ~50 tokens, overview ~19 tokens/req",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"req_id": map[string]interface{}{
						"type":        "string",
						"description": "Requirement ID (e.g. REQ-GO-001). Omit for overview.",
					},
					"limit": map[string]interface{}{
						"type":        "integer",
						"description": "Maximum number of items in overview mode. Omit for all items.",
					},
				},
			},
		},
		{
			Name:        "verify",
			Description: "Run tests, map results to requirements, update database (~30 tokens/req)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"command": map[string]interface{}{
						"type":        "string",
						"description": "Test command to run (e.g. 'npm test', 'pytest -v', 'go test ./...'). If omitted, auto-detects from project files.",
					},
				},
			},
		},
		{
			Name:        "markers",
			Description: "Requirement markers in test files (~22 tokens/req, filterable by category/status)",
			InputSchema: filterSchema,
		},
		{
			Name:        "next",
			Description: "Work webs and highest-priority unblocked requirement (~30 tokens/req, filterable)",
			InputSchema: filterSchema,
		},
		{
			Name:        "claim",
			Description: "Claim a requirement for an agent (~35 tokens, mutation: requires agent_id)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"req_id":   map[string]interface{}{"type": "string", "description": "Requirement ID to claim"},
					"agent_id": map[string]interface{}{"type": "string", "description": "Agent identity claiming the requirement"},
				},
				"required": []string{"req_id", "agent_id"},
			},
		},
		{
			Name:        "release",
			Description: "Release a claimed requirement (~25 tokens, mutation: requires agent_id)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"req_id":   map[string]interface{}{"type": "string", "description": "Requirement ID to release"},
					"agent_id": map[string]interface{}{"type": "string", "description": "Agent identity releasing the requirement"},
				},
				"required": []string{"req_id", "agent_id"},
			},
		},
		{
			Name:        "release_assign",
			Description: "Assign requirements to a version (~35 tokens, mutation: requires agent_id)",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"version":  map[string]interface{}{"type": "string", "description": "Target version (e.g., v0.4.0)"},
					"req_ids":  map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "string"}, "description": "Requirement IDs to assign"},
					"agent_id": map[string]interface{}{"type": "string", "description": "Agent identity performing the assignment"},
				},
				"required": []string{"version", "req_ids", "agent_id"},
			},
		},
		{
			Name:        "set_status",
			Description: "Set a requirement status with provenance (~35 tokens, mutation: requires agent_id). Rejects COMPLETE.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"req_id":   map[string]interface{}{"type": "string", "description": "Requirement ID to update"},
					"status":   map[string]interface{}{"type": "string", "description": "New status (e.g. PARTIAL, MISSING, NOT_STARTED). COMPLETE is rejected."},
					"agent_id": map[string]interface{}{"type": "string", "description": "Agent identity performing the change"},
					"reason":   map[string]interface{}{"type": "string", "description": "Why the status is being set (provenance)"},
				},
				"required": []string{"req_id", "status", "agent_id"},
			},
		},
	}
	tools = append(tools, scientificToolDefs()...)

	return map[string]interface{}{"tools": tools}
}

func (s *Server) handleToolsCall(params json.RawMessage) (interface{}, *rpcError) {
	var call toolCallParams
	if err := json.Unmarshal(params, &call); err != nil {
		return nil, &rpcError{Code: errInvalidReq, Message: "invalid params"}
	}

	db, err := database.Load(s.dbPath)
	if err != nil {
		s.logToolCall(call.Name, 0, true)
		return errorResult(fmt.Sprintf("failed to load database: %v", err)), nil
	}

	var data interface{}

	filter := parseFilter(call.Arguments)

	// REQ-MONO-072i: read-only tools see effective status. In required mode a
	// COMPLETE row without a valid verifier attestation is not COMPLETE. Never
	// applied to tools that save the database.
	if attestationReadTools[call.Name] {
		s.applyReferenceView(db) // REQ-MONO-072c
		s.applyAttestationView(db)
	}

	switch call.Name {
	case "status":
		data = s.toolStatus(db, filter)
	case "backlog":
		data = s.toolBacklog(db, filter)
	case "health":
		data = s.toolHealth(db)
	case "deps":
		reqID, _ := call.Arguments["req_id"].(string)
		limit := filter.Limit
		data, err = s.toolDeps(db, reqID, limit)
		if err != nil {
			s.logToolCall(call.Name, 0, true)
			return errorResult(err.Error()), nil
		}
	case "verify":
		command, _ := call.Arguments["command"].(string)
		data = s.toolVerify(db, command)
	case "markers":
		data = s.toolMarkers(db, filter)
	case "next":
		data = s.toolNext(db, filter)
	case "claim":
		result, rpcErr := s.toolClaim(call.Arguments)
		s.logToolResult(call.Name, result)
		return result, rpcErr
	case "release":
		result, rpcErr := s.toolRelease(call.Arguments)
		s.logToolResult(call.Name, result)
		return result, rpcErr
	case "release_assign":
		result, rpcErr := s.toolReleaseAssign(db, call.Arguments)
		s.logToolResult(call.Name, result)
		return result, rpcErr
	case "set_status":
		result, rpcErr := s.toolSetStatus(db, call.Arguments)
		s.logToolResult(call.Name, result)
		return result, rpcErr
	case "loop_tick":
		result, rpcErr := s.toolLoopTick(db, call.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		if tr, ok := result.(toolResult); ok {
			s.logToolResult(call.Name, tr)
			return tr, nil
		}
		data = result
	case "decompose":
		result, rpcErr := s.toolDecompose(db, call.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		if tr, ok := result.(toolResult); ok {
			s.logToolResult(call.Name, tr)
			return tr, nil
		}
		data = result
	case "hygiene":
		data = s.toolHygiene(db, call.Arguments)
	case "cycles":
		data = s.toolCycles(db)
	case "webs":
		data = s.toolWebs(db, call.Arguments)
	case "context":
		data = s.toolContext(db)
	case "delivery_check":
		result, rpcErr := s.toolDeliveryCheck(call.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		if tr, ok := result.(toolResult); ok {
			s.logToolResult(call.Name, tr)
			return tr, nil
		}
		data = result
	case "trade_open":
		result, rpcErr := s.toolTradeOpen(call.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		if tr, ok := result.(toolResult); ok {
			s.logToolResult(call.Name, tr)
			return tr, nil
		}
		data = result
	case "trade_list":
		result, rpcErr := s.toolTradeList(call.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		if tr, ok := result.(toolResult); ok {
			s.logToolResult(call.Name, tr)
			return tr, nil
		}
		data = result
	case "trade_resolve":
		result, rpcErr := s.toolTradeResolve(call.Arguments)
		if rpcErr != nil {
			return nil, rpcErr
		}
		if tr, ok := result.(toolResult); ok {
			s.logToolResult(call.Name, tr)
			return tr, nil
		}
		data = result
	default:
		return nil, &rpcError{Code: errNoMethod, Message: fmt.Sprintf("unknown tool: %s", call.Name)}
	}

	jsonBytes, err := json.Marshal(data)
	if err != nil {
		s.logToolCall(call.Name, 0, true)
		return errorResult(fmt.Sprintf("failed to marshal result: %v", err)), nil
	}

	s.logToolCall(call.Name, len(jsonBytes), false)

	return toolResult{
		Content: []toolContent{
			{Type: "text", Text: string(jsonBytes)},
		},
	}, nil
}

// logToolCall logs response size metrics to stderr for observability.
// Token estimate uses the 4-bytes-per-token heuristic for JSON-dense content.
func (s *Server) logToolCall(tool string, bytes int, isError bool) {
	if s.quiet {
		return
	}
	tokens := (bytes + 3) / 4 // ceil(bytes/4)
	if isError {
		s.logger.Printf("[rtmx-mcp] tool=%s bytes=%d tokens=%d error=true", tool, bytes, tokens)
	} else {
		s.logger.Printf("[rtmx-mcp] tool=%s bytes=%d tokens=%d", tool, bytes, tokens)
	}
}

// logToolResult logs response size for mutation tools that return early.
func (s *Server) logToolResult(tool string, result interface{}) {
	if s.quiet {
		return
	}
	data, err := json.Marshal(result)
	if err != nil {
		s.logToolCall(tool, 0, true)
		return
	}
	tr, ok := result.(toolResult)
	s.logToolCall(tool, len(data), ok && tr.IsError)
}

func errorResult(msg string) toolResult {
	return toolResult{
		Content: []toolContent{{Type: "text", Text: msg}},
		IsError: true,
	}
}

// ----- Filter helpers -----

// toolFilter holds common filter parameters for MCP tools.
type toolFilter struct {
	Category string
	Status   string
	Limit    int
}

// parseFilter extracts common filter arguments from a tools/call request.
func parseFilter(args map[string]interface{}) toolFilter {
	f := toolFilter{}
	if v, ok := args["category"].(string); ok {
		f.Category = strings.ToUpper(v)
	}
	if v, ok := args["status"].(string); ok {
		f.Status = strings.ToUpper(v)
	}
	if v, ok := args["limit"].(float64); ok && v > 0 {
		f.Limit = int(v)
	}
	return f
}

// matchesFilter checks if a requirement passes the category and status filters.
func (f toolFilter) matchesFilter(req *database.Requirement) bool {
	if f.Category != "" && req.Category != f.Category {
		return false
	}
	if f.Status != "" && string(req.Status) != f.Status {
		return false
	}
	return true
}

// applyLimit truncates a slice to the limit if set.
func applyLimit[T any](items []T, limit int) []T {
	if limit > 0 && len(items) > limit {
		return items[:limit]
	}
	return items
}

// toAppliedFilter returns an appliedFilter pointer if any filters are active, nil otherwise.
func (f toolFilter) toAppliedFilter() *appliedFilter {
	if f.Category == "" && f.Status == "" && f.Limit == 0 {
		return nil
	}
	return &appliedFilter{
		Category: f.Category,
		Status:   f.Status,
		Limit:    f.Limit,
	}
}

// ----- Tool implementations -----

// statusResult is the JSON output for the status tool.
type statusResult struct {
	Total         int                    `json:"total"`
	Complete      int                    `json:"complete"`
	Partial       int                    `json:"partial"`
	Missing       int                    `json:"missing"`
	CompletionPct float64                `json:"completion_pct"`
	Categories    []statusCategoryResult `json:"categories"`
	FilteredBy    *appliedFilter         `json:"filtered_by,omitempty"`
}

// appliedFilter describes which filters were applied to a response.
type appliedFilter struct {
	Category string `json:"category,omitempty"`
	Status   string `json:"status,omitempty"`
	Limit    int    `json:"limit,omitempty"`
}

type statusCategoryResult struct {
	Name     string  `json:"name"`
	Total    int     `json:"total"`
	Complete int     `json:"complete"`
	Pct      float64 `json:"pct"`
}

func (s *Server) toolStatus(db *database.Database, filter toolFilter) interface{} {
	// Apply filters to requirements
	var reqs []*database.Requirement
	for _, r := range db.All() {
		if filter.matchesFilter(r) {
			reqs = append(reqs, r)
		}
	}

	complete, partial, missing := 0, 0, 0
	for _, r := range reqs {
		switch r.Status {
		case database.StatusComplete:
			complete++
		case database.StatusPartial:
			partial++
		default:
			missing++
		}
	}

	total := len(reqs)
	pct := 0.0
	if total > 0 {
		pct = float64(complete) / float64(total) * 100
	}
	pct = math.Round(pct*10) / 10

	result := statusResult{
		Total:         total,
		Complete:      complete,
		Partial:       partial,
		Missing:       missing,
		CompletionPct: pct,
		Categories:    make([]statusCategoryResult, 0),
		FilteredBy:    filter.toAppliedFilter(),
	}

	// Group by category
	catMap := make(map[string][]*database.Requirement)
	catOrder := make([]string, 0)
	for _, r := range reqs {
		if _, exists := catMap[r.Category]; !exists {
			catOrder = append(catOrder, r.Category)
		}
		catMap[r.Category] = append(catMap[r.Category], r)
	}

	for _, cat := range catOrder {
		catReqs := catMap[cat]
		catComplete := 0
		for _, r := range catReqs {
			if r.Status == database.StatusComplete {
				catComplete++
			}
		}
		catPct := 0.0
		if len(catReqs) > 0 {
			catPct = float64(catComplete) / float64(len(catReqs)) * 100
		}
		catPct = math.Round(catPct*10) / 10

		result.Categories = append(result.Categories, statusCategoryResult{
			Name:     cat,
			Total:    len(catReqs),
			Complete: catComplete,
			Pct:      catPct,
		})
	}

	return result
}

// backlogItem is a single item in the backlog tool output.
type backlogItem struct {
	ReqID       string        `json:"req_id"`
	Description string        `json:"description"`
	Priority    string        `json:"priority"`
	Status      string        `json:"status"`
	Effort      float64       `json:"effort_weeks"`
	Blocked     bool          `json:"blocked"`
	Blocks      int           `json:"blocks"`
	ACs         []acView      `json:"acs,omitempty"`
	Bindings    []bindingView `json:"test_bindings,omitempty"`
	ACGapCount  int           `json:"ac_gap_count,omitempty"`
	Gaps        []acGap       `json:"gaps,omitempty"`
}

// backlogResult is the JSON output for the backlog tool.
type backlogResult struct {
	TotalIncomplete int           `json:"total_incomplete"`
	Items           []backlogItem `json:"items"`
}

func (s *Server) toolBacklog(db *database.Database, filter toolFilter) interface{} {
	incomplete := db.Backlog()

	items := make([]backlogItem, 0, len(incomplete))
	for _, req := range incomplete {
		if !filter.matchesFilter(req) {
			continue
		}

		blocked := req.IsBlocked(db)
		blocksCount := 0
		for _, r := range db.All() {
			if r.Dependencies.Contains(req.ReqID) && r.IsIncomplete() {
				blocksCount++
			}
		}

		item := backlogItem{
			ReqID:       req.ReqID,
			Description: req.RequirementText,
			Priority:    string(req.Priority),
			Status:      string(req.Status),
			Effort:      req.EffortWeeks,
			Blocked:     blocked,
			Blocks:      blocksCount,
		}
		s.attachACSurface(&item.ACs, &item.Bindings, &item.Gaps, &item.ACGapCount, req.ReqID, nil)
		items = append(items, item)
	}

	items = applyLimit(items, filter.Limit)

	return backlogResult{
		TotalIncomplete: len(items),
		Items:           items,
	}
}

func (s *Server) toolHealth(db *database.Database) interface{} {
	counts := db.StatusCounts()
	total := db.Len()
	complete := counts[database.StatusComplete]
	partial := counts[database.StatusPartial]
	missing := counts[database.StatusMissing] + counts[database.StatusNotStarted]
	pct := db.CompletionPercentage()

	type checkEntry struct {
		Name    string `json:"name"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}

	checks := make([]checkEntry, 0)

	// Check 1: database loaded
	checks = append(checks, checkEntry{
		Name:    "rtm_loads",
		Status:  "PASS",
		Message: fmt.Sprintf("RTM database loaded: %d requirements", total),
	})

	// Check 2: orphaned dependencies
	orphanCount := 0
	for _, req := range db.All() {
		for dep := range req.Dependencies {
			if len(dep) > 0 && dep[0] != '@' && !db.Exists(dep) {
				orphanCount++
			}
		}
	}
	if orphanCount > 0 {
		checks = append(checks, checkEntry{
			Name:    "orphaned_deps",
			Status:  "FAIL",
			Message: fmt.Sprintf("Orphaned dependencies: %d errors", orphanCount),
		})
	} else {
		checks = append(checks, checkEntry{
			Name:    "orphaned_deps",
			Status:  "PASS",
			Message: "No orphaned dependencies",
		})
	}

	// Check 3: test coverage
	withTests := 0
	for _, req := range db.All() {
		if req.HasTest() {
			withTests++
		}
	}
	testPct := 0.0
	if total > 0 {
		testPct = float64(withTests) / float64(total) * 100
	}
	if testPct >= 80 {
		checks = append(checks, checkEntry{
			Name:    "test_coverage",
			Status:  "PASS",
			Message: fmt.Sprintf("Test coverage: %.1f%%", testPct),
		})
	} else {
		checks = append(checks, checkEntry{
			Name:    "test_coverage",
			Status:  "WARN",
			Message: fmt.Sprintf("Test coverage: %.1f%% (%d without tests)", testPct, total-withTests),
		})
	}

	// Determine overall status
	overallStatus := "HEALTHY"
	for _, c := range checks {
		if c.Status == "FAIL" {
			overallStatus = "UNHEALTHY"
			break
		}
		if c.Status == "WARN" {
			overallStatus = "WARNING"
		}
	}

	root := s.boundRoot
	if root == "" && s.dbPath != "" {
		root = s.projectRoot()
	}

	result := struct {
		Status        string       `json:"status"`
		Checks        []checkEntry `json:"checks"`
		ProjectRoot   string       `json:"project_root,omitempty"`
		DBPath        string       `json:"db_path,omitempty"`
		BindingSource string       `json:"binding_source,omitempty"`
		Stats         struct {
			Total      int     `json:"total"`
			Complete   int     `json:"complete"`
			Partial    int     `json:"partial"`
			Missing    int     `json:"missing"`
			Completion float64 `json:"completion_percent"`
		} `json:"stats"`
	}{
		Status:        overallStatus,
		Checks:        checks,
		ProjectRoot:   root,
		DBPath:        s.dbPath,
		BindingSource: config.ObservableMCPBindSource(s.bindSource),
	}
	result.Stats.Total = total
	result.Stats.Complete = complete
	result.Stats.Partial = partial
	result.Stats.Missing = missing
	result.Stats.Completion = math.Round(pct*10) / 10

	return result
}

// depsResult is the JSON output for the deps tool.
type depsResult struct {
	ReqID        string     `json:"req_id,omitempty"`
	Description  string     `json:"description,omitempty"`
	Status       string     `json:"status,omitempty"`
	Dependencies []depEntry `json:"dependencies,omitempty"`
	Dependents   []depEntry `json:"dependents,omitempty"`
	Overview     []depEntry `json:"overview,omitempty"`
}

type depEntry struct {
	ReqID       string `json:"req_id"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status,omitempty"`
	DepsCount   int    `json:"deps_count,omitempty"`
	BlocksCount int    `json:"blocks_count,omitempty"`
}

func (s *Server) toolDeps(db *database.Database, reqID string, limit int) (interface{}, error) {
	g := graph.NewGraph(db)

	if reqID != "" {
		req := db.Get(reqID)
		if req == nil {
			return nil, fmt.Errorf("requirement %s not found", reqID)
		}

		deps := g.Dependencies(reqID)
		dependents := g.Dependents(reqID)

		depEntries := make([]depEntry, 0, len(deps))
		for _, d := range deps {
			r := db.Get(d)
			desc := ""
			status := ""
			if r != nil {
				desc = r.RequirementText
				status = string(r.Status)
			}
			depEntries = append(depEntries, depEntry{
				ReqID:       d,
				Description: desc,
				Status:      status,
			})
		}

		depntEntries := make([]depEntry, 0, len(dependents))
		for _, d := range dependents {
			r := db.Get(d)
			desc := ""
			status := ""
			if r != nil {
				desc = r.RequirementText
				status = string(r.Status)
			}
			depntEntries = append(depntEntries, depEntry{
				ReqID:       d,
				Description: desc,
				Status:      status,
			})
		}

		return depsResult{
			ReqID:        reqID,
			Description:  req.RequirementText,
			Status:       string(req.Status),
			Dependencies: depEntries,
			Dependents:   depntEntries,
		}, nil
	}

	// Overview mode
	type info struct {
		id   string
		deps int
		blks int
		desc string
	}

	var entries []info
	for _, r := range db.All() {
		d := len(g.Dependencies(r.ReqID))
		b := len(g.Dependents(r.ReqID))
		entries = append(entries, info{r.ReqID, d, b, r.RequirementText})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].blks > entries[j].blks
	})

	overview := make([]depEntry, 0, len(entries))
	for _, e := range entries {
		overview = append(overview, depEntry{
			ReqID:       e.id,
			Description: e.desc,
			DepsCount:   e.deps,
			BlocksCount: e.blks,
		})
	}

	overview = applyLimit(overview, limit)

	return depsResult{Overview: overview}, nil
}

// verifyItem is a single entry in the verify tool output.
type verifyItem struct {
	ReqID      string        `json:"req_id"`
	Status     string        `json:"status"`
	Previous   string        `json:"previous_status,omitempty"`
	HasTest    bool          `json:"has_test"`
	TestFunc   string        `json:"test_function,omitempty"`
	TestPassed bool          `json:"test_passed,omitempty"`
	Updated    bool          `json:"updated,omitempty"`
	ACs        []acView      `json:"acs,omitempty"`
	Bindings   []bindingView `json:"test_bindings,omitempty"`
	ACGapCount int           `json:"ac_gap_count,omitempty"`
	Gaps       []acGap       `json:"gaps,omitempty"`
	// AttestationRequired is set when the test passed but COMPLETE needs a
	// broker attestation, which only `rtmx verify --update` can obtain.
	AttestationRequired bool `json:"attestation_required,omitempty"`
	// ReferenceRefused is set when the test passed but COMPLETE was refused
	// because the row's test reference does not resolve (REQ-MONO-072d).
	ReferenceRefused string `json:"reference_refused,omitempty"`
}

// verifyResult is the JSON output for the verify tool.
type verifyResult struct {
	Total    int          `json:"total"`
	Complete int          `json:"complete"`
	Verified int          `json:"verified"`
	Updated  int          `json:"updated"`
	Command  string       `json:"command,omitempty"`
	Items    []verifyItem `json:"items"`
}

// testResult holds the outcome of a single parsed test.
type testResult struct {
	pkg    string
	name   string
	passed bool
	failed bool
}

func (s *Server) toolVerify(db *database.Database, command string) interface{} {
	// Determine test command
	if command == "" {
		command = detectTestCommand(filepath.Dir(s.dbPath))
	}

	// Run the test command and parse output
	testResults := runAndParseTests(command, filepath.Dir(filepath.Dir(s.dbPath)))

	// Map test results to requirements and update database
	items := make([]verifyItem, 0)
	updated := 0
	verified := 0
	complete := 0

	for _, req := range db.All() {
		item := verifyItem{
			ReqID:    req.ReqID,
			HasTest:  req.HasTest(),
			TestFunc: req.TestFunction,
		}

		if req.TestFunction != "" {
			// Try to find a matching test result
			if tr := findMatchingTest(testResults, req.TestFunction); tr != nil {
				verified++
				item.TestPassed = tr.passed

				prevStatus := req.Status
				if tr.passed {
					// Required mode: COMPLETE is minted only by `rtmx verify`
					// through the broker (REQ-MONO-072i); MCP never writes it.
					if s.attestationRequired() {
						if req.Status == database.StatusMissing || req.Status == database.StatusNotStarted {
							req.Status = database.StatusPartial
						}
						item.AttestationRequired = true
					} else if err := s.referenceResolver().Refuse(req, false); err != nil {
						// REQ-MONO-072d: never COMPLETE on an unresolved reference.
						if req.Status == database.StatusMissing || req.Status == database.StatusNotStarted {
							req.Status = database.StatusPartial
						}
						item.ReferenceRefused = err.Error()
					} else {
						req.Status = database.StatusComplete
					}
				} else if tr.failed && req.Status == database.StatusComplete {
					req.Status = database.StatusPartial
				}

				if req.Status != prevStatus {
					item.Previous = string(prevStatus)
					item.Updated = true
					if req.Status == database.StatusComplete || req.Status == database.StatusPartial {
						req.SetStartedDate()
					}
					if req.Status == database.StatusComplete {
						req.SetCompletedDate()
					}
					updated++
				}
			}
		}

		item.Status = string(req.Status)
		if req.Status == database.StatusComplete {
			complete++
		}
		var evidence []acverify.EvidenceHit
		if req.TestFunction != "" {
			if tr := findMatchingTest(testResults, req.TestFunction); tr != nil {
				evidence = append(evidence, acverify.EvidenceHit{
					TestName: tr.name,
					ReqID:    req.ReqID,
					Passed:   tr.passed,
				})
			}
		}
		s.attachACSurface(&item.ACs, &item.Bindings, &item.Gaps, &item.ACGapCount, req.ReqID, evidence)
		items = append(items, item)
	}

	// Save the database if anything changed
	if updated > 0 {
		_ = db.Save(s.dbPath)
	}

	return verifyResult{
		Total:    db.Len(),
		Complete: complete,
		Verified: verified,
		Updated:  updated,
		Command:  command,
		Items:    items,
	}
}

// detectTestCommand determines the test command from project files.
func detectTestCommand(dir string) string {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	switch {
	case exists("Cargo.toml"):
		return "cargo test --workspace"
	case exists("package.json"):
		return "npm test"
	case exists("pyproject.toml"), exists("setup.py"), exists("requirements.txt"):
		return "python3 -m pytest -v"
	case exists("build.gradle"), exists("build.gradle.kts"):
		return "gradle test"
	case exists("Makefile"):
		return "make test"
	default:
		return "go test -json ./..."
	}
}

// runAndParseTests executes a test command and parses the output into test results.
func runAndParseTests(command string, workDir string) []testResult {
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return nil
	}

	testCmd := exec.Command(parts[0], parts[1:]...)
	testCmd.Dir = workDir

	stdout, err := testCmd.StdoutPipe()
	if err != nil {
		return nil
	}
	testCmd.Stderr = nil // discard stderr

	if err := testCmd.Start(); err != nil {
		return nil
	}

	var results []testResult
	scanner := bufio.NewScanner(stdout)

	// Patterns for multi-framework test output parsing
	goTestEvent := regexp.MustCompile(`"Test"\s*:\s*"([^"]+)"`)
	goTestAction := regexp.MustCompile(`"Action"\s*:\s*"(pass|fail|skip)"`)
	cargoPattern := regexp.MustCompile(`^test\s+(\S+)\s+\.\.\.\s+(ok|FAILED|ignored)`)
	pytestPattern := regexp.MustCompile(`^(\S+\.py)::(\S+)\s+(PASSED|FAILED|SKIPPED)`)
	nodePattern := regexp.MustCompile(`^\s*(ok|not ok)\s+\d+\s+[-—]\s*(.+)`)

	for scanner.Scan() {
		line := scanner.Text()

		// Go test JSON format
		if strings.Contains(line, `"Test"`) && strings.Contains(line, `"Action"`) {
			testMatch := goTestEvent.FindStringSubmatch(line)
			actionMatch := goTestAction.FindStringSubmatch(line)
			if len(testMatch) > 1 && len(actionMatch) > 1 {
				tr := testResult{name: testMatch[1]}
				switch actionMatch[1] {
				case "pass":
					tr.passed = true
				case "fail":
					tr.failed = true
				}
				results = append(results, tr)
			}
			continue
		}

		// Cargo test format
		if m := cargoPattern.FindStringSubmatch(line); len(m) > 2 {
			tr := testResult{name: m[1]}
			switch m[2] {
			case "ok":
				tr.passed = true
			case "FAILED":
				tr.failed = true
			}
			results = append(results, tr)
			continue
		}

		// pytest verbose format
		if m := pytestPattern.FindStringSubmatch(line); len(m) > 3 {
			tr := testResult{pkg: m[1], name: m[2]}
			switch m[3] {
			case "PASSED":
				tr.passed = true
			case "FAILED":
				tr.failed = true
			}
			results = append(results, tr)
			continue
		}

		// Node.js TAP-like format
		if m := nodePattern.FindStringSubmatch(line); len(m) > 2 {
			tr := testResult{name: strings.TrimSpace(m[2])}
			tr.passed = m[1] == "ok"
			tr.failed = m[1] == "not ok"
			results = append(results, tr)
			continue
		}
	}

	_ = testCmd.Wait()
	return results
}

// findMatchingTest finds a test result matching a database test_function,
// supporting suffix matching at path separator boundaries.
//
// A test_function of the form A|B names several tests (REQ-MONO-072d); it
// matches the way `rtmx verify` treats lists: any failure fails the row, and
// the row passes only when every named test ran and passed. Some tests not
// having run (and none failing) yields no result, so nothing is promoted.
func findMatchingTest(results []testResult, testFunc string) *testResult {
	if !strings.Contains(testFunc, "|") {
		return findOneTest(results, testFunc)
	}
	names := 0
	found := 0
	failed := false
	var first *testResult
	for _, name := range strings.Split(testFunc, "|") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		names++
		tr := findOneTest(results, name)
		if tr == nil {
			continue
		}
		if first == nil {
			first = tr
		}
		switch {
		case tr.failed:
			found++
			failed = true
		case tr.passed:
			found++
		}
		// A skipped test (neither passed nor failed) counts as not run.
	}
	switch {
	case names == 0 || found == 0:
		return nil
	case failed:
		return &testResult{pkg: first.pkg, name: testFunc, failed: true}
	case found < names:
		return nil
	}
	return &testResult{pkg: first.pkg, name: testFunc, passed: true}
}

func findOneTest(results []testResult, testFunc string) *testResult {
	for i := range results {
		name := results[i].name
		if name == testFunc {
			return &results[i]
		}
		// Suffix match at :: boundary (Rust module paths)
		if strings.HasSuffix(name, "::"+testFunc) {
			return &results[i]
		}
		// Suffix match at . boundary (Python package paths)
		if strings.HasSuffix(name, "."+testFunc) {
			return &results[i]
		}
		// Suffix match at / boundary (Go package paths)
		if strings.HasSuffix(name, "/"+testFunc) {
			return &results[i]
		}
		// Partial name match (test_database matches test_database_setup)
		if strings.Contains(name, testFunc) {
			return &results[i]
		}
	}
	return nil
}

// markerEntry is a single marker in the markers tool output.
type markerEntry struct {
	ReqID    string `json:"req_id"`
	Status   string `json:"status"`
	HasTest  bool   `json:"has_test"`
	TestFunc string `json:"test_function,omitempty"`
}

// markersResult is the JSON output for the markers tool.
type markersResult struct {
	Total     int           `json:"total"`
	WithTests int           `json:"with_tests"`
	Missing   int           `json:"missing"`
	Items     []markerEntry `json:"items"`
}

func (s *Server) toolMarkers(db *database.Database, filter toolFilter) interface{} {
	items := make([]markerEntry, 0)
	withTests := 0

	for _, req := range db.All() {
		if !filter.matchesFilter(req) {
			continue
		}

		hasTest := req.HasTest()
		if hasTest {
			withTests++
		}

		items = append(items, markerEntry{
			ReqID:    req.ReqID,
			Status:   string(req.Status),
			HasTest:  hasTest,
			TestFunc: req.TestFunction,
		})
	}

	items = applyLimit(items, filter.Limit)

	return markersResult{
		Total:     len(items),
		WithTests: withTests,
		Missing:   len(items) - withTests,
		Items:     items,
	}
}

// nextWebResult is a single web in the next tool output.
type nextWebResult struct {
	ID          int      `json:"id"`
	Size        int      `json:"size"`
	Unblocked   int      `json:"unblocked"`
	Blocked     int      `json:"blocked"`
	EffortWeeks float64  `json:"effort_weeks"`
	Members     []string `json:"members"`
	TopItem     string   `json:"top_item,omitempty"`
	TopPriority string   `json:"top_priority,omitempty"`
}

// nextResult is the JSON output for the next tool.
type nextResult struct {
	TotalWebs        int             `json:"total_webs"`
	TotalIncomplete  int             `json:"total_incomplete"`
	TotalEffortWeeks float64         `json:"total_effort_weeks"`
	Webs             []nextWebResult `json:"webs"`
	Delivery         *deliveryPlan   `json:"delivery,omitempty"`
}

func (s *Server) toolNext(db *database.Database, filter toolFilter) interface{} {
	g := graph.NewGraph(db)
	webs := g.DetectWebs()

	result := nextResult{
		Webs: make([]nextWebResult, 0, len(webs)),
	}

	for i, web := range webs {
		// If category filter set, skip webs that have no members in that category
		if filter.Category != "" {
			hasMatch := false
			for _, id := range web.IDs {
				r := db.Get(id)
				if r != nil && r.Category == filter.Category {
					hasMatch = true
					break
				}
			}
			if !hasMatch {
				continue
			}
		}

		result.TotalIncomplete += len(web.IDs)
		result.TotalEffortWeeks += web.TotalEffort

		wr := nextWebResult{
			ID:          i + 1,
			Size:        len(web.IDs),
			Unblocked:   len(web.Unblocked),
			Blocked:     len(web.Blocked),
			EffortWeeks: web.TotalEffort,
			Members:     web.IDs,
		}

		// Find top-priority unblocked item
		if len(web.Unblocked) > 0 {
			var bestReq *database.Requirement
			for _, id := range web.Unblocked {
				r := db.Get(id)
				if r == nil {
					continue
				}
				if bestReq == nil || r.Priority.Weight() < bestReq.Priority.Weight() {
					bestReq = r
				}
			}
			if bestReq != nil {
				wr.TopItem = bestReq.ReqID
				wr.TopPriority = string(bestReq.Priority)
			}
		}

		result.Webs = append(result.Webs, wr)
	}

	result.TotalWebs = len(result.Webs)
	result.Webs = applyLimit(result.Webs, filter.Limit)
	plan := s.planDelivery(db, webs, filter.Category)
	result.Delivery = &plan

	return result
}

// ----- Mutation tools -----

func (s *Server) toolClaim(args map[string]interface{}) (interface{}, *rpcError) {
	reqID, _ := args["req_id"].(string)
	agentID, _ := args["agent_id"].(string)

	if reqID == "" || agentID == "" {
		return errorResult("req_id and agent_id are required"), nil
	}
	if s.claims == nil {
		return errorResult("claims store not initialized"), nil
	}

	claim, err := s.claims.Claim(reqID, agentID)
	if err != nil {
		return errorResult(err.Error()), nil
	}

	data, _ := json.Marshal(claim)
	return toolResult{
		Content: []toolContent{{Type: "text", Text: string(data)}},
	}, nil
}

func (s *Server) toolRelease(args map[string]interface{}) (interface{}, *rpcError) {
	reqID, _ := args["req_id"].(string)
	agentID, _ := args["agent_id"].(string)

	if reqID == "" || agentID == "" {
		return errorResult("req_id and agent_id are required"), nil
	}
	if s.claims == nil {
		return errorResult("claims store not initialized"), nil
	}

	if err := s.claims.Release(reqID, agentID); err != nil {
		return errorResult(err.Error()), nil
	}

	result := map[string]interface{}{
		"released": reqID,
		"agent_id": agentID,
	}
	data, _ := json.Marshal(result)
	return toolResult{
		Content: []toolContent{{Type: "text", Text: string(data)}},
	}, nil
}

func (s *Server) toolReleaseAssign(db *database.Database, args map[string]interface{}) (interface{}, *rpcError) {
	version, _ := args["version"].(string)
	agentID, _ := args["agent_id"].(string)
	reqIDsRaw, _ := args["req_ids"].([]interface{})

	if version == "" || agentID == "" || len(reqIDsRaw) == 0 {
		return errorResult("version, agent_id, and req_ids are required"), nil
	}

	var assigned []string
	var errs []string

	for _, raw := range reqIDsRaw {
		id, ok := raw.(string)
		if !ok {
			continue
		}
		req := db.Get(id)
		if req == nil {
			errs = append(errs, fmt.Sprintf("%s: not found", id))
			continue
		}
		req.SetTargetVersion(version)
		assigned = append(assigned, id)
	}

	// Save the database
	if len(assigned) > 0 {
		if err := db.Save(s.dbPath); err != nil {
			return errorResult(fmt.Sprintf("failed to save database: %v", err)), nil
		}
	}

	result := map[string]interface{}{
		"version":  version,
		"assigned": assigned,
		"agent_id": agentID,
	}
	if len(errs) > 0 {
		result["errors"] = errs
	}
	data, _ := json.Marshal(result)
	return toolResult{
		Content: []toolContent{{Type: "text", Text: string(data)}},
	}, nil
}

// toolSetStatus sets a requirement's status with provenance. It deliberately
// REFUSES to set COMPLETE: completion is verify-driven (tests decide closure),
// so allowing an agent to mark a requirement COMPLETE would reintroduce a
// self-grading loop. All other valid statuses (PARTIAL, MISSING, NOT_STARTED)
// are permitted — e.g. to reopen a regressed requirement or park work.
func (s *Server) toolSetStatus(db *database.Database, args map[string]interface{}) (interface{}, *rpcError) {
	reqID, _ := args["req_id"].(string)
	statusStr, _ := args["status"].(string)
	agentID, _ := args["agent_id"].(string)
	reason, _ := args["reason"].(string)

	if reqID == "" || statusStr == "" || agentID == "" {
		return errorResult("req_id, status, and agent_id are required"), nil
	}
	status, err := database.ParseStatus(statusStr)
	if err != nil {
		return errorResult(err.Error()), nil
	}
	if status == database.StatusComplete {
		// REQ-MONO-072d: when the reference is the problem, say so exactly as
		// verify does.
		if req := db.Get(reqID); req != nil {
			if err := s.referenceResolver().Refuse(req, false); err != nil {
				return errorResult(fmt.Sprintf("%s: cannot record COMPLETE: %v", reqID, err)), nil
			}
		}
		return errorResult("set_status cannot set COMPLETE; completion comes from verify (tests decide closure)"), nil
	}

	req := db.Get(reqID)
	if req == nil {
		return errorResult(fmt.Sprintf("%s: not found", reqID)), nil
	}
	previous := req.Status
	req.Status = status
	if err := db.Save(s.dbPath); err != nil {
		return errorResult(fmt.Sprintf("failed to save database: %v", err)), nil
	}

	result := map[string]interface{}{
		"req_id":   reqID,
		"status":   status.String(),
		"previous": previous.String(),
		"agent_id": agentID,
		"reason":   reason,
	}
	data, _ := json.Marshal(result)
	return toolResult{
		Content: []toolContent{{Type: "text", Text: string(data)}},
	}, nil
}
