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

// REQ-MONO-080 AC1: industry report files never set COMPLETE alone (069e).
func TestVerifyIndustryFormatsRefuseComplete(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080")

	cases := []struct {
		name    string
		content string
	}{
		{
			name: "junit",
			content: `<?xml version="1.0"?>
<testsuite name="s">
  <testcase classname="auth" name="test_login" file="test_auth.py" time="0.01">
    <properties><property name="req_id" value="REQ-AUTH-001"/></properties>
  </testcase>
</testsuite>`,
		},
		{
			name: "ctrf",
			content: `{
  "results": {
    "tool": {"name": "pytest"},
    "summary": {"tests": 1, "passed": 1, "failed": 0, "pending": 0, "skipped": 0, "other": 0, "start": 0, "stop": 0},
    "tests": [
      {"name": "test_login", "status": "passed", "duration": 12, "filePath": "test_auth.py", "extra": {"req_id": "REQ-AUTH-001"}}
    ]
  }
}`,
		},
		{
			name: "go-json",
			content: strings.Join([]string{
				`{"Action":"run","Package":"example","Test":"TestLogin"}`,
				`{"Action":"output","Package":"example","Test":"TestLogin","Output":"REQ-AUTH-001\n"}`,
				`{"Action":"pass","Package":"example","Test":"TestLogin","Elapsed":0.01}`,
			}, "\n"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			rtmxDir := filepath.Join(tmpDir, ".rtmx")
			_ = os.MkdirAll(rtmxDir, 0755)
			_ = os.WriteFile(filepath.Join(tmpDir, "rtmx.yaml"), []byte("database:\n  path: .rtmx/database.csv\n"), 0644)
			dbContent := testDBHeader +
				"REQ-AUTH-001,AUTH,Login,Login shall work,Tests pass,test_auth.py,test_login,Unit Test,MISSING,HIGH,1,,,,,,,,,\n"
			_ = os.WriteFile(filepath.Join(rtmxDir, "database.csv"), []byte(dbContent), 0644)
			_ = os.WriteFile(filepath.Join(tmpDir, "test_auth.py"), []byte("def test_login():\n    pass\n"), 0644)

			resultsPath := filepath.Join(tmpDir, "report."+tc.name)
			_ = os.WriteFile(resultsPath, []byte(tc.content), 0644)

			origDir, _ := os.Getwd()
			_ = os.Chdir(tmpDir)
			defer func() { _ = os.Chdir(origDir) }()

			cmd := newTestRootCmd()
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			cmd.SetArgs([]string{"verify", "--results", resultsPath, "--update"})
			err := cmd.Execute()
			if err == nil {
				t.Fatal("expected refuse COMPLETE from industry results file alone")
			}
			if !strings.Contains(err.Error(), "results file alone cannot set COMPLETE") {
				t.Fatalf("error = %v\noutput:\n%s", err, buf.String())
			}
			db, err := database.Load(filepath.Join(rtmxDir, "database.csv"))
			if err != nil {
				t.Fatalf("reload: %v", err)
			}
			if got := db.Get("REQ-AUTH-001").Status; got == database.StatusComplete {
				t.Fatalf("status = %v, want not COMPLETE", got)
			}
		})
	}
}
