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

// REQ-MONO-072k AC5: next uses the same reference view as status.
func TestNextSurfacesCompleteRowsWithUnresolvedReferences(t *testing.T) {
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
	must(t, db.Save(filepath.Join(dir, ".rtmx", "database.csv")))

	old, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer func() { _ = os.Chdir(old) }()

	cmd := createNextTestCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs([]string{"next", "--one", "--json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("next: %v\n%s", err, buf)
	}
	out := buf.String()
	start := strings.Index(out, "{")
	if start < 0 {
		t.Fatalf("no JSON:\n%s", out)
	}
	var got struct {
		ReqID string `json:"req_id"`
	}
	if err := json.Unmarshal([]byte(out[start:]), &got); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if got.ReqID != "REQ-STALE" {
		t.Fatalf("next --one = %q, want REQ-STALE (unresolved COMPLETE demoted into the backlog)", got.ReqID)
	}
}
