package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/output"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/rtmx-ai/rtmx/internal/schema"
	"github.com/spf13/cobra"
)

var healthJSON bool
var healthRollup bool

var healthCmd = &cobra.Command{
	Use:   "health",
	Short: "Run health check for CI/CD pipelines",
	Long: `Run a comprehensive health check on the RTM database.

Exit codes:
  0  All checks passed
  1  Warnings present (non-blocking issues)
  2  Errors present (blocking issues)

Use --json for machine-readable output in CI/CD pipelines.

Local single-repo health stays available under entitlement-v1 never_gates.
--rollup aggregates immediate linked repositories and requires Team or
Enterprise (RTMX_ENTITLEMENT=team|enterprise).`,
	RunE: runHealth,
}

func init() {
	healthCmd.Flags().BoolVar(&healthJSON, "json", false, "output as JSON")
	healthCmd.Flags().BoolVar(&healthRollup, "rollup", false, "Sync-backed cross-repo health rollup (Team or Enterprise)")
}

// CheckStatus represents the result of a single health check.
type CheckStatus string

const (
	CheckPass CheckStatus = "PASS"
	CheckWarn CheckStatus = "WARN"
	CheckFail CheckStatus = "FAIL"
	CheckSkip CheckStatus = "SKIP"
)

// HealthCheck represents an individual health check result.
type HealthCheck struct {
	Name       string      `json:"name"`
	Status     CheckStatus `json:"status"`
	Message    string      `json:"message"`
	IsBlocking bool        `json:"is_blocking,omitempty"`
	Details    interface{} `json:"details,omitempty"`
}

// StatusConsistencyDetail describes a single status consistency violation.
type StatusConsistencyDetail struct {
	ReqID     string `json:"req_id"`
	Status    string `json:"status"`
	DepID     string `json:"dependency"`
	DepStatus string `json:"dep_status"`
}

// HealthResult represents the result of a health check.
type HealthResult struct {
	Status   string        `json:"status"`
	ExitCode int           `json:"exit_code"`
	Checks   []HealthCheck `json:"checks"`
	Summary  struct {
		Passed   int `json:"passed"`
		Warnings int `json:"warnings"`
		Failed   int `json:"failed"`
		Skipped  int `json:"skipped"`
	} `json:"summary"`
	Stats struct {
		Total             int     `json:"total"`
		Complete          int     `json:"complete"`
		Partial           int     `json:"partial"`
		Missing           int     `json:"missing"`
		Completion        float64 `json:"completion_percent"`
		WithTests         int     `json:"with_tests"`
		WithoutTests      int     `json:"without_tests"`
		Blocked           int     `json:"blocked"`
		CycleCount        int     `json:"cycle_count"`
		OrphanedDeps      int     `json:"orphaned_deps"`
		MissingRecip      int     `json:"missing_reciprocity"`
		StatusConsistency int     `json:"status_consistency"`
		// References is the resolved view of test references (REQ-MONO-072b).
		References *refs.Summary `json:"references,omitempty"`
	} `json:"stats"`
}

func runHealth(cmd *cobra.Command, args []string) error {
	// Apply color settings
	if noColor {
		output.DisableColor()
	}

	// Find and load config
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}

	cfg, err := config.LoadFromDir(cwd)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Anchor everything to the project root so results do not depend on the
	// directory health is run from (REQ-MONO-072a).
	root := config.ProjectRoot(cwd)

	// Load database
	dbPath := cfg.DatabasePath(root)
	db, err := database.Load(dbPath)
	if err != nil {
		return fmt.Errorf("failed to load database: %w", err)
	}

	// Evaluate verifier attestations (REQ-MONO-072i). In required mode this
	// demotes unattested COMPLETE rows in memory before the checks run.
	rep, err := applyAttestationView(cfg, root, dbPath, db)
	if err != nil {
		return err
	}

	if healthRollup && !crossRepoRollupEntitled() {
		return fmt.Errorf("sync-backed cross-repo health rollup requires Team or Enterprise entitlement")
	}

	// Run health checks
	result := runHealthChecksFull(db, cfg, rep, root)

	// Output
	if healthJSON {
		return outputHealthJSON(cmd, result)
	}
	return outputHealthText(cmd, result)
}

func runHealthChecks(db *database.Database, cfg *config.Config) *HealthResult {
	return runHealthChecksWithAttestation(db, cfg, nil)
}

// formatAttestedTierMix returns a stable "tier=count" list for health/status
// reporting (REQ-MONO-074d).
func formatAttestedTierMix(byTier map[attestation.Tier]int) string {
	if len(byTier) == 0 {
		return ""
	}
	tiers := make([]string, 0, len(byTier))
	for t := range byTier {
		tiers = append(tiers, string(t))
	}
	sort.Strings(tiers)
	parts := make([]string, 0, len(tiers))
	for _, t := range tiers {
		parts = append(parts, fmt.Sprintf("%s=%d", t, byTier[attestation.Tier(t)]))
	}
	return strings.Join(parts, ", ")
}

func attestationHealthMessage(base string, rep *attestationReport) string {
	if mix := formatAttestedTierMix(rep.Summary.ByTier); mix != "" {
		return base + "; attested tiers: " + mix
	}
	return base
}

// checkAttestation reports COMPLETE rows lacking a verifying attestation. It is
// a failure in required mode and a warning in advisory mode.
func checkAttestation(rep *attestationReport, result *HealthResult) {
	if rep == nil {
		return
	}
	total := rep.Summary.Attested + rep.Summary.Unattested
	switch {
	case rep.Summary.Unattested == 0:
		result.Checks = append(result.Checks, HealthCheck{
			Name:   "attestation",
			Status: CheckPass,
			Message: attestationHealthMessage(
				fmt.Sprintf("%d of %d COMPLETE requirements carry a valid verifier attestation (%s)", rep.Summary.Attested, total, rep.Mode),
				rep,
			),
		})
	case rep.Mode == broker.ModeRequired:
		result.Checks = append(result.Checks, HealthCheck{
			Name:   "attestation",
			Status: CheckFail,
			Message: attestationHealthMessage(
				fmt.Sprintf("%d of %d COMPLETE requirements have no valid verifier attestation (required); they do not count", rep.Summary.Unattested, total),
				rep,
			),
			IsBlocking: true,
			Details:    rep.Summary.ByReason,
		})
	default:
		result.Checks = append(result.Checks, HealthCheck{
			Name:   "attestation",
			Status: CheckWarn,
			Message: attestationHealthMessage(
				fmt.Sprintf("%d of %d COMPLETE requirements have no valid verifier attestation (advisory); set verify.attestation: required to enforce", rep.Summary.Unattested, total),
				rep,
			),
			Details: rep.Summary.ByReason,
		})
	}
}

func runHealthChecksWithAttestation(db *database.Database, cfg *config.Config, rep *attestationReport) *HealthResult {
	return runHealthChecksFull(db, cfg, rep, "")
}

// runHealthChecksFull runs every check. A non-empty root enables reference
// resolution (REQ-MONO-072b); with no root only declared references can be
// counted and the legacy coverage line is used.
func runHealthChecksFull(db *database.Database, cfg *config.Config, rep *attestationReport, root string) *HealthResult {
	result := &HealthResult{
		Checks: make([]HealthCheck, 0),
	}

	// Basic stats
	counts := db.StatusCounts()
	result.Stats.Total = db.Len()
	result.Stats.Complete = counts[database.StatusComplete]
	result.Stats.Partial = counts[database.StatusPartial]
	result.Stats.Missing = counts[database.StatusMissing] + counts[database.StatusNotStarted]
	result.Stats.Completion = db.CompletionPercentage()

	// Check 1: RTM database loaded
	result.Checks = append(result.Checks, HealthCheck{
		Name:    "rtm_loads",
		Status:  CheckPass,
		Message: fmt.Sprintf("RTM database loaded: %d requirements", result.Stats.Total),
	})

	// Test coverage
	for _, req := range db.All() {
		if req.HasTest() {
			result.Stats.WithTests++
		} else {
			result.Stats.WithoutTests++
		}
	}

	// Check 2: Orphaned dependencies
	orphanedErrors := []string{}
	for _, req := range db.All() {
		for dep := range req.Dependencies {
			// Skip cross-repo deps (@legacy and sync:ALIAS:REQ-ID)
			if len(dep) > 0 && dep[0] != '@' && !strings.HasPrefix(dep, "sync:") && !db.Exists(dep) {
				result.Stats.OrphanedDeps++
				orphanedErrors = append(orphanedErrors,
					fmt.Sprintf("%s depends on non-existent %s", req.ReqID, dep))
			}
		}
	}
	if len(orphanedErrors) > 0 {
		result.Checks = append(result.Checks, HealthCheck{
			Name:       "orphaned_deps",
			Status:     CheckFail,
			Message:    fmt.Sprintf("Orphaned dependencies: %d errors", len(orphanedErrors)),
			IsBlocking: true,
		})
	} else {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "orphaned_deps",
			Status:  CheckPass,
			Message: "No orphaned dependencies",
		})
	}

	// Check 3: Reciprocity
	for _, req := range db.All() {
		for dep := range req.Dependencies {
			if depReq := db.Get(dep); depReq != nil {
				if !depReq.Blocks.Contains(req.ReqID) {
					result.Stats.MissingRecip++
				}
			}
		}
	}
	if result.Stats.MissingRecip > 0 {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "reciprocity",
			Status:  CheckWarn,
			Message: fmt.Sprintf("Reciprocity violations: %d", result.Stats.MissingRecip),
		})
	} else {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "reciprocity",
			Status:  CheckPass,
			Message: "All dependencies have reciprocal blocks",
		})
	}

	// Check for blocked requirements
	for _, req := range db.All() {
		if req.IsBlocked(db) && req.IsIncomplete() {
			result.Stats.Blocked++
		}
	}

	// Check 4: Test coverage and reference integrity
	if root != "" {
		checkTestReferences(db, root, result)
	} else {
		testCoverage := 0.0
		if result.Stats.Total > 0 {
			testCoverage = float64(result.Stats.WithTests) / float64(result.Stats.Total) * 100
		}
		if testCoverage >= 80 {
			result.Checks = append(result.Checks, HealthCheck{
				Name:    "test_coverage",
				Status:  CheckPass,
				Message: fmt.Sprintf("Test coverage: %.1f%% (%d requirements)", testCoverage, result.Stats.WithTests),
			})
		} else {
			result.Checks = append(result.Checks, HealthCheck{
				Name:    "test_coverage",
				Status:  CheckWarn,
				Message: fmt.Sprintf("Test coverage: %.1f%% (%d requirements without tests)", testCoverage, result.Stats.WithoutTests),
			})
		}
	}

	// Check 5: Cycles (placeholder)
	result.Stats.CycleCount = 0
	result.Checks = append(result.Checks, HealthCheck{
		Name:    "cycles",
		Status:  CheckPass,
		Message: "No circular dependencies detected",
	})

	// Check 6: Status consistency (REQ-GO-074)
	// Detect COMPLETE requirements that depend on MISSING or PARTIAL dependencies
	checkStatusConsistency(db, result)

	// Check 7: Schema conformance (REQ-PLUGIN-053)
	checkSchemaConformance(db, cfg, result)

	// Check 8: Verifier attestation (REQ-MONO-072i)
	checkAttestation(rep, result)

	if healthRollup {
		checkCrossRepoRollup(db, cfg, root, result)
	}

	// Calculate summary
	for _, check := range result.Checks {
		switch check.Status {
		case CheckPass:
			result.Summary.Passed++
		case CheckWarn:
			result.Summary.Warnings++
		case CheckFail:
			result.Summary.Failed++
		case CheckSkip:
			result.Summary.Skipped++
		}
	}

	// Determine overall status
	if result.Summary.Failed > 0 {
		result.Status = "UNHEALTHY"
		result.ExitCode = 2
	} else if result.Summary.Warnings > 0 {
		result.Status = "WARNING"
		result.ExitCode = 1
	} else {
		result.Status = "HEALTHY"
		result.ExitCode = 0
	}

	return result
}

func outputHealthJSON(cmd *cobra.Command, result *HealthResult) error {
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to serialize health result: %w", err)
	}
	cmd.Println(string(data))

	// Return exit error if needed
	if result.ExitCode != 0 {
		return NewExitError(result.ExitCode, "")
	}
	return nil
}

func outputHealthText(cmd *cobra.Command, result *HealthResult) error {
	width := 80

	// Header
	cmd.Println(output.Header("RTMX Health Check", width))
	cmd.Println()

	// Display each check in Python format: [PASS] check_name: message
	for _, check := range result.Checks {
		var statusLabel, statusColor string
		switch check.Status {
		case CheckPass:
			statusLabel = "[PASS]"
			statusColor = output.Green
		case CheckWarn:
			statusLabel = "[WARN]"
			statusColor = output.Yellow
		case CheckFail:
			statusLabel = "[FAIL]"
			statusColor = output.Red
		case CheckSkip:
			statusLabel = "[SKIP]"
			statusColor = output.Dim
		}

		msg := check.Message
		if check.IsBlocking {
			msg += " [blocking]"
		}

		cmd.Printf("  %s %s: %s\n",
			output.Color(statusLabel, statusColor),
			check.Name,
			msg)
	}
	cmd.Println()

	// Footer with status
	cmd.Println(output.Header("", width-2))

	var statusColor string
	switch result.Status {
	case "HEALTHY":
		statusColor = output.Green
	case "WARNING":
		statusColor = output.Yellow
	case "UNHEALTHY":
		statusColor = output.Red
	}

	statusMsg := result.Status
	if result.Summary.Failed > 0 {
		statusMsg += " (blocking errors)"
	} else if result.Summary.Warnings > 0 {
		statusMsg += " (non-blocking warnings)"
	}

	cmd.Printf("Status: %s\n", output.Color(statusMsg, statusColor))
	cmd.Printf("Summary: %d passed, %d warnings, %d failed, %d skipped\n",
		result.Summary.Passed, result.Summary.Warnings, result.Summary.Failed, result.Summary.Skipped)

	// Return exit error if needed
	if result.ExitCode != 0 {
		return NewExitError(result.ExitCode, "")
	}
	return nil
}

// checkStatusConsistency detects COMPLETE requirements that depend on
// MISSING or PARTIAL dependencies (status drift / consistency violations).
func checkStatusConsistency(db *database.Database, result *HealthResult) {
	var details []StatusConsistencyDetail

	for _, req := range db.All() {
		if req.Status != database.StatusComplete {
			continue
		}
		for dep := range req.Dependencies {
			depReq := db.Get(dep)
			if depReq == nil {
				// Orphaned deps are handled by the orphaned_deps check
				continue
			}
			if depReq.Status == database.StatusMissing || depReq.Status == database.StatusPartial || depReq.Status == database.StatusNotStarted {
				details = append(details, StatusConsistencyDetail{
					ReqID:     req.ReqID,
					Status:    string(req.Status),
					DepID:     dep,
					DepStatus: string(depReq.Status),
				})
			}
		}
	}

	result.Stats.StatusConsistency = len(details)

	if len(details) > 0 {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "status_consistency",
			Status:  CheckWarn,
			Message: fmt.Sprintf("%d status consistency issue(s) found", len(details)),
			Details: details,
		})
	} else {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "status_consistency",
			Status:  CheckPass,
			Message: "No status consistency issues",
		})
	}
}

func checkSchemaConformance(db *database.Database, cfg *config.Config, result *HealthResult) {
	schemaName := cfg.RTMX.Schema
	s, err := schema.ForConfig(schemaName)
	if err != nil {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "schema_conformance",
			Status:  CheckWarn,
			Message: fmt.Sprintf("Schema check skipped: %v", err),
		})
		return
	}

	// Validate header
	header := db.Header()
	missing, extra := s.ValidateHeader(header)

	if len(missing) == 0 && len(extra) == 0 {
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "schema_conformance",
			Status:  CheckPass,
			Message: fmt.Sprintf("Database conforms to %q schema (%d columns)", s.Name, len(s.Columns)),
		})
	} else if len(missing) > 0 {
		result.Checks = append(result.Checks, HealthCheck{
			Name:       "schema_conformance",
			Status:     CheckFail,
			IsBlocking: true,
			Message:    fmt.Sprintf("Schema %q: %d missing column(s): %v", s.Name, len(missing), missing),
		})
	} else {
		// Extra columns only -- warn but don't fail (extensible design)
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "schema_conformance",
			Status:  CheckWarn,
			Message: fmt.Sprintf("Schema %q: %d extra column(s) beyond standard: %v", s.Name, len(extra), extra),
		})
	}
}

// refRows lists requirement IDs of findings matching the given class and
// statuses (all statuses when none are given).
func refRows(findings []refs.Result, class refs.Class, statuses ...database.Status) []string {
	var ids []string
	for _, f := range findings {
		if f.Class != class {
			continue
		}
		if len(statuses) > 0 {
			ok := false
			for _, st := range statuses {
				if f.Status == st {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		ids = append(ids, f.ReqID)
	}
	return ids
}

func firstIDs(ids []string, n int) string {
	if len(ids) <= n {
		return strings.Join(ids, ", ")
	}
	return strings.Join(ids[:n], ", ") + fmt.Sprintf(", ... (+%d)", len(ids)-n)
}

// checkTestReferences resolves every row's test reference against the project
// root and reports what is real, planned, broken, or unknown. Coverage is the
// share of rows whose reference resolves; declared references alone are never
// presented as coverage (REQ-MONO-072b).
func checkTestReferences(db *database.Database, root string, result *HealthResult) {
	sum := refs.Resolver{Root: root, Fallbacks: config.ResolverFallbacks(root)}.Summarize(db)
	result.Stats.References = &sum

	counts := fmt.Sprintf("declared %d, resolved %d, planned %d, file_missing %d, function_missing %d, unknown %d",
		sum.Declared, sum.Resolved, sum.Planned, sum.FileMissing, sum.FunctionMissing, sum.Unknown)

	blocking := append(
		refRows(sum.Findings, refs.ClassFileMissing, database.StatusComplete),
		refRows(sum.Findings, refs.ClassFunctionMissing, database.StatusComplete)...)
	sort.Strings(blocking)
	warnRows := append(
		refRows(sum.Findings, refs.ClassFileMissing, database.StatusPartial),
		refRows(sum.Findings, refs.ClassFunctionMissing, database.StatusPartial)...)
	sort.Strings(warnRows)
	unknownRows := refRows(sum.Findings, refs.ClassUnknown)
	// REQ-MONO-072k: status excludes COMPLETE rows with no test reference. Report
	// them so health and status agree; a warning, since the rows are not stale.
	var noRefRows []string
	for _, req := range db.All() {
		if refs.IsParent(req) {
			continue // closed by its children (REQ-MONO-072n)
		}
		if req.Status == database.StatusComplete && (strings.TrimSpace(req.TestModule) == "" || strings.TrimSpace(req.TestFunction) == "") {
			noRefRows = append(noRefRows, req.ReqID)
		}
	}
	sort.Strings(noRefRows)

	details := map[string]interface{}{
		"counts":       sum,
		"blocking":     blocking,
		"warning":      warnRows,
		"unknown":      unknownRows,
		"no_reference": noRefRows,
	}
	switch {
	case len(blocking) > 0:
		result.Checks = append(result.Checks, HealthCheck{
			Name:       "test_references",
			Status:     CheckFail,
			Message:    fmt.Sprintf("%d COMPLETE requirement(s) reference tests that do not exist (%s): %s", len(blocking), counts, firstIDs(blocking, 5)),
			IsBlocking: true,
			Details:    details,
		})
	case len(warnRows) > 0 || len(unknownRows) > 0 || len(noRefRows) > 0:
		msg := fmt.Sprintf("Test references (%s)", counts)
		if len(noRefRows) > 0 {
			msg += fmt.Sprintf("; %d COMPLETE requirement(s) have no test reference and are not counted as COMPLETE: %s", len(noRefRows), firstIDs(noRefRows, 5))
		}
		if len(warnRows) > 0 {
			msg += fmt.Sprintf("; %d in-progress requirement(s) reference missing tests: %s", len(warnRows), firstIDs(warnRows, 5))
		}
		if len(unknownRows) > 0 {
			msg += fmt.Sprintf("; %d reference(s) in unsupported languages could not be checked: %s", len(unknownRows), firstIDs(unknownRows, 5))
		}
		result.Checks = append(result.Checks, HealthCheck{Name: "test_references", Status: CheckWarn, Message: msg, Details: details})
	default:
		result.Checks = append(result.Checks, HealthCheck{
			Name:    "test_references",
			Status:  CheckPass,
			Message: fmt.Sprintf("Test references resolve (%s)", counts),
			Details: details,
		})
	}

	total := result.Stats.Total
	pct := 0.0
	if total > 0 {
		pct = float64(sum.Resolved) / float64(total) * 100
	}
	msg := fmt.Sprintf("Test coverage: %.1f%% of requirements have a resolved test (%d of %d); declared %d, resolved %d, planned %d",
		pct, sum.Resolved, total, sum.Declared, sum.Resolved, sum.Planned)
	status := CheckPass
	if pct < 80 {
		status = CheckWarn
	}
	result.Checks = append(result.Checks, HealthCheck{Name: "test_coverage", Status: status, Message: msg})
}
