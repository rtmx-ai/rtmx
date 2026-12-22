package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestAuditRefsExitCodeAndJSONAreDocumented(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	raw, err := os.ReadFile(filepath.Join(root, "docs", "AUDIT_REFS.md"))
	if err != nil {
		t.Fatalf("docs/AUDIT_REFS.md missing: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"rtmx audit refs",
		"Exit code 0",
		"Exit code 1",
		"`summary`",
		"`blocking`",
		"`findings`",
		"--json",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("AUDIT_REFS.md missing %q", want)
		}
	}
}
