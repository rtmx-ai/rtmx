package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestDoctorMCPFixWritesTimestampedBackupBeforeRepair(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071e")

	home, _ := isolateDoctorEnv(t)
	pin := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     pin,
			},
		},
	})
	before, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}

	out, err := executeDoctorMCP(t, "--fix", "--yes")
	if err != nil {
		t.Fatalf("doctor mcp --fix --yes: %v\n%s", err, out)
	}

	matches, globErr := filepath.Glob(cursorPath + ".rtmx-backup-*")
	if globErr != nil {
		t.Fatal(globErr)
	}
	if len(matches) != 1 {
		t.Fatalf("backup files = %v, want one timestamped backup next to %s", matches, cursorPath)
	}
	backup, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(backup) != string(before) {
		t.Fatalf("backup is not the pre-repair file contents")
	}
	base := filepath.Base(matches[0])
	if !strings.Contains(base, "rtmx-backup-") {
		t.Fatalf("backup name %q is not timestamped", base)
	}

	after, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(after, &parsed); err != nil {
		t.Fatal(err)
	}
	servers, _ := parsed["mcpServers"].(map[string]any)
	rtmxSrv, _ := servers["rtmx"].(map[string]any)
	if _, ok := rtmxSrv["cwd"]; ok {
		t.Fatalf("repaired rtmx entry still has cwd: %v", rtmxSrv)
	}
}

func TestDoctorMCPFixPreservesUnrelatedServersAndLabeledPins(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071e")

	home, work := isolateDoctorEnv(t)
	bin := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0]
	otherName := "other-mcp"
	if runtime.GOOS == "windows" {
		otherName = "other-mcp.exe"
	}
	if err := os.WriteFile(filepath.Join(bin, otherName), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	sticky := t.TempDir()
	demo := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     sticky,
			},
			"demo": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     demo,
				"rtmxPin": "demo",
			},
			"other": map[string]any{
				"command": "other-mcp",
				"args":    []string{"serve"},
				"env":     map[string]any{"KEEP": "1"},
			},
		},
	})
	codexDir := filepath.Join(work, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	codexPath := filepath.Join(codexDir, "config.toml")
	toml := "[mcp_servers.demo]\ncommand = \"rtmx\"\nargs = [\"mcp-server\", \"--stdio\"]\ncwd = " + fmtQuote(demo) + "\nrtmx_pin = \"demo\"\n\n[mcp_servers.other]\ncommand = \"other-mcp\"\nargs = [\"serve\"]\n"
	if err := os.WriteFile(codexPath, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	beforeCodex, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}

	out, err := executeDoctorMCP(t, "--fix", "--yes")
	if err != nil && !strings.Contains(out, "duplicate_rtmx") && !strings.Contains(out, "Reload MCP") {
		t.Fatalf("doctor mcp --fix --yes: %v\n%s", err, out)
	}

	after, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(after, &parsed); err != nil {
		t.Fatal(err)
	}
	servers, _ := parsed["mcpServers"].(map[string]any)
	rtmxSrv, _ := servers["rtmx"].(map[string]any)
	if _, ok := rtmxSrv["cwd"]; ok {
		t.Fatalf("unlabeled rtmx pin was not removed: %v", rtmxSrv)
	}
	demoSrv, _ := servers["demo"].(map[string]any)
	if demoSrv["cwd"] != demo || demoSrv["rtmxPin"] != "demo" {
		t.Fatalf("labeled pin changed: %v", demoSrv)
	}
	other, _ := servers["other"].(map[string]any)
	if other["command"] != "other-mcp" {
		t.Fatalf("unrelated server changed: %v", other)
	}
	env, _ := other["env"].(map[string]any)
	if env["KEEP"] != "1" {
		t.Fatalf("unrelated server env changed: %v", other)
	}

	afterCodex, err := os.ReadFile(codexPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterCodex) != string(beforeCodex) {
		t.Fatalf("Codex labeled pin and unrelated server were rewritten:\n%s", afterCodex)
	}
}

func TestDoctorMCPFixSecondRunIsNoOp(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071e")

	home, _ := isolateDoctorEnv(t)
	pin := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     pin,
			},
		},
	})

	out, err := executeDoctorMCP(t, "--fix", "--yes")
	if err != nil {
		t.Fatalf("first doctor mcp --fix --yes: %v\n%s", err, out)
	}
	afterFirst, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	backupsAfterFirst, err := filepath.Glob(cursorPath + ".rtmx-backup-*")
	if err != nil {
		t.Fatal(err)
	}

	out, err = executeDoctorMCP(t, "--fix", "--yes")
	if err != nil {
		t.Fatalf("second doctor mcp --fix --yes should be a no-op: %v\n%s", err, out)
	}
	afterSecond, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterSecond) != string(afterFirst) {
		t.Fatal("second --fix run changed mcp.json")
	}
	backupsAfterSecond, err := filepath.Glob(cursorPath + ".rtmx-backup-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(backupsAfterSecond) != len(backupsAfterFirst) {
		t.Fatalf("second run wrote another backup: %v", backupsAfterSecond)
	}
}

func TestDoctorMCPFixPrintsReloadNoticeAndJSONChanges(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071e")

	home, _ := isolateDoctorEnv(t)
	pin := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     pin,
			},
		},
	})

	human, err := executeDoctorMCP(t, "--fix", "--yes")
	if err != nil {
		t.Fatalf("doctor mcp --fix --yes: %v\n%s", err, human)
	}
	if !strings.Contains(human, "Reload MCP") {
		t.Fatalf("human output missing reload notice:\n%s", human)
	}

	home2, _ := isolateDoctorEnv(t)
	pin2 := t.TempDir()
	cursorPath2 := filepath.Join(home2, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath2, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     pin2,
			},
		},
	})
	jsonOut, err := executeDoctorMCP(t, "--fix", "--yes", "--json")
	if err != nil {
		t.Fatalf("doctor mcp --fix --yes --json: %v\n%s", err, jsonOut)
	}
	var report map[string]any
	if jsonErr := json.Unmarshal([]byte(jsonOut), &report); jsonErr != nil {
		t.Fatalf("json: %v\n%s", jsonErr, jsonOut)
	}
	changes, _ := report["changes"].([]any)
	if len(changes) != 1 {
		t.Fatalf("changes = %v, want one repair", report["changes"])
	}
	change, _ := changes[0].(map[string]any)
	if change["server"] != "rtmx" || change["action"] != "removed_cwd" {
		t.Fatalf("change = %v", change)
	}
	if change["path"] != cursorPath2 {
		t.Fatalf("change path = %v, want %s", change["path"], cursorPath2)
	}
	reload, _ := report["reload"].(string)
	if !strings.Contains(reload, "Reload MCP") {
		t.Fatalf("json reload = %q", reload)
	}
}

func TestDoctorMCPFixWithoutYesAndNoTTYWritesNothing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071e")

	origTTY := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTTY })

	home, _ := isolateDoctorEnv(t)
	pin := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     pin,
			},
		},
	})
	before, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}

	out, err := executeDoctorMCP(t, "--fix")
	if err == nil {
		t.Fatalf("expected refusal without --yes, output:\n%s", out)
	}
	after, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("doctor mcp --fix without --yes modified mcp.json")
	}
	matches, err := filepath.Glob(cursorPath + ".rtmx-backup-*")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("backup written without --yes: %v", matches)
	}
}
