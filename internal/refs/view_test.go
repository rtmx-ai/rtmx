package refs

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func viewDB(t *testing.T, rows ...*database.Requirement) *database.Database {
	t.Helper()
	db := database.NewDatabase()
	for _, r := range rows {
		if err := db.Add(r); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func req(id string, st database.Status, module, fn string) *database.Requirement {
	r := row(st, module, fn)
	r.ReqID = id
	if r.Dependencies == nil {
		r.Dependencies = database.StringSet{}
	}
	return r
}

func TestApplyViewDemotesOnlyUnresolvedCompleteRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	root := t.TempDir()
	write(t, root, "ok_test.go", "package a\nfunc TestOK(t *testing.T) {}\n")
	write(t, root, "thing.cobol", "IDENTIFICATION DIVISION.\n")
	db := viewDB(t,
		req("REQ-OK", database.StatusComplete, "ok_test.go", "TestOK"),
		req("REQ-NOFILE", database.StatusComplete, "gone_test.go", "TestGone"),
		req("REQ-NOFUNC", database.StatusComplete, "ok_test.go", "TestNope"),
		req("REQ-NOREF", database.StatusComplete, "", ""),
		req("REQ-UNKNOWN", database.StatusComplete, "thing.cobol", "X"),
		req("REQ-PARTIAL", database.StatusPartial, "gone_test.go", "TestGone"),
		req("REQ-LATER", database.StatusMissing, "gone_test.go", "TestGone"),
	)
	got := (Resolver{Root: root}).ApplyView(db)

	// REQ-NOREF (no reference) and REQ-UNKNOWN (no override) are excluded too
	// under the strict status model (REQ-MONO-072k).
	if len(got) != 4 {
		t.Fatalf("excluded = %+v, want four rows", got)
	}
	byID := map[string]Excluded{}
	for _, e := range got {
		byID[e.ReqID] = e
	}
	if byID["REQ-NOFILE"].Class != ClassFileMissing || byID["REQ-NOFUNC"].Class != ClassFunctionMissing {
		t.Errorf("classes = %+v", byID)
	}
	for _, e := range got {
		if e.Reason != "stale_test_reference" {
			t.Errorf("%s reason = %q", e.ReqID, e.Reason)
		}
		if e.Detail == "" {
			t.Errorf("%s has no detail", e.ReqID)
		}
	}
	want := map[string]database.Status{
		"REQ-OK": database.StatusComplete, "REQ-NOFILE": database.StatusPartial, "REQ-NOFUNC": database.StatusPartial,
		"REQ-NOREF": database.StatusPartial, "REQ-UNKNOWN": database.StatusPartial,
		"REQ-PARTIAL": database.StatusPartial, "REQ-LATER": database.StatusMissing,
	}
	for id, st := range want {
		if db.Get(id).Status != st {
			t.Errorf("%s status = %s, want %s", id, db.Get(id).Status, st)
		}
	}
}

func TestApplyViewIsDeterministicallyOrdered(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	root := t.TempDir()
	db := viewDB(t,
		req("REQ-B", database.StatusComplete, "b_test.go", "TestB"),
		req("REQ-A", database.StatusComplete, "a_test.go", "TestA"),
	)
	got := (Resolver{Root: root}).ApplyView(db)
	if len(got) != 2 || got[0].ReqID != "REQ-A" || got[1].ReqID != "REQ-B" {
		t.Fatalf("order = %+v", got)
	}
}

func TestRefuseBlocksUnresolvedAndNamesTheProblem(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	root := t.TempDir()
	write(t, root, "ok_test.go", "package a\nfunc TestOK(t *testing.T) {}\n")
	write(t, root, "thing.cobol", "X\n")
	r := Resolver{Root: root}

	cases := []struct {
		name         string
		req          *database.Requirement
		allowUnknown bool
		wantErr      []string // substrings; nil means no error
	}{
		{"resolved", req("A", database.StatusMissing, "ok_test.go", "TestOK"), false, nil},
		{"no reference refused", req("B", database.StatusMissing, "", ""), false, []string{"no test reference"}},
		{"file missing", req("C", database.StatusMissing, "gone_test.go", "TestGone"), false, []string{"gone_test.go", "rtmx audit refs --fix"}},
		{"function missing", req("D", database.StatusPartial, "ok_test.go", "TestNope"), false, []string{"TestNope", "rtmx audit refs --fix"}},
		{"already complete but stale", req("E", database.StatusComplete, "gone_test.go", "TestGone"), false, []string{"gone_test.go"}},
		{"unknown language refused", req("F", database.StatusMissing, "thing.cobol", "X"), false, []string{"--allow-unknown-reference"}},
		{"unknown language overridden", req("G", database.StatusMissing, "thing.cobol", "X"), true, nil},
		{"override never rescues a missing file", req("H", database.StatusMissing, "gone_test.go", "TestGone"), true, []string{"gone_test.go"}},
	}
	for _, c := range cases {
		err := r.Refuse(c.req, c.allowUnknown)
		if c.wantErr == nil {
			if err != nil {
				t.Errorf("%s: unexpected refusal: %v", c.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: want refusal", c.name)
			continue
		}
		for _, sub := range c.wantErr {
			if !strings.Contains(err.Error(), sub) {
				t.Errorf("%s: error %q missing %q", c.name, err, sub)
			}
		}
	}
}

// REQ-MONO-072k (status model): COMPLETE needs a test that verifies it. A row
// with no test reference, or an unknown-language reference without the recorded
// override, is excluded from status.
func TestApplyViewExcludesCompleteWithoutTestReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072k")

	root := t.TempDir()
	write(t, root, "thing.cobol", "X\n")
	noRef := req("REQ-MANUAL", database.StatusComplete, "", "")
	unknown := req("REQ-COBOL", database.StatusComplete, "thing.cobol", "X")
	overridden := req("REQ-COBOL-OK", database.StatusComplete, "thing.cobol", "X")
	overridden.Notes = "unchecked_test_reference: COMPLETE recorded with --allow-unknown-reference on 2026-11-29"
	partialManual := req("REQ-PARTIAL-MANUAL", database.StatusPartial, "", "")
	db := viewDB(t, noRef, unknown, overridden, partialManual)

	got := (Resolver{Root: root}).ApplyView(db)
	excluded := map[string]string{}
	for _, e := range got {
		excluded[e.ReqID] = e.Detail
	}
	if _, ok := excluded["REQ-MANUAL"]; !ok {
		t.Errorf("COMPLETE with no test reference must be excluded: %+v", got)
	}
	if _, ok := excluded["REQ-COBOL"]; !ok {
		t.Errorf("COMPLETE with unchecked reference must be excluded without override: %+v", got)
	}
	if _, ok := excluded["REQ-COBOL-OK"]; ok {
		t.Errorf("recorded override must keep the row COMPLETE")
	}
	if db.Get("REQ-MANUAL").Status != database.StatusPartial || db.Get("REQ-COBOL-OK").Status != database.StatusComplete {
		t.Errorf("statuses: manual=%s overridden=%s", db.Get("REQ-MANUAL").Status, db.Get("REQ-COBOL-OK").Status)
	}
	if db.Get("REQ-PARTIAL-MANUAL").Status != database.StatusPartial {
		t.Errorf("non-COMPLETE rows must pass through")
	}
}

func TestRefuseCompleteWithoutTestReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072k")

	r := Resolver{Root: t.TempDir()}
	err := r.Refuse(req("REQ-MANUAL", database.StatusMissing, "", ""), true)
	if err == nil || !strings.Contains(err.Error(), "no test reference") {
		t.Fatalf("Refuse(no reference) = %v, want refusal even with the unknown-reference override", err)
	}
}

func parent(id string, st database.Status, children ...string) *database.Requirement {
	r := req(id, st, "", "")
	r.ValidationMethod = "Child Requirements"
	for _, c := range children {
		r.Dependencies[c] = struct{}{}
	}
	return r
}

// REQ-MONO-072n: a parent row (validation method Child Requirements) has no test of
// its own; it is COMPLETE exactly when every child is COMPLETE after the view.
func TestApplyViewDerivesParentFromChildren(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	root := t.TempDir()
	write(t, root, "a_test.go", "package a\n\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n")
	db := viewDB(t,
		req("REQ-A", database.StatusComplete, "a_test.go", "TestA"),
		req("REQ-B", database.StatusComplete, "a_test.go", "TestB"),
		req("REQ-C-NOREF", database.StatusComplete, "", ""), // excluded: no test
		parent("REQ-P-ALL", database.StatusPartial, "REQ-A", "REQ-B"),
		parent("REQ-P-STALE", database.StatusComplete, "REQ-A", "REQ-C-NOREF"),
		parent("REQ-P-MISSING", database.StatusComplete, "REQ-A", "REQ-NOPE"),
		parent("REQ-P-OPEN", database.StatusPartial, "REQ-A", "REQ-C-NOREF"),
		parent("REQ-G", database.StatusPartial, "REQ-P-ALL", "REQ-A"), // nested
	)

	res := (Resolver{Root: root}).ApplyViewDetailed(db)

	want := map[string]database.Status{
		"REQ-P-ALL":     database.StatusComplete, // derived up
		"REQ-P-STALE":   database.StatusPartial,  // a child is excluded, so closure is withdrawn
		"REQ-P-MISSING": database.StatusPartial,  // unknown child never counts
		"REQ-P-OPEN":    database.StatusPartial,
		"REQ-G":         database.StatusComplete, // nested parent resolves through its child
	}
	for id, st := range want {
		if got := db.Get(id).Status; got != st {
			t.Errorf("%s = %s, want %s", id, got, st)
		}
	}
	if strings.Join(res.Derived, ",") != "REQ-G,REQ-P-ALL" {
		t.Errorf("derived = %v, want REQ-G and REQ-P-ALL", res.Derived)
	}
	withdrawn := map[string]Class{}
	for _, e := range res.Excluded {
		withdrawn[e.ReqID] = e.Class
	}
	if withdrawn["REQ-P-STALE"] != ClassDerived || withdrawn["REQ-P-MISSING"] != ClassDerived {
		t.Errorf("withdrawn closures = %v, want derived class for REQ-P-STALE and REQ-P-MISSING", withdrawn)
	}
	if _, ok := withdrawn["REQ-P-ALL"]; ok {
		t.Error("a derived-COMPLETE parent must not be reported as excluded")
	}
}

func TestChildDerivedViewsIgnoreParentID(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d") // AC3: Child-derived views remain compatible

	root := t.TempDir()
	write(t, root, "a_test.go", "package a\n\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n")

	allocOnly := req("REQ-ALLOC", database.StatusComplete, "a_test.go", "TestA")
	allocOnly.ParentID = "REQ-P"
	depChild := req("REQ-DEP", database.StatusPartial, "a_test.go", "TestB")
	p := parent("REQ-P", database.StatusPartial, "REQ-DEP")
	db := viewDB(t, allocOnly, depChild, p)

	res := (Resolver{Root: root}).ApplyViewDetailed(db)
	if db.Get("REQ-P").Status == database.StatusComplete {
		t.Fatal("parent_id children must not close a Child Requirements parent")
	}
	if len(res.Derived) != 0 {
		t.Fatalf("derived = %v, want none while dependency child is PARTIAL", res.Derived)
	}

	db.Get("REQ-DEP").Status = database.StatusComplete
	db.Get("REQ-P").Status = database.StatusPartial
	res = (Resolver{Root: root}).ApplyViewDetailed(db)
	if db.Get("REQ-P").Status != database.StatusComplete {
		t.Fatal("Child Requirements parent must still derive COMPLETE from dependencies")
	}
	if strings.Join(res.Derived, ",") != "REQ-P" {
		t.Fatalf("derived = %v, want REQ-P", res.Derived)
	}
}

func TestApplyViewDerivationIgnoresRowsThatAreNotParents(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	root := t.TempDir()
	write(t, root, "a_test.go", "package a\n\nfunc TestA(t *testing.T) {}\n")
	notParent := req("REQ-X", database.StatusPartial, "", "")
	notParent.Dependencies["REQ-A"] = struct{}{} // a plain dependency, not a parent
	noChildren := parent("REQ-P-EMPTY", database.StatusPartial)
	db := viewDB(t, req("REQ-A", database.StatusComplete, "a_test.go", "TestA"), notParent, noChildren)

	res := (Resolver{Root: root}).ApplyViewDetailed(db)
	if db.Get("REQ-X").Status != database.StatusPartial || db.Get("REQ-P-EMPTY").Status != database.StatusPartial || len(res.Derived) != 0 {
		t.Errorf("only rows with validation method Child Requirements and children derive: %+v", res)
	}
}

func TestApplyViewDerivationSurvivesCycles(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	db := viewDB(t,
		parent("REQ-P1", database.StatusComplete, "REQ-P2"),
		parent("REQ-P2", database.StatusComplete, "REQ-P1"),
	)
	res := (Resolver{Root: t.TempDir()}).ApplyViewDetailed(db)
	for _, id := range []string{"REQ-P1", "REQ-P2"} {
		if db.Get(id).Status == database.StatusComplete {
			t.Errorf("%s is COMPLETE inside a cycle", id)
		}
	}
	if len(res.Derived) != 0 {
		t.Errorf("derived = %v", res.Derived)
	}
}

// REQ-MONO-072n: verify writes derived parents. The plan is computed on a copy,
// from the statuses the run is about to write, and never mutates the database.
func TestPlanParentUpdatesUsesPendingChildStatuses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	root := t.TempDir()
	write(t, root, "a_test.go", "package a\n\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n")
	db := viewDB(t,
		req("REQ-A", database.StatusComplete, "a_test.go", "TestA"),
		req("REQ-B", database.StatusPartial, "a_test.go", "TestB"), // a pending promotion closes it
		parent("REQ-P-UP", database.StatusPartial, "REQ-A", "REQ-B"),
		parent("REQ-P-DOWN", database.StatusComplete, "REQ-A", "REQ-NOPE"),
		parent("REQ-P-SAME", database.StatusComplete, "REQ-A"),
	)

	// Without the pending update REQ-B is PARTIAL, so REQ-P-UP is not derivable.
	if got := (Resolver{Root: root}).PlanParentUpdates(db, nil); len(got) != 1 || got[0].ReqID != "REQ-P-DOWN" {
		t.Fatalf("without pending: %+v, want only REQ-P-DOWN withdrawn", got)
	}

	got := (Resolver{Root: root}).PlanParentUpdates(db, map[string]database.Status{"REQ-B": database.StatusComplete})
	want := map[string]database.Status{"REQ-P-UP": database.StatusComplete, "REQ-P-DOWN": database.StatusPartial}
	if len(got) != len(want) {
		t.Fatalf("plan = %+v, want %v", got, want)
	}
	for _, u := range got {
		if want[u.ReqID] != u.NewStatus {
			t.Errorf("%s -> %s, want %s", u.ReqID, u.NewStatus, want[u.ReqID])
		}
	}
	// The database itself is untouched.
	if db.Get("REQ-P-UP").Status != database.StatusPartial || db.Get("REQ-B").Status != database.StatusPartial || db.Get("REQ-P-DOWN").Status != database.StatusComplete {
		t.Error("PlanParentUpdates mutated the database")
	}
}

func TestRefuseExplainsParentRowsCloseThroughChildren(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	err := (Resolver{Root: t.TempDir()}).Refuse(parent("REQ-P", database.StatusPartial, "REQ-A"), false)
	if err == nil || !strings.Contains(err.Error(), "every child") || strings.Contains(err.Error(), "manual validation") {
		t.Fatalf("err = %v, want guidance that a parent closes when every child is COMPLETE", err)
	}
}
