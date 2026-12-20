package database

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestCSVRoundTripParentIDAndAllocationLevel(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d") // AC1: first-class parent_id and allocation_level columns

	dir := t.TempDir()
	path := filepath.Join(dir, "database.csv")
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id,parent_id,allocation_level\n"
	row := "REQ-SW-001,SOFTWARE,,leaf,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,REQ-SYS-001,SOFTWARE\n"
	if err := os.WriteFile(path, []byte(header+row), 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	req := db.Get("REQ-SW-001")
	if req == nil {
		t.Fatal("missing REQ-SW-001")
	}
	if req.ParentID != "REQ-SYS-001" {
		t.Fatalf("ParentID = %q, want REQ-SYS-001", req.ParentID)
	}
	if req.AllocationLevel != "SOFTWARE" {
		t.Fatalf("AllocationLevel = %q, want SOFTWARE", req.AllocationLevel)
	}
	if _, ok := req.Extra["parent_id"]; ok {
		t.Fatal("parent_id must be first-class, not Extra")
	}

	if err := db.Save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(saved)
	if !strings.Contains(text, "parent_id") || !strings.Contains(text, "allocation_level") {
		t.Fatalf("saved CSV missing hierarchy columns:\n%s", text)
	}

	reloaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	got := reloaded.Get("REQ-SW-001")
	if got.ParentID != "REQ-SYS-001" || got.AllocationLevel != "SOFTWARE" {
		t.Fatalf("reload parent_id=%q allocation_level=%q", got.ParentID, got.AllocationLevel)
	}
}

func TestCSVWithoutHierarchyColumnsStaysCompatible(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d")

	dir := t.TempDir()
	path := filepath.Join(dir, "database.csv")
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id\n"
	row := "REQ-A-001,CAT,,text,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,\n"
	if err := os.WriteFile(path, []byte(header+row), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Save(path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(string(saved), "\n", 2)[0]
	if strings.Contains(first, "parent_id") || strings.Contains(first, "allocation_level") {
		t.Fatalf("21-column database grew hierarchy columns on save: %s", first)
	}
}
