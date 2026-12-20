package agentpack

import (
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestAbsoluteCwdFindingsJSONAndTOML(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")

	clean := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"]}}}`)
	if got := AbsoluteCwdFindings(clean); len(got) != 0 {
		t.Fatalf("clean pack flagged: %v", got)
	}

	pinned := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"],"cwd":"/Users/demo/proj"}}}`)
	if got := AbsoluteCwdFindings(pinned); len(got) != 1 || got[0] != "/Users/demo/proj" {
		t.Fatalf("json pin: %v", got)
	}

	win := []byte(`{"mcpServers":{"rtmx":{"cwd":"C:\\work\\demo"}}}`)
	if got := AbsoluteCwdFindings(win); len(got) != 1 {
		t.Fatalf("windows pin: %v", got)
	}

	toml := []byte("[mcp_servers.rtmx]\ncommand = \"rtmx\"\ncwd = \"/work/demo\"\n")
	if got := AbsoluteCwdFindings(toml); len(got) != 1 || got[0] != "/work/demo" {
		t.Fatalf("toml pin: %v", got)
	}

	rel := []byte(`{"mcpServers":{"rtmx":{"cwd":"."}}}`)
	if got := AbsoluteCwdFindings(rel); len(got) != 0 {
		t.Fatalf("relative cwd is not an absolute pin: %v", got)
	}
}

func TestRejectPackCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071c")
	clean := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"]}}}`)
	if err := RejectPackCwd(clean); err != nil {
		t.Fatal(err)
	}
	pinned := []byte(`{"mcpServers":{"rtmx":{"command":"rtmx","args":["mcp-server","--stdio"],"cwd":"/tmp/proj"}}}`)
	if err := RejectPackCwd(pinned); err == nil {
		t.Fatal("pack cwd must fail closed")
	}
}
