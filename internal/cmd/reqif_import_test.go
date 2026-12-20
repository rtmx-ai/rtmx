package cmd

import (
	"archive/zip"
	"encoding/csv"
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func reqifFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("testdata", "reqif", name)
	if _, err := os.Stat(src); err != nil {
		t.Fatal(err)
	}
	return src
}

func setupReqIFProject(t *testing.T, yamlExtra string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := "rtmx:\n  database: .rtmx/database.csv\n  requirements_dir: docs/requirements\n" + yamlExtra
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reqifFixture(t, "golden.reqif"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "golden.reqif"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeReqIFZip(t *testing.T, dir string) string {
	t.Helper()
	src := filepath.Join(dir, "golden.reqif")
	dst := filepath.Join(dir, "golden.reqifz")
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(out)
	w, err := zw.Create("golden.reqif")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return dst
}

func runReqIFImportCmd(t *testing.T, dir, path string) {
	t.Helper()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origDir) }()
	if err := reqifImportCmd.RunE(reqifImportCmd, []string{path}); err != nil {
		t.Fatalf("reqif import %s: %v", path, err)
	}
}

func loadReqIFDB(t *testing.T, dir string) *database.Database {
	t.Helper()
	db, err := database.Load(filepath.Join(dir, ".rtmx", "database.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func reqIDs(db *database.Database) []string {
	var ids []string
	for _, req := range db.All() {
		ids = append(ids, req.ReqID)
	}
	return ids
}

// TestReqIFImportGoldenFixture REQ-MONO-078a AC1.
func TestReqIFImportGoldenFixture(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078a")
	dir := setupReqIFProject(t, "")
	runReqIFImportCmd(t, dir, "golden.reqif")
	db := loadReqIFDB(t, dir)
	if db.Len() == 0 {
		t.Fatal("expected imported ReqIF SPEC-OBJECTs in the RTM")
	}

	zipDir := setupReqIFProject(t, "")
	writeReqIFZip(t, zipDir)
	runReqIFImportCmd(t, zipDir, "golden.reqifz")
	if loadReqIFDB(t, zipDir).Len() == 0 {
		t.Fatal("expected .reqifz import to write RTM rows")
	}
}

// TestReqIFReimportUpdatesInPlace REQ-MONO-078a AC1.
func TestReqIFReimportUpdatesInPlace(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078a")
	dir := setupReqIFProject(t, "")
	runReqIFImportCmd(t, dir, "golden.reqif")
	first := loadReqIFDB(t, dir)
	firstIDs := reqIDs(first)
	if len(firstIDs) == 0 {
		t.Fatal("first import wrote no rows")
	}

	updated := `<?xml version="1.0" encoding="UTF-8"?>
<REQ-IF xmlns="http://www.omg.org/spec/ReqIF/20110401/reqif.xsd">
  <CORE-CONTENT>
    <REQ-IF-CONTENT>
      <SPEC-TYPES>
        <SPEC-OBJECT-TYPE IDENTIFIER="sot-req" LONG-NAME="Requirement">
          <SPEC-ATTRIBUTES>
            <ATTRIBUTE-DEFINITION-STRING IDENTIFIER="ad-foreign" LONG-NAME="FOREIGN-ID"/>
            <ATTRIBUTE-DEFINITION-STRING IDENTIFIER="ad-text" LONG-NAME="ReqIF.Text"/>
          </SPEC-ATTRIBUTES>
        </SPEC-OBJECT-TYPE>
      </SPEC-TYPES>
      <SPEC-OBJECTS>
        <SPEC-OBJECT IDENTIFIER="obj-parent" LONG-NAME="Parent requirement">
          <VALUES>
            <ATTRIBUTE-VALUE-STRING THE-VALUE="REQ-AUTH-001">
              <DEFINITION><ATTRIBUTE-DEFINITION-STRING-REF>ad-foreign</ATTRIBUTE-DEFINITION-STRING-REF></DEFINITION>
            </ATTRIBUTE-VALUE-STRING>
            <ATTRIBUTE-VALUE-STRING THE-VALUE="Updated parent text after re-import.">
              <DEFINITION><ATTRIBUTE-DEFINITION-STRING-REF>ad-text</ATTRIBUTE-DEFINITION-STRING-REF></DEFINITION>
            </ATTRIBUTE-VALUE-STRING>
          </VALUES>
        </SPEC-OBJECT>
      </SPEC-OBJECTS>
    </REQ-IF-CONTENT>
  </CORE-CONTENT>
</REQ-IF>
`
	if err := os.WriteFile(filepath.Join(dir, "update.reqif"), []byte(updated), 0o644); err != nil {
		t.Fatal(err)
	}
	runReqIFImportCmd(t, dir, "update.reqif")
	second := loadReqIFDB(t, dir)
	if second.Len() != first.Len() {
		t.Fatalf("re-import minted extra rows: first=%d second=%d", first.Len(), second.Len())
	}
	found := false
	for _, req := range second.All() {
		if req.Extra["alm_object_id"] == "REQ-AUTH-001" {
			found = true
			if req.RequirementText != "Updated parent text after re-import." {
				t.Fatalf("re-import did not update text in place: %q", req.RequirementText)
			}
		}
	}
	if !found {
		t.Fatal("re-import lost alm_object_id REQ-AUTH-001")
	}
}

func findByALM(t *testing.T, db *database.Database, key string) *database.Requirement {
	t.Helper()
	for _, req := range db.All() {
		if req.Extra["alm_object_id"] == key {
			return req
		}
	}
	t.Fatalf("no row with alm_object_id %q", key)
	return nil
}

// TestReqIFImportStableALMKeyAndExternalID REQ-MONO-078a AC2.
func TestReqIFImportStableALMKeyAndExternalID(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078a")
	dir := setupReqIFProject(t, "  reqif_stable_attribute: Stable-Key\n")
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id\n"
	row := "REQ-AUTH-001,AUTH,,Existing auth requirement,,,,,MISSING,HIGH,1,,,,,,,,,,github:42\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "database.csv"), []byte(header+row), 0o644); err != nil {
		t.Fatal(err)
	}

	runReqIFImportCmd(t, dir, "golden.reqif")
	db := loadReqIFDB(t, dir)

	parent := findByALM(t, db, "REQ-AUTH-001")
	if parent.ReqID != "REQ-AUTH-001" {
		t.Fatalf("FOREIGN-ID row req_id = %s", parent.ReqID)
	}
	if parent.ExternalID != "github:42" {
		t.Fatalf("external_id clobbered: %q", parent.ExternalID)
	}

	configured := findByALM(t, db, "CFG-STABLE-9")
	if configured.Extra["alm_object_id"] != "CFG-STABLE-9" {
		t.Fatalf("configured attribute not used: %+v", configured.Extra)
	}

	ident := findByALM(t, db, "obj-ident-only")
	if ident.Extra["alm_object_id"] != "obj-ident-only" {
		t.Fatalf("IDENTIFIER fallback missing: %+v", ident.Extra)
	}
}

// TestReqIFImportTypedLinksAndHierarchy REQ-MONO-078a AC3.
func TestReqIFImportTypedLinksAndHierarchy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078a")
	dir := setupReqIFProject(t, "")
	runReqIFImportCmd(t, dir, "golden.reqif")
	db := loadReqIFDB(t, dir)
	parent := findByALM(t, db, "REQ-AUTH-001")
	child := findByALM(t, db, "REQ-AUTH-002")
	if child.Extra["parent_id"] != parent.ReqID {
		t.Fatalf("SPEC-HIERARCHY parent_id = %q, want %s", child.Extra["parent_id"], parent.ReqID)
	}
	if child.Dependencies.Contains(parent.ReqID) || parent.Dependencies.Contains(child.ReqID) {
		t.Fatal("SPEC-HIERARCHY must not become Child Requirements dependencies")
	}

	f, err := os.Open(filepath.Join(dir, ".rtmx", "reqif_links.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	foundTyped := false
	for _, row := range rows[1:] {
		if len(row) < 3 {
			continue
		}
		if row[2] == "SPEC-HIERARCHY" {
			t.Fatal("SPEC-HIERARCHY must use parent_id, not typed links")
		}
		if row[2] == "satisfies" && row[0] == child.ReqID && row[1] == parent.ReqID {
			foundTyped = true
		}
		if child.Dependencies.Contains(row[0]) || child.Dependencies.Contains(row[1]) {
			t.Fatalf("typed link leaked into dependencies: %v", row)
		}
	}
	if !foundTyped {
		t.Fatalf("expected satisfies typed link, got %v", rows)
	}
}
