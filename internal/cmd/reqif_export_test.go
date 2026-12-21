package cmd

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/reqif"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func runReqIFExportCmd(t *testing.T, dir, path string) {
	t.Helper()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(origDir) }()
	if err := reqifExportCmd.RunE(reqifExportCmd, []string{path}); err != nil {
		t.Fatalf("reqif export %s: %v", path, err)
	}
}

func addOriginRow(t *testing.T, dir string) {
	t.Helper()
	db := loadReqIFDB(t, dir)
	req := database.NewRequirement("REQ-LOCAL-001")
	req.Category = "CLI"
	req.RequirementText = "rtmx-origin requirement without an ALM key"
	if err := db.Add(req); err != nil {
		t.Fatal(err)
	}
	if err := db.Save(filepath.Join(dir, ".rtmx", "database.csv")); err != nil {
		t.Fatal(err)
	}
}

func exportedKeys(t *testing.T, path string) map[string]reqif.Object {
	t.Helper()
	doc, err := reqif.ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]reqif.Object{}
	for _, obj := range doc.Objects {
		key := obj.Attr("FOREIGN-ID")
		if key == "" {
			key = obj.Identifier
		}
		out[key] = obj
	}
	return out
}

// TestReqIFExportPreservesImportedGUIDs REQ-MONO-078b AC1.
func TestReqIFExportPreservesImportedGUIDs(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078b")
	dir := setupReqIFProject(t, "")
	runReqIFImportCmd(t, dir, "golden.reqif")
	addOriginRow(t, dir)
	before := loadReqIFDB(t, dir)

	runReqIFExportCmd(t, dir, "roundtrip.reqif")
	keys := exportedKeys(t, filepath.Join(dir, "roundtrip.reqif"))
	for _, req := range before.All() {
		if req.ReqID == "REQ-LOCAL-001" {
			continue
		}
		want := req.Extra["alm_object_id"]
		obj, ok := keys[want]
		if !ok {
			t.Fatalf("export missing unchanged GUID %s; got %v", want, keys)
		}
		if obj.Identifier != want && obj.Attr("FOREIGN-ID") != want {
			t.Fatalf("GUID %s not re-emitted as IDENTIFIER or FOREIGN-ID: %+v", want, obj)
		}
		if obj.Attr("FOREIGN-ID") != want {
			t.Fatalf("GUID %s FOREIGN-ID = %q", want, obj.Attr("FOREIGN-ID"))
		}
	}
	origin, ok := keys["REQ-LOCAL-001"]
	if !ok {
		t.Fatalf("rtmx-origin row missing deterministic identifier; got %v", keys)
	}
	if origin.Identifier == "" {
		t.Fatal("rtmx-origin IDENTIFIER empty")
	}

	runReqIFExportCmd(t, dir, "roundtrip-again.reqif")
	again := exportedKeys(t, filepath.Join(dir, "roundtrip-again.reqif"))
	if again["REQ-LOCAL-001"].Identifier != origin.Identifier {
		t.Fatalf("rtmx-origin identifier not deterministic: %q vs %q", origin.Identifier, again["REQ-LOCAL-001"].Identifier)
	}

	runReqIFImportCmd(t, dir, "roundtrip.reqif")
	after := loadReqIFDB(t, dir)
	if after.Len() != before.Len() {
		t.Fatalf("re-import of export duplicated rows: before=%d after=%d", before.Len(), after.Len())
	}
}

func requireReqIF12(t *testing.T, path string) {
	t.Helper()
	doc, err := reqif.ParseFile(path)
	if err != nil {
		t.Fatalf("%s did not parse as ReqIF: %v", path, err)
	}
	if len(doc.Objects) == 0 {
		t.Fatalf("%s has no SPEC-OBJECT entries", path)
	}
	if filepath.Ext(path) == ".reqifz" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		XMLName xml.Name `xml:"REQ-IF"`
		Header  struct {
			ReqIFHeader struct {
				Identifier string `xml:"IDENTIFIER,attr"`
				Version    string `xml:"REQ-IF-VERSION"`
			} `xml:"REQ-IF-HEADER"`
		} `xml:"THE-HEADER"`
		Content struct {
			Objects []struct {
				Identifier string `xml:"IDENTIFIER,attr"`
			} `xml:"REQ-IF-CONTENT>SPEC-OBJECTS>SPEC-OBJECT"`
		} `xml:"CORE-CONTENT"`
	}
	if err := xml.Unmarshal(data, &root); err != nil {
		t.Fatalf("%s is not well-formed ReqIF XML: %v", path, err)
	}
	if root.XMLName.Local != "REQ-IF" {
		t.Fatalf("root = %s, want REQ-IF", root.XMLName.Local)
	}
	if root.Header.ReqIFHeader.Identifier == "" || root.Header.ReqIFHeader.Version == "" {
		t.Fatalf("REQ-IF-HEADER missing IDENTIFIER or REQ-IF-VERSION: %+v", root.Header.ReqIFHeader)
	}
	if len(root.Content.Objects) == 0 {
		t.Fatal("exported ReqIF has no SPEC-OBJECT elements")
	}
	for _, obj := range root.Content.Objects {
		if obj.Identifier == "" {
			t.Fatal("SPEC-OBJECT missing IDENTIFIER")
		}
	}
}

// TestReqIFExportValidatesAsReqIF12 REQ-MONO-078b AC2.
func TestReqIFExportValidatesAsReqIF12(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078b")
	dir := setupReqIFProject(t, "")
	runReqIFImportCmd(t, dir, "golden.reqif")
	runReqIFExportCmd(t, dir, "out.reqif")
	requireReqIF12(t, filepath.Join(dir, "out.reqif"))
	runReqIFExportCmd(t, dir, "out.reqifz")
	requireReqIF12(t, filepath.Join(dir, "out.reqifz"))
}
