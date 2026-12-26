package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestBranchProtection validates that the repository's CI configuration and
// security command enforce branch protection for CI-only status changes.
// REQ-INT-003: Git Branch Protection Integration
func TestBranchProtection(t *testing.T) {
	rtmx.Req(t, "REQ-INT-003")

	wd, _ := os.Getwd()
	projectRoot := filepath.Dir(wd)
	if _, err := os.Stat(filepath.Join(projectRoot, "cmd/rtmx")); err != nil {
		projectRoot = wd
	}

	ciPath := filepath.Join(projectRoot, ".github", "workflows", "ci.yml")
	ciContent, err := os.ReadFile(ciPath)
	if err != nil {
		t.Fatalf("Failed to read ci.yml: %v", err)
	}
	ci := string(ciContent)

	// AC1: CI does not auto-commit RTM status on the protected branch.
	t.Run("verify_job_absent", func(t *testing.T) {
		if strings.Contains(ci, "verify-requirements:") {
			t.Fatal("CI workflow must not contain a verify-requirements auto-commit job")
		}
	})

	// AC2: CI still gates merges with test and lint.
	t.Run("test_and_lint_jobs_exist", func(t *testing.T) {
		if !strings.Contains(ci, "name: Test") {
			t.Error("CI workflow must keep the test job")
		}
		if !strings.Contains(ci, "name: Lint") {
			t.Error("CI workflow must keep the lint job")
		}
	})

	// AC3: CI does not push RTM database updates.
	t.Run("ci_does_not_push_rtm_updates", func(t *testing.T) {
		if strings.Contains(ci, "git add .rtmx/database.csv") {
			t.Error("CI workflow must not stage RTM database updates")
		}
		if strings.Contains(ci, "ci: Auto-update RTM status") {
			t.Error("CI workflow must not commit RTM status updates")
		}
	})

	// AC4: CI does not run rtmx verify --update.
	t.Run("ci_does_not_run_verify_update", func(t *testing.T) {
		if strings.Contains(ci, "rtmx verify --update") {
			t.Error("CI workflow must not run 'rtmx verify --update'")
		}
	})

	// AC5: The security command checks branch protection via gh CLI.
	// This validates that `rtmx security` includes the branch_protection check
	// so users can audit their repository's enforcement posture.
	t.Run("security_command_checks_branch_protection", func(t *testing.T) {
		securityPath := filepath.Join(projectRoot, "internal", "cmd", "security.go")
		secContent, err := os.ReadFile(securityPath)
		if err != nil {
			t.Fatalf("Failed to read security.go: %v", err)
		}
		sec := string(secContent)

		// The security command must include the branch protection check function.
		if !strings.Contains(sec, "checkBranchProtection") {
			t.Error("security.go must contain checkBranchProtection function")
		}

		// The check must query the GitHub API for repository rules.
		if !strings.Contains(sec, "repos/%s/rules") {
			t.Error("checkBranchProtection must query GitHub API repos/{owner/repo}/rules endpoint")
		}

		// The check must produce a result with category "repository" and
		// name "branch_protection".
		if !strings.Contains(sec, `"branch_protection"`) {
			t.Error("branch protection check must use name \"branch_protection\"")
		}
		if !strings.Contains(sec, `"repository"`) {
			t.Error("branch protection check must use category \"repository\"")
		}
	})

	// AC6: CI does not grant contents: write for RTM auto-commits.
	t.Run("ci_permissions_stay_read_only", func(t *testing.T) {
		if strings.Contains(ci, "contents: write") {
			t.Error("CI workflow must not grant contents: write for RTM auto-commits")
		}
	})
}
