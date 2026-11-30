package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

type refRow struct {
	id     string
	status database.Status
	module string
	fn     string
}

func refDB(t *testing.T, rows []refRow) *database.Database {
	t.Helper()
	db := database.NewDatabase()
	for _, r := range rows {
		if err := db.Add(&database.Requirement{
			ReqID: r.id, Category: "C", RequirementText: r.id, Status: r.status,
			Priority: database.PriorityMedium, Phase: 1, TestModule: r.module, TestFunction: r.fn,
		}); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func refRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	body := "package a\n\nfunc TestReal(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(root, "real_test.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func healthCheckNamed(t *testing.T, res *HealthResult, name string) HealthCheck {
	t.Helper()
	for _, c := range res.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s check in %+v", name, res.Checks)
	return HealthCheck{}
}

func TestHealthCompleteRowsWithMissingFilesAreUnhealthy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	var rows []refRow
	for i := 0; i < 42; i++ {
		rows = append(rows, refRow{fmt.Sprintf("REQ-S-%03d", i), database.StatusComplete, fmt.Sprintf("tests/gone_%d.py", i), "test_x"})
	}
	res := runHealthChecksFull(refDB(t, rows), config.DefaultConfig(), nil, refRoot(t))
	c := healthCheckNamed(t, res, "test_references")
	if c.Status != CheckFail || !c.IsBlocking {
		t.Fatalf("test_references = %+v, want blocking FAIL", c)
	}
	if res.Status != "UNHEALTHY" || res.ExitCode == 0 {
		t.Fatalf("health = %s exit %d, want UNHEALTHY non-zero", res.Status, res.ExitCode)
	}
}

func TestHealthGVShapedDatabaseDoesNotPassCoverage(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	var rows []refRow
	for i := 0; i < 7; i++ {
		rows = append(rows, refRow{fmt.Sprintf("REQ-R-%02d", i), database.StatusComplete, "real_test.go", "TestReal"})
	}
	for i := 0; i < 6; i++ {
		rows = append(rows, refRow{fmt.Sprintf("REQ-F-%02d", i), database.StatusPartial, "real_test.go", "TestGone"})
	}
	for i := 0; i < 41; i++ {
		rows = append(rows, refRow{fmt.Sprintf("REQ-P-%02d", i), database.StatusMissing, fmt.Sprintf("tests/future_%d_test.go", i), "TestFuture"})
	}
	res := runHealthChecksFull(refDB(t, rows), config.DefaultConfig(), nil, refRoot(t))

	cov := healthCheckNamed(t, res, "test_coverage")
	if cov.Status == CheckPass {
		t.Fatalf("coverage passes on a database where 7 of 54 references resolve: %s", cov.Message)
	}
	for _, want := range []string{"declared 54", "resolved 7", "planned 41", "function_missing 6"} {
		if !strings.Contains(cov.Message+" "+healthCheckNamed(t, res, "test_references").Message, want) {
			t.Fatalf("health output lacks %q:\n%s\n%s", want, cov.Message, healthCheckNamed(t, res, "test_references").Message)
		}
	}
	refs := healthCheckNamed(t, res, "test_references")
	if refs.Status != CheckWarn {
		t.Fatalf("PARTIAL function_missing rows must warn, got %s", refs.Status)
	}
}

func TestHealthFunctionMissingOnCompleteRowNamesTheRequirement(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	db := refDB(t, []refRow{
		{"REQ-OK-001", database.StatusComplete, "real_test.go", "TestReal"},
		{"REQ-BAD-007", database.StatusComplete, "real_test.go", "TestGone"},
	})
	res := runHealthChecksFull(db, config.DefaultConfig(), nil, refRoot(t))
	c := healthCheckNamed(t, res, "test_references")
	if c.Status != CheckFail || !c.IsBlocking {
		t.Fatalf("test_references = %+v, want blocking FAIL", c)
	}
	raw, _ := json.Marshal(c.Details)
	if !strings.Contains(string(raw), "REQ-BAD-007") || strings.Contains(string(raw), "REQ-OK-001") {
		t.Fatalf("details must list exactly the offending rows: %s", raw)
	}
	if !strings.Contains(c.Message, "REQ-BAD-007") {
		t.Fatalf("message should name the row: %s", c.Message)
	}
}

func TestHealthUnknownReferencesWarnNotPass(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	root := refRoot(t)
	if err := os.WriteFile(filepath.Join(root, "spec.cobol"), []byte("X\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := refDB(t, []refRow{{"REQ-U-001", database.StatusComplete, "spec.cobol", "WHATEVER"}})
	c := healthCheckNamed(t, runHealthChecksFull(db, config.DefaultConfig(), nil, root), "test_references")
	if c.Status != CheckWarn || !strings.Contains(c.Message, "unknown 1") {
		t.Fatalf("test_references = %+v, want WARN with unknown 1", c)
	}
}

func TestHealthAllReferencesResolvedPasses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	db := refDB(t, []refRow{
		{"REQ-A-001", database.StatusComplete, "real_test.go", "TestReal"},
		{"REQ-A-002", database.StatusComplete, "real_test.go", "TestReal"},
	})
	res := runHealthChecksFull(db, config.DefaultConfig(), nil, refRoot(t))
	if c := healthCheckNamed(t, res, "test_references"); c.Status != CheckPass {
		t.Fatalf("test_references = %+v", c)
	}
	if c := healthCheckNamed(t, res, "test_coverage"); c.Status != CheckPass {
		t.Fatalf("test_coverage = %+v", c)
	}
}

func TestHealthJSONCarriesReferenceCounts(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072b")

	db := refDB(t, []refRow{
		{"REQ-A-001", database.StatusComplete, "real_test.go", "TestReal"},
		{"REQ-A-002", database.StatusMissing, "future_test.go", "TestFuture"},
	})
	res := runHealthChecksFull(db, config.DefaultConfig(), nil, refRoot(t))
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Stats struct {
			References struct {
				Declared, Resolved, Planned int
			} `json:"references"`
		} `json:"stats"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Stats.References.Declared != 2 || out.Stats.References.Resolved != 1 || out.Stats.References.Planned != 1 {
		t.Fatalf("stats.references = %+v in %s", out.Stats.References, raw)
	}
}
