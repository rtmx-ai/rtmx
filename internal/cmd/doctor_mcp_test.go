package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/spf13/cobra"
)

func isolateDoctorEnv(t *testing.T) (home, work string) {
	t.Helper()
	home = t.TempDir()
	work = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	bin := t.TempDir()
	name := "rtmx"
	if runtime.GOOS == "windows" {
		name = "rtmx.exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(work)
	return home, work
}

func writeDoctorJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func executeDoctorMCP(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "rtmx", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(newDoctorCmd())
	buf := new(strings.Builder)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(append([]string{"doctor", "mcp"}, args...))
	err := root.Execute()
	return buf.String(), err
}

func TestDoctorMCPThreeAbsoluteCwdPinsYieldThreeFindings(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071d")

	home, _ := isolateDoctorEnv(t)
	alpha := t.TempDir()
	beta := t.TempDir()
	gamma := t.TempDir()
	writeDoctorJSON(t, filepath.Join(home, ".cursor", "mcp.json"), map[string]any{
		"mcpServers": map[string]any{
			"rtmx-alpha": map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}, "cwd": alpha},
			"rtmx-beta":  map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}, "cwd": beta},
			"rtmx-gamma": map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}, "cwd": gamma},
		},
	})

	out, err := executeDoctorMCP(t, "--json")
	if err == nil {
		t.Fatalf("expected non-zero exit for sticky cwd pins, output:\n%s", out)
	}
	var report map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &report); jsonErr != nil {
		t.Fatalf("doctor mcp --json: %v\n%s", jsonErr, out)
	}
	findings, _ := report["findings"].([]any)
	cwdFindings := 0
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		if f["kind"] == "absolute_cwd" {
			cwdFindings++
		}
	}
	if cwdFindings != 3 {
		t.Fatalf("absolute_cwd findings = %d, want 3; report=%v", cwdFindings, report)
	}
}

func TestDoctorMCPLabeledPinIsIntentionalNotDefect(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071d")

	home, work := isolateDoctorEnv(t)
	demo := t.TempDir()
	writeDoctorJSON(t, filepath.Join(home, ".cursor", "mcp.json"), map[string]any{
		"mcpServers": map[string]any{
			"demo": map[string]any{
				"command": "rtmx",
				"args":    []string{"mcp-server", "--stdio"},
				"cwd":     demo,
				"rtmxPin": "demo",
			},
		},
	})
	codexDir := filepath.Join(work, ".codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := "[mcp_servers.demo]\ncommand = \"rtmx\"\nargs = [\"mcp-server\", \"--stdio\"]\ncwd = " + fmtQuote(demo) + "\nrtmx_pin = \"demo\"\n"
	if err := os.WriteFile(filepath.Join(codexDir, "config.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := executeDoctorMCP(t, "--json")
	if err != nil {
		t.Fatalf("labeled pins should not be defects: %v\n%s", err, out)
	}
	var report map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &report); jsonErr != nil {
		t.Fatalf("doctor mcp --json: %v\n%s", jsonErr, out)
	}
	if report["status"] != "ok" {
		t.Fatalf("status = %v, want ok; report=%v", report["status"], report)
	}
	findings, _ := report["findings"].([]any)
	intentional := 0
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		if f["kind"] == "absolute_cwd" {
			t.Fatalf("labeled pin reported as defect: %v", f)
		}
		if f["kind"] == "intentional_pin" {
			intentional++
		}
	}
	if intentional < 2 {
		t.Fatalf("intentional_pin findings = %d, want at least 2; report=%v", intentional, report)
	}
}

func fmtQuote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestDoctorMCPIsReadOnlyAndExitsNonZeroOnDefects(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071d")

	home, work := isolateDoctorEnv(t)
	pin := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}, "cwd": pin},
		},
	})
	workspacePath := filepath.Join(work, ".cursor", "mcp.json")
	writeDoctorJSON(t, workspacePath, map[string]any{
		"mcpServers": map[string]any{
			"other": map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}},
		},
	})

	beforeCursor, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeWorkspace, err := os.ReadFile(workspacePath)
	if err != nil {
		t.Fatal(err)
	}

	out, err := executeDoctorMCP(t)
	if err == nil {
		t.Fatalf("expected non-zero exit when defects exist, output:\n%s", out)
	}
	if !strings.Contains(out, "absolute_cwd") && !strings.Contains(out, "pins absolute cwd") {
		t.Fatalf("human output should name the cwd defect:\n%s", out)
	}

	afterCursor, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	afterWorkspace, err := os.ReadFile(workspacePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterCursor) != string(beforeCursor) {
		t.Fatal("doctor mcp modified user-global mcp.json")
	}
	if string(afterWorkspace) != string(beforeWorkspace) {
		t.Fatal("doctor mcp modified workspace mcp.json")
	}
}

func TestUnquoteTOMLUnescapesWindowsPaths(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071d")

	got := unquoteTOML(`"C:\\Users\\demo"`)
	want := `C:\Users\demo`
	if got != want {
		t.Fatalf("unquoteTOML Windows path = %q, want %q", got, want)
	}
	if lit := unquoteTOML(`'C:\Users\demo'`); lit != `C:\Users\demo` {
		t.Fatalf("literal TOML string = %q, want unescaped Windows path", lit)
	}

	servers := parseTOMLMCPServers([]byte("[mcp_servers.demo]\ncommand = \"rtmx\"\ncwd = \"C:\\\\Users\\\\demo\"\nrtmx_pin = \"demo\"\n"))
	if len(servers) != 1 {
		t.Fatalf("parsed servers = %d, want 1", len(servers))
	}
	if servers[0].Cwd != want {
		t.Fatalf("parsed cwd = %q, want %q", servers[0].Cwd, want)
	}
}

func TestDoctorMCPMissingConfigsAreSkipped(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071d")

	isolateDoctorEnv(t)
	out, err := executeDoctorMCP(t, "--json")
	if err != nil {
		t.Fatalf("missing configs should be skipped, not errors: %v\n%s", err, out)
	}
	var report map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &report); jsonErr != nil {
		t.Fatalf("doctor mcp --json: %v\n%s", jsonErr, out)
	}
	if report["status"] != "ok" {
		t.Fatalf("status = %v, want ok; report=%v", report["status"], report)
	}
	skipped, _ := report["skipped"].([]any)
	if len(skipped) == 0 {
		t.Fatalf("expected skipped missing config paths, report=%v", report)
	}
	scanned, _ := report["scanned"].([]any)
	if len(scanned) != 0 {
		t.Fatalf("no configs exist, scanned=%v", scanned)
	}
}
