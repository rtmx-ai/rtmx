package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"runtime"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/spf13/cobra"
)

func jsonUnmarshalDoctor(raw string, dest any) error {
	return json.Unmarshal([]byte(raw), dest)
}

var errDoctorBrokerRepairStub = errors.New("elevated broker repair stub")

func executeDoctor(t *testing.T, args ...string) (string, error) {
	t.Helper()
	root := &cobra.Command{Use: "rtmx", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(newDoctorCmd())
	buf := new(strings.Builder)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(append([]string{"doctor"}, args...))
	err := root.Execute()
	return buf.String(), err
}

func TestDoctorUmbrellaListsMCPAndBrokerSections(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071l")

	isolateDoctorEnv(t)
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", t.TempDir())
	t.Setenv("RTMX_VERIFIER_SOCKET", t.TempDir()+"/missing.sock")

	out, _ := executeDoctor(t)
	lower := strings.ToLower(out)
	if !strings.Contains(lower, "mcp") {
		t.Fatalf("rtmx doctor must list an mcp section:\n%s", out)
	}
	if !strings.Contains(lower, "broker") {
		t.Fatalf("rtmx doctor must list a broker section:\n%s", out)
	}
}

func TestDoctorUmbrellaJSONIsStable(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071l")

	isolateDoctorEnv(t)
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", t.TempDir())
	t.Setenv("RTMX_VERIFIER_SOCKET", t.TempDir()+"/missing.sock")

	out, _ := executeDoctor(t, "--json")
	var report map[string]any
	if err := jsonUnmarshalDoctor(out, &report); err != nil {
		t.Fatalf("doctor --json: %v\n%s", err, out)
	}
	for _, key := range []string{"status", "mcp", "broker"} {
		if _, ok := report[key]; !ok {
			t.Fatalf("doctor --json missing %q:\n%s", key, out)
		}
	}
	mcp, _ := report["mcp"].(map[string]any)
	broker, _ := report["broker"].(map[string]any)
	if mcp == nil || broker == nil {
		t.Fatalf("mcp and broker must be objects:\n%s", out)
	}
	for _, key := range []string{"status", "findings", "scanned", "skipped"} {
		if _, ok := mcp[key]; !ok {
			t.Fatalf("mcp missing %q:\n%s", key, out)
		}
	}
	for _, key := range []string{"status", "findings"} {
		if _, ok := broker[key]; !ok {
			t.Fatalf("broker missing %q:\n%s", key, out)
		}
	}

	again, _ := executeDoctor(t, "--json")
	var second map[string]any
	if err := jsonUnmarshalDoctor(again, &second); err != nil {
		t.Fatal(err)
	}
	if report["status"] != second["status"] {
		t.Fatalf("status changed between runs: %v vs %v", report["status"], second["status"])
	}
}

func TestDoctorUmbrellaExitsNonZeroWhenAnySectionIsDefective(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071l")

	home, _ := isolateDoctorEnv(t)
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", t.TempDir())
	t.Setenv("RTMX_VERIFIER_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))

	out, err := executeDoctor(t)
	if err == nil {
		t.Fatalf("unhealthy broker must make doctor exit non-zero:\n%s", out)
	}

	pinned := t.TempDir()
	writeDoctorJSON(t, filepath.Join(home, ".cursor", "mcp.json"), map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}, "cwd": pinned},
		},
	})
	out, err = executeDoctor(t)
	if err == nil {
		t.Fatalf("mcp defect must make doctor exit non-zero:\n%s", out)
	}
}

func TestDoctorUmbrellaExitsZeroWhenMCPAndBrokerAreHealthy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071l")

	isolateDoctorEnv(t)
	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho broker\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := broker.DefaultPackagePaths()
	plan := broker.InstallPlan{Layout: broker.InstallLayout{
		Root:         root,
		SourceBinary: src,
		Paths:        paths,
	}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	sockFile := stagedPath(root, paths.SocketPath)
	if err := os.MkdirAll(filepath.Dir(sockFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sockFile, []byte{}, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sockFile, 0o666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", root)
	t.Setenv("RTMX_VERIFIER_SOCKET", startRealDaemon(t))

	out, err := executeDoctor(t)
	if err != nil {
		t.Fatalf("healthy mcp and broker must exit zero: %v\n%s", err, out)
	}
	if !strings.Contains(out, "doctor: ok") {
		t.Fatalf("healthy doctor should report ok:\n%s", out)
	}
}

func TestDoctorUmbrellaFixRepairsMCPAndDelegatesBrokerRepair(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071l")

	home, _ := isolateDoctorEnv(t)
	pinned := t.TempDir()
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	writeDoctorJSON(t, cursorPath, map[string]any{
		"mcpServers": map[string]any{
			"rtmx": map[string]any{"command": "rtmx", "args": []string{"mcp-server", "--stdio"}, "cwd": pinned},
		},
	})
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", t.TempDir())
	t.Setenv("RTMX_VERIFIER_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))

	calls := 0
	old := broker.ElevateOS
	broker.ElevateOS = func(args []string) error {
		calls++
		if len(args) < 3 || args[1] != "broker" || args[2] != "repair" {
			t.Fatalf("broker repair elevation args = %v", args)
		}
		return errDoctorBrokerRepairStub
	}
	t.Cleanup(func() { broker.ElevateOS = old })

	out, _ := executeDoctor(t, "--fix", "--yes")
	after, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), `"cwd"`) {
		t.Fatalf("doctor --fix must remove unlabeled MCP cwd:\n%s\n%s", after, out)
	}
	if calls != 1 {
		t.Fatalf("doctor --fix must delegate one broker repair elevation, calls=%d\n%s", calls, out)
	}
}

func TestDoctorUmbrellaLinkedFromFirstSessionDocs(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071l")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	path := filepath.Join(root, "docs", "FIRST_SESSION_SUCCESS.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "rtmx doctor") {
		t.Fatal("first-session docs must link to rtmx doctor")
	}
}
