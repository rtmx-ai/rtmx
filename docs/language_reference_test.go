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

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(body)
}

func apiDocsTree(t *testing.T) map[string]string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "api")
	docs := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		body, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		docs[rel] = string(body)
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return docs
		}
		t.Fatalf("walk docs/api: %v", err)
	}
	return docs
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

// TestApiDocsAreNotPythonPdoc asserts client API docs are not the retired
// Python pdoc tree and, if present, describe the Go API.
func TestApiDocsAreNotPythonPdoc(t *testing.T) {
	rtmx.Req(t, "REQ-GO-111")

	docs := apiDocsTree(t)
	if html, ok := docs["rtmx.html"]; ok {
		for _, forbidden := range []string{"pdoc", "RTMDatabase", "Python package"} {
			if strings.Contains(html, forbidden) {
				t.Fatalf("docs/api/rtmx.html still contains %q", forbidden)
			}
		}
	}
	for name, body := range docs {
		for _, forbidden := range []string{"pdoc 16.0.0", "generator\" content=\"pdoc", "RTMDatabase", "from rtmx import"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("docs/api/%s still contains %q", name, forbidden)
			}
		}
	}
	if len(docs) > 0 {
		foundGoAPI := false
		for _, body := range docs {
			if strings.Contains(body, "pkg/rtmx") {
				foundGoAPI = true
				break
			}
		}
		if !foundGoAPI {
			t.Fatal("remaining API docs must describe the Go pkg/rtmx API")
		}
	}

	readme := repoFile(t, "README.md")
	for _, forbidden := range []string{"docs/api/rtmx.html", "from rtmx import", "RTMDatabase"} {
		if strings.Contains(readme, forbidden) {
			t.Fatalf("README.md still links or documents the Python package API via %q", forbidden)
		}
	}
}

func adrMarkdown(t *testing.T, name string) string {
	t.Helper()
	return docsMarkdown(t, filepath.Join("adr", name))
}

func adrStatus(t *testing.T, body string) string {
	t.Helper()
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "## Status" {
			continue
		}
		for _, next := range lines[i+1:] {
			status := strings.TrimSpace(next)
			if status == "" {
				continue
			}
			return status
		}
	}
	t.Fatal("ADR is missing a Status section")
	return ""
}

// TestPythonEraAdrsSuperseded asserts Python-era ADRs are not Accepted as
// current product design and ADR-006 does not describe PyPI as current distribution.
func TestPythonEraAdrsSuperseded(t *testing.T) {
	rtmx.Req(t, "REQ-GO-112")

	for _, name := range []string{
		"0002-click-cli-framework.md",
		"0003-lazy-imports.md",
		"0004-pytest-markers-traceability.md",
		"0005-adapter-pattern.md",
		"ADR-006-npm-distribution.md",
	} {
		status := adrStatus(t, adrMarkdown(t, name))
		if status != "Superseded" && status != "Historical" {
			t.Fatalf("%s status is %q; want Superseded or Historical", name, status)
		}
	}

	adr006 := adrMarkdown(t, "ADR-006-npm-distribution.md")
	if strings.Contains(adr006, "currently distributed exclusively via PyPI") {
		t.Fatal("ADR-006 still says RTMX is currently distributed exclusively via PyPI")
	}
	if !strings.Contains(adr006, "Current distribution is the Go binary") {
		t.Fatal("ADR-006 must name the Go binary as current distribution")
	}
}

// TestTemplateAndAuditAreHistoricalOrGo asserts the example template and
// audit report are labeled historical or rewritten to the Go API.
func TestTemplateAndAuditAreHistoricalOrGo(t *testing.T) {
	rtmx.Req(t, "REQ-GO-113")

	example := repoFile(t, filepath.Join("templates", "example.typ"))
	exampleHistorical := strings.Contains(strings.ToLower(example), "historical python-era sample")
	exampleGo := strings.Contains(example, "database.Load") && !strings.Contains(example, "from rtmx import RTMDatabase")
	if !exampleHistorical && !exampleGo {
		t.Fatal("example.typ must use the Go API or be labeled a historical Python-era sample")
	}
	if strings.Contains(example, "from rtmx import RTMDatabase") && !exampleHistorical {
		t.Fatal("example.typ still presents from rtmx import RTMDatabase as the current product API")
	}

	audit := repoFile(t, "AUDIT_REPORT.md")
	auditLower := strings.ToLower(audit)
	auditHistorical := strings.Contains(auditLower, "historical 2026-02-11 go-port parity audit")
	auditRewritten := !strings.Contains(audit, "Python CLI") && !strings.Contains(auditLower, "go cli port")
	if !auditHistorical && !auditRewritten {
		t.Fatal("AUDIT_REPORT.md must be labeled a historical 2026-02-11 Go-port parity audit or rewritten so it does not treat the Python CLI as current")
	}
}
