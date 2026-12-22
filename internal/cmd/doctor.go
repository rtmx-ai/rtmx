package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/agentpack"
	"github.com/spf13/cobra"
)

var (
	doctorJSON bool
	doctorFix  bool
	doctorYes  bool
)

func newDoctorCmd() *cobra.Command {
	doctorJSON = false
	doctorFix = false
	doctorYes = false
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose RTMX host state (MCP configs and broker install)",
		Long: `Read-only diagnosis of machine-global RTMX state.

  rtmx doctor                  aggregate MCP and broker checks
  rtmx doctor mcp              scan Cursor, Claude, and Codex MCP configs
  rtmx doctor mcp --json       machine-readable findings
  rtmx doctor mcp --fix --yes  remove unlabeled absolute cwd pins after backup`,
		RunE: runDoctor,
	}
	cmd.Flags().BoolVar(&doctorJSON, "json", false, "output as JSON")
	cmd.Flags().BoolVar(&doctorFix, "fix", false, "repair MCP configs and delegate broker repair")
	cmd.Flags().BoolVar(&doctorYes, "yes", false, "apply --fix without prompting")
	mcp := &cobra.Command{
		Use:   "mcp",
		Short: "Scan host MCP configs for sticky cwd pins and wrong-project risk",
		Long: `Read-only scan of known host MCP config locations:

  Cursor user:      ~/.cursor/mcp.json
  Cursor workspace: .cursor/mcp.json
  Claude Code:      ~/.claude.json and .mcp.json
  Codex:            ~/.codex/config.toml and .codex/config.toml

Reports unlabeled absolute cwd pins, labeled --pin entries as intentional,
duplicate RTMX servers that resolve to different projects, a server command
that does not resolve on PATH, and the effective binding when determinable.
Missing files are skipped. Exit non-zero when defects exist.

--fix writes a timestamped backup, then removes unlabeled absolute cwd pins.
Labeled pins are preserved. Non-interactive runs require --yes.`,
		RunE: runDoctorMCP,
	}
	mcp.Flags().BoolVar(&doctorJSON, "json", false, "output as JSON")
	mcp.Flags().BoolVar(&doctorFix, "fix", false, "repair unlabeled absolute cwd pins")
	mcp.Flags().BoolVar(&doctorYes, "yes", false, "apply --fix without prompting")
	cmd.AddCommand(mcp)
	return cmd
}

func init() {
	rootCmd.AddCommand(newDoctorCmd())
}

type doctorFinding struct {
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Path     string `json:"path"`
	Server   string `json:"server,omitempty"`
	Message  string `json:"message"`
	Cwd      string `json:"cwd,omitempty"`
	Binding  string `json:"binding,omitempty"`
}

type doctorReport struct {
	Status   string          `json:"status"`
	Findings []doctorFinding `json:"findings"`
	Scanned  []string        `json:"scanned"`
	Skipped  []string        `json:"skipped"`
	Changes  []doctorChange  `json:"changes,omitempty"`
	Reload   string          `json:"reload,omitempty"`
}

type doctorChange struct {
	Path   string `json:"path"`
	Server string `json:"server"`
	Action string `json:"action"`
	Cwd    string `json:"cwd,omitempty"`
	Backup string `json:"backup,omitempty"`
}

const doctorReloadNotice = "Reload MCP in Cursor, Claude, and Codex so the repaired config takes effect."

type mcpServerEntry struct {
	Name    string
	Command string
	Args    []string
	Cwd     string
	Pin     string
	Env     map[string]string
}

func runDoctorMCP(cmd *cobra.Command, args []string) error {
	var changes []doctorChange
	if doctorFix {
		applied, err := applyDoctorMCPFix(cmd)
		if err != nil {
			return err
		}
		changes = applied
	}
	report, err := scanDoctorMCP()
	if err != nil {
		return err
	}
	report.Changes = changes
	if len(changes) > 0 {
		report.Reload = doctorReloadNotice
	}
	if doctorJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		printDoctorMCP(cmd, report)
		if len(changes) > 0 {
			cmd.Println(doctorReloadNotice)
		}
	}
	if report.Status != "ok" {
		return NewExitError(1, "mcp host config has defects")
	}
	return nil
}

func printDoctorMCP(cmd *cobra.Command, report doctorReport) {
	cmd.Printf("MCP doctor: %s\n", report.Status)
	for _, path := range report.Scanned {
		cmd.Printf("scanned: %s\n", path)
	}
	for _, path := range report.Skipped {
		cmd.Printf("skipped: %s\n", path)
	}
	if len(report.Findings) == 0 {
		cmd.Println("no findings")
		return
	}
	for _, f := range report.Findings {
		cmd.Printf("%s %s %s: %s\n", f.Severity, f.Kind, f.Path, f.Message)
	}
}

func scanDoctorMCP() (doctorReport, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctorReport{}, fmt.Errorf("home directory: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return doctorReport{}, fmt.Errorf("working directory: %w", err)
	}
	targets := []string{
		filepath.Join(home, ".cursor", "mcp.json"),
		filepath.Join(cwd, ".cursor", "mcp.json"),
		filepath.Join(home, ".claude.json"),
		filepath.Join(cwd, ".mcp.json"),
		filepath.Join(home, ".codex", "config.toml"),
		filepath.Join(cwd, ".codex", "config.toml"),
	}

	report := doctorReport{Status: "ok", Findings: []doctorFinding{}, Scanned: []string{}, Skipped: []string{}}
	var rtmxBinds []rtmxBind
	for _, path := range targets {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				report.Skipped = append(report.Skipped, path)
				continue
			}
			return doctorReport{}, err
		}
		if info.IsDir() {
			report.Skipped = append(report.Skipped, path)
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return doctorReport{}, err
		}
		report.Scanned = append(report.Scanned, path)
		servers, err := parseMCPServers(path, data)
		if err != nil {
			report.Findings = append(report.Findings, doctorFinding{
				Kind:     "parse_error",
				Severity: "defect",
				Path:     path,
				Message:  err.Error(),
			})
			continue
		}
		for _, srv := range servers {
			findings, bind := diagnoseMCPServer(path, srv)
			report.Findings = append(report.Findings, findings...)
			if bind != nil {
				rtmxBinds = append(rtmxBinds, *bind)
			}
		}
	}
	report.Findings = append(report.Findings, duplicateRTMXFindings(rtmxBinds)...)
	for _, f := range report.Findings {
		if f.Severity == "defect" {
			report.Status = "defects"
			break
		}
	}
	return report, nil
}

type rtmxBind struct {
	Path    string
	Server  string
	Project string
}

func diagnoseMCPServer(path string, srv mcpServerEntry) ([]doctorFinding, *rtmxBind) {
	var findings []doctorFinding
	if srv.Command != "" {
		if _, err := lookPath(srv.Command); err != nil {
			findings = append(findings, doctorFinding{
				Kind:     "command_missing",
				Severity: "defect",
				Path:     path,
				Server:   srv.Name,
				Message:  fmt.Sprintf("server %s command %q does not resolve on PATH", srv.Name, srv.Command),
			})
		}
	}
	if agentpack.IsAbsoluteProjectCwd(srv.Cwd) {
		if srv.Pin != "" {
			findings = append(findings, doctorFinding{
				Kind:     "intentional_pin",
				Severity: "info",
				Path:     path,
				Server:   srv.Name,
				Cwd:      srv.Cwd,
				Binding:  srv.Cwd,
				Message:  fmt.Sprintf("server %s has labeled pin %s to %s", srv.Name, srv.Pin, srv.Cwd),
			})
		} else {
			findings = append(findings, doctorFinding{
				Kind:     "absolute_cwd",
				Severity: "defect",
				Path:     path,
				Server:   srv.Name,
				Cwd:      srv.Cwd,
				Binding:  srv.Cwd,
				Message:  fmt.Sprintf("server %s pins absolute cwd %s", srv.Name, srv.Cwd),
			})
		}
	}
	if isRTMXServer(srv) {
		project := effectiveMCPBinding(srv)
		findings = append(findings, doctorFinding{
			Kind:     "effective_binding",
			Severity: "info",
			Path:     path,
			Server:   srv.Name,
			Binding:  project,
			Message:  fmt.Sprintf("server %s effective binding %s", srv.Name, project),
		})
		return findings, &rtmxBind{Path: path, Server: srv.Name, Project: project}
	}
	return findings, nil
}

func lookPath(command string) (string, error) {
	if filepath.IsAbs(command) {
		if _, err := os.Stat(command); err != nil {
			return "", err
		}
		return command, nil
	}
	return exec.LookPath(command)
}

func isRTMXServer(srv mcpServerEntry) bool {
	base := strings.ToLower(filepath.Base(srv.Command))
	base = strings.TrimSuffix(base, ".exe")
	if base == "rtmx" {
		return true
	}
	for _, a := range srv.Args {
		if a == "mcp-server" {
			return true
		}
	}
	return strings.Contains(strings.ToLower(srv.Name), "rtmx")
}

func effectiveMCPBinding(srv mcpServerEntry) string {
	if srv.Cwd != "" {
		return srv.Cwd
	}
	for i, a := range srv.Args {
		if a == "--project" && i+1 < len(srv.Args) {
			return srv.Args[i+1]
		}
		if strings.HasPrefix(a, "--project=") {
			return strings.TrimPrefix(a, "--project=")
		}
	}
	if srv.Env != nil {
		if v := strings.TrimSpace(srv.Env["RTMX_PROJECT"]); v != "" {
			return v
		}
	}
	return "unbound"
}

func duplicateRTMXFindings(binds []rtmxBind) []doctorFinding {
	projects := map[string][]rtmxBind{}
	for _, b := range binds {
		key := canonicalBindProject(b.Project)
		projects[key] = append(projects[key], b)
	}
	if len(projects) <= 1 {
		return nil
	}
	var findings []doctorFinding
	for _, group := range projects {
		for _, b := range group {
			findings = append(findings, doctorFinding{
				Kind:     "duplicate_rtmx",
				Severity: "defect",
				Path:     b.Path,
				Server:   b.Server,
				Binding:  b.Project,
				Message:  fmt.Sprintf("RTMX server %s resolves to %s while other RTMX servers resolve elsewhere", b.Server, b.Project),
			})
		}
	}
	return findings
}

func parseMCPServers(path string, data []byte) ([]mcpServerEntry, error) {
	if strings.HasSuffix(strings.ToLower(path), ".toml") {
		return parseTOMLMCPServers(data), nil
	}
	return parseJSONMCPServers(data)
}

func parseJSONMCPServers(data []byte) ([]mcpServerEntry, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	servers, _ := raw["mcpServers"].(map[string]any)
	if servers == nil {
		if nested, ok := raw["mcp"].(map[string]any); ok {
			servers, _ = nested["servers"].(map[string]any)
		}
	}
	out := make([]mcpServerEntry, 0, len(servers))
	for name, entry := range servers {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		srv := mcpServerEntry{Name: name}
		srv.Command, _ = m["command"].(string)
		srv.Cwd, _ = m["cwd"].(string)
		if pin, ok := m[agentpack.PinLabelJSON].(string); ok {
			srv.Pin = pin
		}
		if args, ok := m["args"].([]any); ok {
			for _, a := range args {
				if s, ok := a.(string); ok {
					srv.Args = append(srv.Args, s)
				}
			}
		}
		if env, ok := m["env"].(map[string]any); ok {
			srv.Env = map[string]string{}
			for k, v := range env {
				if s, ok := v.(string); ok {
					srv.Env[k] = s
				}
			}
		}
		out = append(out, srv)
	}
	return out, nil
}

var (
	tomlSection = regexp.MustCompile(`(?m)^\s*\[mcp_servers\.([^\]]+)\]\s*$`)
	tomlKV      = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_]+)\s*=\s*(.+?)\s*$`)
)

func parseTOMLMCPServers(data []byte) []mcpServerEntry {
	text := string(data)
	idxs := tomlSection.FindAllStringSubmatchIndex(text, -1)
	var out []mcpServerEntry
	for i, loc := range idxs {
		name := text[loc[2]:loc[3]]
		start := loc[1]
		end := len(text)
		if i+1 < len(idxs) {
			end = idxs[i+1][0]
		}
		body := text[start:end]
		srv := mcpServerEntry{Name: name}
		for _, kv := range tomlKV.FindAllStringSubmatch(body, -1) {
			key, val := kv[1], strings.TrimSpace(kv[2])
			switch key {
			case "command":
				srv.Command = unquoteTOML(val)
			case "cwd":
				srv.Cwd = unquoteTOML(val)
			case agentpack.PinLabelTOML:
				srv.Pin = unquoteTOML(val)
			case "args":
				srv.Args = parseTOMLStringArray(val)
			}
		}
		out = append(out, srv)
	}
	return out
}

func unquoteTOML(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		if unquoted, err := strconv.Unquote(v); err == nil {
			return unquoted
		}
		return unescapeTOMLBasic(v[1 : len(v)-1])
	}
	if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
		return v[1 : len(v)-1]
	}
	return v
}

func unescapeTOMLBasic(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case '\\', '"':
			b.WriteByte(s[i])
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func canonicalBindProject(project string) string {
	project = strings.TrimSpace(project)
	if project == "" || project == "unbound" {
		return project
	}
	return filepath.Clean(project)
}

func parseTOMLStringArray(v string) []string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "[")
	v = strings.TrimSuffix(v, "]")
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		out = append(out, unquoteTOML(strings.TrimSpace(part)))
	}
	return out
}
