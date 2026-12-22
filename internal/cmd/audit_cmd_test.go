package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// auditFixture is a project with: one resolved row, one COMPLETE row whose
// test moved (marker present), one COMPLETE row with no test anywhere, one
// planned row.
func auditFixture(t *testing.T) (dir, dbPath string) {
	t.Helper()
	dir = t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644))
	must(os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "ok_test.go"), []byte("package a\n\nfunc TestOK(t *testing.T) {}\n"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "moved_test.go"), []byte("package a\n\nfunc TestMovedHere(t *testing.T) {\n\trtmx.Req(t, \"REQ-MOVED\")\n}\n"), 0o644))
	db := database.NewDatabase()
	add := func(id string, st database.Status, m, f string) {
		must(db.Add(&database.Requirement{ReqID: id, Category: "C", RequirementText: id, Status: st,
			Priority: database.PriorityHigh, Phase: 1, TestModule: m, TestFunction: f, CompletedDate: "2026-01-01"}))
	}
	add("REQ-OK", database.StatusComplete, "ok_test.go", "TestOK")
	add("REQ-MOVED", database.StatusComplete, "old_test.go", "TestOld")
	add("REQ-GONE", database.StatusComplete, "old_test.go", "TestNowhere")
	add("REQ-LATER", database.StatusMissing, "later_test.go", "TestLater")
	dbPath = filepath.Join(dir, ".rtmx", "database.csv")
	must(db.Save(dbPath))
	return dir, dbPath
}

func runAudit2(t *testing.T, dir, stdin string, args ...string) (string, error) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	root := newTestRootCmd()
	root.AddCommand(newAuditCmd())
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(append([]string{"audit", "refs"}, args...))
	err := root.Execute()
	return buf.String(), err
}

func exitCode(err error) int {
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	if err == nil {
		return 0
	}
	return -1
}

func TestAuditRefsExitsNonZeroWhenCompleteRowIsStale(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	dir, _ := auditFixture(t)
	out, err := runAudit2(t, dir, "")
	if exitCode(err) != 1 {
		t.Fatalf("exit = %d (%v), want 1\n%s", exitCode(err), err, out)
	}
	for _, id := range []string{"REQ-MOVED", "REQ-GONE"} {
		if !strings.Contains(out, id) {
			t.Errorf("output lacks %s:\n%s", id, out)
		}
	}
}

func TestAuditRefsThousandRowsFinishUnderOneSecondOffline(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok_test.go"), []byte("package a\nfunc TestOK(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := database.NewDatabase()
	for i := 0; i < 1000; i++ {
		if err := db.Add(&database.Requirement{
			ReqID: fmt.Sprintf("REQ-%04d", i), Category: "C", RequirementText: "row",
			Status: database.StatusComplete, Priority: database.PriorityHigh, Phase: 1,
			TestModule: "ok_test.go", TestFunction: "TestOK",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Save(filepath.Join(dir, ".rtmx", "database.csv")); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")
	start := time.Now()
	out, err := runAudit2(t, dir, "")
	elapsed := time.Since(start)
	if exitCode(err) != 0 {
		t.Fatalf("exit = %d (%v)\n%s", exitCode(err), err, out)
	}
	if elapsed >= time.Second {
		t.Fatalf("audit refs on 1000 rows took %s, want under 1s", elapsed)
	}
}

func TestAuditRefsExitsZeroWhenClean(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "ok_test.go"), []byte("package a\nfunc TestOK(t *testing.T) {}\n"), 0o644)
	db := database.NewDatabase()
	_ = db.Add(&database.Requirement{ReqID: "REQ-OK", Category: "C", RequirementText: "x", Status: database.StatusComplete,
		Priority: database.PriorityHigh, Phase: 1, TestModule: "ok_test.go", TestFunction: "TestOK"})
	_ = db.Save(filepath.Join(dir, ".rtmx", "database.csv"))
	if out, err := runAudit2(t, dir, ""); exitCode(err) != 0 {
		t.Fatalf("exit = %d (%v)\n%s", exitCode(err), err, out)
	}
}

func TestAuditRefsJSONIsStable(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	dir, _ := auditFixture(t)
	out, _ := runAudit2(t, dir, "", "--json")
	var doc struct {
		Summary  map[string]interface{}   `json:"summary"`
		Blocking []string                 `json:"blocking"`
		Findings []map[string]interface{} `json:"findings"`
	}
	i := strings.Index(out, "{")
	if i < 0 || json.NewDecoder(strings.NewReader(out[i:])).Decode(&doc) != nil {
		t.Fatalf("not JSON:\n%s", out)
	}
	if strings.Join(doc.Blocking, ",") != "REQ-GONE,REQ-MOVED" {
		t.Fatalf("blocking = %v", doc.Blocking)
	}
	for _, k := range []string{"declared", "resolved", "planned", "file_missing", "function_missing", "unknown"} {
		if _, ok := doc.Summary[k]; !ok {
			t.Errorf("summary lacks %q: %v", k, doc.Summary)
		}
	}
	if len(doc.Findings) == 0 || doc.Findings[0]["req_id"] == nil || doc.Findings[0]["class"] == nil {
		t.Fatalf("findings shape: %v", doc.Findings)
	}
}

func TestAuditRefsFixRebindsDemotesBacksUpAndNeverDeletes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, dbPath := auditFixture(t)
	before, _ := os.ReadFile(dbPath)
	out, err := runAudit2(t, dir, "", "--fix", "--yes")
	if err != nil {
		t.Fatalf("fix: %v\n%s", err, out)
	}
	db, _ := database.Load(dbPath)
	if db.Len() != 4 {
		t.Fatalf("rows = %d, want 4 (never delete)", db.Len())
	}
	if m := db.Get("REQ-MOVED"); m.TestModule != "moved_test.go" || m.TestFunction != "TestMovedHere" || m.Status != database.StatusComplete {
		t.Fatalf("REQ-MOVED = %+v", m)
	}
	if g := db.Get("REQ-GONE"); g.Status != database.StatusPartial || g.CompletedDate != "" {
		t.Fatalf("REQ-GONE = %+v", g)
	}
	if l := db.Get("REQ-LATER"); l.Status != database.StatusMissing || l.TestModule != "later_test.go" {
		t.Fatalf("planned row was touched: %+v", l)
	}
	for _, s := range []string{"Rebound", "Demoted"} {
		if !strings.Contains(out, s) {
			t.Errorf("output lacks %q section:\n%s", s, out)
		}
	}
	// Backup holds the pre-fix bytes.
	backups, _ := filepath.Glob(filepath.Join(dir, ".rtmx", "backups", "database.csv.*"))
	if len(backups) != 1 {
		t.Fatalf("backups = %v, want 1", backups)
	}
	if got, _ := os.ReadFile(backups[0]); !bytes.Equal(got, before) {
		t.Fatal("backup does not match the pre-fix database")
	}
}

func TestAuditRefsFixIsIdempotent(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, dbPath := auditFixture(t)
	if _, err := runAudit2(t, dir, "", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}
	after1, _ := os.ReadFile(dbPath)
	out, err := runAudit2(t, dir, "", "--fix", "--yes")
	if err != nil {
		t.Fatalf("second run: %v\n%s", err, out)
	}
	after2, _ := os.ReadFile(dbPath)
	if !bytes.Equal(after1, after2) {
		t.Fatal("second run changed the database")
	}
	if backups, _ := filepath.Glob(filepath.Join(dir, ".rtmx", "backups", "*")); len(backups) != 1 {
		t.Fatalf("second run wrote another backup: %v", backups)
	}
}

func TestAuditRefsFixNeedsConfirmation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, dbPath := auditFixture(t)
	before, _ := os.ReadFile(dbPath)

	// No --yes and nothing on stdin: plan is shown, nothing applied.
	out, _ := runAudit2(t, dir, "", "--fix")
	if got, _ := os.ReadFile(dbPath); !bytes.Equal(got, before) {
		t.Fatalf("applied without confirmation:\n%s", out)
	}
	// Declined interactively.
	if _, _ = runAudit2(t, dir, "n\n", "--fix"); !bytes.Equal(mustRead(t, dbPath), before) {
		t.Fatal("applied after the user declined")
	}
	// --dry-run never applies, even with --yes.
	if _, _ = runAudit2(t, dir, "", "--fix", "--yes", "--dry-run"); !bytes.Equal(mustRead(t, dbPath), before) {
		t.Fatal("--dry-run modified the database")
	}
	// Accepted interactively.
	if _, err := runAudit2(t, dir, "y\n", "--fix"); err != nil && exitCode(err) != 1 {
		t.Fatal(err)
	}
	if bytes.Equal(mustRead(t, dbPath), before) {
		t.Fatal("confirmed fix was not applied")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAuditRefsFromSubdirectoryMatchesRoot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	dir, _ := auditFixture(t)
	sub := filepath.Join(dir, "deep")
	_ = os.MkdirAll(sub, 0o755)
	rootOut, _ := runAudit2(t, dir, "", "--json")
	subOut, _ := runAudit2(t, sub, "", "--json")
	if rootOut != subOut {
		t.Fatalf("results differ by directory:\nroot: %s\nsub: %s", rootOut, subOut)
	}
}

// REQ-MONO-072m: --demote-unverified demotes COMPLETE rows without a verifying
// reference and touches nothing else, even when a marker could rebind them.
func TestAuditRefsDemoteUnverifiedOnlyDemotes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072m")

	dir, dbPath := auditFixture(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Add a marker-backed row with no test reference, and a manual row.
	must(os.WriteFile(filepath.Join(dir, "marked_test.go"), []byte("package a\n\nfunc TestMarked(t *testing.T) {\n\trtmx.Req(t, \"REQ-MANUAL-MARKED\")\n}\n"), 0o644))
	db, err := database.Load(dbPath)
	must(err)
	must(db.Add(&database.Requirement{ReqID: "REQ-MANUAL-MARKED", Category: "C", RequirementText: "m", Status: database.StatusComplete, Priority: database.PriorityHigh, Phase: 1, CompletedDate: "2026-01-01"}))
	must(db.Add(&database.Requirement{ReqID: "REQ-MANUAL-NOREF", Category: "C", RequirementText: "m", Status: database.StatusComplete, Priority: database.PriorityHigh, Phase: 1, CompletedDate: "2026-01-01"}))
	must(db.Save(dbPath))

	if _, err := runAudit2(t, dir, "", "--fix", "--demote-unverified", "--yes"); err != nil && exitCode(err) != 1 {
		t.Fatal(err)
	}
	after, err := database.Load(dbPath)
	must(err)
	if got := after.Get("REQ-MANUAL-NOREF"); got.Status != database.StatusPartial || !strings.Contains(got.Notes, "unverified_completion") {
		t.Errorf("no-reference row = %+v, want demoted with provenance", got)
	}
	if got := after.Get("REQ-MANUAL-MARKED"); got.Status != database.StatusPartial || got.TestModule != "" {
		t.Errorf("marker-backed row = %+v, must not be rebound or left COMPLETE by this mode", got)
	}
	// The stale file-missing row is not this migration's business.
	if got := after.Get("REQ-GONE"); got.Status != database.StatusComplete || got.TestModule != "old_test.go" {
		t.Errorf("file-missing row = %+v, must be untouched by --demote-unverified", got)
	}
}

// REQ-MONO-072m: --bind-unverified binds a marker-backed test to a demoted row and
// leaves it PARTIAL; combining it with --demote-unverified is rejected.
func TestAuditRefsBindUnverifiedBindsButNeverCloses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072m")

	dir, dbPath := auditFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "marked_test.go"), []byte("package a\n\nfunc TestMarked(t *testing.T) {\n\trtmx.Req(t, \"REQ-MANUAL-MARKED\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Add(&database.Requirement{ReqID: "REQ-MANUAL-MARKED", Category: "C", RequirementText: "m", Status: database.StatusPartial, Priority: database.PriorityHigh, Phase: 1,
		Notes: "unverified_completion: demoted to PARTIAL on 2026-11-29; no test reference"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(dbPath); err != nil {
		t.Fatal(err)
	}

	if _, err := runAudit2(t, dir, "", "--fix", "--demote-unverified", "--bind-unverified", "--yes"); err == nil {
		t.Fatal("combining the two narrow modes must fail")
	}
	if _, err := runAudit2(t, dir, "", "--fix", "--bind-unverified", "--yes"); err != nil && exitCode(err) != 1 {
		t.Fatal(err)
	}
	after, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	got := after.Get("REQ-MANUAL-MARKED")
	if got.Status != database.StatusPartial || got.TestModule != "marked_test.go" || got.TestFunction != "TestMarked" {
		t.Errorf("row = %+v, want bound to marked_test.go::TestMarked and still PARTIAL", got)
	}
	if gone := after.Get("REQ-GONE"); gone.Status != database.StatusComplete || gone.TestModule != "old_test.go" {
		t.Errorf("file-missing row = %+v, must be untouched by --bind-unverified", gone)
	}
}
