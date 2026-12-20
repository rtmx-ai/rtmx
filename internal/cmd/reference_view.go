package cmd

import (
	"strings"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/output"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/spf13/cobra"
)

// maxExcludedListed bounds the human-readable list; --json carries every row.
const maxExcludedListed = 10

// referenceReport is the outcome of the reference view over a database.
type referenceReport struct {
	// Complete is the number of COMPLETE rows before the view was applied.
	Complete int
	Excluded []refs.Excluded
	// Derived lists parent rows shown COMPLETE because every child is
	// (REQ-MONO-072n).
	Derived []string
}

// applyReferenceView rewrites, in memory, COMPLETE rows whose test reference
// does not resolve to PARTIAL (REQ-MONO-072c). Like the attestation view it is
// only for read-only paths; never call it before db.Save, and not before
// checks that report the unresolved rows themselves (health).
func applyReferenceView(root string, db *database.Database) *referenceReport {
	rep := &referenceReport{Complete: db.StatusCounts()[database.StatusComplete]}
	res := refs.Resolver{Root: root, Fallbacks: config.ResolverFallbacks(root)}.ApplyViewDetailed(db)
	rep.Excluded, rep.Derived = res.Excluded, res.Derived
	return rep
}

// printReferenceSummary prints nothing when every COMPLETE reference resolves.
func printReferenceSummary(cmd *cobra.Command, rep *referenceReport) {
	if rep == nil {
		return
	}
	if len(rep.Derived) > 0 {
		cmd.Printf("\n%s %d parent requirement(s) derived COMPLETE (every child is COMPLETE): %s\n",
			output.Color("Derived:", output.Cyan), len(rep.Derived), strings.Join(rep.Derived, ", "))
	}
	if len(rep.Excluded) == 0 {
		return
	}
	cmd.Printf("\n%s %d of %d COMPLETE requirements are excluded: unresolved test reference.\n",
		output.Color("References:", output.Yellow), len(rep.Excluded), rep.Complete)
	for i, e := range rep.Excluded {
		if i == maxExcludedListed {
			cmd.Printf("  ... and %d more (see --json)\n", len(rep.Excluded)-maxExcludedListed)
			break
		}
		cmd.Printf("  %-18s %s\n", e.ReqID, e.Detail)
	}
	cmd.Println("  Run `rtmx audit refs --fix` to rebind or demote them.")
}
