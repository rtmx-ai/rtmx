package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-080b: golden CTRF fixture updates statuses like the native results path.
func TestVerifyCTRFFixtureUpdatesStatuses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080b")

	tmpDir := t.TempDir()
	rtmxDir := filepath.Join(tmpDir, ".rtmx")
	_ = os.MkdirAll(rtmxDir, 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "rtmx.yaml"), []byte("database:\n  path: .rtmx/database.csv\n"), 0644)
	dbContent := testDBHeader +
		"REQ-AUTH-001,AUTH,Login,Login shall work,Tests pass,test_auth.py,test_login,Unit Test,COMPLETE,HIGH,1,,,,,,,,,\n"
	_ = os.WriteFile(filepath.Join(rtmxDir, "database.csv"), []byte(dbContent), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "test_auth.py"), []byte("def test_login():\n    pass\n"), 0644)

	ctrf := `{
  "results": {
    "tool": {"name": "pytest"},
    "summary": {"tests": 1, "passed": 0, "failed": 1, "pending": 0, "skipped": 0, "other": 0, "start": 0, "stop": 1},
    "tests": [
      {"name": "test_login", "status": "failed", "duration": 15, "filePath": "test_auth.py", "extra": {"req_id": "REQ-AUTH-001"}}
    ]
  }
}`
	resultsPath := filepath.Join(tmpDir, "ctrf.json")
	_ = os.WriteFile(resultsPath, []byte(ctrf), 0644)

	origDir, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origDir) }()

	cmd := newTestRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"verify", "--results", resultsPath, "--update"})
	err := cmd.Execute()
	out := buf.String()
	if err == nil {
		t.Fatal("expected non-zero exit when CTRF fixture fails a requirement")
	}
	if !strings.Contains(out, "format=ctrf") {
		t.Fatalf("expected format=ctrf:\n%s", out)
	}
	db, loadErr := database.Load(filepath.Join(rtmxDir, "database.csv"))
	if loadErr != nil {
		t.Fatalf("reload: %v", loadErr)
	}
	if got := db.Get("REQ-AUTH-001").Status; got != database.StatusPartial {
		t.Fatalf("status = %v, want PARTIAL after failing CTRF fixture", got)
	}
}
