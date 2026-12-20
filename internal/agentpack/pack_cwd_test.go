package agentpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestShippedPackHasNoAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	root := filepath.Join("..", "..")
	if err := ValidatePackNoCwd(root); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePackNoCwdFailsOnAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	root := t.TempDir()
	pack := filepath.Join(root, "plugins", "rtmx")
	if err := os.MkdirAll(pack, 0755); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"],"cwd":"/Users/demo/pinned"}}}`)
	if err := os.WriteFile(filepath.Join(pack, "mcp.json"), body, 0644); err != nil {
		t.Fatal(err)
	}
	err := ValidatePackNoCwd(root)
	if err == nil {
		t.Fatal("pack validation must fail on an absolute cwd")
	}
	if !strings.Contains(err.Error(), "cwd") {
		t.Fatalf("error should name cwd: %v", err)
	}
}

func TestPluginPackWorkflowFailsOnAbsoluteCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	paths := []string{
		filepath.Join("..", "..", ".github", "workflows", "plugin-pack.yml"),
	}
	mono := filepath.Join("..", "..", "..", ".github", "workflows", "plugin-pack.yml")
	if _, err := os.Stat(mono); err == nil {
		paths = append(paths, mono)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.Contains(text, "REQ-MONO-071c") {
			t.Fatalf("%s missing REQ-MONO-071c pack cwd gate", path)
		}
		if !strings.Contains(text, "must not set cwd") && !strings.Contains(text, "TestShippedPackHasNoAbsoluteCwd") {
			t.Fatalf("%s must fail when pack mcp.json pins cwd:\n%s", path, text)
		}
	}
}
