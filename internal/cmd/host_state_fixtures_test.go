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

func TestHostStateFixtureUnlabeledAbsoluteCwdPinExistsAndRepairs(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	fixture := filepath.Join(filepath.Dir(file), "testdata", "host-state", "upgrade", "mcp-unlabeled-cwd.json")
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("unlabeled absolute cwd fixture missing: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"cwd"`) {
		t.Fatal("fixture must pin an unlabeled absolute cwd")
	}

	home, _ := isolateDoctorEnv(t)
	cursorPath := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(cursorPath), 0o755); err != nil {
		t.Fatal(err)
	}
	body := raw
	if runtime.GOOS == "windows" {
		servers := parsed["mcpServers"].(map[string]any)
		rtmxSrv := servers["rtmx"].(map[string]any)
		rtmxSrv["cwd"] = filepath.Join(home, "legacy-rtmx-project")
		rewritten, err := json.MarshalIndent(parsed, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		body = rewritten
	}
	if err := os.WriteFile(cursorPath, body, 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := executeDoctorMCP(t, "--fix", "--yes")
	if err != nil {
		t.Fatalf("doctor mcp --fix --yes: %v\n%s", err, out)
	}
	after, err := os.ReadFile(cursorPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(after), `"cwd"`) {
		t.Fatalf("repaired config still has cwd:\n%s", after)
	}
}
