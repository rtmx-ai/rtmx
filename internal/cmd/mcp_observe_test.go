package cmd

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func assertStartupBinding(t *testing.T, stderr, root, dbPath, source string) {
	t.Helper()
	if !strings.Contains(stderr, "project: "+root) {
		t.Fatalf("startup stderr missing project root %s: %q", root, stderr)
	}
	if !strings.Contains(stderr, "database: "+dbPath) {
		t.Fatalf("startup stderr missing db path %s: %q", dbPath, stderr)
	}
	if !strings.Contains(stderr, "source: "+source) {
		t.Fatalf("startup stderr missing binding source %q: %q", source, stderr)
	}
}

func TestMCPStartupNamesBindingFromFlag(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	alpha := setupMCPTestProject(t, testDBHeader)
	beta := setupMCPTestProject(t, testDBHeader)
	alphaDB := filepath.Join(alpha, ".rtmx", "database.csv")

	stderr, err := runMCPStdioEOF(t, beta, "--project", alpha)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server --project: %v\nstderr: %s", err, stderr)
	}
	assertStartupBinding(t, stderr, alpha, alphaDB, "flag")
}

func TestMCPStartupNamesBindingFromEnv(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	alpha := setupMCPTestProject(t, testDBHeader)
	beta := setupMCPTestProject(t, testDBHeader)
	alphaDB := filepath.Join(alpha, ".rtmx", "database.csv")

	t.Setenv("RTMX_PROJECT", alpha)
	stderr, err := runMCPStdioEOF(t, beta)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server RTMX_PROJECT: %v\nstderr: %s", err, stderr)
	}
	assertStartupBinding(t, stderr, alpha, alphaDB, "env")
}

func TestMCPStartupNamesBindingFromAncestor(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	root := setupMCPTestProject(t, testDBHeader)
	sub := filepath.Join(root, "pkg", "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	rootDB := filepath.Join(root, ".rtmx", "database.csv")

	stderr, err := runMCPStdioEOF(t, sub)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server from subdirectory: %v\nstderr: %s", err, stderr)
	}
	assertStartupBinding(t, stderr, root, rootDB, "ancestor")
}

func healthPayload(t *testing.T, resp map[string]interface{}) map[string]interface{} {
	t.Helper()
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
	return payload
}

func callMCPHealth(t *testing.T, dir string, roots []string, extraArgs ...string) map[string]interface{} {
	t.Helper()
	t.Chdir(dir)

	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = stdinR, stdoutW
	defer func() { os.Stdin, os.Stdout = oldIn, oldOut }()

	done := make(chan error, 1)
	go func() {
		cmd := createMCPTestCmd()
		cmd.SetArgs(append([]string{"mcp-server", "--stdio", "--quiet"}, extraArgs...))
		done <- cmd.Execute()
		_ = stdoutW.Close()
	}()

	host := &rootsHost{t: t, in: stdinW, out: bufio.NewReader(stdoutR), roots: roots}
	initCaps := map[string]interface{}{}
	if len(roots) > 0 {
		initCaps["roots"] = map[string]interface{}{"listChanged": true}
	}
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]interface{}{"capabilities": initCaps},
	})
	host.readUntil(1)
	host.write(map[string]interface{}{"jsonrpc": "2.0", "method": "notifications/initialized"})
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]interface{}{"name": "health", "arguments": map[string]interface{}{}},
	})
	payload := healthPayload(t, host.readUntil(2))
	_ = stdinW.Close()
	select {
	case err := <-done:
		if err != nil && !strings.Contains(err.Error(), "EOF") && err != io.EOF {
			t.Fatalf("server exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit after stdin close")
	}
	return payload
}

func assertHealthBinding(t *testing.T, payload map[string]interface{}, root, dbPath, source string) {
	t.Helper()
	gotRoot, _ := payload["project_root"].(string)
	gotDB, _ := payload["db_path"].(string)
	gotSource, _ := payload["binding_source"].(string)
	if filepath.Clean(gotRoot) != filepath.Clean(root) {
		t.Fatalf("project_root = %q, want %q; payload=%v", gotRoot, root, payload)
	}
	if filepath.Clean(gotDB) != filepath.Clean(dbPath) {
		t.Fatalf("db_path = %q, want %q; payload=%v", gotDB, dbPath, payload)
	}
	if gotSource != source {
		t.Fatalf("binding_source = %q, want %q; payload=%v", gotSource, source, payload)
	}
}

func TestMCPHealthReportsBindingFromFlag(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	alpha := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	beta := setupMCPTestProject(t, oneRequirementCSV("REQ-B-001"))
	payload := callMCPHealth(t, beta, nil, "--project", alpha)
	assertHealthBinding(t, payload, alpha, filepath.Join(alpha, ".rtmx", "database.csv"), "flag")
}

func TestMCPHealthReportsBindingFromEnv(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	alpha := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	beta := setupMCPTestProject(t, oneRequirementCSV("REQ-B-001"))
	t.Setenv("RTMX_PROJECT", alpha)
	payload := callMCPHealth(t, beta, nil)
	assertHealthBinding(t, payload, alpha, filepath.Join(alpha, ".rtmx", "database.csv"), "env")
}

func TestMCPHealthReportsBindingFromAncestor(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	root := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	sub := filepath.Join(root, "pkg")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := callMCPHealth(t, sub, nil)
	assertHealthBinding(t, payload, root, filepath.Join(root, ".rtmx", "database.csv"), "ancestor")
}

func TestMCPHealthReportsBindingFromRoots(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	alpha := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	empty := t.TempDir()
	payload := callMCPHealth(t, empty, []string{alpha})
	assertHealthBinding(t, payload, alpha, filepath.Join(alpha, ".rtmx", "database.csv"), "roots")
}
