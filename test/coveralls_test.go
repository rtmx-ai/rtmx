package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestCoverallsIntegration validates that CI uploads coverage once through
// Codecov and that the README shows that coverage badge.
// REQ-GO-068: Go CLI shall integrate coverage badges.
func TestCoverallsIntegration(t *testing.T) {
	rtmx.Req(t, "REQ-GO-068")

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

	readmePath := filepath.Join(projectRoot, "README.md")
	readmeContent, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("Failed to read README.md: %v", err)
	}
	readme := string(readmeContent)

	t.Run("coverage_profile_generated", func(t *testing.T) {
		if !strings.Contains(ci, "-coverprofile=") {
			t.Fatal("CI workflow must generate a coverage profile using -coverprofile flag")
		}
		if !strings.Contains(ci, "-covermode=atomic") {
			t.Error("CI workflow should use atomic cover mode for race-safe coverage")
		}
	})

	t.Run("codecov_upload_step", func(t *testing.T) {
		if !strings.Contains(ci, "codecov/codecov-action") {
			t.Fatal("CI workflow must use codecov/codecov-action for coverage upload")
		}
		if !strings.Contains(ci, "coverage.out") {
			t.Error("Codecov step must reference the coverage.out file")
		}
		if strings.Contains(ci, "coverallsapp/github-action") {
			t.Fatal("CI workflow must not upload coverage to Coveralls")
		}
	})

	t.Run("readme_coverage_badge", func(t *testing.T) {
		if !strings.Contains(readme, "codecov.io") {
			t.Fatal("README must contain a Codecov coverage badge")
		}
		if !strings.Contains(readme, "Coverage Status") {
			t.Error("README badge should use 'Coverage Status' alt text")
		}
		if strings.Contains(readme, "coveralls.io") {
			t.Fatal("README must not contain a Coveralls coverage badge")
		}
	})

	t.Run("codecov_os_condition", func(t *testing.T) {
		idx := strings.Index(ci, "codecov/codecov-action")
		if idx < 0 {
			t.Fatal("codecov/codecov-action not found in CI workflow")
		}
		start := idx - 200
		if start < 0 {
			start = 0
		}
		block := ci[start:idx]
		if !strings.Contains(block, "ubuntu-latest") {
			t.Error("Codecov upload should be conditioned on ubuntu-latest to avoid duplicate uploads")
		}
	})
}
