package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-072n: verify --update writes derived parent status. A parent closes
// when every child is COMPLETE and is withdrawn when one is not. Nothing is
// closed from a results file here: the children were already COMPLETE.
func TestVerifyUpdateWritesDerivedParents(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "test_a.py"), []byte("def test_a():\n    pass\n\n\ndef test_b():\n    pass\n"), 0o644))

	db := database.NewDatabase()
	add := func(r database.Requirement) {
		r.Category, r.RequirementText, r.Priority, r.Phase = "C", r.ReqID, database.PriorityHigh, 1
		if r.Dependencies == nil {
			r.Dependencies = database.StringSet{}
		}
		must(t, db.Add(&r))
	}
	child := func(id, fn string, st database.Status) {
		add(database.Requirement{ReqID: id, Status: st, TestModule: "test_a.py", TestFunction: fn})
	}
	child("REQ-PAR-001", "test_a", database.StatusComplete)
	child("REQ-PAR-002", "test_b", database.StatusComplete)
	child("REQ-PAR-003", "test_b", database.StatusPartial)
	add(database.Requirement{ReqID: "REQ-PAR-010", Status: database.StatusPartial, ValidationMethod: "Child Requirements",
		Dependencies: database.StringSet{"REQ-PAR-001": {}, "REQ-PAR-002": {}}})
	add(database.Requirement{ReqID: "REQ-PAR-011", Status: database.StatusComplete, ValidationMethod: "Child Requirements",
		Dependencies: database.StringSet{"REQ-PAR-001": {}, "REQ-PAR-003": {}}})
	dbPath := filepath.Join(dir, ".rtmx", "database.csv")
	must(t, db.Save(dbPath))

	results := `[{"marker":{"req_id":"REQ-PAR-001","test_name":"test_a","test_file":"test_a.py"},"passed":true}]`
	resultsPath := filepath.Join(dir, "results.json")
	must(t, os.WriteFile(resultsPath, []byte(results), 0o644))

	old, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer func() { _ = os.Chdir(old) }()

	// Dry run reports and writes nothing.
	before, _ := os.ReadFile(dbPath)
	cmd := newTestRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"verify", "--results", resultsPath, "--update", "--dry-run"})
	must(t, cmd.Execute())
	if !strings.Contains(buf.String(), "REQ-PAR-010") || !strings.Contains(buf.String(), "derived") {
		t.Errorf("dry run does not report the derived parent:\n%s", buf)
	}
	if after, _ := os.ReadFile(dbPath); !bytes.Equal(before, after) {
		t.Fatal("dry run wrote the database")
	}

	cmd = newTestRootCmd()
	buf = new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"verify", "--results", resultsPath, "--update"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("verify --update: %v\n%s", err, buf)
	}
	got, err := database.Load(dbPath)
	must(t, err)
	if st := got.Get("REQ-PAR-010").Status; st != database.StatusComplete {
		t.Errorf("REQ-PAR-010 = %s, want COMPLETE (every child is)", st)
	}
	if got.Get("REQ-PAR-010").CompletedDate == "" {
		t.Error("derived COMPLETE has no completed date")
	}
	if st := got.Get("REQ-PAR-011").Status; st != database.StatusPartial {
		t.Errorf("REQ-PAR-011 = %s, want PARTIAL (REQ-PAR-003 is not COMPLETE)", st)
	}
	if st := got.Get("REQ-PAR-003").Status; st != database.StatusPartial {
		t.Errorf("REQ-PAR-003 = %s, a derived rule must never close a child", st)
	}
}
