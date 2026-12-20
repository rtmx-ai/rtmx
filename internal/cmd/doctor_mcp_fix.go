package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/rtmx-ai/rtmx/internal/agentpack"
	"github.com/spf13/cobra"
)

func applyDoctorMCPFix(cmd *cobra.Command) ([]doctorChange, error) {
	targets, err := doctorMCPTargets()
	if err != nil {
		return nil, err
	}
	planned, err := planDoctorMCPFixes(targets)
	if err != nil {
		return nil, err
	}
	if len(planned) == 0 {
		return nil, nil
	}
	if !doctorYes && !stdinIsTerminal() {
		return nil, NewExitError(1, "refusing to write MCP configs without --yes in a non-interactive run")
	}
	if !doctorYes {
		cmd.Printf("Apply %d MCP cwd pin repair(s)? [y/N] ", len(planned))
		line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return nil, NewExitError(1, "no changes applied; re-run with --yes to repair without a prompt")
		}
	}

	stamp := time.Now().UTC().Format("20060102T150405Z")
	byPath := map[string][]doctorChange{}
	for _, change := range planned {
		byPath[change.Path] = append(byPath[change.Path], change)
	}
	var applied []doctorChange
	for path, group := range byPath {
		original, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		backup := path + ".rtmx-backup-" + stamp
		if err := os.WriteFile(backup, original, 0o644); err != nil {
			return nil, fmt.Errorf("backup %s: %w", path, err)
		}
		repaired, err := repairMCPConfigBytes(path, original)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, repaired, 0o644); err != nil {
			return nil, fmt.Errorf("write %s (backup at %s): %w", path, backup, err)
		}
		for _, change := range group {
			change.Backup = backup
			applied = append(applied, change)
		}
	}
	return applied, nil
}

func doctorMCPTargets() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("home directory: %w", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("working directory: %w", err)
	}
	return []string{
		filepath.Join(home, ".cursor", "mcp.json"),
		filepath.Join(cwd, ".cursor", "mcp.json"),
		filepath.Join(home, ".claude.json"),
		filepath.Join(cwd, ".mcp.json"),
		filepath.Join(home, ".codex", "config.toml"),
		filepath.Join(cwd, ".codex", "config.toml"),
	}, nil
}

func planDoctorMCPFixes(targets []string) ([]doctorChange, error) {
	var planned []doctorChange
	for _, path := range targets {
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if info.IsDir() {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		servers, err := parseMCPServers(path, data)
		if err != nil {
			continue
		}
		for _, srv := range servers {
			if !isRTMXServer(srv) {
				continue
			}
			if srv.Pin != "" {
				continue
			}
			if !agentpack.IsAbsoluteProjectCwd(srv.Cwd) {
				continue
			}
			planned = append(planned, doctorChange{
				Path:   path,
				Server: srv.Name,
				Action: "removed_cwd",
				Cwd:    srv.Cwd,
			})
		}
	}
	return planned, nil
}

func repairMCPConfigBytes(path string, data []byte) ([]byte, error) {
	if strings.HasSuffix(strings.ToLower(path), ".toml") {
		return repairTOMLMCPConfig(data), nil
	}
	return repairJSONMCPConfig(data)
}

func repairJSONMCPConfig(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	servers := jsonMCPServerMap(raw)
	for name, entry := range servers {
		m, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		srv := jsonEntryToServer(name, m)
		if !isRTMXServer(srv) || srv.Pin != "" || !agentpack.IsAbsoluteProjectCwd(srv.Cwd) {
			continue
		}
		delete(m, "cwd")
		servers[name] = m
	}
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func jsonMCPServerMap(raw map[string]any) map[string]any {
	if servers, ok := raw["mcpServers"].(map[string]any); ok {
		return servers
	}
	if nested, ok := raw["mcp"].(map[string]any); ok {
		if servers, ok := nested["servers"].(map[string]any); ok {
			return servers
		}
	}
	return nil
}

func jsonEntryToServer(name string, m map[string]any) mcpServerEntry {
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
	return srv
}

func repairTOMLMCPConfig(data []byte) []byte {
	text := string(data)
	idxs := tomlSection.FindAllStringSubmatchIndex(text, -1)
	if len(idxs) == 0 {
		return data
	}
	var b strings.Builder
	b.WriteString(text[:idxs[0][0]])
	for i, loc := range idxs {
		start := loc[0]
		end := len(text)
		if i+1 < len(idxs) {
			end = idxs[i+1][0]
		}
		section := text[start:end]
		servers := parseTOMLMCPServers([]byte(section))
		if len(servers) == 1 {
			srv := servers[0]
			if isRTMXServer(srv) && srv.Pin == "" && agentpack.IsAbsoluteProjectCwd(srv.Cwd) {
				section = stripTOMLCwdLine(section)
			}
		}
		b.WriteString(section)
	}
	return []byte(b.String())
}

func stripTOMLCwdLine(section string) string {
	lines := strings.Split(section, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "cwd") && strings.Contains(trim, "=") {
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
