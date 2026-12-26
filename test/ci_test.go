package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestCIVerifyJob validates that CI does not auto-commit RTM status.
// Main requires signed commits, so the old verify-requirements push job
// could not land and is no longer part of the CI pattern.
// REQ-CI-001: Closed-loop verification in CI
func TestCIVerifyJob(t *testing.T) {
	rtmx.Req(t, "REQ-CI-001")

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

	t.Run("no_auto_commit_job", func(t *testing.T) {
		if strings.Contains(ci, "verify-requirements:") {
			t.Fatal("CI workflow must not auto-commit RTM status from verify-requirements")
		}
		if strings.Contains(ci, "rtmx verify --update") {
			t.Fatal("CI workflow must not run rtmx verify --update")
		}
		if strings.Contains(ci, "ci: Auto-update RTM status") {
			t.Fatal("CI workflow must not push RTM status commits")
		}
	})

	t.Run("tests_still_run", func(t *testing.T) {
		if !strings.Contains(ci, "go test") {
			t.Fatal("CI workflow must still run Go tests")
		}
	})
}
