package cmd

import (
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func listResults(pass, fail []string) map[string]*TestResult {
	m := map[string]*TestResult{}
	for _, n := range pass {
		m[n] = &TestResult{Test: n, Passed: true}
	}
	for _, n := range fail {
		m[n] = &TestResult{Test: n, Failed: true}
	}
	return m
}

func listStatus(t *testing.T, st database.Status, fn string, res map[string]*TestResult) (database.Status, bool) {
	t.Helper()
	db := database.NewDatabase()
	if err := db.Add(&database.Requirement{ReqID: "REQ-L-001", Status: st, TestModule: "m_test.go", TestFunction: fn}); err != nil {
		t.Fatal(err)
	}
	for _, r := range mapTestsToRequirements(db, res) {
		return r.NewStatus, true
	}
	return st, false
}

func TestVerifyFunctionListRequiresEveryNamedTestToPass(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	// All named tests pass: COMPLETE.
	if got, ok := listStatus(t, database.StatusMissing, "TestA|TestB", listResults([]string{"TestA", "TestB"}, nil)); !ok || got != database.StatusComplete {
		t.Fatalf("both pass: status = %s (matched %v), want COMPLETE", got, ok)
	}
	// One fails: a COMPLETE row is demoted.
	if got, _ := listStatus(t, database.StatusComplete, "TestA|TestB", listResults([]string{"TestA"}, []string{"TestB"})); got != database.StatusPartial {
		t.Fatalf("one fails: status = %s, want PARTIAL", got)
	}
	// One named test did not run: no promotion from a partial result.
	if got, _ := listStatus(t, database.StatusMissing, "TestA|TestB", listResults([]string{"TestA"}, nil)); got == database.StatusComplete {
		t.Fatal("promoted to COMPLETE although TestB never ran")
	}
	// Nothing matched: the row is not reported at all (as before).
	if _, ok := listStatus(t, database.StatusMissing, "TestA|TestB", listResults([]string{"Other"}, nil)); ok {
		t.Fatal("row with no matching tests must not be reported")
	}
}

func TestVerifySingleFunctionUnchangedByListSupport(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	if got, ok := listStatus(t, database.StatusMissing, "TestA", listResults([]string{"TestA"}, nil)); !ok || got != database.StatusComplete {
		t.Fatalf("single pass: %s %v", got, ok)
	}
}
