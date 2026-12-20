package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/rtmx-ai/rtmx/internal/adapters"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/output"
)

var (
	syncService      string
	syncImport       bool
	syncExport       bool
	syncBidirect     bool
	syncDryRun       bool
	syncPreferLocal  bool
	syncPreferRemote bool

	syncURL     string
	syncToken   string
	syncOrg     string
	syncRoom    string
	syncSet     []string
	syncPull    bool
	syncPush    bool
	syncTimeout int

	// saveDatabase persists the RTM CSV. Tests override this to force save failures
	// without relying on OS-specific permission bits (chmod is not enforced on NTFS).
	saveDatabase = func(db *database.Database, path string) error {
		return db.Save(path)
	}
)

// SyncResult holds the results of a sync operation
type SyncResult struct {
	Created   []string
	Updated   []string
	Skipped   []string
	Conflicts []SyncConflict
	Errors    []SyncError
	// Claims lists rows whose external status sync withheld (REQ-MONO-072l).
	Claims []string
}

// SyncConflict represents a conflict during sync
type SyncConflict struct {
	ID     string
	Reason string
}

// SyncError represents an error during sync
type SyncError struct {
	ID    string
	Error string
}

// Summary returns a summary string of the sync result
func (r *SyncResult) Summary() string {
	parts := []string{}
	if len(r.Created) > 0 {
		parts = append(parts, fmt.Sprintf("%d created", len(r.Created)))
	}
	if len(r.Updated) > 0 {
		parts = append(parts, fmt.Sprintf("%d updated", len(r.Updated)))
	}
	if len(r.Skipped) > 0 {
		parts = append(parts, fmt.Sprintf("%d skipped", len(r.Skipped)))
	}
	if len(r.Conflicts) > 0 {
		parts = append(parts, fmt.Sprintf("%d conflicts", len(r.Conflicts)))
	}
	if len(r.Errors) > 0 {
		parts = append(parts, fmt.Sprintf("%d errors", len(r.Errors)))
	}
	if len(parts) == 0 {
		return "No changes"
	}
	return strings.Join(parts, ", ")
}

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Ongoing collaboration with Sync rooms or external trackers",
	Long: `Ongoing collaboration: join a managed Sync room, or keep tracker adapters
in sync with GitHub Issues / Jira.

sync is not a one-shot import. Use rtmx bootstrap --from-* to generate or
import an RTM. rtmx migrate stays the Python-to-Go compatibility check.

Hosted Sync (default after rtmx login):
  rtmx sync

Self-hosted: pass your host — the client adds wss://:
  rtmx sync --sync-url sync.example.com/sync/acme/main

Tracker adapters still use --service with --import / --export / --bidirectional.

Examples:
  # Managed Sync after login (defaults to --pull)
  rtmx sync

  # Self-hosted room (no wss:// prefix)
  rtmx sync --sync-url sync.example.com/sync/acme/mvp --pull

  # Publish one status change to the room
  rtmx sync --set REQ-DEMO-001=COMPLETE

  # Import issues from GitHub
  rtmx sync --service github --import

  # Export requirements to Jira
  rtmx sync --service jira --export

  # Bidirectional sync with local preference
  rtmx sync --service github --bidirectional --prefer-local

  # Preview changes without writing
  rtmx sync --service github --import --dry-run`,
	RunE: runSync,
}

func init() {
	syncCmd.Flags().StringVarP(&syncService, "service", "s", "github", "service to sync with (github, jira)")
	syncCmd.Flags().BoolVarP(&syncImport, "import", "i", false, "pull from service into RTM")
	syncCmd.Flags().BoolVarP(&syncExport, "export", "e", false, "push RTM to service")
	syncCmd.Flags().BoolVarP(&syncBidirect, "bidirectional", "b", false, "two-way sync")
	syncCmd.Flags().BoolVar(&syncDryRun, "dry-run", false, "preview changes without writing")
	syncCmd.Flags().BoolVar(&syncPreferLocal, "prefer-local", false, "RTM wins on conflicts")
	syncCmd.Flags().BoolVar(&syncPreferRemote, "prefer-remote", false, "service wins on conflicts")

	syncCmd.Flags().StringVar(&syncURL, "sync-url", os.Getenv("RTMX_SYNC_URL"),
		"rtmx-sync room URL (scheme optional; managed Sync omits this)")
	syncCmd.Flags().StringVar(&syncOrg, "org", os.Getenv("RTMX_SYNC_ORG"),
		"organization slug for managed Sync when multiple orgs exist")
	syncCmd.Flags().StringVar(&syncRoom, "room", envOr("RTMX_SYNC_ROOM", "main"),
		"room name for managed Sync (default main)")
	syncCmd.Flags().StringVar(&syncToken, "token", "",
		"API key or session token for the room (or set RTMX_SYNC_TOKEN)")
	syncCmd.Flags().StringArrayVar(&syncSet, "set", nil,
		"set a requirement status in the room, e.g. --set REQ-DEMO-001=COMPLETE")
	syncCmd.Flags().BoolVar(&syncPull, "pull", false, "pull room state into the local database")
	syncCmd.Flags().BoolVar(&syncPush, "push", false, "push the local database into the room")
	syncCmd.Flags().IntVar(&syncTimeout, "timeout", 30, "seconds to wait for the room")

	rootCmd.AddCommand(syncCmd)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func runSync(cmd *cobra.Command, args []string) error {
	wantRoom := syncURL != "" || len(syncSet) > 0 || syncPull || syncPush ||
		(!syncImport && !syncExport && !syncBidirect)
	if wantRoom && syncURL == "" && !syncImport && !syncExport && !syncBidirect {
		resolved, err := resolveManagedRoomURL()
		if err != nil {
			return err
		}
		syncURL = resolved
	}
	if syncURL != "" {
		if !syncPull && !syncPush && len(syncSet) == 0 {
			syncPull = true // seamless managed default
		}
		cfg, err := config.LoadFromDir(".")
		if err != nil {
			cfg = config.DefaultConfig()
		}
		return runRoomSync(cfg)
	}

	// Validate flags
	if !syncImport && !syncExport && !syncBidirect {
		fmt.Printf("%sNo sync direction specified. Use --import, --export, or --bidirectional%s\n",
			output.Yellow, output.Reset)
		return NewExitError(1, "no sync direction specified")
	}

	if syncPreferLocal && syncPreferRemote {
		fmt.Printf("%sCannot use both --prefer-local and --prefer-remote%s\n",
			output.Red, output.Reset)
		return NewExitError(1, "conflicting preferences")
	}

	// Header
	fmt.Printf("=== RTMX Sync: %s ===\n\n", strings.ToUpper(syncService))

	if syncDryRun {
		fmt.Printf("%sDRY RUN - no changes will be made%s\n\n", output.Yellow, output.Reset)
	}

	// Determine mode
	mode := "import"
	if syncBidirect || (syncImport && syncExport) {
		mode = "bidirectional"
	} else if syncExport {
		mode = "export"
	}

	// Determine conflict resolution
	conflictRes := "ask"
	if syncPreferLocal {
		conflictRes = "prefer-local"
	} else if syncPreferRemote {
		conflictRes = "prefer-remote"
	}

	fmt.Printf("Mode: %s\n", mode)
	fmt.Printf("Conflict resolution: %s\n\n", conflictRes)

	// Load config
	cfg, err := config.LoadFromDir(".")
	if err != nil {
		fmt.Printf("%sWarning: Could not load config, using defaults%s\n", output.Yellow, output.Reset)
		cfg = config.DefaultConfig()
	}

	// Get adapter
	adapter, err := getAdapter(syncService, cfg)
	if err != nil {
		fmt.Printf("%s✗%s %v\n", output.Red, output.Reset, err)
		return NewExitError(1, err.Error())
	}

	// Test connection
	fmt.Printf("%sTesting connection...%s\n", output.Bold, output.Reset)
	success, message := adapter.TestConnection()
	if !success {
		fmt.Printf("  %s✗%s %s\n", output.Red, output.Reset, message)
		return NewExitError(1, "connection failed")
	}
	fmt.Printf("  %s✓%s %s\n\n", output.Green, output.Reset, message)

	// Run sync
	var result *SyncResult
	switch mode {
	case "import":
		result = runImport(adapter, cfg, syncDryRun)
	case "export":
		result = runExport(adapter, cfg, syncDryRun)
	default:
		result = runBidirectional(adapter, cfg, conflictRes, syncDryRun)
	}

	// Print summary
	printSyncSummary(result)

	if len(result.Errors) > 0 {
		return NewExitError(1, "sync completed with errors")
	}

	return nil
}

func getAdapter(service string, cfg *config.Config) (adapters.ServiceAdapter, error) {
	switch service {
	case "github":
		if !cfg.RTMX.Adapters.GitHub.Enabled {
			return nil, fmt.Errorf("github adapter not enabled in rtmx.yaml")
		}
		// REQ-MONO-046c: vault credential when GITHUB_TOKEN unset.
		return adapters.NewGitHubAdapter(
			&cfg.RTMX.Adapters.GitHub,
			adapters.WithEnvGetter(githubEnvWithVault(os.Getenv)),
		)

	case "jira":
		if !cfg.RTMX.Adapters.Jira.Enabled {
			return nil, fmt.Errorf("jira adapter not enabled in rtmx.yaml")
		}
		return adapters.NewJiraAdapter(&cfg.RTMX.Adapters.Jira)

	case "asana":
		if !cfg.RTMX.Adapters.Asana.Enabled {
			return nil, fmt.Errorf("asana adapter not enabled in rtmx.yaml")
		}
		return adapters.NewAsanaAdapter(&cfg.RTMX.Adapters.Asana)

	case "monday":
		if !cfg.RTMX.Adapters.Monday.Enabled {
			return nil, fmt.Errorf("monday adapter not enabled in rtmx.yaml")
		}
		return adapters.NewMondayAdapter(&cfg.RTMX.Adapters.Monday)

	case "gitlab":
		if !cfg.RTMX.Adapters.GitLab.Enabled {
			return nil, fmt.Errorf("gitlab adapter not enabled in rtmx.yaml")
		}
		return adapters.NewGitLabAdapter(&cfg.RTMX.Adapters.GitLab)

	default:
		return nil, fmt.Errorf("unknown service: %s (supported: github, jira, asana, monday, gitlab)", service)
	}
}

func runImport(adapter adapters.ServiceAdapter, cfg *config.Config, dryRun bool) *SyncResult {
	result := &SyncResult{}

	fmt.Printf("%sFetching items from %s...%s\n", output.Bold, adapter.Name(), output.Reset)

	dbPath := cfg.RTMX.Database
	if dbPath == "" {
		dbPath = ".rtmx/database.csv"
	}

	var db *database.Database
	requirements := make(map[string]*database.Requirement)
	externalIDMap := make(map[string]string) // external_id -> req_id

	if _, err := os.Stat(dbPath); err == nil {
		loaded, err := database.Load(dbPath)
		if err != nil {
			result.Errors = append(result.Errors, SyncError{ID: "", Error: fmt.Sprintf("failed to load database: %v", err)})
			return result
		}
		db = loaded
		for _, req := range db.All() {
			requirements[req.ReqID] = req
			if req.ExternalID != "" {
				externalIDMap[req.ExternalID] = req.ReqID
			}
		}
	} else if err != nil && !os.IsNotExist(err) {
		result.Errors = append(result.Errors, SyncError{ID: "", Error: fmt.Sprintf("failed to stat database: %v", err)})
		return result
	} else {
		db = database.NewDatabase()
	}

	items, err := adapter.FetchItems(nil)
	if err != nil {
		result.Errors = append(result.Errors, SyncError{ID: "", Error: err.Error()})
		return result
	}

	dirty := false
	for _, item := range items {
		if reqID, ok := externalIDMap[item.ExternalID]; ok {
			req := requirements[reqID]
			newStatus := adapter.MapStatusToRTMX(item.Status)
			target, withheld := syncTarget(req.Status, newStatus)
			if withheld {
				// REQ-MONO-072l: an external status sync will not write is a claim.
				result.Claims = append(result.Claims, reqID)
				fmt.Printf("  %s~%s %s: external %s recorded as a claim; status stays %s\n",
					output.Yellow, output.Reset, reqID, newStatus, req.Status)
				if !dryRun {
					recordSyncClaim(req, newStatus, adapter.Name())
					dirty = true
				}
			}
			if target != req.Status {
				oldStatus := req.Status
				if dryRun {
					fmt.Printf("  Would update %s status: %s → %s\n", reqID, oldStatus, target)
				} else {
					req.Status = target
					dirty = true
					fmt.Printf("  %s↻%s %s: %s → %s\n", output.Blue, output.Reset, reqID, oldStatus, target)
				}
				result.Updated = append(result.Updated, reqID)
			} else if !withheld {
				result.Skipped = append(result.Skipped, item.ExternalID)
			}
			continue
		}

		if item.RequirementID != "" {
			if req, ok := requirements[item.RequirementID]; ok {
				if dryRun {
					fmt.Printf("  Would link %s to %s\n", item.RequirementID, item.ExternalID)
				} else {
					if req.ExternalID != item.ExternalID {
						req.ExternalID = item.ExternalID
						externalIDMap[item.ExternalID] = req.ReqID
						dirty = true
					}
					fmt.Printf("  %s⇄%s Linked %s ↔ %s\n", output.Green, output.Reset, item.RequirementID, item.ExternalID)
				}
				result.Updated = append(result.Updated, item.RequirementID)
			}
			continue
		}

		title := item.Title
		if len(title) > 50 {
			title = title[:50] + "..."
		}
		if dryRun {
			fmt.Printf("  Would import: [%s] %s\n", item.ExternalID, title)
		} else {
			fmt.Printf("  %s+%s [%s] %s\n", output.Green, output.Reset, item.ExternalID, title)
		}
		result.Created = append(result.Created, item.ExternalID)
	}

	if dirty && !dryRun {
		if err := saveDatabase(db, dbPath); err != nil {
			syncErr := fmt.Sprintf("failed to persist imported changes: %v", err)
			fmt.Printf("  %s✗%s %s\n", output.Red, output.Reset, syncErr)
			result.Errors = append(result.Errors, SyncError{ID: "", Error: syncErr})
			// Do not report mutations as successful updates when persistence failed.
			result.Updated = nil
			result.Created = nil
			return result
		}
	}

	fmt.Printf("\nFound %d items in %s\n", len(items), adapter.Name())
	return result
}

func runExport(adapter adapters.ServiceAdapter, cfg *config.Config, dryRun bool) *SyncResult {
	result := &SyncResult{}

	fmt.Printf("%sExporting requirements to %s...%s\n", output.Bold, adapter.Name(), output.Reset)

	// Load RTM
	dbPath := cfg.RTMX.Database
	if dbPath == "" {
		dbPath = ".rtmx/database.csv"
	}

	if _, err := os.Stat(dbPath); os.IsNotExist(err) {
		fmt.Printf("%sRTM database not found: %s%s\n", output.Red, dbPath, output.Reset)
		result.Errors = append(result.Errors, SyncError{ID: "", Error: "database not found"})
		return result
	}

	db, err := database.Load(dbPath)
	if err != nil {
		result.Errors = append(result.Errors, SyncError{ID: "", Error: err.Error()})
		return result
	}

	for _, req := range db.All() {
		if req.ExternalID != "" {
			// Already exported - update
			if dryRun {
				fmt.Printf("  Would update: %s → %s\n", req.ReqID, req.ExternalID)
			} else {
				success := adapter.UpdateItem(req.ExternalID, req)
				if success {
					fmt.Printf("  %s↻%s Updated %s → %s\n", output.Blue, output.Reset, req.ReqID, req.ExternalID)
					result.Updated = append(result.Updated, req.ReqID)
				} else {
					fmt.Printf("  %s✗%s Failed to update %s\n", output.Red, output.Reset, req.ReqID)
					result.Errors = append(result.Errors, SyncError{ID: req.ReqID, Error: "update failed"})
				}
			}
		} else {
			// New export
			if dryRun {
				fmt.Printf("  Would export: %s\n", req.ReqID)
			} else {
				externalID, err := adapter.CreateItem(req)
				if err != nil {
					fmt.Printf("  %s✗%s Failed to export %s: %v\n", output.Red, output.Reset, req.ReqID, err)
					result.Errors = append(result.Errors, SyncError{ID: req.ReqID, Error: err.Error()})
					continue
				}
				if strings.TrimSpace(externalID) == "" {
					err := fmt.Errorf("adapter returned empty external ID")
					fmt.Printf("  %s✗%s Failed to export %s: %v\n", output.Red, output.Reset, req.ReqID, err)
					result.Errors = append(result.Errors, SyncError{ID: req.ReqID, Error: err.Error()})
					return result
				}

				req.ExternalID = externalID
				if err := saveDatabase(db, dbPath); err != nil {
					syncErr := fmt.Sprintf(
						"remote item %s created for %s but failed to persist external_id: %v",
						externalID, req.ReqID, err,
					)
					fmt.Printf("  %s✗%s %s\n", output.Red, output.Reset, syncErr)
					result.Errors = append(result.Errors, SyncError{ID: req.ReqID, Error: syncErr})
					return result
				}

				fmt.Printf("  %s+%s Exported %s → %s\n", output.Green, output.Reset, req.ReqID, externalID)
				result.Created = append(result.Created, req.ReqID)
			}
		}
	}

	return result
}

func runBidirectional(adapter adapters.ServiceAdapter, cfg *config.Config, conflictRes string, dryRun bool) *SyncResult {
	result := &SyncResult{}

	fmt.Printf("%sRunning bidirectional sync with %s...%s\n", output.Bold, adapter.Name(), output.Reset)

	dbPath := cfg.RTMX.Database
	if dbPath == "" {
		dbPath = ".rtmx/database.csv"
	}

	var db *database.Database
	requirements := make(map[string]*database.Requirement)
	externalIDMap := make(map[string]string)

	if _, err := os.Stat(dbPath); err == nil {
		loaded, err := database.Load(dbPath)
		if err != nil {
			result.Errors = append(result.Errors, SyncError{ID: "", Error: fmt.Sprintf("failed to load database: %v", err)})
			return result
		}
		db = loaded
		for _, req := range db.All() {
			requirements[req.ReqID] = req
			if req.ExternalID != "" {
				externalIDMap[req.ExternalID] = req.ReqID
			}
		}
	} else if err != nil && !os.IsNotExist(err) {
		result.Errors = append(result.Errors, SyncError{ID: "", Error: fmt.Sprintf("failed to stat database: %v", err)})
		return result
	} else {
		db = database.NewDatabase()
	}

	fmt.Printf("\n%sFetching external items...%s\n", output.Dim, output.Reset)
	items, err := adapter.FetchItems(nil)
	if err != nil {
		result.Errors = append(result.Errors, SyncError{ID: "", Error: err.Error()})
		return result
	}

	externalItems := make(map[string]adapters.ExternalItem)
	for _, item := range items {
		externalItems[item.ExternalID] = item
	}

	fmt.Printf("Found %d external items\n", len(externalItems))
	fmt.Printf("Have %d local requirements\n\n", len(requirements))

	dirty := false
	checkpoint := func() bool {
		if dryRun || !dirty {
			return true
		}
		if err := saveDatabase(db, dbPath); err != nil {
			syncErr := fmt.Sprintf("failed to persist sync changes: %v", err)
			fmt.Printf("  %s✗%s %s\n", output.Red, output.Reset, syncErr)
			result.Errors = append(result.Errors, SyncError{ID: "", Error: syncErr})
			result.Updated = nil
			result.Created = nil
			dirty = false
			return false
		}
		dirty = false
		return true
	}

	// Process already-linked items.
	for externalID, reqID := range externalIDMap {
		item, ok := externalItems[externalID]
		if !ok {
			continue
		}
		req := requirements[reqID]
		externalStatus := adapter.MapStatusToRTMX(item.Status)
		// REQ-MONO-072l: sync applies only the target status; a withheld external
		// status is a claim, not a change.
		target, withheld := syncTarget(req.Status, externalStatus)
		if withheld {
			result.Claims = append(result.Claims, reqID)
			fmt.Printf("  %s~%s %s: external %s recorded as a claim; status stays %s\n",
				output.Yellow, output.Reset, reqID, externalStatus, req.Status)
			if !dryRun {
				recordSyncClaim(req, externalStatus, adapter.Name())
				dirty = true
			}
		}
		if externalStatus != req.Status && (conflictRes == "prefer-local" || target != req.Status) {
			switch conflictRes {
			case "prefer-local":
				if dryRun {
					fmt.Printf("  Would update %s: %s → %s\n", externalID, item.Status, req.Status)
					result.Updated = append(result.Updated, reqID)
				} else if adapter.UpdateItem(externalID, req) {
					fmt.Printf("  %s↻%s %s: Local wins (%s)\n", output.Blue, output.Reset, reqID, req.Status)
					result.Updated = append(result.Updated, reqID)
				} else {
					fmt.Printf("  %s✗%s Failed to push local status for %s\n", output.Red, output.Reset, reqID)
					result.Errors = append(result.Errors, SyncError{ID: reqID, Error: "remote update failed"})
				}

			case "prefer-remote":
				old := req.Status
				if dryRun {
					fmt.Printf("  Would update %s: %s → %s\n", reqID, old, externalStatus)
				} else {
					req.Status = target
					dirty = true
					fmt.Printf("  %s↻%s %s: Remote wins (%s)\n", output.Blue, output.Reset, reqID, target)
					if !checkpoint() {
						return result
					}
				}
				result.Updated = append(result.Updated, reqID)

			default:
				fmt.Printf("  %s?%s Conflict: %s (local=%s, remote=%s)\n",
					output.Yellow, output.Reset, reqID, req.Status, target)
				result.Conflicts = append(result.Conflicts, SyncConflict{
					ID:     reqID,
					Reason: fmt.Sprintf("Status conflict: %s vs %s", req.Status, target),
				})
			}
		} else {
			result.Skipped = append(result.Skipped, reqID)
		}
		delete(externalItems, externalID)
	}

	// Remaining external items: link by embedded requirement ID, else import candidate.
	for externalID, item := range externalItems {
		if item.RequirementID != "" {
			if req, ok := requirements[item.RequirementID]; ok {
				if dryRun {
					fmt.Printf("  Would link %s to %s\n", item.RequirementID, externalID)
				} else if req.ExternalID != externalID {
					req.ExternalID = externalID
					externalIDMap[externalID] = req.ReqID
					dirty = true
					fmt.Printf("  %s⇄%s Linked %s ↔ %s\n", output.Green, output.Reset, item.RequirementID, externalID)
					if !checkpoint() {
						return result
					}
				} else {
					fmt.Printf("  %s⇄%s Linked %s ↔ %s\n", output.Green, output.Reset, item.RequirementID, externalID)
				}
				result.Updated = append(result.Updated, item.RequirementID)
				continue
			}
		}
		title := item.Title
		if len(title) > 50 {
			title = title[:50] + "..."
		}
		if dryRun {
			fmt.Printf("  Would import: [%s] %s\n", externalID, title)
		} else {
			fmt.Printf("  %s←%s Import candidate: [%s] %s\n", output.Green, output.Reset, externalID, title)
		}
		result.Created = append(result.Created, externalID)
	}

	// Unlinked local requirements: export and persist external_id.
	linked := make(map[string]bool)
	for _, reqID := range externalIDMap {
		linked[reqID] = true
	}
	for reqID, req := range requirements {
		if linked[reqID] {
			continue
		}
		if dryRun {
			fmt.Printf("  Would export: %s\n", reqID)
			continue
		}
		externalID, err := adapter.CreateItem(req)
		if err != nil {
			fmt.Printf("  %s✗%s Failed to export %s: %v\n", output.Red, output.Reset, reqID, err)
			result.Errors = append(result.Errors, SyncError{ID: reqID, Error: err.Error()})
			continue
		}
		if strings.TrimSpace(externalID) == "" {
			result.Errors = append(result.Errors, SyncError{ID: reqID, Error: "adapter returned empty external ID"})
			continue
		}
		req.ExternalID = externalID
		externalIDMap[externalID] = reqID
		dirty = true
		fmt.Printf("  %s→%s Exported %s → %s\n", output.Green, output.Reset, reqID, externalID)
		result.Created = append(result.Created, reqID)
		if !checkpoint() {
			return result
		}
	}

	if !checkpoint() {
		return result
	}
	return result
}

func printSyncSummary(result *SyncResult) {
	fmt.Printf("\n%sSync Summary:%s\n", output.Bold, output.Reset)
	fmt.Printf("  %s\n", result.Summary())

	if len(result.Conflicts) > 0 {
		fmt.Printf("\n%sConflicts requiring attention:%s\n", output.Yellow, output.Reset)
		for _, c := range result.Conflicts {
			fmt.Printf("  • %s: %s\n", c.ID, c.Reason)
		}
	}

	if len(result.Errors) > 0 {
		fmt.Printf("\n%sErrors:%s\n", output.Red, output.Reset)
		for _, e := range result.Errors {
			fmt.Printf("  • %s: %s\n", e.ID, e.Error)
		}
	}
}
