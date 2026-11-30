package cmd

import (
	"fmt"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/database"
)

// syncTarget decides what sync may record for a row (REQ-MONO-072l).
//
// Closure is derived from verified evidence, not from a tracker. Sync never
// writes COMPLETE and never changes a COMPLETE row. Any other external status
// is applied as before. withheld reports that the external status differs from
// what sync recorded, so it must be kept as a claim.
func syncTarget(local, external database.Status) (target database.Status, withheld bool) {
	if local == database.StatusComplete || external == database.StatusComplete {
		return local, external != local
	}
	return external, false
}

// recordSyncClaim keeps an external status that sync withheld in the row's
// notes. It never changes the status and is idempotent.
func recordSyncClaim(req *database.Requirement, external database.Status, source string) {
	claim := fmt.Sprintf("external_claim: %s from %s", external, source)
	if strings.Contains(req.Notes, claim) {
		return
	}
	if strings.TrimSpace(req.Notes) == "" {
		req.Notes = claim
		return
	}
	req.Notes = req.Notes + "; " + claim
}
