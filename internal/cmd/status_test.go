package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/output"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/spf13/cobra"
)

func TestStatusRealCommand(t *testing.T) {
	// Find project root with .rtmx directory
	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	// Run the real status command
	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status command failed: %v", err)
	}

	output := buf.String()

	// Verify output contains expected elements
	expectedPhrases := []string{
		"RTM Status Check",
		"Requirements:",
		"phases",
		"complete",
	}

	for _, phrase := range expectedPhrases {
		if !strings.Contains(output, phrase) {
			t.Errorf("Expected output to contain %q, got:\n%s", phrase, output)
		}
	}
}

// TestStatusPhaseNames verifies that phase names from config are displayed
// REQ-GO-049: Go CLI shall display phase names from config in status output
func TestStatusPhaseNames(t *testing.T) {
	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "-vv"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status command failed: %v", err)
	}

	output := buf.String()

	// Verify phase names from config are shown in -vv output
	expectedPhases := []string{
		"Phase 1",
		"Foundation",
		"Phase 2",
		"Core Data Model",
	}

	for _, phrase := range expectedPhases {
		if !strings.Contains(output, phrase) {
			t.Errorf("Expected output to contain %q, got:\n%s", phrase, output)
		}
	}
}

// TestStatusCategoryListFormat verifies that status -v shows Python-style category list
// REQ-GO-050: Go CLI status -v shall match Python category list format
func TestStatusCategoryListFormat(t *testing.T) {
	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "-v"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status -v failed: %v", err)
	}

	output := buf.String()

	// Verify Python-style category list format
	expectedPhrases := []string{
		"Requirements by Category:",
		"complete",
		"partial",
		"missing",
	}

	for _, phrase := range expectedPhrases {
		if !strings.Contains(output, phrase) {
			t.Errorf("Expected output to contain %q, got:\n%s", phrase, output)
		}
	}

	// Verify it does NOT contain progress bars (old format)
	if strings.Contains(output, "[██") || strings.Contains(output, "[░░") {
		// Progress bars in category section would indicate old format
		// Note: overall progress bar is OK, just not per-category
		lines := strings.Split(output, "\n")
		for _, line := range lines {
			if strings.Contains(line, "complete") && strings.Contains(line, "missing") {
				// This is a category line - should not have progress bar
				if strings.Contains(line, "[██") || strings.Contains(line, "[░░") {
					t.Errorf("Category line should not contain progress bar: %s", line)
				}
			}
		}
	}
}

func TestStatusVerbosityLevels(t *testing.T) {
	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	// Test -vv shows phase and category breakdown
	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "-vv"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status -vv failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "Phase and Category") {
		t.Errorf("Expected -vv to show Phase and Category breakdown, got:\n%s", output)
	}
}

// findProjectRootDir looks for the project root with .rtmx directory
func findProjectRootDir(start string) string {
	dir := start
	for i := 0; i < 10; i++ {
		rtmxDir := filepath.Join(dir, ".rtmx")
		if info, err := os.Stat(rtmxDir); err == nil && info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// TestStatusJSON verifies that --json produces valid JSON with correct structure.
// REQ-PAR-001: JSON output flag for status command
func TestStatusJSON(t *testing.T) {
	rtmx.Req(t, "REQ-PAR-001", rtmx.Scope("unit"), rtmx.Technique("nominal"))

	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "--json"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status --json failed: %v", err)
	}

	output := buf.String()

	// Must be valid JSON
	var result map[string]interface{}
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("output is not valid JSON: %v\nOutput:\n%s", err, output)
	}

	// Verify required top-level fields
	requiredFields := []string{"total", "complete", "partial", "missing", "completion_pct", "phases", "categories"}
	for _, field := range requiredFields {
		if _, ok := result[field]; !ok {
			t.Errorf("JSON output missing required field %q", field)
		}
	}

	// Verify phases is an array with correct structure
	phases, ok := result["phases"].([]interface{})
	if !ok {
		t.Fatalf("phases is not an array")
	}
	if len(phases) > 0 {
		phase := phases[0].(map[string]interface{})
		for _, field := range []string{"phase", "name", "total", "complete", "pct"} {
			if _, ok := phase[field]; !ok {
				t.Errorf("phase entry missing required field %q", field)
			}
		}
	}

	// Verify categories is an array with correct structure
	categories, ok := result["categories"].([]interface{})
	if !ok {
		t.Fatalf("categories is not an array")
	}
	if len(categories) > 0 {
		cat := categories[0].(map[string]interface{})
		for _, field := range []string{"name", "total", "complete", "pct"} {
			if _, ok := cat[field]; !ok {
				t.Errorf("category entry missing required field %q", field)
			}
		}
	}

	// Verify numeric values are reasonable
	total := result["total"].(float64)
	complete := result["complete"].(float64)
	if total <= 0 {
		t.Errorf("total should be positive, got %v", total)
	}
	if complete < 0 || complete > total {
		t.Errorf("complete should be between 0 and total, got %v", complete)
	}
}

// TestStatusJSONSuppressesNonJSON verifies that --json suppresses headers and progress bars.
// REQ-PAR-001: JSON output should contain no non-JSON text
func TestStatusJSONSuppressesNonJSON(t *testing.T) {
	rtmx.Req(t, "REQ-PAR-001", rtmx.Scope("unit"), rtmx.Technique("nominal"))

	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "--json"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status --json failed: %v", err)
	}

	output := strings.TrimSpace(buf.String())

	// Must not contain human-readable elements
	if strings.Contains(output, "RTM Status Check") {
		t.Error("JSON output should not contain 'RTM Status Check' header")
	}
	if strings.Contains(output, "Requirements:") {
		t.Error("JSON output should not contain 'Requirements:' text")
	}

	// Must start with { and end with }
	if !strings.HasPrefix(output, "{") || !strings.HasSuffix(output, "}") {
		t.Errorf("JSON output should be a JSON object, got:\n%s", output)
	}
}

// TestStatusFailUnder verifies that --fail-under exits with error when below threshold.
// REQ-PAR-002: Fail-under threshold for status command
func TestStatusFailUnder(t *testing.T) {
	rtmx.Req(t, "REQ-PAR-002", rtmx.Scope("unit"), rtmx.Technique("nominal"))

	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	// Use 101% threshold - impossible to meet, always triggers failure
	rootCmd.SetArgs([]string{"status", "--fail-under", "101"})

	err := rootCmd.Execute()
	if err == nil {
		t.Fatal("expected error when completion is below --fail-under threshold")
	}

	// Verify it's an ExitError with code 1
	exitErr, ok := err.(*ExitError)
	if !ok {
		t.Fatalf("expected *ExitError, got %T: %v", err, err)
	}
	if exitErr.Code != 1 {
		t.Errorf("expected exit code 1, got %d", exitErr.Code)
	}
}

// TestStatusFailUnderPassing verifies that --fail-under passes when above threshold.
// REQ-PAR-002: Fail-under threshold for status command (passing case)
func TestStatusFailUnderPassing(t *testing.T) {
	rtmx.Req(t, "REQ-PAR-002", rtmx.Scope("unit"), rtmx.Technique("nominal"))

	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	// Use 0% threshold - should always pass
	rootCmd.SetArgs([]string{"status", "--fail-under", "0"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("expected no error when completion is above --fail-under threshold, got: %v", err)
	}
}

// TestStatusJSONWithFailUnder verifies that --json and --fail-under work together.
// REQ-PAR-001, REQ-PAR-002: JSON output with fail-under threshold
func TestStatusJSONWithFailUnder(t *testing.T) {
	rtmx.Req(t, "REQ-PAR-001", rtmx.Scope("unit"), rtmx.Technique("nominal"))

	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "--json", "--fail-under", "101"})

	err := rootCmd.Execute()
	// Should fail because 101% is impossible to meet
	if err == nil {
		t.Fatal("expected error when below threshold")
	}

	// Output should still be valid JSON
	output := strings.TrimSpace(buf.String())
	var result map[string]interface{}
	if jsonErr := json.Unmarshal([]byte(output), &result); jsonErr != nil {
		t.Fatalf("output should be valid JSON even when fail-under triggers: %v\nOutput:\n%s", jsonErr, output)
	}

	// JSON should include fail_under info
	if _, ok := result["fail_under"]; !ok {
		t.Error("JSON output should include fail_under field when --fail-under is used")
	}
	if _, ok := result["threshold_passed"]; !ok {
		t.Error("JSON output should include threshold_passed field when --fail-under is used")
	}
}

// TestStatusDetailedVerbosity tests -vvv which calls displayDetailedStatus
func TestStatusDetailedVerbosity(t *testing.T) {
	cwd, _ := os.Getwd()
	projectRoot := findProjectRootDir(cwd)
	if projectRoot == "" {
		t.Skip("Could not find project root with .rtmx")
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(projectRoot)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "-vvv"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status -vvv failed: %v", err)
	}

	out := buf.String()

	// displayDetailedStatus outputs "RTM Detailed Status" header
	if !strings.Contains(out, "RTM Detailed Status") {
		t.Errorf("expected 'RTM Detailed Status' header in output, got:\n%s", out)
	}

	// Should show overall progress with requirement count
	if !strings.Contains(out, "Overall:") {
		t.Errorf("expected 'Overall:' line in output, got:\n%s", out)
	}
	if !strings.Contains(out, "requirements") {
		t.Errorf("expected 'requirements' count in output, got:\n%s", out)
	}

	// Should show phase sub-headers
	if !strings.Contains(out, "Phase") {
		t.Errorf("expected phase sections in output, got:\n%s", out)
	}

	// Should show individual requirement IDs (REQ-*)
	if !strings.Contains(out, "REQ-") {
		t.Errorf("expected individual requirement IDs (REQ-*) in output, got:\n%s", out)
	}
}

// TestStatusDetailedWithTempDB tests displayDetailedStatus with a controlled temp database.
func TestStatusDetailedWithTempDB(t *testing.T) {
	dir := t.TempDir()

	// Create config
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0755); err != nil {
		t.Fatalf("failed to create .rtmx dir: %v", err)
	}
	cfgContent := `rtmx:
  database: database.csv
  phases:
    1: Foundation
    2: Integration
`
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfgContent), 0644); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	// Create database with requirements in multiple phases and categories
	// Use a minimal CSV with only the columns needed
	csvContent := `req_id,category,requirement_text,status,priority,phase
REQ-CORE-001,CORE,Core feature one,COMPLETE,HIGH,1
REQ-CORE-002,CORE,Core feature two,MISSING,MEDIUM,1
REQ-INT-001,INTEGRATION,Integration feature,PARTIAL,P0,2
REQ-INT-002,INTEGRATION,Another integration feature with a very long description that should be truncated,NOT_STARTED,LOW,2
`
	if err := os.WriteFile(filepath.Join(dir, "database.csv"), []byte(csvContent), 0644); err != nil {
		t.Fatalf("failed to write database: %v", err)
	}

	oldWd, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "-vvv"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status -vvv with temp DB failed: %v", err)
	}

	out := buf.String()

	// Verify phase headers
	if !strings.Contains(out, "Phase 1") {
		t.Errorf("expected Phase 1 section, got:\n%s", out)
	}
	if !strings.Contains(out, "Phase 2") {
		t.Errorf("expected Phase 2 section, got:\n%s", out)
	}

	// Verify requirement IDs are shown
	for _, reqID := range []string{"REQ-CORE-001", "REQ-CORE-002", "REQ-INT-001", "REQ-INT-002"} {
		if !strings.Contains(out, reqID) {
			t.Errorf("expected %s in output, got:\n%s", reqID, out)
		}
	}

	// Verify priority labels appear
	if !strings.Contains(out, "HIGH") {
		t.Errorf("expected HIGH priority in output, got:\n%s", out)
	}

	// Verify overall line includes requirement count
	if !strings.Contains(out, "4 requirements") {
		t.Errorf("expected '4 requirements' in output, got:\n%s", out)
	}
}

// createStatusTestCmd creates a root command with real status command for testing
func createStatusTestCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "rtmx",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	// Create fresh status command with local flags
	var verbosity int
	var jsonOutput bool
	var failUnder float64
	var byVersion bool
	statusCmd := &cobra.Command{
		Use:   "status",
		Short: "Show RTM completion status",
		RunE: func(cmd *cobra.Command, args []string) error {
			statusVerbosity = verbosity
			statusJSON = jsonOutput
			statusFailUnder = failUnder
			statusByVersion = byVersion
			return runStatus(cmd, args)
		},
	}
	statusCmd.Flags().CountVarP(&verbosity, "verbose", "v", "increase verbosity")
	statusCmd.Flags().BoolVar(&jsonOutput, "json", false, "output as JSON")
	statusCmd.Flags().Float64Var(&failUnder, "fail-under", 0, "fail if completion below threshold")
	statusCmd.Flags().BoolVar(&byVersion, "by-version", false, "show status by version")
	root.AddCommand(statusCmd)

	return root
}

func TestStatusByVersion(t *testing.T) {
	rtmx.Req(t, "REQ-PLAN-004")

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0755); err != nil {
		t.Fatal(err)
	}
	cfgContent := "rtmx:\n  database: database.csv\n"
	_ = os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfgContent), 0644)

	// COMPLETE rows must cite a test that exists (REQ-MONO-072k).
	_ = os.WriteFile(filepath.Join(dir, "cli_test.go"), []byte("package cli\n\nfunc TestOne(t *testing.T) {}\n\nfunc TestTwo(t *testing.T) {}\n"), 0644)
	csvContent := `req_id,category,requirement_text,status,priority,phase,sprint,test_module,test_function
REQ-001,CLI,Feature one,COMPLETE,HIGH,1,v0.3.0,cli_test.go,TestOne
REQ-002,CLI,Feature two,COMPLETE,HIGH,1,v0.3.0,cli_test.go,TestTwo
REQ-003,PLAN,Feature three,MISSING,HIGH,2,v0.4.0
REQ-004,PLAN,Feature four,COMPLETE,MEDIUM,2,
`
	_ = os.WriteFile(filepath.Join(dir, "database.csv"), []byte(csvContent), 0644)

	oldWd, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "--by-version"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status --by-version failed: %v\nOutput: %s", err, buf.String())
	}

	out := buf.String()

	if !strings.Contains(out, "by Version") {
		t.Errorf("expected 'by Version' header, got:\n%s", out)
	}
	if !strings.Contains(out, "v0.3.0") {
		t.Errorf("expected v0.3.0 in output, got:\n%s", out)
	}
	if !strings.Contains(out, "v0.4.0") {
		t.Errorf("expected v0.4.0 in output, got:\n%s", out)
	}
	if !strings.Contains(out, "(none)") {
		t.Errorf("expected (none) for unversioned, got:\n%s", out)
	}
	// v0.3.0 should show 2/2 complete
	if !strings.Contains(out, "2/2") {
		t.Errorf("expected 2/2 for v0.3.0, got:\n%s", out)
	}
}

func TestBacklogDisplayAssignee(t *testing.T) {
	rtmx.Req(t, "REQ-PLAN-001")

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0755); err != nil {
		t.Fatal(err)
	}
	cfgContent := "rtmx:\n  database: database.csv\n"
	_ = os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfgContent), 0644)

	csvContent := `req_id,category,requirement_text,status,priority,phase,assignee,sprint
REQ-001,CLI,Feature one,MISSING,HIGH,1,alice,v0.4.0
REQ-002,CLI,Feature two,MISSING,MEDIUM,1,,v0.3.0
`
	_ = os.WriteFile(filepath.Join(dir, "database.csv"), []byte(csvContent), 0644)

	oldWd, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createBacklogTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"backlog"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("backlog failed: %v\nOutput: %s", err, buf.String())
	}

	out := buf.String()

	// Remaining table should show Version and Assignee columns
	if !strings.Contains(out, "Version") {
		t.Errorf("expected Version column header, got:\n%s", out)
	}
	if !strings.Contains(out, "Assignee") {
		t.Errorf("expected Assignee column header, got:\n%s", out)
	}
	if !strings.Contains(out, "alice") {
		t.Errorf("expected assignee 'alice' in output, got:\n%s", out)
	}
	if !strings.Contains(out, "v0.4.0") {
		t.Errorf("expected version 'v0.4.0' in output, got:\n%s", out)
	}
}

func TestStatusDatesDisplay(t *testing.T) {
	rtmx.Req(t, "REQ-PLAN-002")

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0755); err != nil {
		t.Fatal(err)
	}
	cfgContent := "rtmx:\n  database: database.csv\n  phases:\n    1: Foundation\n"
	_ = os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfgContent), 0644)

	csvContent := `req_id,category,requirement_text,status,priority,phase,started_date,completed_date,sprint
REQ-001,CLI,Feature one,COMPLETE,HIGH,1,2026-04-01,2026-04-15,v0.3.0
REQ-002,CLI,Feature two,MISSING,HIGH,1,2026-05-01,,
`
	_ = os.WriteFile(filepath.Join(dir, "database.csv"), []byte(csvContent), 0644)

	oldWd, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer func() { _ = os.Chdir(oldWd) }()

	rootCmd := createStatusTestCmd()
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetArgs([]string{"status", "-vvv"})

	err := rootCmd.Execute()
	if err != nil {
		t.Fatalf("status -vvv failed: %v\nOutput: %s", err, buf.String())
	}

	out := buf.String()

	// Should show date range for completed requirement
	if !strings.Contains(out, "2026-04-01..2026-04-15") {
		t.Errorf("expected date range '2026-04-01..2026-04-15' in output, got:\n%s", out)
	}
	// Should show started date for in-progress requirement
	if !strings.Contains(out, "started:2026-05-01") {
		t.Errorf("expected 'started:2026-05-01' in output, got:\n%s", out)
	}
	// Should show version
	if !strings.Contains(out, "v0.3.0") {
		t.Errorf("expected version 'v0.3.0' in output, got:\n%s", out)
	}
}

func TestStatusBarAlignment(t *testing.T) {
	rtmx.Req(t, "REQ-OUTPUT-001")

	t.Run("clamp_bar_width", func(t *testing.T) {
		if output.ClampBarWidth(200) != output.MaxBarWidth {
			t.Errorf("200 should clamp to %d, got %d", output.MaxBarWidth, output.ClampBarWidth(200))
		}
		if output.ClampBarWidth(5) != 10 {
			t.Errorf("5 should clamp to 10, got %d", output.ClampBarWidth(5))
		}
		if output.ClampBarWidth(40) != 40 {
			t.Errorf("40 should stay 40, got %d", output.ClampBarWidth(40))
		}
	})

	t.Run("percent_right_aligned", func(t *testing.T) {
		// FormatPercent should produce fixed-width output (6 chars before ANSI)
		p100 := output.FormatPercent(100.0)
		p0 := output.FormatPercent(0.0)

		// Strip ANSI codes for length comparison
		strip := func(s string) string {
			result := ""
			inEsc := false
			for _, c := range s {
				if c == '\033' {
					inEsc = true
					continue
				}
				if inEsc {
					if c == 'm' {
						inEsc = false
					}
					continue
				}
				result += string(c)
			}
			return result
		}

		if len(strip(p100)) != len(strip(p0)) {
			t.Errorf("FormatPercent should produce fixed-width: 100.0%% len=%d, 0.0%% len=%d",
				len(strip(p100)), len(strip(p0)))
		}
	})

	t.Run("wide_terminal_bars_capped", func(t *testing.T) {
		output.SetTerminalWidthOverride(300)
		defer output.SetTerminalWidthOverride(0)

		dir := t.TempDir()
		_ = os.MkdirAll(filepath.Join(dir, ".rtmx"), 0755)
		_ = os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"),
			[]byte("rtmx:\n  database: database.csv\n"), 0644)
		csvContent := `req_id,category,requirement_text,status,priority,phase
REQ-001,CLI,Feature,COMPLETE,HIGH,1
REQ-002,CLI,Feature two,MISSING,HIGH,1
`
		_ = os.WriteFile(filepath.Join(dir, "database.csv"), []byte(csvContent), 0644)

		oldWd, _ := os.Getwd()
		_ = os.Chdir(dir)
		defer func() { _ = os.Chdir(oldWd) }()

		cmd := createStatusTestCmd()
		buf := new(bytes.Buffer)
		cmd.SetOut(buf)
		cmd.SetArgs([]string{"status"})

		_ = cmd.Execute()
		out := buf.String()

		// Count the bar characters. With MaxBarWidth=60, no line should have
		// more than 60 consecutive bar chars (block elements).
		for _, line := range strings.Split(out, "\n") {
			barCount := 0
			for _, c := range line {
				if c == '\u2588' || c == '\u2591' { // filled or empty block
					barCount++
				} else {
					if barCount > output.MaxBarWidth {
						t.Errorf("bar width %d exceeds max %d in line: %s", barCount, output.MaxBarWidth, line)
					}
					barCount = 0
				}
			}
			if barCount > output.MaxBarWidth {
				t.Errorf("bar width %d exceeds max %d", barCount, output.MaxBarWidth)
			}
		}
	})
}
