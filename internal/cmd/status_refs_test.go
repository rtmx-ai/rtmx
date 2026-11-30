package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// staleStatusFixture: 2 COMPLETE rows resolve, 2 COMPLETE rows do not, 1 MISSING.
func staleStatusFixture(t *testing.T) (dir, dbPath string) {
	t.Helper()
	dir = t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "ok_test.go"), []byte("package a\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n"), 0o644))
	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f string) {
		must(t, db.Add(&database.Requirement{ReqID: id, Category: "C", RequirementText: id, Status: st,
			Priority: database.PriorityHigh, Phase: 1, TestModule: m, TestFunction: f}))
	}
	add("REQ-A", database.StatusComplete, "ok_test.go", "TestA")
	add("REQ-B", database.StatusComplete, "ok_test.go", "TestB")
	add("REQ-GONE", database.StatusComplete, "gone_test.go", "TestGone")
	add("REQ-NOFN", database.StatusComplete, "ok_test.go", "TestNope")
	add("REQ-LATER", database.StatusMissing, "", "")
	dbPath = filepath.Join(dir, ".rtmx", "database.csv")
	must(t, db.Save(dbPath))
	return dir, dbPath
}

func runStatusIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	old, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer func() { _ = os.Chdir(old) }()
	root := createStatusTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(append([]string{"status"}, args...))
	if err := root.Execute(); err != nil {
		t.Fatalf("status %v: %v\n%s", args, err, buf)
	}
	return buf.String()
}

func TestStatusExcludesCompleteRowsWithUnresolvedReferences(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	dir, _ := staleStatusFixture(t)
	out := runStatusIn(t, dir, "--json")
	var got struct {
		Complete      int     `json:"complete"`
		Partial       int     `json:"partial"`
		CompletionPct float64 `json:"completion_pct"`
		References    *struct {
			Excluded int `json:"excluded"`
			Rows     []struct {
				ReqID  string `json:"req_id"`
				Reason string `json:"reason"`
				Class  string `json:"class"`
				Detail string `json:"detail"`
			} `json:"rows"`
		} `json:"references"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got.Complete != 2 || got.Partial != 2 {
		t.Errorf("complete=%d partial=%d, want 2 and 2", got.Complete, got.Partial)
	}
	// 2 resolved COMPLETE + 2 excluded (PARTIAL, half credit) of 5 = 60%; counting
	// the stale rows as COMPLETE would report 80%.
	if got.CompletionPct != 60 {
		t.Errorf("completion = %.1f%%, want 60 (stale rows must not count as COMPLETE)", got.CompletionPct)
	}
	if got.References == nil || got.References.Excluded != 2 || len(got.References.Rows) != 2 {
		t.Fatalf("references = %+v", got.References)
	}
	for _, r := range got.References.Rows {
		if r.Reason != "stale_test_reference" || r.Detail == "" || r.Class == "" {
			t.Errorf("row = %+v", r)
		}
	}
}

func TestStatusTextReportsExcludedCount(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	dir, _ := staleStatusFixture(t)
	out := runStatusIn(t, dir)
	for _, want := range []string{"2 of 4 COMPLETE", "unresolved test reference", "REQ-GONE", "rtmx audit refs --fix"} {
		if !strings.Contains(out, want) {
			t.Errorf("status output missing %q:\n%s", want, out)
		}
	}
}

func TestStatusDoesNotRewriteDatabase(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	dir, dbPath := staleStatusFixture(t)
	before, err := os.ReadFile(dbPath)
	must(t, err)
	runStatusIn(t, dir)
	runStatusIn(t, dir, "--json")
	after, _ := os.ReadFile(dbPath)
	if !bytes.Equal(before, after) {
		t.Fatal("status modified the database file")
	}
}

func TestStatusSilentWhenEveryReferenceResolves(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	dir, dbPath := staleStatusFixture(t)
	db, err := database.Load(dbPath)
	must(t, err)
	db.Get("REQ-GONE").Status = database.StatusPartial
	db.Get("REQ-NOFN").Status = database.StatusPartial
	must(t, db.Save(dbPath))
	out := runStatusIn(t, dir)
	if strings.Contains(out, "unresolved test reference") {
		t.Errorf("unexpected notice:\n%s", out)
	}
}

// status gives the same answer from a subdirectory: the database path and the
// reference root both anchor on the project root (REQ-MONO-072a/072c).
func TestStatusFromSubdirectoryUsesProjectRoot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	dir, _ := staleStatusFixture(t)
	sub := filepath.Join(dir, "pkg", "deep")
	must(t, os.MkdirAll(sub, 0o755))
	out := runStatusIn(t, sub)
	if !strings.Contains(out, "2 of 4 COMPLETE") {
		t.Errorf("status from a subdirectory lost the reference view:\n%s", out)
	}
}

// REQ-MONO-072n: status shows a parent COMPLETE only while every child is, and
// says so; the CSV is not rewritten.
func TestStatusDerivesParentFromChildren(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	dir, dbPath := staleStatusFixture(t)
	db, err := database.Load(dbPath)
	must(t, err)
	mk := func(id string, st database.Status, children ...string) {
		r := &database.Requirement{ReqID: id, Category: "C", RequirementText: id, Status: st,
			Priority: database.PriorityHigh, Phase: 1, ValidationMethod: "Child Requirements", Dependencies: database.StringSet{}}
		for _, c := range children {
			r.Dependencies[c] = struct{}{}
		}
		must(t, db.Add(r))
	}
	mk("REQ-P-OK", database.StatusPartial, "REQ-A", "REQ-B")      // derived up
	mk("REQ-P-BAD", database.StatusComplete, "REQ-A", "REQ-GONE") // withdrawn
	must(t, db.Save(dbPath))
	before, _ := os.ReadFile(dbPath)

	out := runStatusIn(t, dir, "--json")
	var got struct {
		Complete   int `json:"complete"`
		References *struct {
			Excluded int      `json:"excluded"`
			Derived  []string `json:"derived"`
			Rows     []struct {
				ReqID string `json:"req_id"`
				Class string `json:"class"`
			} `json:"rows"`
		} `json:"references"`
	}
	must(t, json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &got))
	// A, B and the derived REQ-P-OK are COMPLETE; GONE, NOFN and P-BAD are not.
	if got.Complete != 3 {
		t.Errorf("complete = %d, want 3", got.Complete)
	}
	if got.References == nil || len(got.References.Derived) != 1 || got.References.Derived[0] != "REQ-P-OK" {
		t.Fatalf("references = %+v, want derived [REQ-P-OK]", got.References)
	}
	var withdrawn bool
	for _, r := range got.References.Rows {
		if r.ReqID == "REQ-P-BAD" && r.Class == "derived" {
			withdrawn = true
		}
	}
	if !withdrawn {
		t.Errorf("REQ-P-BAD must be reported with class derived: %+v", got.References.Rows)
	}
	if text := runStatusIn(t, dir); !strings.Contains(text, "derived") || !strings.Contains(text, "REQ-P-OK") {
		t.Errorf("text status does not say which parents are derived:\n%s", text)
	}
	if after, _ := os.ReadFile(dbPath); !bytes.Equal(before, after) {
		t.Error("status rewrote the database")
	}
}
