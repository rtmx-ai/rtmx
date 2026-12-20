package csvmerge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

const header = "req_id,category,requirement_text\n"

func writeCSV(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestDisjointReqIDAddsMergeCleanly covers REQ-MONO-079a AC1.
func TestDisjointReqIDAddsMergeCleanly(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	base := writeCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Shared base row\n")
	ours := writeCSV(t, dir, "ours.csv", header+"REQ-A-001,SW,Shared base row\nREQ-A-002,SW,Added on ours\n")
	theirs := writeCSV(t, dir, "theirs.csv", header+"REQ-A-001,SW,Shared base row\nREQ-A-003,SW,Added on theirs\n")

	got, err := MergeFiles(base, ours, theirs)
	if err != nil {
		t.Fatalf("disjoint adds should merge cleanly: %v", err)
	}
	text := string(got)
	if !strings.Contains(text, "REQ-A-002") || !strings.Contains(text, "REQ-A-003") {
		t.Fatalf("merged CSV missing disjoint rows:\n%s", text)
	}
	if !strings.Contains(text, "REQ-A-001") {
		t.Fatalf("merged CSV dropped the shared base row:\n%s", text)
	}
}

// TestSameReqIDFieldEditsConflict covers REQ-MONO-079a AC2.
func TestSameReqIDFieldEditsConflict(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	base := writeCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Original text\n")
	ours := writeCSV(t, dir, "ours.csv", header+"REQ-A-001,SW,Ours text\n")
	theirs := writeCSV(t, dir, "theirs.csv", header+"REQ-A-001,HW,Original text\n")

	got, err := MergeFiles(base, ours, theirs)
	if err == nil {
		t.Fatalf("same req_id field edits must conflict, got merge:\n%s", got)
	}
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("want ConflictError, got %T %v", err, err)
	}
	if len(conflict.ReqIDs) != 1 || conflict.ReqIDs[0] != "REQ-A-001" {
		t.Fatalf("conflict ids = %v", conflict.ReqIDs)
	}
}

// TestModifyVersusDeleteConflicts covers REQ-MONO-079a AC3.
func TestModifyVersusDeleteConflicts(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	base := writeCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Original text\nREQ-A-002,SW,Keep me\n")
	ours := writeCSV(t, dir, "ours.csv", header+"REQ-A-001,SW,Edited on ours\nREQ-A-002,SW,Keep me\n")
	theirs := writeCSV(t, dir, "theirs.csv", header+"REQ-A-002,SW,Keep me\n")

	got, err := MergeFiles(base, ours, theirs)
	if err == nil {
		t.Fatalf("modify versus delete must conflict, got merge:\n%s", got)
	}
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("want ConflictError, got %T %v", err, err)
	}
	if len(conflict.ReqIDs) != 1 || conflict.ReqIDs[0] != "REQ-A-001" {
		t.Fatalf("conflict ids = %v", conflict.ReqIDs)
	}
}

// TestSchemaDriftKeepsUnrelatedRows covers REQ-MONO-079a AC4.
func TestSchemaDriftKeepsUnrelatedRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	base := writeCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Unrelated row\n")
	ours := writeCSV(t, dir, "ours.csv", "req_id,category,requirement_text,notes\nREQ-A-001,SW,Unrelated row,keep notes\n")
	theirs := writeCSV(t, dir, "theirs.csv", header+"REQ-A-001,SW,Unrelated row\nREQ-A-009,SW,Added on theirs\n")

	got, err := MergeFiles(base, ours, theirs)
	if err != nil {
		t.Fatalf("schema drift should merge: %v", err)
	}
	text := string(got)
	if !strings.Contains(text, "notes") {
		t.Fatalf("merged header lost drifted column:\n%s", text)
	}
	if !strings.Contains(text, "REQ-A-001,SW,Unrelated row,keep notes") {
		t.Fatalf("unrelated row corrupted:\n%s", text)
	}
	if !strings.Contains(text, "REQ-A-009") {
		t.Fatalf("disjoint add lost during schema drift:\n%s", text)
	}
}

// TestMalformedCSVDoesNotMerge covers REQ-MONO-079a AC4.
func TestMalformedCSVDoesNotMerge(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	base := writeCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Shared\n")
	ours := writeCSV(t, dir, "ours.csv", header+"REQ-A-001,SW,Shared\n")
	theirs := writeCSV(t, dir, "theirs.csv", "category,requirement_text\nSW,Missing req_id column\n")

	_, err := MergeFiles(base, ours, theirs)
	if err == nil {
		t.Fatal("malformed CSV must fail")
	}
	var malformed *MalformedError
	if !errors.As(err, &malformed) {
		t.Fatalf("want MalformedError, got %T %v", err, err)
	}
}
