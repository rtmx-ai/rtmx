package test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestHealthRejectsStaleReferencesEndToEnd drives the built rtmx binary: a
// project whose COMPLETE rows cite tests that do not exist is UNHEALTHY, from
// the project root and from a subdirectory, and the JSON names the rows.
// REQ-MONO-072b: health resolves references instead of counting strings.
func TestHealthRejectsStaleReferencesEndToEnd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	bin := buildGoBinary(t, "./cmd/rtmx", "rtmx")

	proj := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(proj, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644))
	must(os.MkdirAll(filepath.Join(proj, ".rtmx"), 0o755))
	must(os.MkdirAll(filepath.Join(proj, "deep", "dir"), 0o755))
	must(os.WriteFile(filepath.Join(proj, "ok_test.go"), []byte("package a\n\nfunc TestOK(t *testing.T) {}\n"), 0o644))

	db := database.NewDatabase()
	add := func(id string, st database.Status, mod, fn string) {
		must(db.Add(&database.Requirement{
			ReqID: id, Category: "C", RequirementText: id, Status: st,
			Priority: database.PriorityHigh, Phase: 1, TestModule: mod, TestFunction: fn,
		}))
	}
	add("REQ-OK-001", database.StatusComplete, "ok_test.go", "TestOK")
	add("REQ-GONE-001", database.StatusComplete, "tests/gone_test.go", "TestGone")
	add("REQ-RENAMED-001", database.StatusComplete, "ok_test.go", "TestRenamedAway")
	add("REQ-LATER-001", database.StatusMissing, "later_test.go", "TestLater")
	must(db.Save(filepath.Join(proj, ".rtmx", "database.csv")))

	for _, dir := range []string{proj, filepath.Join(proj, "deep", "dir")} {
		c := exec.Command(bin, "health", "--json")
		c.Dir = dir
		out, err := c.CombinedOutput()
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 2 {
			t.Fatalf("%s: err = %v, want exit code 2\n%s", dir, err, out)
		}
		var res struct {
			Status string `json:"status"`
			Checks []struct {
				Name    string          `json:"name"`
				Status  string          `json:"status"`
				Details json.RawMessage `json:"details"`
			} `json:"checks"`
			Stats struct {
				References struct {
					Declared        int `json:"declared"`
					Resolved        int `json:"resolved"`
					Planned         int `json:"planned"`
					FileMissing     int `json:"file_missing"`
					FunctionMissing int `json:"function_missing"`
				} `json:"references"`
			} `json:"stats"`
		}
		body := string(out)
		if i := strings.Index(body, "{"); i >= 0 {
			body = body[i:]
		}
		// The command prints a trailing exit-code line after the JSON document.
		if err := json.NewDecoder(strings.NewReader(body)).Decode(&res); err != nil {
			t.Fatalf("%s: health --json is not JSON: %v\n%s", dir, err, out)
		}
		if res.Status != "UNHEALTHY" {
			t.Fatalf("%s: status = %s, want UNHEALTHY", dir, res.Status)
		}
		r := res.Stats.References
		if r.Declared != 4 || r.Resolved != 1 || r.FileMissing != 1 || r.FunctionMissing != 1 || r.Planned != 1 {
			t.Fatalf("%s: references = %+v", dir, r)
		}
		var named string
		for _, ch := range res.Checks {
			if ch.Name == "test_references" {
				if ch.Status != "FAIL" {
					t.Fatalf("%s: test_references = %s, want FAIL", dir, ch.Status)
				}
				named = string(ch.Details)
			}
		}
		var det struct {
			Blocking []string `json:"blocking"`
		}
		if err := json.Unmarshal([]byte(named), &det); err != nil {
			t.Fatalf("%s: details: %v\n%s", dir, err, named)
		}
		if strings.Join(det.Blocking, ",") != "REQ-GONE-001,REQ-RENAMED-001" {
			t.Fatalf("%s: blocking rows = %v, want exactly the two stale COMPLETE rows", dir, det.Blocking)
		}
	}
}
