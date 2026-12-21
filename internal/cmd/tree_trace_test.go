package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/spf13/cobra"
)

func writeHierarchyProject(t *testing.T, rows string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "rtmx:\n  database: .rtmx/database.csv\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id,parent_id,allocation_level\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "database.csv"), []byte(header+rows), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runRootIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	root := &cobra.Command{Use: "rtmx", SilenceUsage: true, SilenceErrors: true}
	root.AddCommand(newTreeCmd())
	root.AddCommand(newTraceCmd())
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(args)
	err := root.Execute()
	return buf.String(), err
}

func TestTreeAndTraceWalkParentID(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d") // AC2: tree and trace walk hierarchy without cycles

	rows := "" +
		"REQ-SYS-001,SYSTEM,,system req,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,,SYSTEM\n" +
		"REQ-SW-001,SOFTWARE,,software req,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,REQ-SYS-001,SOFTWARE\n" +
		"REQ-TEST-001,TEST,,test req,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,REQ-SW-001,TEST\n"
	dir := writeHierarchyProject(t, rows)

	treeOut, err := runRootIn(t, dir, "tree")
	if err != nil {
		t.Fatalf("tree: %v\n%s", err, treeOut)
	}
	if !strings.Contains(treeOut, "REQ-SYS-001") || !strings.Contains(treeOut, "REQ-SW-001") || !strings.Contains(treeOut, "REQ-TEST-001") {
		t.Fatalf("tree missing hierarchy nodes:\n%s", treeOut)
	}
	sysIdx := strings.Index(treeOut, "REQ-SYS-001")
	swIdx := strings.Index(treeOut, "REQ-SW-001")
	testIdx := strings.Index(treeOut, "REQ-TEST-001")
	if sysIdx >= swIdx || swIdx >= testIdx {
		t.Fatalf("tree order should follow parent_id allocation:\n%s", treeOut)
	}

	up, err := runRootIn(t, dir, "trace", "REQ-TEST-001", "--upstream")
	if err != nil {
		t.Fatalf("trace upstream: %v\n%s", err, up)
	}
	if !strings.Contains(up, "REQ-SW-001") || !strings.Contains(up, "REQ-SYS-001") {
		t.Fatalf("upstream trace missing parents:\n%s", up)
	}

	down, err := runRootIn(t, dir, "trace", "REQ-SYS-001", "--downstream")
	if err != nil {
		t.Fatalf("trace downstream: %v\n%s", err, down)
	}
	if !strings.Contains(down, "REQ-SW-001") || !strings.Contains(down, "REQ-TEST-001") {
		t.Fatalf("downstream trace missing children:\n%s", down)
	}
}

func TestTreeRejectsHierarchyCycle(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d")

	rows := "" +
		"REQ-A-001,SYSTEM,,a,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,REQ-B-001,SYSTEM\n" +
		"REQ-B-001,SYSTEM,,b,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,REQ-A-001,SYSTEM\n"
	dir := writeHierarchyProject(t, rows)
	out, err := runRootIn(t, dir, "tree")
	if err == nil {
		t.Fatalf("cycle must fail closed, got:\n%s", out)
	}
	if !strings.Contains(strings.ToLower(out+err.Error()), "cycle") {
		t.Fatalf("cycle error missing: %v\n%s", err, out)
	}
}

func TestChildDerivedViewsRemainCompatible(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d") // AC3: Child-derived views remain compatible

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a_test.go"), []byte("package a\n\nfunc TestA(t *testing.T) {}\nfunc TestB(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id,parent_id,allocation_level\n"
	rows := "" +
		"REQ-P-001,SYSTEM,,parent,,,,Child Requirements,PARTIAL,HIGH,1,,,REQ-DEP-001,,,,,,,,,SYSTEM\n" +
		"REQ-DEP-001,SOFTWARE,,dep child,,a_test.go,TestB,Unit Test,PARTIAL,HIGH,1,,,,,,,,,,,,SOFTWARE\n" +
		"REQ-ALLOC-001,SOFTWARE,,alloc child,,a_test.go,TestA,Unit Test,COMPLETE,HIGH,1,,,,,,,,,,,REQ-P-001,SOFTWARE\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "database.csv"), []byte(header+rows), 0o644); err != nil {
		t.Fatal(err)
	}

	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	root := createStatusTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"status", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("status: %v\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), `"complete": 1`) && !strings.Contains(buf.String(), `"complete":1`) {
		t.Fatalf("status counted parent_id allocation as Child Requirements closure:\n%s", buf.String())
	}
}

func TestTreeReportsMultiParentWithoutCollapsing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078d")

	rows := "" +
		"REQ-P1-001,SYSTEM,,p1,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,,SYSTEM\n" +
		"REQ-P2-001,SYSTEM,,p2,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,,SYSTEM\n" +
		"REQ-C-001,SOFTWARE,,child,,,,,NOT_STARTED,HIGH,1,,,,,,,,,,,REQ-P1-001|REQ-P2-001,SOFTWARE\n"
	dir := writeHierarchyProject(t, rows)
	out, err := runRootIn(t, dir, "tree")
	if err == nil {
		t.Fatalf("multi-parent must be reported, got:\n%s", out)
	}
	msg := strings.ToLower(out + err.Error())
	if !strings.Contains(msg, "multiple") && !strings.Contains(msg, "two parents") {
		t.Fatalf("multi-parent report missing: %v\n%s", err, out)
	}
}
