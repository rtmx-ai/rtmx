package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestHealthIncludesProjectBinding(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	tmpDir := t.TempDir()
	rtmxDir := filepath.Join(tmpDir, ".rtmx")
	if err := os.MkdirAll(rtmxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(rtmxDir, "database.csv")
	writeTestDB(t, dbPath)
	cfgPath := filepath.Join(tmpDir, "rtmx.yaml")
	writeTestConfig(t, cfgPath)
	cfg, err := config.LoadFromDir(tmpDir)
	if err != nil {
		t.Fatal(err)
	}

	srv := NewServer(dbPath, cfg, WithMCPBinding(&config.MCPProjectBinding{
		Root:   tmpDir,
		DBPath: dbPath,
		Config: cfg,
		Source: config.MCPBindCwd,
	}))
	raw := srv.processRPC([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"health"}}`))
	var resp map[string]interface{}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("health rpc: %v (%s)", err, raw)
	}
	result, _ := resp["result"].(map[string]interface{})
	content, _ := result["content"].([]interface{})
	if len(content) == 0 {
		t.Fatalf("empty health content: %v", resp)
	}
	item, _ := content[0].(map[string]interface{})
	text, _ := item["text"].(string)
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("health payload: %v (%s)", err, text)
	}
	if payload["project_root"] != tmpDir {
		t.Fatalf("project_root = %v, want %s", payload["project_root"], tmpDir)
	}
	if payload["db_path"] != dbPath {
		t.Fatalf("db_path = %v, want %s", payload["db_path"], dbPath)
	}
	if payload["binding_source"] != "ancestor" {
		t.Fatalf("binding_source = %v, want ancestor", payload["binding_source"])
	}
}

func TestWithMCPBindingNilIsNoop(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")
	srv := NewServer("", nil, WithMCPBinding(nil))
	if srv.boundRoot != "" || srv.bindSource != "" {
		t.Fatalf("nil binding mutated server: root=%q source=%q", srv.boundRoot, srv.bindSource)
	}
}
