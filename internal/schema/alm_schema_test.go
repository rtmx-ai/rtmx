package schema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestALMSchemaDocumentsParentIDAndAllocationLevel(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d") // AC1: schema/plugin documents parent_id and allocation_level

	s := Get("alm")
	if s == nil {
		t.Fatal("alm schema is not registered")
	}
	if !s.HasColumn("parent_id") {
		t.Fatal("alm schema missing parent_id")
	}
	if !s.HasColumn("allocation_level") {
		t.Fatal("alm schema missing allocation_level")
	}
	var alloc *Column
	for i := range s.Columns {
		if s.Columns[i].Name == "allocation_level" {
			alloc = &s.Columns[i]
			break
		}
	}
	if alloc == nil || alloc.Type != TypeEnum {
		t.Fatal("allocation_level must be an enum column")
	}
	want := []string{"SYSTEM", "SUBSYSTEM", "SOFTWARE", "TEST"}
	if len(alloc.EnumValues) != len(want) {
		t.Fatalf("allocation_level enum = %v, want %v", alloc.EnumValues, want)
	}
	for i, v := range want {
		if alloc.EnumValues[i] != v {
			t.Fatalf("allocation_level enum = %v, want %v", alloc.EnumValues, want)
		}
	}

	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "schema.md"))
	if err != nil {
		t.Fatalf("read docs/schema.md: %v", err)
	}
	body := string(doc)
	for _, needle := range []string{"parent_id", "allocation_level", "SYSTEM", "SUBSYSTEM", "SOFTWARE", "TEST"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("docs/schema.md missing %q", needle)
		}
	}
}
