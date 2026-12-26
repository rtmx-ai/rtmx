package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestCIScreenshots validates that CI no longer runs the low-value screenshots
// job that wrote text dumps named screenshots.
// REQ-CI-004: Screenshot Generation
func TestCIScreenshots(t *testing.T) {
	rtmx.Req(t, "REQ-CI-004")

	wd, _ := os.Getwd()
	projectRoot := filepath.Dir(wd)
	if _, err := os.Stat(filepath.Join(projectRoot, "cmd/rtmx")); err != nil {
		projectRoot = wd
	}

	ciPath := filepath.Join(projectRoot, ".github", "workflows", "ci.yml")
	content, err := os.ReadFile(ciPath)
	if err != nil {
		t.Fatalf("Failed to read ci.yml: %v", err)
	}
	ci := string(content)

	if strings.Contains(ci, "screenshots:") {
		t.Fatal("CI workflow must not include the screenshots job")
	}
	if strings.Contains(ci, "terminal-screenshots") {
		t.Fatal("CI workflow must not upload terminal-screenshots artifacts")
	}
	if !strings.Contains(ci, "smoke-test:") {
		t.Fatal("CI workflow must keep the smoke-test job for CLI output coverage")
	}
}
