package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestAuditResolvesAgainstProjectRootNotCwd(t *testing.T) {
	rtmx.Req(t, "REQ-VERIFY-005")

	root := refRoot(t)
	db := refDB(t, []refRow{{"REQ-A-001", database.StatusComplete, "real_test.go", "TestReal"}})

	old, _ := os.Getwd()
	defer func() { _ = os.Chdir(old) }()
	if err := os.Chdir(t.TempDir()); err != nil { // cwd without the file
		t.Fatal(err)
	}
	audit := runAuditAt(root, db, nil)
	if len(audit.StalePaths) != 0 {
		t.Fatalf("existing file reported stale because cwd differs: %+v", audit.StalePaths)
	}
}

func TestAuditReportsFunctionNotDefinedInExistingFile(t *testing.T) {
	rtmx.Req(t, "REQ-VERIFY-005")

	root := refRoot(t)
	db := refDB(t, []refRow{{"REQ-A-001", database.StatusComplete, "real_test.go", "TestGone"}})
	audit := runAuditAt(root, db, nil)
	if len(audit.MissingFunctions) != 1 || audit.MissingFunctions[0].ReqID != "REQ-A-001" {
		t.Fatalf("missing functions = %+v, want REQ-A-001", audit.MissingFunctions)
	}
	if len(audit.StalePaths) != 0 {
		t.Fatalf("file exists; stale paths = %+v", audit.StalePaths)
	}
}

func TestAuditLabelsPlannedReferencesAsPlanned(t *testing.T) {
	rtmx.Req(t, "REQ-VERIFY-005")

	db := refDB(t, []refRow{{"REQ-A-001", database.StatusMissing, "future_test.go", "TestFuture"}})
	audit := runAuditAt(refRoot(t), db, nil)
	if len(audit.StalePaths) != 1 || !strings.Contains(audit.StalePaths[0].Detail, "planned") {
		t.Fatalf("planned reference must be listed and labeled planned: %+v", audit.StalePaths)
	}
}

func TestAuditReportsMissingFileForCompleteRow(t *testing.T) {
	rtmx.Req(t, "REQ-VERIFY-005")

	db := refDB(t, []refRow{{"REQ-A-001", database.StatusComplete, filepath.Join("tests", "gone_test.go"), "TestX"}})
	audit := runAuditAt(refRoot(t), db, nil)
	if len(audit.StalePaths) != 1 {
		t.Fatalf("stale paths = %+v, want 1", audit.StalePaths)
	}
}
