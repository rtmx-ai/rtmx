package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestReleaseChecklistReferencesHostStateGate(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	raw, err := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "REQ-MONO-071k") {
		t.Fatal("release checklist must reference REQ-MONO-071k")
	}
	if !strings.Contains(text, "host-state") && !strings.Contains(text, "HOST_STATE_MIGRATION") {
		t.Fatal("release checklist must reference the host-state fixture gate")
	}
}
