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

// REQ-MONO-072k AC5: backlog uses the same reference view as status.
func TestBacklogIncludesCompleteRowsWithUnresolvedReferences(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072k")

	dir := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "ok_test.go"), []byte("package a\nfunc TestA(t *testing.T) {}\n"), 0o644))

	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f string) {
		must(t, db.Add(&database.Requirement{
			ReqID: id, Category: "C", RequirementText: id, Status: st,
			Priority: database.PriorityP0, Phase: 1, TestModule: m, TestFunction: f,
		}))
	}
	add("REQ-OK", database.StatusComplete, "ok_test.go", "TestA")
	add("REQ-STALE", database.StatusComplete, "gone_test.go", "TestGone")
	add("REQ-NOREF", database.StatusComplete, "", "")
	must(t, db.Save(filepath.Join(dir, ".rtmx", "database.csv")))

	old, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer func() { _ = os.Chdir(old) }()

	root := createBacklogTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"backlog", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("backlog: %v\n%s", err, buf)
	}
	out := buf.String()
	start := strings.Index(out, "{")
	if start < 0 {
		t.Fatalf("no JSON:\n%s", out)
	}
	var got struct {
		CriticalPath []struct {
			ReqID string `json:"req_id"`
		} `json:"critical_path"`
		Remaining []struct {
			ReqID string `json:"req_id"`
		} `json:"remaining"`
	}
	if err := json.Unmarshal([]byte(out[start:]), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	ids := map[string]bool{}
	for _, r := range got.CriticalPath {
		ids[r.ReqID] = true
	}
	for _, r := range got.Remaining {
		ids[r.ReqID] = true
	}
	if ids["REQ-OK"] {
		t.Fatalf("resolved COMPLETE must not appear in backlog: %+v", ids)
	}
	if !ids["REQ-STALE"] || !ids["REQ-NOREF"] {
		t.Fatalf("unresolved COMPLETE rows must appear as incomplete: %+v\n%s", ids, out)
	}
}
