package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// gvShapedFixture models iotactical/gv: 54 rows, 42 of them stale COMPLETE
// references. Half of the stale rows have a marker in a new file; the rest
// have no discoverable test.
func gvShapedFixture(t *testing.T) (dir, dbPath string) {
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

	db := database.NewDatabase()
	add := func(id string, st database.Status, module, fn string) {
		must(db.Add(&database.Requirement{
			ReqID: id, Category: "C", RequirementText: id, Status: st,
			Priority: database.PriorityHigh, Phase: 1, TestModule: module, TestFunction: fn,
			CompletedDate: "2026-01-01",
		}))
	}

	for i := 1; i <= 8; i++ {
		add(fmt.Sprintf("REQ-OK-%02d", i), database.StatusComplete, "ok_test.go", "TestOK")
	}
	for i := 1; i <= 4; i++ {
		add(fmt.Sprintf("REQ-PLAN-%02d", i), database.StatusMissing, "later_test.go", "TestLater")
	}
	for i := 1; i <= 21; i++ {
		id := fmt.Sprintf("REQ-MARK-%02d", i)
		body := fmt.Sprintf("package a\n\nfunc TestMarked%02d(t *testing.T) {\n\trtmx.Req(t, %q)\n}\n", i, id)
		must(os.WriteFile(filepath.Join(dir, fmt.Sprintf("marked_%02d_test.go", i)), []byte(body), 0o644))
		add(id, database.StatusComplete, "gone_test.go", "TestGone")
	}
	for i := 1; i <= 21; i++ {
		add(fmt.Sprintf("REQ-GONE-%02d", i), database.StatusComplete, "gone_test.go", "TestNowhere")
	}

	dbPath = filepath.Join(dir, ".rtmx", "database.csv")
	must(db.Save(dbPath))
	if db.Len() != 54 {
		t.Fatalf("fixture rows = %d, want 54", db.Len())
	}
	return dir, dbPath
}

func TestAuditRefsFixGvFixtureRebindsMarkersAndDemotesTheRest(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, dbPath := gvShapedFixture(t)
	before, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	stale := 0
	for _, req := range before.All() {
		if req.Status == database.StatusComplete && req.TestModule == "gone_test.go" {
			stale++
		}
	}
	if stale != 42 {
		t.Fatalf("stale COMPLETE rows = %d, want 42", stale)
	}

	out, err := runAudit2(t, dir, "", "--fix", "--yes")
	if err != nil {
		t.Fatalf("fix: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Rebound") || !strings.Contains(out, "Demoted") {
		t.Fatalf("fix output lacks rebound/demoted sections:\n%s", out)
	}

	after, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.Len() != 54 {
		t.Fatalf("rows after fix = %d, want 54", after.Len())
	}
	for i := 1; i <= 21; i++ {
		id := fmt.Sprintf("REQ-MARK-%02d", i)
		got := after.Get(id)
		wantModule := fmt.Sprintf("marked_%02d_test.go", i)
		wantFn := fmt.Sprintf("TestMarked%02d", i)
		if got.TestModule != wantModule || got.TestFunction != wantFn || got.Status != database.StatusComplete {
			t.Errorf("%s = %+v, want rebound to %s::%s and still COMPLETE", id, got, wantModule, wantFn)
		}
	}
	for i := 1; i <= 21; i++ {
		id := fmt.Sprintf("REQ-GONE-%02d", i)
		got := after.Get(id)
		if got.Status != database.StatusPartial || got.CompletedDate != "" || !strings.Contains(got.Notes, "stale_test_reference") {
			t.Errorf("%s = %+v, want demoted PARTIAL with stale_test_reference", id, got)
		}
	}
	for i := 1; i <= 8; i++ {
		got := after.Get(fmt.Sprintf("REQ-OK-%02d", i))
		if got.Status != database.StatusComplete || got.TestModule != "ok_test.go" {
			t.Errorf("resolved row changed: %+v", got)
		}
	}
	for i := 1; i <= 4; i++ {
		got := after.Get(fmt.Sprintf("REQ-PLAN-%02d", i))
		if got.Status != database.StatusMissing || got.TestModule != "later_test.go" {
			t.Errorf("planned row changed: %+v", got)
		}
	}
}

func TestAuditRefsFixGvFixtureBacksUpThenSecondRunIsNoOp(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, dbPath := gvShapedFixture(t)
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runAudit2(t, dir, "", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, ".rtmx", "backups", "database.csv.*"))
	if len(backups) != 1 {
		t.Fatalf("backups = %v, want 1", backups)
	}
	got, err := os.ReadFile(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, before) {
		t.Fatal("backup does not match the pre-fix database")
	}

	afterFirst, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runAudit2(t, dir, "", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}
	afterSecond, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterFirst, afterSecond) {
		t.Fatal("second run changed the database")
	}
	backups, _ = filepath.Glob(filepath.Join(dir, ".rtmx", "backups", "database.csv.*"))
	if len(backups) != 1 {
		t.Fatalf("second run wrote another backup: %v", backups)
	}
}

func TestAuditRefsFixGvFixtureNeverDeletesRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, dbPath := gvShapedFixture(t)
	before, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, req := range before.All() {
		ids[req.ReqID] = true
	}
	if _, err := runAudit2(t, dir, "", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}
	after, err := database.Load(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if after.Len() != before.Len() {
		t.Fatalf("rows = %d, want %d (never delete)", after.Len(), before.Len())
	}
	for id := range ids {
		if after.Get(id) == nil {
			t.Errorf("row %s was removed", id)
		}
	}
}

func healthRefsCheck(t *testing.T, dir string) HealthCheck {
	t.Helper()
	out, err := runHealthIn(t, dir, "--json")
	if err != nil && exitCode(err) < 0 {
		t.Fatalf("health --json: %v\n%s", err, out)
	}
	var result HealthResult
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &result); err != nil {
		t.Fatalf("health JSON: %v\n%s", err, out)
	}
	return healthCheckNamed(t, &result, "test_references")
}

func TestAuditRefsFixGvFixtureLeavesHealthWithoutBlockingRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072h")

	dir, _ := gvShapedFixture(t)
	before := healthRefsCheck(t, dir)
	if before.Status != CheckFail || !before.IsBlocking {
		t.Fatalf("pre-fix test_references = %+v, want blocking FAIL", before)
	}

	if _, err := runAudit2(t, dir, "", "--fix", "--yes"); err != nil {
		t.Fatal(err)
	}

	after := healthRefsCheck(t, dir)
	if after.Status == CheckFail || after.IsBlocking {
		t.Fatalf("post-fix test_references = %+v, want pass or human-action warnings", after)
	}
	raw, err := json.Marshal(after.Details)
	if err != nil {
		t.Fatal(err)
	}
	var details struct {
		Blocking []string `json:"blocking"`
		Warning  []string `json:"warning"`
	}
	if err := json.Unmarshal(raw, &details); err != nil {
		t.Fatal(err)
	}
	if len(details.Blocking) != 0 {
		t.Fatalf("blocking rows remain after fix: %v", details.Blocking)
	}
	for _, id := range details.Warning {
		if !strings.HasPrefix(id, "REQ-GONE-") {
			t.Errorf("health listed %s, want only human-action demoted rows", id)
		}
	}
	if after.Status == CheckWarn && len(details.Warning) != 21 {
		t.Fatalf("human-action warnings = %v, want the 21 demoted rows", details.Warning)
	}
}
