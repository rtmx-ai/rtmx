package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func writeRegisteredRemote(t *testing.T, dir, alias, remotePath string) {
	t.Helper()
	cfg := "rtmx:\n  database: .rtmx/database.csv\n  project_name: test-project\n  sync:\n    remotes:\n      " + alias + ":\n        repo: example/" + alias + "\n        database: .rtmx/database.csv\n        path: " + remotePath + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeALMRow(t *testing.T, dir, reqID, text, externalID, almObjectID string) {
	t.Helper()
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id,alm_object_id\n"
	row := strings.Join([]string{
		reqID, "CORE", "", text, "",
		"", "", "", "NOT_STARTED", "HIGH",
		"1", "", "", "", "",
		"", "", "", "", "",
		externalID, almObjectID,
	}, ",") + "\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "database.csv"), []byte(header+row), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCrossRepoTwoFixtureHappyPath covers REQ-MONO-081a AC1:
// two local fixture repos, Community move/clone, preserved ALM identity,
// and resolvable sync:ALIAS links when a remote is registered.
func TestCrossRepoTwoFixtureHappyPath(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-081a")

	srcDir := createTestProject(t, nil)
	dstDir := createTestProject(t, nil)
	writeALMRow(t, srcDir, "REQ-SYS-010", "System requirement to link", "JIRA-441", "ALM-OBJ-10")
	writeRegisteredRemote(t, srcDir, "firmware", dstDir)

	origDir, _ := os.Getwd()
	_ = os.Chdir(srcDir)
	defer func() { _ = os.Chdir(origDir) }()

	root := newTestMoveRootCmd()
	output, err := executeCommand(root, "clone", "REQ-SYS-010", "--to", "firmware")
	if err != nil {
		t.Fatalf("clone --to firmware failed: %v\noutput: %s", err, output)
	}
	if !strings.Contains(output, "Cloned") {
		t.Fatalf("expected clone output, got: %s", output)
	}

	srcDB, err := database.Load(filepath.Join(srcDir, ".rtmx", "database.csv"))
	if err != nil {
		t.Fatal(err)
	}
	dstDB, err := database.Load(filepath.Join(dstDir, ".rtmx", "database.csv"))
	if err != nil {
		t.Fatal(err)
	}

	srcReq := srcDB.Get("REQ-SYS-010")
	if srcReq == nil {
		t.Fatal("source requirement missing after clone")
	}
	if srcReq.ExternalID != "JIRA-441" {
		t.Fatalf("PM external_id was not preserved on source: %q", srcReq.ExternalID)
	}
	if srcReq.Extra["alm_object_id"] != "ALM-OBJ-10" {
		t.Fatalf("source alm_object_id = %q", srcReq.Extra["alm_object_id"])
	}
	if !srcReq.Dependencies.Contains("sync:firmware:REQ-SYS-010") {
		t.Fatalf("source missing resolvable sync link, deps=%v extra_ext=%q", srcReq.Dependencies.Slice(), srcReq.ExternalID)
	}

	dstReq := dstDB.Get("REQ-SYS-010")
	if dstReq == nil {
		t.Fatal("cloned requirement missing in destination")
	}
	if dstReq.Extra["alm_object_id"] != "ALM-OBJ-10" {
		t.Fatalf("destination alm_object_id = %q", dstReq.Extra["alm_object_id"])
	}
	if dstReq.ExternalID != "JIRA-441" {
		t.Fatalf("PM external_id was not preserved on destination: %q", dstReq.ExternalID)
	}

	docs := filepath.Join("..", "..", "docs", "crossrepo.md")
	// Command tests chdir into the fixture; docs live next to the rtmx module.
	_ = os.Chdir(origDir)
	body, err := os.ReadFile(docs)
	if err != nil {
		t.Fatalf("happy path must be documented in rtmx/docs/crossrepo.md: %v", err)
	}
	text := string(body)
	for _, phrase := range []string{"rtmx remote add", "rtmx clone", "rtmx move", "sync:ALIAS:REQ-ID", "two"} {
		if !strings.Contains(text, phrase) {
			t.Errorf("docs/crossrepo.md missing %q", phrase)
		}
	}
	if !strings.Contains(strings.ToLower(text), "community") {
		t.Error("docs/crossrepo.md should state Community local move/clone is ungated")
	}
}

func snapshotCSV(t *testing.T, dir string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(dir, ".rtmx", "database.csv"))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// TestCrossRepoUnauthorizedTargetFailsClosed covers REQ-MONO-081a AC2.
func TestCrossRepoUnauthorizedTargetFailsClosed(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-081a")

	srcRows := [][]string{
		makeRow("REQ-SYS-011", "CORE", "Must not leak to unauthorized target", "NOT_STARTED", "HIGH", 1, 0.5, ""),
	}
	srcDir := createTestProject(t, srcRows)
	allowedDir := createTestProject(t, nil)
	foreignDir := createTestProject(t, nil)
	writeRegisteredRemote(t, srcDir, "firmware", allowedDir)

	srcBefore := snapshotCSV(t, srcDir)
	foreignBefore := snapshotCSV(t, foreignDir)

	origDir, _ := os.Getwd()
	_ = os.Chdir(srcDir)
	defer func() { _ = os.Chdir(origDir) }()

	root := newTestMoveRootCmd()

	_, err := executeCommand(root, "clone", "REQ-SYS-011", "--to", "missing-alias")
	if err == nil {
		t.Fatal("expected unknown alias to fail closed")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "unauthorized") {
		t.Fatalf("unknown alias error should say unauthorized, got: %v", err)
	}

	_, err = executeCommand(root, "clone", "REQ-SYS-011", "--to", foreignDir)
	if err == nil {
		t.Fatal("expected unregistered checkout to fail closed when remotes exist")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "unauthorized") {
		t.Fatalf("unregistered path error should say unauthorized, got: %v", err)
	}

	if snapshotCSV(t, srcDir) != srcBefore {
		t.Fatal("source database changed after unauthorized clone")
	}
	if snapshotCSV(t, foreignDir) != foreignBefore {
		t.Fatal("unauthorized destination database was written")
	}
	dstDB, err := database.Load(filepath.Join(foreignDir, ".rtmx", "database.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if dstDB.Get("REQ-SYS-011") != nil {
		t.Fatal("unauthorized destination received the requirement")
	}
}
