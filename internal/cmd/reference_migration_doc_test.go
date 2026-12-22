package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestReferenceMigrationDocListsDetectAndRepair(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	raw, err := os.ReadFile(filepath.Join(root, "docs", "REFERENCE_MIGRATION.md"))
	if err != nil {
		t.Fatalf("docs/REFERENCE_MIGRATION.md missing: %v", err)
	}
	text := string(raw)
	for _, want := range []string{
		"rtmx audit refs",
		"rtmx health",
		"rtmx audit refs --fix",
		"rtmx audit refs --fix --yes",
		"stale_test_reference",
		".rtmx/backups/",
		"never deletes rows",
		"human action",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("migration doc missing %q", want)
		}
	}
}
