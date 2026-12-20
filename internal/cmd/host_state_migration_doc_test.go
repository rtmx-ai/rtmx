package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestHostStateMigrationDocListsLegacyDetectAndRepair(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	path := filepath.Join(root, "docs", "HOST_STATE_MIGRATION.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("docs/HOST_STATE_MIGRATION.md missing: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"unlabeled absolute cwd",
		"2.0.1",
		"2.0.3",
		"rtmx doctor mcp",
		"rtmx broker status",
		"rtmx doctor mcp --fix",
		"rtmx broker repair",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("migration doc missing %q", want)
		}
	}
}
