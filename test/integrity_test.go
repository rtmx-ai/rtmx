package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestIntegrityFramework validates that the integrity design document
// exists and covers all required enforcement mechanisms.
// REQ-INT-001: Database integrity framework
func TestIntegrityFramework(t *testing.T) {
	rtmx.Req(t, "REQ-INT-001")

	wd, _ := os.Getwd()
	projectRoot := filepath.Dir(wd)
	if _, err := os.Stat(filepath.Join(projectRoot, "cmd/rtmx")); err != nil {
		projectRoot = wd
	}

	designPath := filepath.Join(projectRoot, "docs", "INTEGRITY_DESIGN.md")
	content, err := os.ReadFile(designPath)
	if err != nil {
		t.Fatalf("Design document not found at %s: %v", designPath, err)
	}
	doc := string(content)

	t.Run("analyzes_all_enforcement_mechanisms", func(t *testing.T) {
		mechanisms := []string{
			"file permissions",
			"remote attestation",
			"branch protection",
			"confirmation",
			"hardware token",
			"proof-of-verification",
		}
		for _, m := range mechanisms {
			if !strings.Contains(strings.ToLower(doc), strings.ToLower(m)) {
				t.Errorf("Design document must analyze enforcement mechanism: %s", m)
			}
		}
	})

	t.Run("defines_trust_models", func(t *testing.T) {
		models := []string{"self", "team", "delegated", "web-of-trust"}
		for _, m := range models {
			if !strings.Contains(doc, m) {
				t.Errorf("Design document must define trust model: %s", m)
			}
		}
	})

	t.Run("addresses_deployment_constraints", func(t *testing.T) {
		constraints := []string{"sudo", "offline", "air-gapped", "cross-platform"}
		for _, c := range constraints {
			if !strings.Contains(strings.ToLower(doc), strings.ToLower(c)) {
				t.Errorf("Design document must address deployment constraint: %s", c)
			}
		}
	})

	t.Run("provides_migration_path", func(t *testing.T) {
		if !strings.Contains(doc, "Migration") {
			t.Error("Design document must include migration path")
		}
	})

	t.Run("includes_adversarial_analysis", func(t *testing.T) {
		if !strings.Contains(doc, "Adversarial") || !strings.Contains(doc, "Attack") {
			t.Error("Design document must include adversarial analysis")
		}
	})

	t.Run("chooses_implementation_approach", func(t *testing.T) {
		if !strings.Contains(doc, "Chosen") {
			t.Error("Design document must specify chosen enforcement approach")
		}
	})
}

// TestStaleTestReferences validates that test_module and test_function
// references are resolved, not merely present: files must exist and functions
// must be defined, checked with the same resolver `rtmx health` uses.
// REQ-INT-004: Stale test reference lint
func TestStaleTestReferences(t *testing.T) {
	rtmx.Req(t, "REQ-INT-004")

	// Fixture project: the guarantee every user's database gets, independent
	// of rtmx's own repository.
	t.Run("fixture_project_stale_references_are_found", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "ok_test.go"), []byte("package a\n\nfunc TestOK(t *testing.T) {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		db := database.NewDatabase()
		add := func(id string, st database.Status, mod, fn string) {
			if err := db.Add(&database.Requirement{ReqID: id, Status: st, TestModule: mod, TestFunction: fn}); err != nil {
				t.Fatal(err)
			}
		}
		add("REQ-F-1", database.StatusComplete, "ok_test.go", "TestOK")
		add("REQ-F-2", database.StatusComplete, "gone_test.go", "TestOK")
		add("REQ-F-3", database.StatusComplete, "ok_test.go", "TestRenamedAway")
		add("REQ-F-4", database.StatusMissing, "future_test.go", "TestLater")

		sum := refs.Resolver{Root: root}.Summarize(db)
		if sum.Resolved != 1 || sum.FileMissing != 1 || sum.FunctionMissing != 1 || sum.Planned != 1 {
			t.Fatalf("summary = %+v, want 1 resolved, 1 file_missing, 1 function_missing, 1 planned", sum)
		}
	})

	// rtmx's own database: no COMPLETE row may point at a file or function
	// that does not exist.
	t.Run("own_database_has_no_stale_complete_rows", func(t *testing.T) {
		wd, _ := os.Getwd()
		projectRoot := filepath.Dir(wd)
		if _, err := os.Stat(filepath.Join(projectRoot, "cmd/rtmx")); err != nil {
			projectRoot = wd
		}
		db, err := database.Load(filepath.Join(projectRoot, ".rtmx", "database.csv"))
		if err != nil {
			t.Fatalf("failed to load database: %v", err)
		}
		var stale []string
		for _, f := range (refs.Resolver{Root: projectRoot}).Summarize(db).Findings {
			if f.Status == database.StatusComplete && (f.Class == refs.ClassFileMissing || f.Class == refs.ClassFunctionMissing) {
				stale = append(stale, f.ReqID+" -> "+f.Module+"::"+f.Function+" ("+f.Detail+")")
			}
		}
		if len(stale) > 0 {
			t.Errorf("%d COMPLETE requirements reference tests that do not exist:\n  %s", len(stale), strings.Join(stale, "\n  "))
		}
	})
}
