package refs

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestFindMarkersBindsEachStyleToItsTest(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	root := t.TempDir()
	write(t, root, "internal/a_test.go", "package a\n\nfunc TestGoOne(t *testing.T) {\n\trtmx.Req(t, \"REQ-GO-001\")\n}\n")
	write(t, root, "tests/test_b.py", "import pytest\n\n@pytest.mark.req(\"REQ-PY-001\")\n@pytest.mark.technique_nominal\nclass TestPyClass:\n    pass\n\n@pytest.mark.req(\"REQ-PY-002\")\ndef test_py_fn():\n    pass\n")
	write(t, root, "web/c.spec.ts", "// @req REQ-TS-001\ntest('the title of the test', async () => {})\n")
	write(t, root, "src/lib.rs", "// rtmx:req REQ-RS-001\n#[test]\nfn rust_test() {}\n")
	write(t, root, "node_modules/x/ignored_test.go", "package x\nfunc TestIgnored(t *testing.T) {\n\trtmx.Req(t, \"REQ-GO-001\")\n}\n")

	m, err := FindMarkers(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Binding{
		"REQ-GO-001": {"internal/a_test.go", "TestGoOne"},
		"REQ-PY-001": {"tests/test_b.py", "TestPyClass"},
		"REQ-PY-002": {"tests/test_b.py", "test_py_fn"},
		"REQ-TS-001": {"web/c.spec.ts", "the title of the test"},
		"REQ-RS-001": {"src/lib.rs", "rust_test"},
	}
	for id, w := range want {
		got := m[id]
		if len(got) != 1 || got[0] != w {
			t.Errorf("%s: bindings = %+v, want [%+v]", id, got, w)
		}
	}
}

func TestPlanFixRebindsRelocatesDemotesAndLeaves(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	root := t.TempDir()
	write(t, root, "new/marked_test.go", "package a\n\nfunc TestMarked(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\n")
	write(t, root, "moved/moved_test.go", "package a\n\nfunc TestMoved(t *testing.T) {}\n")
	write(t, root, "ok_test.go", "package a\n\nfunc TestOK(t *testing.T) {}\n")

	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f string) {
		_ = db.Add(&database.Requirement{ReqID: id, Status: st, TestModule: m, TestFunction: f})
	}
	add("REQ-A", database.StatusComplete, "old/gone_test.go", "TestGone") // marker rebind
	add("REQ-B", database.StatusComplete, "old/b_test.go", "TestMoved")   // function exists elsewhere
	add("REQ-C", database.StatusComplete, "old/c_test.go", "TestNowhere") // nothing: demote
	add("REQ-D", database.StatusPartial, "old/d_test.go", "TestNowhere")  // nothing: leave
	add("REQ-E", database.StatusMissing, "old/e_test.go", "TestFuture")   // planned: untouched
	add("REQ-F", database.StatusComplete, "ok_test.go", "TestOK")         // resolved: untouched

	changes, err := Resolver{Root: root}.PlanFix(db)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Change{}
	for _, c := range changes {
		got[c.ReqID] = c
	}
	check := func(id string, a Action, mod, fn string) {
		t.Helper()
		c, ok := got[id]
		if !ok || c.Action != a || c.NewModule != mod || c.NewFunction != fn {
			t.Errorf("%s: change = %+v, want %s -> %s::%s", id, c, a, mod, fn)
		}
	}
	check("REQ-A", ActionRebind, "new/marked_test.go", "TestMarked")
	check("REQ-B", ActionRelocate, "moved/moved_test.go", "TestMoved")
	check("REQ-C", ActionDemote, "", "")
	check("REQ-D", ActionLeave, "", "")
	for _, id := range []string{"REQ-E", "REQ-F"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s must not be changed: %+v", id, got[id])
		}
	}
}

func TestPlanFixRelocateRequiresUniqueDefinition(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	root := t.TempDir()
	write(t, root, "x/a_test.go", "package a\nfunc TestAmbiguous(t *testing.T) {}\n")
	write(t, root, "y/b_test.go", "package b\nfunc TestAmbiguous(t *testing.T) {}\n")
	db := database.NewDatabase()
	_ = db.Add(&database.Requirement{ReqID: "REQ-A", Status: database.StatusComplete, TestModule: "old_test.go", TestFunction: "TestAmbiguous"})
	changes, _ := Resolver{Root: root}.PlanFix(db)
	if len(changes) != 1 || changes[0].Action != ActionDemote {
		t.Fatalf("ambiguous function must not be guessed: %+v", changes)
	}
}

func TestApplyChangesIsIdempotentAndNeverDeletes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	root := t.TempDir()
	write(t, root, "new_test.go", "package a\nfunc TestNew(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\n")
	db := database.NewDatabase()
	_ = db.Add(&database.Requirement{ReqID: "REQ-A", Status: database.StatusComplete, TestModule: "old_test.go", TestFunction: "TestOld", CompletedDate: "2026-01-01"})
	_ = db.Add(&database.Requirement{ReqID: "REQ-B", Status: database.StatusComplete, TestModule: "old_test.go", TestFunction: "TestNone", CompletedDate: "2026-01-01"})
	r := Resolver{Root: root}

	changes, _ := r.PlanFix(db)
	ApplyChanges(db, changes, "2026-11-29")
	if db.Len() != 2 {
		t.Fatalf("rows = %d, want 2", db.Len())
	}
	a, b := db.Get("REQ-A"), db.Get("REQ-B")
	if a.TestModule != "new_test.go" || a.TestFunction != "TestNew" || a.Status != database.StatusComplete {
		t.Fatalf("REQ-A = %+v", a)
	}
	if b.Status != database.StatusPartial || b.CompletedDate != "" {
		t.Fatalf("REQ-B must be demoted and its completed date cleared: %+v", b)
	}
	for _, req := range []*database.Requirement{a, b} {
		if req.Notes == "" {
			t.Errorf("%s has no provenance note", req.ReqID)
		}
	}
	again, _ := r.PlanFix(db)
	if len(again) != 0 {
		t.Fatalf("second plan must be empty, got %+v", again)
	}
}

func TestResolveThousandRowsIsFast(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	root := t.TempDir()
	for i := 0; i < 50; i++ {
		write(t, root, fmt.Sprintf("tests/t%d_test.go", i), "package a\n\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n")
	}
	db := database.NewDatabase()
	for i := 0; i < 1000; i++ {
		_ = db.Add(&database.Requirement{ReqID: fmt.Sprintf("REQ-P-%04d", i), Status: database.StatusComplete,
			TestModule: fmt.Sprintf("tests/t%d_test.go", i%50), TestFunction: "TestB"})
	}
	start := time.Now()
	sum := Resolver{Root: root}.Summarize(db)
	if sum.Resolved != 1000 {
		t.Fatalf("resolved = %d", sum.Resolved)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("1000 rows took %v, want under 1s", d)
	}
}

func TestPlanFixBindsAllMarkedTestsInTheChosenModule(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	root := t.TempDir()
	write(t, root, "a_test.go", "package a\nfunc TestFirst(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\nfunc TestSecond(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\n")
	write(t, root, "z_test.go", "package a\nfunc TestElsewhere(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\n")
	db := database.NewDatabase()
	_ = db.Add(&database.Requirement{ReqID: "REQ-A", Status: database.StatusComplete, TestModule: "old_test.go", TestFunction: "TestOld"})
	changes, _ := Resolver{Root: root}.PlanFix(db)
	if len(changes) != 1 {
		t.Fatalf("changes = %+v", changes)
	}
	c := changes[0]
	if c.NewModule != "a_test.go" || c.NewFunction != "TestFirst|TestSecond" {
		t.Fatalf("binding = %s::%s, want a_test.go::TestFirst|TestSecond (module with the most markers, all its tests)", c.NewModule, c.NewFunction)
	}
	ApplyChanges(db, changes, "2026-11-29")
	if got := (Resolver{Root: root}).Resolve(db.Get("REQ-A")); got.Class != ClassResolved {
		t.Fatalf("rebound row does not resolve: %+v", got)
	}
}

func TestPlanFixKeepsTheRowsOwnFunctionNameWhenMarked(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	root := t.TempDir()
	write(t, root, "new_test.go", "package a\nfunc TestKept(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\nfunc TestOther(t *testing.T) {\n\trtmx.Req(t, \"REQ-A\")\n}\n")
	db := database.NewDatabase()
	_ = db.Add(&database.Requirement{ReqID: "REQ-A", Status: database.StatusComplete, TestModule: "old_test.go", TestFunction: "TestKept"})
	changes, _ := Resolver{Root: root}.PlanFix(db)
	if len(changes) != 1 || changes[0].NewFunction != "TestKept" {
		t.Fatalf("changes = %+v, want the row's own function kept", changes)
	}
}

// REQ-MONO-072m: a COMPLETE row the status view excludes (no test reference, or
// an unchecked language) is rebound when a marker or unique definition exists,
// and otherwise demoted with its own provenance tag.
func TestPlanFixHandlesUnverifiedCompleteRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072m")

	root := t.TempDir()
	write(t, root, "new/marked_test.go", "package a\n\nfunc TestMarked(t *testing.T) {\n\trtmx.Req(t, \"REQ-MANUAL-MARKED\")\n}\n")
	write(t, root, "thing.cobol", "X\n")
	write(t, root, "ci/checks.sh", "#!/bin/sh\n")

	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f, notes string) {
		_ = db.Add(&database.Requirement{ReqID: id, Status: st, TestModule: m, TestFunction: f, Notes: notes})
	}
	add("REQ-MANUAL-NOREF", database.StatusComplete, "", "", "")                                            // demote
	add("REQ-MANUAL-MARKED", database.StatusComplete, "", "", "")                                           // rebind from marker
	add("REQ-COBOL", database.StatusComplete, "thing.cobol", "X", "")                                       // demote (unchecked)
	add("REQ-COBOL-OK", database.StatusComplete, "thing.cobol", "X", "unchecked_test_reference: CI-backed") // untouched
	add("REQ-MANUAL-PARTIAL", database.StatusPartial, "", "", "")                                           // untouched

	changes, err := Resolver{Root: root}.PlanFix(db)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Change{}
	for _, c := range changes {
		got[c.ReqID] = c
	}
	if c := got["REQ-MANUAL-NOREF"]; c.Action != ActionDemote || c.Reason != unverifiedTag {
		t.Errorf("no-reference row: %+v", c)
	}
	if c := got["REQ-MANUAL-MARKED"]; c.Action != ActionRebind || c.NewModule != "new/marked_test.go" {
		t.Errorf("marked row: %+v", c)
	}
	if c := got["REQ-COBOL"]; c.Action != ActionDemote || c.Reason != unverifiedTag {
		t.Errorf("unchecked row: %+v", c)
	}
	for _, id := range []string{"REQ-COBOL-OK", "REQ-MANUAL-PARTIAL"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s must not be changed: %+v", id, got[id])
		}
	}

	ApplyChanges(db, changes, "2026-11-29")
	for _, id := range []string{"REQ-MANUAL-NOREF", "REQ-COBOL"} {
		req := db.Get(id)
		if req == nil || req.Status != database.StatusPartial || !strings.Contains(req.Notes, unverifiedTag) {
			t.Errorf("%s after apply: %+v", id, req)
		}
	}
	if db.Get("REQ-MANUAL-NOREF") == nil {
		t.Fatal("rows must never be deleted")
	}
	if db.Get("REQ-COBOL-OK").Status != database.StatusComplete {
		t.Error("override row changed")
	}

	// Idempotent: a second plan finds nothing to change.
	again, err := Resolver{Root: root}.PlanFix(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range again {
		if c.Reason == unverifiedTag {
			t.Errorf("second plan still proposes %+v", c)
		}
	}
}

// REQ-MONO-072m: the unverified-COMPLETE migration demotes only. It never rebinds
// or relocates, so a marker-backed row is left for an explicit decision.
func TestPlanUnverifiedDemotionsOnlyDemotes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072m")

	root := t.TempDir()
	write(t, root, "new/marked_test.go", "package a\n\nfunc TestMarked(t *testing.T) {\n\trtmx.Req(t, \"REQ-MANUAL-MARKED\")\n}\n")
	write(t, root, "thing.cobol", "X\n")
	write(t, root, "moved/moved_test.go", "package a\n\nfunc TestMoved(t *testing.T) {}\n")

	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f, notes string) {
		_ = db.Add(&database.Requirement{ReqID: id, Status: st, TestModule: m, TestFunction: f, Notes: notes})
	}
	add("REQ-MANUAL-NOREF", database.StatusComplete, "", "", "")
	add("REQ-MANUAL-MARKED", database.StatusComplete, "", "", "")
	add("REQ-COBOL", database.StatusComplete, "thing.cobol", "TestMoved", "")
	add("REQ-COBOL-OK", database.StatusComplete, "thing.cobol", "X", "unchecked_test_reference: CI-backed")
	add("REQ-STALE", database.StatusComplete, "old_test.go", "TestMoved", "") // file missing: not this migration

	changes := Resolver{Root: root}.PlanUnverifiedDemotions(db)
	got := map[string]Change{}
	for _, c := range changes {
		got[c.ReqID] = c
	}
	// Every excluded COMPLETE row is demoted; a marker-backed one is demoted too,
	// not rebound. REQ-COBOL-OK (override) and REQ-STALE (file missing) are out of scope.
	if len(changes) != 3 {
		t.Fatalf("changes = %+v, want demotions for REQ-MANUAL-NOREF, REQ-MANUAL-MARKED and REQ-COBOL", changes)
	}
	for _, id := range []string{"REQ-MANUAL-NOREF", "REQ-MANUAL-MARKED", "REQ-COBOL"} {
		c := got[id]
		if c.Action != ActionDemote || c.Reason != unverifiedTag || c.NewModule != "" || c.NewFunction != "" {
			t.Errorf("%s = %+v, want demotion only with %s", id, c, unverifiedTag)
		}
	}
	for _, id := range []string{"REQ-COBOL-OK", "REQ-STALE"} {
		if _, ok := got[id]; ok {
			t.Errorf("%s must not be in the unverified migration: %+v", id, got[id])
		}
	}
}

// REQ-MONO-072m: a demoted row can be bound to a marker-backed test that exists.
// Binding is evidence, not closure: the row stays PARTIAL for verify to promote.
func TestPlanUnverifiedBindingsBindsMarkedRowsAndKeepsStatus(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072m")

	root := t.TempDir()
	write(t, root, "pkg/a_test.go", "package a\n\nfunc TestMarked(t *testing.T) {\n\trtmx.Req(t, \"REQ-B-MARKED\")\n}\n")
	write(t, root, "ci.yml", "jobs: {}\n")
	write(t, root, "pkg/b_test.go", "package a\n\nfunc TestRelocated(t *testing.T) {}\n")

	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f, notes string) {
		_ = db.Add(&database.Requirement{ReqID: id, Status: st, TestModule: m, TestFunction: f, Notes: notes})
	}
	demoted := "unverified_completion: demoted to PARTIAL on 2026-11-29; no test reference"
	add("REQ-B-MARKED", database.StatusPartial, "", "", demoted)
	add("REQ-B-UNMARKED", database.StatusPartial, "ci.yml", "TestCI", demoted)
	add("REQ-B-RELOC", database.StatusPartial, "ci.yml", "TestRelocated", demoted)
	add("REQ-B-OTHER", database.StatusPartial, "", "", "hand written note") // never demoted by us
	add("REQ-B-DONE", database.StatusComplete, "pkg/a_test.go", "TestMarked", "")

	changes, err := Resolver{Root: root}.PlanUnverifiedBindings(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 2 {
		t.Fatalf("changes = %+v, want REQ-B-MARKED (marker) and REQ-B-RELOC (unique definition)", changes)
	}
	if c := changes[0]; c.ReqID != "REQ-B-MARKED" || c.Action != ActionRebind || c.NewModule != "pkg/a_test.go" || c.NewFunction != "TestMarked" {
		t.Fatalf("marker change = %+v", c)
	}
	if c := changes[1]; c.ReqID != "REQ-B-RELOC" || c.Action != ActionRelocate || c.NewModule != "pkg/b_test.go" || c.NewFunction != "TestRelocated" {
		t.Fatalf("relocation change = %+v", c)
	}

	ApplyChanges(db, changes, "2026-11-29")
	got := db.Get("REQ-B-MARKED")
	if got.Status != database.StatusPartial {
		t.Errorf("status = %s, binding must not close the row", got.Status)
	}
	if got.TestModule != "pkg/a_test.go" || got.TestFunction != "TestMarked" {
		t.Errorf("reference = %s::%s", got.TestModule, got.TestFunction)
	}
	if !strings.Contains(got.Notes, "unverified_completion: bound to") || strings.Contains(got.Notes, "stale_test_reference") {
		t.Errorf("notes = %q, want an unverified_completion binding note", got.Notes)
	}
	again, _ := Resolver{Root: root}.PlanUnverifiedBindings(db)
	if len(again) != 0 {
		t.Errorf("second plan = %+v, want none (idempotent)", again)
	}
}
