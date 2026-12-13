package broker

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rtmx-ai/rtmx/internal/attestation"
)

// WireRequest is the JSON body a client sends over the broker socket.
type WireRequest struct {
	// V is the protocol version the client speaks; omitted means 0
	// (REQ-MONO-075b).
	V int `json:"v,omitempty"`
	// Op selects the operation; omitted means verify. hello asks the daemon to
	// identify itself (REQ-MONO-075f).
	Op             string     `json:"op,omitempty"`
	RequirementID  string     `json:"requirement_id"`
	RequirementIDs []string   `json:"requirement_ids,omitempty"`
	CommitSHA      string     `json:"commit_sha"`
	ClientCommand  []string   `json:"client_command,omitempty"`
	RepoID         string     `json:"repo_id,omitempty"`
	ProjectDir     string     `json:"project_dir,omitempty"`
	Pack           []byte     `json:"pack,omitempty"`
	Gate           GateResult `json:"gate"`
}

// WireResponse is the JSON body the broker returns.
type WireResponse struct {
	// V is the protocol version of this exchange; omitted for v0.
	V     int    `json:"v,omitempty"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Code is a stable machine-readable error code (see protocol.go).
	Code string `json:"code,omitempty"`
	// SupportedVersions accompanies CodeUnsupportedVersion and hello.
	SupportedVersions []int                 `json:"supported_versions,omitempty"`
	Attestation       *attestation.Record   `json:"attestation,omitempty"`
	Attestations      []*attestation.Record `json:"attestations,omitempty"`
	Output            []byte                `json:"output,omitempty"`
	// Daemon is the daemon identity, present in a hello response.
	Daemon *DaemonInfo `json:"daemon,omitempty"`
}

// ServeConfig configures the packaged verifier daemon.
type ServeConfig struct {
	SocketPath string
	KeyPath    string
	WorkDir    string
	Command    []string
	Key        ed25519.PrivateKey // optional; loaded from KeyPath when nil
	// PublicKeyPath is where the daemon publishes its public key at startup
	// (REQ-MONO-072i). Defaults to PublicKeyPath(KeyPath) when KeyPath is set.
	PublicKeyPath string
	// RegistryDir selects registry mode: the verification command comes from
	// the admin-owned registry per repository and Command is ignored
	// (REQ-MONO-071j).
	RegistryDir string
	// CatalogDir is the admin-owned default-runner catalog used for projects
	// with no registry entry (REQ-MONO-073b). Ignored outside registry mode.
	CatalogDir string
	// RegistryOnly disables the catalog even when CatalogDir is set.
	RegistryOnly bool
	// RunnerUser is the unprivileged account that executes repository code. The
	// daemon must run as root to drop to it (REQ-MONO-076b).
	RunnerUser string
	// AllowSameUserRunner is the explicit opt-out for single-user machines:
	// repository code then runs as the key owner and can read the key.
	AllowSameUserRunner bool
	// RunTimeout bounds each run; zero means DefaultRunTimeout (REQ-MONO-077b).
	RunTimeout time.Duration
	// MaxOutputBytes caps combined output per run; zero means
	// DefaultMaxOutputBytes (REQ-MONO-077b).
	MaxOutputBytes int
	// MaxRunSpaceBytes caps runSpace disk usage per run; zero means
	// DefaultMaxRunSpaceBytes (REQ-MONO-077b).
	MaxRunSpaceBytes int64
	// MaxRunSpaceFiles caps runSpace entry count per run; zero means
	// DefaultMaxRunSpaceFiles (REQ-MONO-077b).
	MaxRunSpaceFiles int
	// MaxMemoryBytes sets Linux cgroup memory.max; zero means DefaultMaxMemoryBytes.
	MaxMemoryBytes int64
	// MaxPIDs sets Linux cgroup pids.max; zero means DefaultMaxPIDs.
	MaxPIDs int
	// AllowLocalDev opts the daemon into the local-dev execution tier for all
	// runs (retaining rtmx-runner key isolation, stamping tier: local-dev).
	// Administrator-only daemon flag (REQ-MONO-077f).
	AllowLocalDev bool
}

// LoadKey reads an ed25519 private key (64 bytes) from path.
func LoadKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("broker: key %s has %d bytes, want %d", path, len(raw), ed25519.PrivateKeySize)
	}
	return ed25519.PrivateKey(raw), nil
}

// Serve listens on SocketPath and handles one JSON request per connection.
func Serve(ctx context.Context, cfg ServeConfig) error {
	if cfg.SocketPath == "" {
		cfg.SocketPath = DefaultBrokerSocket()
	}
	key := cfg.Key
	if key == nil {
		var err error
		key, err = LoadKey(cfg.KeyPath)
		if err != nil {
			return err
		}
	}
	isolation, err := validateIsolation(cfg, os.Geteuid())
	if err != nil {
		return err
	}
	var runAs *RunAs
	var trust *TrustPolicy
	if isolation == IsolationRunnerAccount {
		runAs, err = LookupRunner(cfg.RunnerUser)
		if err != nil {
			return err
		}
		if err := checkKeyNotRunnerOwned(cfg.KeyPath, runAs); err != nil {
			return err
		}
		// Isolating the runner is only half the boundary: what the broker executes
		// and reads as admin must also be out of a developer's reach (076d).
		trust = &TrustPolicy{}
		// A root daemon whose own binary a developer can replace is root for them.
		if exe, err := os.Executable(); err == nil {
			if err := trust.CheckPath("daemon binary", exe); err != nil {
				return err
			}
		}
	}
	pubPath := cfg.PublicKeyPath
	if pubPath == "" && cfg.KeyPath != "" {
		pubPath = PublicKeyPath(cfg.KeyPath)
	}
	if pubPath != "" {
		if err := WritePublicKey(pubPath, key); err != nil {
			return fmt.Errorf("broker: publish public key: %w", err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(cfg.SocketPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(cfg.SocketPath)
	ln, err := net.Listen("unix", cfg.SocketPath)
	if err != nil {
		return fmt.Errorf("broker: listen %s: %w", cfg.SocketPath, err)
	}
	defer func() { _ = ln.Close() }()
	// Developers dial as their login user; the signing key (mode 600,
	// verifier-owned) remains the privilege boundary — not the socket mode.
	_ = os.Chmod(cfg.SocketPath, 0o666)

	info := DaemonInfo{Version: BuildVersion, Mode: ModeFixed, Isolation: string(isolation)}
	if cfg.RegistryDir != "" {
		info.Mode = ModeRegistry
		if cfg.CatalogDir != "" && !cfg.RegistryOnly {
			info.Mode = ModeRegistryCatalog
		}
	}

	errCh := make(chan error, 1)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				select {
				case <-ctx.Done():
					errCh <- nil
				default:
					errCh <- err
				}
				return
			}
			runCfg := Config{
				WorkDir:          cfg.WorkDir,
				Command:          cfg.Command,
				Key:              key,
				RunAs:            runAs,
				Trust:            trust,
				RunTimeout:       cfg.RunTimeout,
				MaxOutputBytes:   cfg.MaxOutputBytes,
				MaxRunSpaceBytes: cfg.MaxRunSpaceBytes,
				MaxRunSpaceFiles: cfg.MaxRunSpaceFiles,
				MaxMemoryBytes:   cfg.MaxMemoryBytes,
				MaxPIDs:          cfg.MaxPIDs,
				LocalDev:         cfg.AllowLocalDev,
			}
			if cfg.RegistryDir != "" {
				runCfg.Registry = &Registry{Dir: cfg.RegistryDir}
				runCfg.RegistryOnly = cfg.RegistryOnly
				if cfg.CatalogDir != "" {
					runCfg.Catalog = &Catalog{Dir: cfg.CatalogDir}
				}
			}
			go handleConn(conn, runCfg, info)
		}
	}()

	select {
	case <-ctx.Done():
		_ = ln.Close()
		return nil
	case err := <-errCh:
		return err
	}
}

func handleConn(conn net.Conn, cfg Config, info DaemonInfo) {
	defer func() { _ = conn.Close() }()
	enc := json.NewEncoder(conn)
	var wreq WireRequest
	if err := json.NewDecoder(conn).Decode(&wreq); err != nil {
		_ = enc.Encode(WireResponse{Error: "bad request: " + err.Error(), Code: CodeBadRequest})
		return
	}
	if !supportsProtocol(wreq.V) {
		_ = enc.Encode(unsupportedVersionResponse(wreq.V))
		return
	}
	// Unnumbered (v0) requests keep the v0 response shape: no "v".
	respV := wreq.V
	switch wreq.Op {
	case "", OpVerify:
	case OpHello:
		if wreq.V < 1 {
			_ = enc.Encode(WireResponse{Error: "bad request: hello needs protocol version 1 or later", Code: CodeBadRequest})
			return
		}
		_ = enc.Encode(WireResponse{V: respV, OK: true, Daemon: &info, SupportedVersions: SupportedProtocolVersions()})
		return
	default:
		_ = enc.Encode(WireResponse{V: respV, Error: fmt.Sprintf("bad request: unknown op %q", wreq.Op), Code: CodeBadRequest})
		return
	}
	if wreq.V >= 1 && (strings.TrimSpace(wreq.CommitSHA) == "" ||
		(strings.TrimSpace(wreq.RequirementID) == "" && len(wreq.RequirementIDs) == 0)) {
		_ = enc.Encode(WireResponse{V: respV, Error: "bad request: commit_sha and a requirement id are required", Code: CodeBadRequest})
		return
	}
	res, err := cfg.Run(requestFromWire(wreq))
	if err != nil {
		_ = enc.Encode(WireResponse{V: respV, Error: err.Error()})
		return
	}
	_ = enc.Encode(WireResponse{
		V:            respV,
		OK:           true,
		Attestation:  res.Attestation,
		Attestations: res.Attestations,
		Output:       res.Output,
	})
}

func requestFromWire(w WireRequest) Request {
	return Request{
		RequirementID:  w.RequirementID,
		RequirementIDs: w.RequirementIDs,
		CommitSHA:      w.CommitSHA,
		ClientCommand:  w.ClientCommand,
		RepoID:         w.RepoID,
		ProjectDir:     w.ProjectDir,
		Pack:           w.Pack,
		Gate:           w.Gate,
	}
}

func wireFromRequest(r Request, v int) WireRequest {
	return WireRequest{
		V:              v,
		RequirementID:  r.RequirementID,
		RequirementIDs: r.RequirementIDs,
		CommitSHA:      r.CommitSHA,
		ClientCommand:  r.ClientCommand,
		RepoID:         r.RepoID,
		ProjectDir:     r.ProjectDir,
		Pack:           r.Pack,
		Gate:           r.Gate,
	}
}

// DialSubmit sends a verify request to a running broker socket. It offers the
// highest protocol version this build speaks. A daemon that predates
// negotiation ignores the version and answers in the v0 shape; a daemon that
// lists other versions is retried once at the highest version both share
// (REQ-MONO-075b).
func DialSubmit(socketPath string, req Request) (*Result, error) {
	if socketPath == "" {
		socketPath = DefaultBrokerSocket()
	}
	resp, err := roundTrip(socketPath, wireFromRequest(req, ProtocolVersion))
	if err != nil {
		return nil, err
	}
	if !resp.OK && resp.Code == CodeUnsupportedVersion {
		v, ok := highestCommonVersion(resp.SupportedVersions)
		if !ok {
			return nil, noCommonVersionError(resp.SupportedVersions)
		}
		if resp, err = roundTrip(socketPath, wireFromRequest(req, v)); err != nil {
			return nil, err
		}
	}
	if !resp.OK {
		return nil, fmt.Errorf("%s", resp.Error)
	}
	return &Result{
		Attestation:     resp.Attestation,
		Attestations:    resp.Attestations,
		Output:          resp.Output,
		ProtocolVersion: resp.V,
	}, nil
}

func roundTrip(socketPath string, wreq any) (*WireResponse, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("verify: broker not reachable at %s (%v); run `sudo rtmx broker install`", socketPath, err)
	}
	defer func() { _ = conn.Close() }()
	if err := json.NewEncoder(conn).Encode(wreq); err != nil {
		return nil, err
	}
	var resp WireResponse
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// SocketReachable reports whether a broker is listening (no admin).
func SocketReachable(socketPath string) bool {
	if socketPath == "" {
		socketPath = DefaultBrokerSocket()
	}
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
