package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func fileURI(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	u := url.URL{Scheme: "file", Path: slash}
	return u.String()
}

func oneRequirementCSV(id string) string {
	return testDBHeader + id + ",CLI,,text,,m.go,TestX,Unit Test,NOT_STARTED,P1,1,,,,,,,,,\n"
}

type rootsHost struct {
	t     *testing.T
	in    io.Writer
	out   *bufio.Reader
	roots []string
}

func (h *rootsHost) write(v interface{}) {
	h.t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.in.Write(append(data, '\n')); err != nil {
		h.t.Fatalf("write: %v", err)
	}
}

func (h *rootsHost) readUntil(id interface{}) map[string]interface{} {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		line, err := h.out.ReadBytes('\n')
		if err != nil {
			h.t.Fatalf("read: %v", err)
		}
		var msg map[string]interface{}
		if err := json.Unmarshal(line, &msg); err != nil {
			h.t.Fatalf("unmarshal %q: %v", line, err)
		}
		if method, _ := msg["method"].(string); method == "roots/list" {
			roots := make([]map[string]string, 0, len(h.roots))
			for _, r := range h.roots {
				roots = append(roots, map[string]string{"uri": fileURI(r), "name": filepath.Base(r)})
			}
			h.write(map[string]interface{}{
				"jsonrpc": "2.0",
				"id":      msg["id"],
				"result":  map[string]interface{}{"roots": roots},
			})
			continue
		}
		if fmt.Sprint(msg["id"]) == fmt.Sprint(id) {
			return msg
		}
	}
	h.t.Fatal("timed out waiting for MCP response")
	return nil
}

func statusTotal(t *testing.T, resp map[string]interface{}) float64 {
	t.Helper()
	result, _ := resp["result"].(map[string]interface{})
	content, _ := result["content"].([]interface{})
	if len(content) == 0 {
		t.Fatalf("empty tool content: %v", resp)
	}
	item, _ := content[0].(map[string]interface{})
	text, _ := item["text"].(string)
	var payload map[string]interface{}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		t.Fatalf("status payload: %v (%s)", err, text)
	}
	total, _ := payload["total"].(float64)
	return total
}

func TestMCPRootsRebindWithoutRestart(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	alpha := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	beta := setupMCPTestProject(t, oneRequirementCSV("REQ-B-001")+
		"REQ-B-002,CLI,,text,,m.go,TestY,Unit Test,NOT_STARTED,P1,1,,,,,,,,,\n")
	gamma := setupMCPTestProject(t, oneRequirementCSV("REQ-G-001")+
		"REQ-G-002,CLI,,text,,m.go,TestY,Unit Test,NOT_STARTED,P1,1,,,,,,,,,\n"+
		"REQ-G-003,CLI,,text,,m.go,TestZ,Unit Test,NOT_STARTED,P1,1,,,,,,,,,\n")

	t.Chdir(gamma)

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
	defer func() {
		os.Stdin, os.Stdout = oldIn, oldOut
	}()

	done := make(chan error, 1)
	go func() {
		cmd := createMCPTestCmd()
		cmd.SetArgs([]string{"mcp-server", "--stdio", "--quiet"})
		done <- cmd.Execute()
		_ = stdoutW.Close()
	}()

	host := &rootsHost{t: t, in: stdinW, out: bufio.NewReader(stdoutR), roots: []string{alpha}}
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]interface{}{"roots": map[string]interface{}{"listChanged": true}},
			"clientInfo":      map[string]interface{}{"name": "test", "version": "0"},
		},
	})
	host.readUntil(1)
	host.write(map[string]interface{}{"jsonrpc": "2.0", "method": "notifications/initialized"})

	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]interface{}{"name": "status", "arguments": map[string]interface{}{}},
	})
	first := host.readUntil(2)
	if got := statusTotal(t, first); got != 1 {
		t.Fatalf("first roots status total = %v, want 1 (alpha); resp=%v", got, first)
	}

	host.roots = []string{beta}
	host.write(map[string]interface{}{"jsonrpc": "2.0", "method": "notifications/roots/list_changed"})
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params":  map[string]interface{}{"name": "status", "arguments": map[string]interface{}{}},
	})
	second := host.readUntil(3)
	if got := statusTotal(t, second); got != 2 {
		t.Fatalf("second roots status total = %v, want 2 (beta); resp=%v", got, second)
	}

	_ = stdinW.Close()
	select {
	case err := <-done:
		if err != nil && !strings.Contains(err.Error(), "EOF") && err != io.EOF {
			t.Fatalf("server exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit after stdin close")
	}
}

func TestMCPRootsBindFromCwdWithoutConfig(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	alpha := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	empty := t.TempDir()
	t.Chdir(empty)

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
		cmd.SetArgs([]string{"mcp-server", "--stdio", "--quiet"})
		done <- cmd.Execute()
		_ = stdoutW.Close()
	}()

	host := &rootsHost{t: t, in: stdinW, out: bufio.NewReader(stdoutR), roots: []string{alpha}}
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"capabilities": map[string]interface{}{"roots": map[string]interface{}{"listChanged": true}},
		},
	})
	host.readUntil(1)
	host.write(map[string]interface{}{"jsonrpc": "2.0", "method": "notifications/initialized"})
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]interface{}{"name": "status", "arguments": map[string]interface{}{}},
	})
	resp := host.readUntil(2)
	if got := statusTotal(t, resp); got != 1 {
		t.Fatalf("roots from empty cwd status total = %v, want 1; resp=%v", got, resp)
	}
	_ = stdinW.Close()
	select {
	case err := <-done:
		if err != nil && !strings.Contains(err.Error(), "EOF") && err != io.EOF {
			t.Fatalf("server exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit")
	}
}

func TestMCPProjectFlagOverridesAdvertisedRoots(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	alpha := setupMCPTestProject(t, oneRequirementCSV("REQ-A-001"))
	beta := setupMCPTestProject(t, oneRequirementCSV("REQ-B-001")+
		"REQ-B-002,CLI,,text,,m.go,TestY,Unit Test,NOT_STARTED,P1,1,,,,,,,,,\n")
	t.Chdir(beta)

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
		cmd.SetArgs([]string{"mcp-server", "--stdio", "--quiet", "--project", alpha})
		done <- cmd.Execute()
		_ = stdoutW.Close()
	}()

	host := &rootsHost{t: t, in: stdinW, out: bufio.NewReader(stdoutR), roots: []string{beta}}
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]interface{}{
			"capabilities": map[string]interface{}{"roots": map[string]interface{}{}},
		},
	})
	host.readUntil(1)
	host.write(map[string]interface{}{"jsonrpc": "2.0", "method": "notifications/initialized"})
	host.write(map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/call",
		"params":  map[string]interface{}{"name": "status", "arguments": map[string]interface{}{}},
	})
	resp := host.readUntil(2)
	if got := statusTotal(t, resp); got != 1 {
		t.Fatalf("explicit --project status total = %v, want 1; resp=%v", got, resp)
	}
	_ = stdinW.Close()
	select {
	case err := <-done:
		if err != nil && !strings.Contains(err.Error(), "EOF") && err != io.EOF {
			t.Fatalf("server exit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit")
	}
}
