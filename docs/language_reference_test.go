package docs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func docsMarkdown(t *testing.T, name string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(body)
}

func schemaMarkdown(t *testing.T) string {
	t.Helper()
	return docsMarkdown(t, "schema.md")
}

func configurationMarkdown(t *testing.T) string {
	t.Helper()
	return docsMarkdown(t, "configuration.md")
}

func lifecycleMarkdown(t *testing.T) string {
	t.Helper()
	return docsMarkdown(t, "LIFECYCLE.md")
}

func patternsMarkdown(t *testing.T) string {
	t.Helper()
	return docsMarkdown(t, "patterns.md")
}

func claudeMarkdown(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "CLAUDE.md"))
	if err != nil {
		t.Fatalf("read CLAUDE.md: %v", err)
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

// TestConfigurationDocsAreGo asserts client configuration docs load rtmx.yaml
// through the Go config package rather than the retired Python package.
func TestConfigurationDocsAreGo(t *testing.T) {
	rtmx.Req(t, "REQ-GO-107")

	md := configurationMarkdown(t)
	if !strings.Contains(md, "config.LoadFromDir") {
		t.Fatal("configuration.md must show config.LoadFromDir")
	}
	if !strings.Contains(md, "config.Load") {
		t.Fatal("configuration.md must show config.Load")
	}
	for _, forbidden := range []string{
		"from rtmx import RTMXConfig",
		"load_config",
		"RTMXConfig",
		"```python",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("configuration.md still contains %q", forbidden)
		}
	}
}

// TestLifecycleDocsAreGo asserts client lifecycle docs update requirements
// through the CLI or Go API and describe from-tests as multi-language.
func TestLifecycleDocsAreGo(t *testing.T) {
	rtmx.Req(t, "REQ-GO-108")

	md := lifecycleMarkdown(t)
	if !strings.Contains(md, "database.Load") {
		t.Fatal("LIFECYCLE.md must show database.Load")
	}
	if !strings.Contains(md, "rtmx verify --update") {
		t.Fatal("LIFECYCLE.md must show rtmx verify --update")
	}
	if !strings.Contains(md, "Scan test files for requirement markers across supported languages") {
		t.Fatal("LIFECYCLE.md must describe from-tests as multi-language marker scanning")
	}
	if !strings.Contains(md, "rtmx from-pytest") {
		t.Fatal("LIFECYCLE.md must keep from-pytest listed as the pytest helper")
	}
	for _, forbidden := range []string{
		"from rtmx import RTMDatabase",
		"RTMDatabase",
		"Discover requirements from pytest markers",
		"Sync from pytest markers",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("LIFECYCLE.md still contains %q", forbidden)
		}
	}
}

// TestPatternsDocsAreGo asserts client patterns docs install the Go binary
// and describe verify as multi-language marker scanning.
func TestPatternsDocsAreGo(t *testing.T) {
	rtmx.Req(t, "REQ-GO-109")

	md := patternsMarkdown(t)
	if !strings.Contains(md, "curl -fsSL https://rtmx.ai/install.sh | sh") {
		t.Fatal("patterns.md must install the Go binary in CI")
	}
	if !strings.Contains(md, "Runs tests linked to requirements with language markers") {
		t.Fatal("patterns.md must describe verify as multi-language marker scanning")
	}
	for _, forbidden := range []string{
		"pip install rtmx",
		"RTMDatabase",
		"Runs all tests with `@pytest.mark.req()` markers",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("patterns.md still contains %q", forbidden)
		}
	}
}

// TestClaudeMdDescribesGoProduct asserts client CLAUDE.md describes the Go
// CLI as the RTMX product and does not require matching a living Python CLI.
func TestClaudeMdDescribesGoProduct(t *testing.T) {
	rtmx.Req(t, "REQ-GO-110")

	md := claudeMarkdown(t)
	if !strings.Contains(md, "The Go implementation is the product") {
		t.Fatal("CLAUDE.md overview must state that the Go implementation is the product")
	}
	if !strings.Contains(md, "## Local CI Parity") {
		t.Fatal("CLAUDE.md must keep Local CI Parity for hooks matching remote CI")
	}
	for _, forbidden := range []string{
		"port of the Python CLI",
		"make parity",
		"python -m rtmx",
		"identically to Python",
		"Must match Python",
		"output parity with Python CLI",
		"identical output to the Python CLI",
	} {
		if strings.Contains(md, forbidden) {
			t.Fatalf("CLAUDE.md still contains %q", forbidden)
		}
	}
}
