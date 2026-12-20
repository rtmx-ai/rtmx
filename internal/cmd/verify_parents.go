package cmd

import (
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/output"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/spf13/cobra"
)

// appendParentUpdates adds the status changes of parent rows (validation method
// Child Requirements) that follow from the child statuses this run is about to
// write: a parent closes when every child is COMPLETE after the reference view
// and is withdrawn when one is not (REQ-MONO-072n). The changes are reported with
// the other status changes and written by the same update, so raw readers of the
// CSV agree with the status view. A parent is derived from children that were
// verified (or already COMPLETE), never from a results file on its own, so these
// entries are exempt from the results-file refusal.
func appendParentUpdates(cmd *cobra.Command, root string, db *database.Database, results []VerificationResult) []VerificationResult {
	pending := map[string]database.Status{}
	for _, r := range results {
		if r.Updated {
			pending[r.ReqID] = r.NewStatus
		}
	}
	resolver := refs.Resolver{Root: root, Fallbacks: config.ResolverFallbacks(root)}
	updates := resolver.PlanParentUpdates(db, pending)
	if len(updates) == 0 {
		return results
	}
	cmd.Printf("\n%s\n", output.Color("Derived parent status (parents follow their children):", output.Cyan))
	for _, u := range updates {
		arrow := output.Color("↑", output.Green)
		if u.NewStatus != database.StatusComplete {
			arrow = output.Color("↓", output.Yellow)
		}
		cmd.Printf("  %s %s: %s → %s (derived: %s)\n", arrow, u.ReqID, u.Previous, u.NewStatus, u.Detail)
		results = append(results, VerificationResult{
			ReqID: u.ReqID, PreviousStatus: u.Previous, NewStatus: u.NewStatus, Updated: true, Derived: true,
		})
	}
	return results
}
