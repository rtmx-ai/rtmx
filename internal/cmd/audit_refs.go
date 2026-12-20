package cmd

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/spf13/cobra"
)

// Exit codes for `rtmx audit refs` (stable; documented in the command help).
const (
	auditRefsExitClean   = 0
	auditRefsExitBlocked = 1
)

func init() {
	rootCmd.AddCommand(newAuditCmd())
}

func newAuditCmd() *cobra.Command {
	audit := &cobra.Command{
		Use:   "audit",
		Short: "Audit the RTM database against the codebase",
	}
	audit.AddCommand(newAuditRefsCmd())
	return audit
}

type auditRefsReport struct {
	Root     string         `json:"root"`
	Summary  refs.Summary   `json:"summary"`
	Blocking []string       `json:"blocking"`
	Findings []refs.Result  `json:"findings"`
	Fix      *auditFixState `json:"fix,omitempty"`
}

type auditFixState struct {
	Applied bool          `json:"applied"`
	Backup  string        `json:"backup,omitempty"`
	Changes []refs.Change `json:"changes"`
}

func newAuditRefsCmd() *cobra.Command {
	var (
		asJSON     bool
		fix        bool
		yes        bool
		dryRun     bool
		demoteOnly bool
		bindOnly   bool
	)
	c := &cobra.Command{
		Use:   "refs",
		Short: "Check that every test reference in the RTM resolves to a real test",
		Long: `Resolve every test_module and test_function against the project's files,
without running tests. References resolve against the project root (the directory
of the RTMX config), so the result does not depend on where you run it.

Exit codes:
  0  no COMPLETE requirement has an unresolved reference
  1  at least one COMPLETE requirement references a file or function that
     does not exist

Classes: resolved, file_missing, function_missing, planned (unresolved on a
MISSING/NOT_STARTED row: an intended future test), unknown (unsupported
language: not checked, never counted as resolved).

--fix repairs stale references without deleting rows:
  rebind    a requirement marker (rtmx.Req, @pytest.mark.req, // @req,
            // rtmx:req) names a test that exists
  relocate  the named function exists in exactly one other file
  demote    COMPLETE becomes PARTIAL when no test can be found
  leave     in-progress rows with no test are listed for a human
Every edit leaves a provenance note, the database is backed up under
<database dir>/backups/ first, and a second run changes nothing. Pass --yes to
apply without a prompt; --dry-run shows the plan only.

CI usage:
  rtmx audit refs`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if demoteOnly && bindOnly {
				return fmt.Errorf("--demote-unverified and --bind-unverified are mutually exclusive")
			}
			return runAuditRefs(cmd, asJSON, fix, yes, dryRun, fixMode(demoteOnly, bindOnly))
		},
	}
	c.Flags().BoolVar(&asJSON, "json", false, "emit machine-readable JSON")
	c.Flags().BoolVar(&fix, "fix", false, "rebind, relocate or demote stale references")
	c.Flags().BoolVar(&yes, "yes", false, "apply --fix without prompting")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "with --fix, show the plan without applying it")
	c.Flags().BoolVar(&demoteOnly, "demote-unverified", false, "with --fix, only demote COMPLETE rows that have no verifying test reference; never rebind or relocate (REQ-MONO-072m)")
	c.Flags().BoolVar(&bindOnly, "bind-unverified", false, "with --fix, only bind marker-backed tests to rows demoted by --demote-unverified; status stays PARTIAL until rtmx verify promotes it (REQ-MONO-072m)")
	return c
}

func blockingRefs(sum refs.Summary) []string {
	ids := []string{}
	for _, f := range sum.Findings {
		if f.Status == database.StatusComplete && (f.Class == refs.ClassFileMissing || f.Class == refs.ClassFunctionMissing) {
			ids = append(ids, f.ReqID)
		}
	}
	sort.Strings(ids)
	return ids
}

func runAuditRefs(cmd *cobra.Command, asJSON, fix, yes, dryRun bool, mode string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("failed to get working directory: %w", err)
	}
	cfg, err := config.LoadFromDir(cwd)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}
	root := config.ProjectRoot(cwd)
	dbPath := cfg.DatabasePath(root)
	db, err := database.Load(dbPath)
	if err != nil {
		return fmt.Errorf("failed to load database: %w", err)
	}
	resolver := refs.Resolver{Root: root, Fallbacks: config.ResolverFallbacks(root)}

	var fixState *auditFixState
	if fix {
		fixState, err = runAuditFix(cmd, resolver, db, dbPath, yes, dryRun, asJSON, mode)
		if err != nil {
			return err
		}
		if fixState.Applied {
			if db, err = database.Load(dbPath); err != nil {
				return err
			}
		}
	}

	sum := resolver.Summarize(db)
	report := auditRefsReport{Root: root, Summary: sum, Blocking: blockingRefs(sum), Findings: sum.Findings, Fix: fixState}
	if report.Findings == nil {
		report.Findings = []refs.Result{}
	}

	if asJSON {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		cmd.Println(string(data))
	} else {
		printAuditRefs(cmd, report)
	}
	if len(report.Blocking) > 0 {
		return NewExitError(auditRefsExitBlocked,
			fmt.Sprintf("%d COMPLETE requirement(s) reference tests that do not exist", len(report.Blocking)))
	}
	return nil
}

func printAuditRefs(cmd *cobra.Command, r auditRefsReport) {
	s := r.Summary
	cmd.Printf("Test references (root %s)\n", r.Root)
	cmd.Printf("  declared %d, resolved %d, planned %d, file_missing %d, function_missing %d, unknown %d\n",
		s.Declared, s.Resolved, s.Planned, s.FileMissing, s.FunctionMissing, s.Unknown)
	blocking := map[string]bool{}
	for _, id := range r.Blocking {
		blocking[id] = true
	}
	for _, class := range []refs.Class{refs.ClassFileMissing, refs.ClassFunctionMissing, refs.ClassUnknown, refs.ClassPlanned} {
		var rows []refs.Result
		for _, f := range r.Findings {
			if f.Class == class {
				rows = append(rows, f)
			}
		}
		if len(rows) == 0 {
			continue
		}
		cmd.Printf("\n%s (%d):\n", class, len(rows))
		for _, f := range rows {
			mark := " "
			if blocking[f.ReqID] {
				mark = "!"
			}
			cmd.Printf("  %s %-18s %-12s %s :: %s\n", mark, f.ReqID, f.Status, f.Module, f.Function)
		}
	}
	if len(r.Blocking) > 0 {
		cmd.Printf("\n%d COMPLETE requirement(s) reference tests that do not exist (marked !). Run: rtmx audit refs --fix\n", len(r.Blocking))
	} else {
		cmd.Println("\nNo COMPLETE requirement has an unresolved reference.")
	}
}

func runAuditFix(cmd *cobra.Command, resolver refs.Resolver, db *database.Database, dbPath string, yes, dryRun, quiet bool, mode string) (*auditFixState, error) {
	state := &auditFixState{Changes: []refs.Change{}}
	var changes []refs.Change
	var err error
	switch mode {
	case fixModeDemote:
		changes = resolver.PlanUnverifiedDemotions(db)
	case fixModeBind:
		changes, err = resolver.PlanUnverifiedBindings(db)
	default:
		changes, err = resolver.PlanFix(db)
	}
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		if !quiet {
			cmd.Println("Nothing to fix.")
		}
		return state, nil
	}
	state.Changes = changes

	actionable := 0
	if !quiet {
		printFixPlan(cmd, changes)
	}
	for _, c := range changes {
		if c.Action != refs.ActionLeave {
			actionable++
		}
	}
	if actionable == 0 || dryRun {
		return state, nil
	}

	if !yes {
		if quiet {
			return state, nil
		}
		cmd.Printf("\nApply %d change(s)? [y/N] ", actionable)
		line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			cmd.Println("\nNo changes applied. Re-run with --yes to apply without a prompt.")
			return state, nil
		}
	}

	backup, err := backupDatabase(dbPath)
	if err != nil {
		return nil, fmt.Errorf("refusing to modify the database without a backup: %w", err)
	}
	refs.ApplyChanges(db, changes, time.Now().Format("2006-01-02"))
	if err := db.Save(dbPath); err != nil {
		return nil, fmt.Errorf("failed to save database (backup at %s): %w", backup, err)
	}
	state.Applied, state.Backup = true, backup
	if !quiet {
		cmd.Printf("\nApplied %d change(s). Backup: %s\n", actionable, backup)
	}
	return state, nil
}

func printFixPlan(cmd *cobra.Command, changes []refs.Change) {
	sections := []struct {
		title   string
		actions []refs.Action
		// reason selects demotions by provenance (REQ-MONO-072m): 0 any,
		// 1 unverified COMPLETE only, 2 stale reference only.
		reason int
	}{
		{"Rebound (marker names an existing test)", []refs.Action{refs.ActionRebind}, 0},
		{"Relocated (function exists in one other file)", []refs.Action{refs.ActionRelocate}, 0},
		{"Demoted to PARTIAL (COMPLETE without a verifying test reference)", []refs.Action{refs.ActionDemote}, 1},
		{"Demoted to PARTIAL (no test found)", []refs.Action{refs.ActionDemote}, 2},
		{"Left for human action (in progress, no test found)", []refs.Action{refs.ActionLeave}, 0},
	}
	for _, s := range sections {
		var rows []refs.Change
		for _, c := range changes {
			unverified := c.Reason == "unverified_completion"
			if (s.reason == 1 && !unverified) || (s.reason == 2 && unverified) {
				continue
			}
			for _, a := range s.actions {
				if c.Action == a {
					rows = append(rows, c)
				}
			}
		}
		if len(rows) == 0 {
			continue
		}
		cmd.Printf("\n%s (%d):\n", s.title, len(rows))
		for _, c := range rows {
			switch c.Action {
			case refs.ActionRebind, refs.ActionRelocate:
				cmd.Printf("  %-18s %s::%s -> %s::%s\n", c.ReqID, c.OldModule, c.OldFunction, c.NewModule, c.NewFunction)
			default:
				cmd.Printf("  %-18s %s::%s\n", c.ReqID, c.OldModule, c.OldFunction)
			}
		}
	}
}

// backupDatabase copies the database to <dir>/backups/<name>.<UTC timestamp>.
func backupDatabase(dbPath string) (string, error) {
	raw, err := os.ReadFile(dbPath)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(filepath.Dir(dbPath), "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, filepath.Base(dbPath)+"."+time.Now().UTC().Format("20060102T150405.000000Z"))
	if err := os.WriteFile(dest, raw, 0o644); err != nil {
		return "", err
	}
	return dest, nil
}

const (
	fixModeDemote = "demote-unverified"
	fixModeBind   = "bind-unverified"
)

// fixMode picks the --fix planner; the two narrow modes are mutually exclusive
// with each other and with the full planner.
func fixMode(demoteOnly, bindOnly bool) string {
	switch {
	case demoteOnly:
		return fixModeDemote
	case bindOnly:
		return fixModeBind
	}
	return ""
}
