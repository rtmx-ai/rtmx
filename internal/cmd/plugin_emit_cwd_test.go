package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/agentpack"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func normalizeNewlines(data []byte) []byte {
	return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
}

func emitCwdFixture(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	packDir := filepath.Join(tmp, "pack")
	if err := os.MkdirAll(packDir, 0755); err != nil {
		t.Fatal(err)
	}
	packBody := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"]}}}`)
	if err := os.WriteFile(filepath.Join(packDir, "mcp.json"), packBody, 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTMX_AGENT_PACK", packDir)
	work := filepath.Join(tmp, "proj")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	return work
}

func TestNormalizeNewlinesTreatsCRLFGoldenAsLF(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	lf := []byte("{\n  \"mcpServers\": {}\n}\n")
	crlf := []byte("{\r\n  \"mcpServers\": {}\r\n}\r\n")
	if !bytes.Equal(normalizeNewlines(lf), normalizeNewlines(crlf)) {
		t.Fatal("golden compare must ignore Windows CRLF checkout")
	}
}

func TestPluginEmitGoldenConfigsHaveNoAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")

	emitList, emitAll, emitDryRun, emitForce, emitAgentsMD = false, false, false, true, false
	emitAgents = []string{"claude", "cursor", "codex"}
	pkgDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	work := emitCwdFixture(t)

	root := newTestEmitRoot()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"plugin", "emit", "--agents", "claude,cursor,codex", "--force"})
	if err := root.Execute(); err != nil {
		t.Fatalf("emit: %v\n%s", err, buf.String())
	}

	cases := []struct {
		golden string
		rel    string
	}{
		{"plugin_emit_cursor", filepath.Join(".cursor", "mcp.json")},
		{"plugin_emit_claude", filepath.Join(".rtmx", "emit", "claude", "mcp.json")},
		{"plugin_emit_codex", filepath.Join(".rtmx", "emit", "codex", "mcp_servers.rtmx.toml")},
	}
	for _, tc := range cases {
		data, err := os.ReadFile(filepath.Join(work, tc.rel))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(pkgDir, "testdata", tc.golden+".golden"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(normalizeNewlines(data), normalizeNewlines(want)) {
			t.Fatalf("%s does not match golden %s\nGot:\n%s\nWant:\n%s", tc.rel, tc.golden, data, want)
		}
		if findings := agentpack.AbsoluteCwdFindings(data); len(findings) > 0 {
			t.Fatalf("%s wrote absolute project cwd: %v\n%s", tc.rel, findings, data)
		}
		if bytes.Contains(bytes.ToLower(data), []byte(`"cwd"`)) || strings.Contains(strings.ToLower(string(data)), "cwd =") {
			t.Fatalf("%s must not write a cwd pin:\n%s", tc.rel, data)
		}
		if strings.Contains(string(data), work) {
			t.Fatalf("%s leaked the project cwd %s:\n%s", tc.rel, work, data)
		}
	}
}

func TestBootstrapAgentsGoldenConfigsHaveNoAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	defer resetBootstrapAgentsFlags()()

	bootstrapAgentsDryRun = false
	bootstrapAgentsEmit = true
	bootstrapAgentsForce = true
	bootstrapAgentsTargets = []string{"claude", "cursor", "codex"}
	work := emitCwdFixture(t)

	cmd := newTestEmitRoot()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	if err := runBootstrapAgents(cmd, nil); err != nil {
		t.Fatalf("bootstrap agents: %v\n%s", err, buf.String())
	}

	for _, rel := range []string{
		filepath.Join(".cursor", "mcp.json"),
		filepath.Join(".rtmx", "emit", "claude", "mcp.json"),
		filepath.Join(".rtmx", "emit", "codex", "mcp_servers.rtmx.toml"),
	} {
		data, err := os.ReadFile(filepath.Join(work, rel))
		if err != nil {
			t.Fatal(err)
		}
		if findings := agentpack.AbsoluteCwdFindings(data); len(findings) > 0 {
			t.Fatalf("bootstrap %s wrote absolute project cwd: %v\n%s", rel, findings, data)
		}
		if strings.Contains(string(data), work) {
			t.Fatalf("bootstrap %s leaked project cwd:\n%s", rel, data)
		}
	}
}

func TestPluginEmitRejectsPackWithAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")

	emitList, emitAll, emitDryRun, emitForce, emitAgentsMD = false, false, false, true, false
	emitAgents = []string{"cursor"}
	tmp := t.TempDir()
	packDir := filepath.Join(tmp, "pack")
	if err := os.MkdirAll(packDir, 0755); err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(tmp, "pinned")
	body := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"],"cwd":"` + filepath.ToSlash(abs) + `"}}}`)
	if err := os.WriteFile(filepath.Join(packDir, "mcp.json"), body, 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTMX_AGENT_PACK", packDir)
	work := filepath.Join(tmp, "proj")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)

	root := newTestEmitRoot()
	root.SetArgs([]string{"plugin", "emit", "--agents", "cursor", "--force"})
	err := root.Execute()
	if err == nil {
		data, _ := os.ReadFile(filepath.Join(work, ".cursor", "mcp.json"))
		t.Fatalf("emit must fail closed when the pack pins an absolute cwd; wrote:\n%s", data)
	}
	if _, statErr := os.Stat(filepath.Join(work, ".cursor", "mcp.json")); !os.IsNotExist(statErr) {
		t.Fatal("failed emit must not write host config")
	}
}
