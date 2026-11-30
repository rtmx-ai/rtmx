package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/adapters"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-072l (status model): closure is derived from verified evidence, so
// sync never writes COMPLETE and never changes a COMPLETE row. An external
// status it withholds is kept as a claim in the row's notes.
func TestSyncTargetNeverWritesOrChangesCompletion(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072l")

	cases := []struct {
		name            string
		local, external database.Status
		target          database.Status
		withheld        bool
	}{
		{"external closed onto missing is a claim", database.StatusMissing, database.StatusComplete, database.StatusMissing, true},
		{"external closed onto partial is a claim", database.StatusPartial, database.StatusComplete, database.StatusPartial, true},
		{"external closed onto not started is a claim", database.StatusNotStarted, database.StatusComplete, database.StatusNotStarted, true},
		{"external reopen does not demote a COMPLETE row", database.StatusComplete, database.StatusMissing, database.StatusComplete, true},
		{"external partial does not demote a COMPLETE row", database.StatusComplete, database.StatusPartial, database.StatusComplete, true},
		{"agreement on COMPLETE is quiet", database.StatusComplete, database.StatusComplete, database.StatusComplete, false},
		{"agreement on missing is quiet", database.StatusMissing, database.StatusMissing, database.StatusMissing, false},
		{"planning states sync as before", database.StatusMissing, database.StatusPartial, database.StatusPartial, false},
		{"not started syncs to missing", database.StatusPartial, database.StatusMissing, database.StatusMissing, false},
	}
	for _, c := range cases {
		target, withheld := syncTarget(c.local, c.external)
		if target != c.target || withheld != c.withheld {
			t.Errorf("%s: syncTarget(%s, %s) = (%s, %v), want (%s, %v)",
				c.name, c.local, c.external, target, withheld, c.target, c.withheld)
		}
		if target == database.StatusComplete && c.local != database.StatusComplete {
			t.Errorf("%s: sync wrote COMPLETE", c.name)
		}
	}
}

func TestSyncClaimIsRecordedOnceAndNeverClosesTheRow(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072l")

	req := database.NewRequirement("REQ-CLM-001")
	req.Status = database.StatusMissing
	recordSyncClaim(req, database.StatusComplete, "github")
	recordSyncClaim(req, database.StatusComplete, "github")
	if req.Status != database.StatusMissing {
		t.Fatalf("claim changed status to %s", req.Status)
	}
	if n := strings.Count(req.Notes, "external_claim"); n != 1 {
		t.Fatalf("claim recorded %d times in notes %q", n, req.Notes)
	}
	if !strings.Contains(req.Notes, "external_claim: COMPLETE from github") {
		t.Fatalf("notes = %q", req.Notes)
	}
}

func TestImportClosedIssueDoesNotCloseRequirement(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072l")

	req := database.NewRequirement("REQ-TEST-010")
	req.Category = "TEST"
	req.RequirementText = "Linked requirement"
	req.Status = database.StatusMissing
	req.ExternalID = "EXT-10"
	dbPath := createTestDatabase(t, []*database.Requirement{req})
	cfg := createTestConfig(dbPath)
	adapter := &mockAdapter{
		name: "test-service", connected: true,
		items:         []adapters.ExternalItem{{ExternalID: "EXT-10", Title: "Linked", Status: "closed"}},
		statusMapping: map[string]database.Status{"closed": database.StatusComplete},
	}
	old := os.Stdout
	_, w, _ := os.Pipe()
	os.Stdout = w
	result := runImport(adapter, cfg, false)
	_ = w.Close()
	os.Stdout = old

	if len(result.Errors) != 0 {
		t.Fatalf("errors: %+v", result.Errors)
	}
	reloaded, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Get("REQ-TEST-010")
	if got.Status == database.StatusComplete {
		t.Fatal("an external closed issue wrote COMPLETE")
	}
	if !strings.Contains(got.Notes, "external_claim: COMPLETE from test-service") {
		t.Fatalf("claim not recorded: notes = %q", got.Notes)
	}
	if len(result.Claims) != 1 {
		t.Fatalf("claims = %v", result.Claims)
	}
}
