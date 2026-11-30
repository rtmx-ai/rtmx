package cmd

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

type countingBroker struct{ calls int }

func (b *countingBroker) SubmitBatch([]string, string) ([]*attestation.Record, error) {
	b.calls++
	return nil, errors.New("broker unreachable (test)")
}

func withBroker(t *testing.T) *countingBroker {
	t.Helper()
	b := &countingBroker{}
	old := newBrokerSubmitter
	newBrokerSubmitter = func(string, bool) brokerSubmitter { return b }
	t.Cleanup(func() { newBrokerSubmitter = old })
	return b
}

func withVerifyFlags(t *testing.T, update, attest, allowUnknown bool) {
	t.Helper()
	ou, oa, ok, od := verifyUpdate, verifyAttest, verifyAllowUnknownRef, verifyDryRun
	verifyUpdate, verifyAttest, verifyAllowUnknownRef, verifyDryRun = update, attest, allowUnknown, false
	t.Cleanup(func() { verifyUpdate, verifyAttest, verifyAllowUnknownRef, verifyDryRun = ou, oa, ok, od })
}

func refuseDB(t *testing.T, f *attestFixture, rows ...[3]string) *database.Database {
	t.Helper()
	db := database.NewDatabase()
	for _, r := range rows {
		must(t, db.Add(&database.Requirement{ReqID: r[0], Category: "C", RequirementText: r[0], Status: database.StatusMissing,
			Priority: database.PriorityHigh, Phase: 1, TestModule: r[1], TestFunction: r[2]}))
	}
	must(t, db.Save(f.dbPath))
	return db
}

func runPhase(t *testing.T, f *attestFixture, db *database.Database, results []VerificationResult) (*attestPhase, string) {
	t.Helper()
	cmd := newTestRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	phase, err := runAttestPhase(cmd, f.cfg(t), f.dir, f.dbPath, db, results, false)
	must(t, err)
	return phase, buf.String()
}

func newlyComplete(id string) VerificationResult {
	return VerificationResult{ReqID: id, PreviousStatus: database.StatusMissing, NewStatus: database.StatusComplete, Updated: true, TestsPassed: 1}
}

// REQ-MONO-072d: a requirement whose test reference does not resolve is never
// recorded COMPLETE and never reaches the broker, in any attestation mode.
func TestVerifyRefusesCompleteForUnresolvedReferenceBeforeBroker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	for _, mode := range []string{"", "required"} {
		f := newAttestFixture(t, mode)
		must(t, os.WriteFile(filepath.Join(f.dir, "ok_test.go"), []byte("package a\nfunc TestOK(t *testing.T) {}\n"), 0o644))
		b := withBroker(t)
		withVerifyFlags(t, true, false, false)
		db := refuseDB(t, f, [3]string{"REQ-GONE", "gone_test.go", "TestGone"}, [3]string{"REQ-NOFN", "ok_test.go", "TestNope"})
		results := []VerificationResult{newlyComplete("REQ-GONE"), newlyComplete("REQ-NOFN")}

		phase, out := runPhase(t, f, db, results)

		if b.calls != 0 {
			t.Errorf("mode %q: broker contacted %d time(s) for refused requirements", mode, b.calls)
		}
		for i, id := range []string{"REQ-GONE", "REQ-NOFN"} {
			if results[i].NewStatus == database.StatusComplete {
				t.Errorf("mode %q: %s still headed for COMPLETE", mode, id)
			}
			if phase.attested[id] {
				t.Errorf("mode %q: %s attested", mode, id)
			}
			if phase.failed[id] == nil {
				t.Errorf("mode %q: %s not recorded as refused", mode, id)
			}
		}
		for _, want := range []string{"gone_test.go", "TestNope", "rtmx audit refs --fix"} {
			if !strings.Contains(out, want) {
				t.Errorf("mode %q: output missing %q:\n%s", mode, want, out)
			}
		}
		if entries, _ := os.ReadDir(attestationDir(f.dbPath)); len(entries) != 0 {
			t.Errorf("mode %q: attestation produced for a refused requirement", mode)
		}
	}
}

func TestVerifyAttestBackfillSkipsStaleCompleteRowsAndFails(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	f := newAttestFixture(t, "")
	b := withBroker(t)
	withVerifyFlags(t, false, true, false)
	db := refuseDB(t, f, [3]string{"REQ-OLD", "gone_test.go", "TestGone"})
	db.Get("REQ-OLD").Status = database.StatusComplete
	must(t, db.Save(f.dbPath))

	phase, out := runPhase(t, f, db, nil)
	if b.calls != 0 {
		t.Errorf("broker contacted for a stale COMPLETE row")
	}
	if !phase.backfillFailed || phase.failed["REQ-OLD"] == nil {
		t.Errorf("stale COMPLETE row must fail --attest: %+v\n%s", phase, out)
	}
}

func TestVerifyUnknownLanguageNeedsExplicitOverrideRecordedInProvenance(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	f := newAttestFixture(t, "")
	must(t, os.WriteFile(filepath.Join(f.dir, "thing.cobol"), []byte("X\n"), 0o644))

	// Without the override: refused, broker untouched.
	b := withBroker(t)
	withVerifyFlags(t, true, false, false)
	db := refuseDB(t, f, [3]string{"REQ-COB", "thing.cobol", "X"})
	results := []VerificationResult{newlyComplete("REQ-COB")}
	_, out := runPhase(t, f, db, results)
	if b.calls != 0 || results[0].NewStatus == database.StatusComplete || !strings.Contains(out, "--allow-unknown-reference") {
		t.Fatalf("unknown reference not refused (calls=%d status=%s):\n%s", b.calls, results[0].NewStatus, out)
	}

	// With the override: proceeds to the broker and the override is recorded.
	withVerifyFlags(t, true, false, true)
	db = refuseDB(t, f, [3]string{"REQ-COB", "thing.cobol", "X"})
	results = []VerificationResult{newlyComplete("REQ-COB")}
	runPhase(t, f, db, results)
	if b.calls != 1 {
		t.Fatalf("override should reach the broker once, calls=%d", b.calls)
	}
	if note := db.Get("REQ-COB").Notes; !strings.Contains(note, "unchecked_test_reference") {
		t.Errorf("override not recorded in provenance: notes = %q", note)
	}
}
