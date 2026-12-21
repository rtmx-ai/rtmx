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

// REQ-MONO-080a AC1: golden JUnit fixture updates statuses.
func TestVerifyJUnitFixtureUpdatesStatuses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080a")

	tmpDir := t.TempDir()
	rtmxDir := filepath.Join(tmpDir, ".rtmx")
	_ = os.MkdirAll(rtmxDir, 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "rtmx.yaml"), []byte("database:\n  path: .rtmx/database.csv\n"), 0644)
	dbContent := testDBHeader +
		"REQ-AUTH-001,AUTH,Login,Login shall work,Tests pass,test_auth.py,test_login,Unit Test,COMPLETE,HIGH,1,,,,,,,,,\n"
	_ = os.WriteFile(filepath.Join(rtmxDir, "database.csv"), []byte(dbContent), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "test_auth.py"), []byte("def test_login():\n    pass\n"), 0644)

	junit := `<?xml version="1.0"?>
<testsuite name="s">
  <testcase classname="auth" name="test_login" file="test_auth.py" time="0.01">
    <properties><property name="req_id" value="REQ-AUTH-001"/></properties>
    <failure message="assertion failed"/>
  </testcase>
</testsuite>`
	resultsPath := filepath.Join(tmpDir, "junit.xml")
	_ = os.WriteFile(resultsPath, []byte(junit), 0644)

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
		t.Fatal("expected non-zero exit when JUnit fixture fails a requirement")
	}
	if !strings.Contains(out, "format=junit") {
		t.Fatalf("expected format=junit:\n%s", out)
	}
	db, loadErr := database.Load(filepath.Join(rtmxDir, "database.csv"))
	if loadErr != nil {
		t.Fatalf("reload: %v", loadErr)
	}
	if got := db.Get("REQ-AUTH-001").Status; got != database.StatusPartial {
		t.Fatalf("status = %v, want PARTIAL after failing JUnit fixture", got)
	}
}

// REQ-MONO-080a AC2: empty / all-skipped JUnit suites fail closed (MONO-064e).
func TestVerifyJUnitEmptyOrAllSkippedFailsClosed(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080a")

	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "empty_suite",
			content: `<?xml version="1.0"?><testsuite name="s"></testsuite>`,
			want:    "no test cases",
		},
		{
			name: "all_skipped",
			content: `<?xml version="1.0"?>
<testsuite name="s">
  <testcase classname="auth" name="test_login" file="test_auth.py" time="0.01">
    <properties><property name="req_id" value="REQ-AUTH-001"/></properties>
    <skipped message="not run"/>
  </testcase>
</testsuite>`,
			want: "all skipped",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			rtmxDir := filepath.Join(tmpDir, ".rtmx")
			_ = os.MkdirAll(rtmxDir, 0755)
			_ = os.WriteFile(filepath.Join(tmpDir, "rtmx.yaml"), []byte("database:\n  path: .rtmx/database.csv\n"), 0644)
			dbContent := testDBHeader +
				"REQ-AUTH-001,AUTH,Login,Login shall work,Tests pass,test_auth.py,test_login,Unit Test,PARTIAL,HIGH,1,,,,,,,,,\n"
			_ = os.WriteFile(filepath.Join(rtmxDir, "database.csv"), []byte(dbContent), 0644)
			_ = os.WriteFile(filepath.Join(tmpDir, "test_auth.py"), []byte("def test_login():\n    pass\n"), 0644)
			resultsPath := filepath.Join(tmpDir, "junit.xml")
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
				t.Fatal("expected fail-closed error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.want) && !strings.Contains(strings.ToLower(buf.String()), tc.want) {
				t.Fatalf("error = %v\noutput:\n%s\nwant substring %q", err, buf.String(), tc.want)
			}
			db, loadErr := database.Load(filepath.Join(rtmxDir, "database.csv"))
			if loadErr != nil {
				t.Fatalf("reload: %v", loadErr)
			}
			if got := db.Get("REQ-AUTH-001").Status; got != database.StatusPartial {
				t.Fatalf("status changed to %v; fail-closed must not update", got)
			}
		})
	}
}
