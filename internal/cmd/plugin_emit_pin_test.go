package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/agentpack"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func containsEmittedPath(text, path string) bool {
	if strings.Contains(text, path) || strings.Contains(text, filepath.ToSlash(path)) {
		return true
	}
	quoted := strconv.Quote(path)
	if strings.Contains(text, quoted) {
		return true
	}
	// TOML %q escapes Windows backslashes: C:\work -> "C:\\work"
	return strings.Contains(text, strings.ReplaceAll(path, `\`, `\\`))
}

func TestContainsEmittedPathAcceptsWindowsTOMLEscapes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	path := `C:\Users\demo\proj`
	toml := "cwd = " + strconv.Quote(path) + "\n"
	if !containsEmittedPath(toml, path) {
		t.Fatalf("did not match escaped Windows path in %q", toml)
	}
}

func TestPluginEmitPinWritesLabeledEntry(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")

	emitList, emitAll, emitDryRun, emitForce, emitAgentsMD = false, false, false, true, false
	emitAgents = []string{"claude", "cursor", "codex"}
	emitPins = nil
	work := emitCwdFixture(t)
	pinDir := filepath.Join(work, "demo")
	if err := os.MkdirAll(pinDir, 0755); err != nil {
		t.Fatal(err)
	}

	root := newTestEmitRoot()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{
		"plugin", "emit",
		"--agents", "claude,cursor,codex",
		"--force",
		"--pin", "demo=" + pinDir,
	})
	if err := root.Execute(); err != nil {
		t.Fatalf("emit --pin: %v\n%s", err, buf.String())
	}

	type pinned struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
		Cwd     string   `json:"cwd"`
		RtmxPin string   `json:"rtmxPin"`
	}
	for _, rel := range []string{
		filepath.Join(".cursor", "mcp.json"),
		filepath.Join(".rtmx", "emit", "claude", "mcp.json"),
	} {
		data, err := os.ReadFile(filepath.Join(work, rel))
		if err != nil {
			t.Fatal(err)
		}
		var parsed struct {
			MCPServers map[string]pinned `json:"mcpServers"`
		}
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("%s: %v\n%s", rel, err, data)
		}
		got, ok := parsed.MCPServers["demo"]
		if !ok {
			t.Fatalf("%s missing labeled pin server demo:\n%s", rel, data)
		}
		if got.RtmxPin != "demo" {
			t.Fatalf("%s pin label = %q, want demo\n%s", rel, got.RtmxPin, data)
		}
		if got.Cwd != pinDir {
			t.Fatalf("%s pin cwd = %q, want %q\n%s", rel, got.Cwd, pinDir, data)
		}
		if srv, ok := parsed.MCPServers["rtmx"]; ok && srv.Cwd != "" && srv.RtmxPin == "" {
			t.Fatalf("%s wrote unlabeled absolute cwd:\n%s", rel, data)
		}
		for name, srv := range parsed.MCPServers {
			if srv.Cwd != "" && srv.RtmxPin == "" {
				t.Fatalf("%s server %s has unlabeled cwd %q", rel, name, srv.Cwd)
			}
		}
	}

	codex, err := os.ReadFile(filepath.Join(work, ".rtmx", "emit", "codex", "mcp_servers.rtmx.toml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(codex)
	if !strings.Contains(text, "[mcp_servers.demo]") {
		t.Fatalf("codex missing labeled pin table:\n%s", text)
	}
	if !strings.Contains(text, `rtmx_pin = "demo"`) {
		t.Fatalf("codex missing rtmx_pin label:\n%s", text)
	}
	if !containsEmittedPath(text, pinDir) {
		t.Fatalf("codex missing pin dir:\n%s", text)
	}
	if strings.Contains(text, "cwd =") && !strings.Contains(text, "rtmx_pin") {
		t.Fatalf("codex wrote unlabeled cwd:\n%s", text)
	}
}

func TestPluginEmitWithoutPinNeverWritesUnlabeledAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")

	emitList, emitAll, emitDryRun, emitForce, emitAgentsMD = false, true, false, true, false
	emitAgents = nil
	emitPins = nil
	work := emitCwdFixture(t)

	root := newTestEmitRoot()
	root.SetArgs([]string{"plugin", "emit", "--all", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	err := filepath.Walk(work, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if findings := agentpack.AbsoluteCwdFindings(data); len(findings) > 0 {
			t.Errorf("%s unlabeled absolute cwd %v\n%s", path, findings, data)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPluginEmitPinRejectsBadSyntax(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	emitList, emitAll, emitDryRun, emitForce = false, false, false, true
	emitAgents = []string{"cursor"}
	emitPins = nil
	_ = emitCwdFixture(t)

	root := newTestEmitRoot()
	root.SetArgs([]string{"plugin", "emit", "--agents", "cursor", "--force", "--pin", "nopath"})
	if err := root.Execute(); err == nil {
		t.Fatal("expected --pin name=dir syntax error")
	}
}

func TestBootstrapAgentsPinWritesLabeledEntry(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	defer resetBootstrapAgentsFlags()()

	bootstrapAgentsDryRun = false
	bootstrapAgentsEmit = true
	bootstrapAgentsForce = true
	bootstrapAgentsTargets = []string{"cursor"}
	work := emitCwdFixture(t)
	pinDir := filepath.Join(work, "demo")
	if err := os.MkdirAll(pinDir, 0755); err != nil {
		t.Fatal(err)
	}

	bootstrapAgentsPins = []string{"demo=" + pinDir}
	cmd := newTestEmitRoot()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	if err := runBootstrapAgents(cmd, nil); err != nil {
		t.Fatalf("bootstrap --pin: %v\n%s", err, buf.String())
	}
	data, err := os.ReadFile(filepath.Join(work, ".cursor", "mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"rtmxPin": "demo"`) {
		t.Fatalf("bootstrap pin missing label:\n%s", data)
	}
}
