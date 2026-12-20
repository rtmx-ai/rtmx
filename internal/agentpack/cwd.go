package agentpack

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// PinLabelJSON is the MCP JSON field that marks an intentional --pin cwd.
const PinLabelJSON = "rtmxPin"

// PinLabelTOML is the Codex TOML field that marks an intentional --pin cwd.
const PinLabelTOML = "rtmx_pin"

var tomlCwd = regexp.MustCompile(`(?im)^\s*cwd\s*=\s*["']([^"']+)["']`)

// RejectPackCwd fails closed when a marketplace pack entry sets cwd.
// Pack files stay cwd-free so emit cannot copy an absolute project pin.
func RejectPackCwd(data []byte) error {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	servers, _ := raw["mcpServers"].(map[string]any)
	for name, entry := range servers {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if _, has := m["cwd"]; has {
			return fmt.Errorf("mcp pack server %q must not set cwd", name)
		}
	}
	return nil
}

// AbsoluteCwdFindings reports absolute project cwd pins in MCP JSON or TOML.
// Pack, emit, and bootstrap must keep this list empty unless the user created
// a labeled --pin.
func AbsoluteCwdFindings(data []byte) []string {
	var findings []string
	var raw any
	if err := json.Unmarshal(data, &raw); err == nil {
		walkJSONCwd(raw, "", &findings)
		return findings
	}
	for _, m := range tomlCwd.FindAllSubmatch(data, -1) {
		cwd := string(m[1])
		if IsAbsoluteProjectCwd(cwd) {
			findings = append(findings, cwd)
		}
	}
	return findings
}

func walkJSONCwd(node any, path string, findings *[]string) {
	switch v := node.(type) {
	case map[string]any:
		if cwd, ok := v["cwd"].(string); ok && IsAbsoluteProjectCwd(cwd) {
			*findings = append(*findings, cwd)
		}
		for k, child := range v {
			next := k
			if path != "" {
				next = path + "." + k
			}
			walkJSONCwd(child, next, findings)
		}
	case []any:
		for i, child := range v {
			walkJSONCwd(child, fmt.Sprintf("%s[%d]", path, i), findings)
		}
	}
}

// IsAbsoluteProjectCwd reports whether cwd is an absolute host path.
func IsAbsoluteProjectCwd(cwd string) bool {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return false
	}
	if filepath.IsAbs(cwd) {
		return true
	}
	if strings.HasPrefix(cwd, "/") {
		return true
	}
	if len(cwd) >= 3 && cwd[1] == ':' && (cwd[2] == '/' || cwd[2] == '\\') {
		return true
	}
	return false
}
