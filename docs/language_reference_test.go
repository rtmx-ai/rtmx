package docs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func schemaMarkdown(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "schema.md"))
	if err != nil {
		t.Fatalf("read schema.md: %v", err)
	}
	return string(body)
}

// TestSchemaDocsAreGo asserts client schema docs describe a language-neutral
// test_module and use the Go API rather than the retired Python package.
func TestSchemaDocsAreGo(t *testing.T) {
	rtmx.Req(t, "REQ-GO-106")

	md := schemaMarkdown(t)
	if !strings.Contains(md, "| 6 | `test_module` | string | No | Test file path") {
		t.Fatal("schema.md must describe test_module as a Test file path")
	}
	for _, forbidden := range []string{
		"Python test file path",
		"from rtmx import RTMDatabase",
		"from rtmx.schema import",
		"RTMDatabase",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("schema.md still contains %q", forbidden)
		}
	}
	if !strings.Contains(md, "database.Load") {
		t.Fatal("schema.md must show database.Load")
	}
	if !strings.Contains(md, "schema.CoreSchema") {
		t.Fatal("schema.md must show schema.CoreSchema")
	}
}
