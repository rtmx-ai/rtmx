package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func almFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("testdata", "alm", name)
	if _, err := os.Stat(src); err != nil {
		t.Fatal(err)
	}
	return src
}

func setupALMProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n  requirements_dir: docs/requirements\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"jama.csv", "doors.csv", "login.png", "power.png"} {
		data, err := os.ReadFile(almFixture(t, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runALMBootstrap(t *testing.T, dir, flag, csvName string) string {
	t.Helper()
	restore := resetBootstrapFlags()
	t.Cleanup(restore)

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	switch flag {
	case "jama":
		bootstrapFromJama = csvName
	case "doors":
		bootstrapFromDoors = csvName
	default:
		t.Fatalf("unknown flag %s", flag)
	}
	var buf bytes.Buffer
	bootstrapCmd.SetOut(&buf)
	bootstrapCmd.SetErr(&buf)
	t.Cleanup(func() {
		bootstrapCmd.SetOut(nil)
		bootstrapCmd.SetErr(nil)
	})
	if err := bootstrapCmd.RunE(bootstrapCmd, []string{}); err != nil {
		t.Fatalf("bootstrap --from-%s: %v\n%s", flag, err, buf.String())
	}
	return buf.String()
}

func requireMarkdownFiles(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "docs", "requirements", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Fatalf("expected docs/requirements/*.md under %s", dir)
	}
}

// TestBootstrapFromJamaCSVWritesMarkdown REQ-MONO-078c AC1.
func TestBootstrapFromJamaCSVWritesMarkdown(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078c")
	dir := setupALMProject(t)
	runALMBootstrap(t, dir, "jama", "jama.csv")
	requireMarkdownFiles(t, dir)
}

// TestBootstrapFromDoorsCSVWritesMarkdown REQ-MONO-078c AC1.
func TestBootstrapFromDoorsCSVWritesMarkdown(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078c")
	dir := setupALMProject(t)
	runALMBootstrap(t, dir, "doors", "doors.csv")
	requireMarkdownFiles(t, dir)
}

func requireAsset(t *testing.T, dir, name string) {
	t.Helper()
	path := filepath.Join(dir, "docs", "assets", name)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("expected docs/assets/%s: %v", name, err)
	}
	if info.Size() == 0 {
		t.Fatalf("docs/assets/%s is empty", name)
	}
}

func requireMarkdownContains(t *testing.T, dir, needle string) {
	t.Helper()
	if !markdownContains(t, dir, needle) {
		t.Fatalf("no Markdown file under docs/requirements contains %q", needle)
	}
}

func requireMarkdownLacks(t *testing.T, dir, needle string) {
	t.Helper()
	if markdownContains(t, dir, needle) {
		t.Fatalf("Markdown under docs/requirements still contains %q", needle)
	}
}

func markdownContains(t *testing.T, dir, needle string) bool {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "docs", "requirements", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range matches {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), needle) {
			return true
		}
	}
	return false
}

// TestBootstrapFromJamaCSVCopiesImages REQ-MONO-078c AC2.
func TestBootstrapFromJamaCSVCopiesImages(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078c")
	dir := setupALMProject(t)
	runALMBootstrap(t, dir, "jama", "jama.csv")
	requireAsset(t, dir, "login.png")
	requireMarkdownContains(t, dir, "../assets/login.png")
}

// TestBootstrapFromDoorsCSVCopiesImages REQ-MONO-078c AC2.
func TestBootstrapFromDoorsCSVCopiesImages(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078c")
	dir := setupALMProject(t)
	runALMBootstrap(t, dir, "doors", "doors.csv")
	requireAsset(t, dir, "power.png")
	requireMarkdownContains(t, dir, "../assets/power.png")
}

// TestBootstrapFromJamaCSVConvertsHTML REQ-MONO-078c AC3.
func TestBootstrapFromJamaCSVConvertsHTML(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078c")
	dir := setupALMProject(t)
	out := runALMBootstrap(t, dir, "jama", "jama.csv")
	requireMarkdownContains(t, dir, "**shall**")
	requireMarkdownLacks(t, dir, "<b>")
	requireMarkdownLacks(t, dir, "<p>")
	if !strings.Contains(out, "OLE") {
		t.Fatalf("jama OLE content must warn, got:\n%s", out)
	}
}

// TestBootstrapFromDoorsCSVConvertsHTML REQ-MONO-078c AC3.
func TestBootstrapFromDoorsCSVConvertsHTML(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078c")
	dir := setupALMProject(t)
	out := runALMBootstrap(t, dir, "doors", "doors.csv")
	requireMarkdownContains(t, dir, "*shall*")
	requireMarkdownLacks(t, dir, "<i>")
	requireMarkdownLacks(t, dir, "<table")
	if !strings.Contains(strings.ToLower(out), "table") {
		t.Fatalf("doors complex table must warn, got:\n%s", out)
	}

	var help bytes.Buffer
	migrateCmd.SetOut(&help)
	migrateCmd.SetErr(&help)
	t.Cleanup(func() {
		migrateCmd.SetOut(nil)
		migrateCmd.SetErr(nil)
	})
	if err := migrateCmd.Help(); err != nil {
		t.Fatal(err)
	}
	mig := help.String()
	if !strings.Contains(mig, "Python-to-Go") {
		t.Fatalf("migrate help must stay Python-to-Go:\n%s", mig)
	}
	if strings.Contains(mig, "--from-jama") || strings.Contains(mig, "--from-doors") {
		t.Fatalf("migrate help must not grow Jama/DOORS import flags:\n%s", mig)
	}
}
