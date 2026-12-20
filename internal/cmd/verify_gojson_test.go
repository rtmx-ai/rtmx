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

// REQ-MONO-080c: golden go test -json fixture updates statuses on the results path.
func TestVerifyGoJSONFixtureUpdatesStatuses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-080c")

	tmpDir := t.TempDir()
	rtmxDir := filepath.Join(tmpDir, ".rtmx")
	_ = os.MkdirAll(rtmxDir, 0755)
	_ = os.WriteFile(filepath.Join(tmpDir, "rtmx.yaml"), []byte("database:\n  path: .rtmx/database.csv\n"), 0644)
	dbContent := testDBHeader +
		"REQ-AUTH-001,AUTH,Login,Login shall work,Tests pass,test_auth.go,TestLogin,Unit Test,COMPLETE,HIGH,1,,,,,,,,,\n"
	_ = os.WriteFile(filepath.Join(rtmxDir, "database.csv"), []byte(dbContent), 0644)
	_ = os.WriteFile(filepath.Join(tmpDir, "test_auth.go"), []byte("package auth\nfunc TestLogin(t *testing.T) {}\n"), 0644)

	// Failing go test -json stream: demote COMPLETE → PARTIAL on the results path.
	stream := strings.Join([]string{
		`{"Action":"run","Package":"example","Test":"TestLogin"}`,
		`{"Action":"output","Package":"example","Test":"TestLogin","Output":"REQ-AUTH-001\n"}`,
		`{"Action":"fail","Package":"example","Test":"TestLogin","Elapsed":0.02}`,
	}, "\n")
	resultsPath := filepath.Join(tmpDir, "go-test.json")
	_ = os.WriteFile(resultsPath, []byte(stream), 0644)

	origDir, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origDir) }()

	cmd := newTestRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetArgs([]string{"verify", "--results", resultsPath, "--update"})
	err := cmd.Execute()
	out := buf.String()
	// Failing tests make verify exit non-zero after writing the demotion.
	if err == nil {
		t.Fatal("expected non-zero exit when the go-json fixture fails a requirement")
	}
	if !strings.Contains(out, "format=go-json") {
		t.Fatalf("expected format=go-json in output:\n%s", out)
	}
	if !strings.Contains(out, "COMPLETE → PARTIAL") && !strings.Contains(out, "PARTIAL") {
		t.Fatalf("expected demotion in output:\n%s", out)
	}
	db, err := database.Load(filepath.Join(rtmxDir, "database.csv"))
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := db.Get("REQ-AUTH-001").Status; got != database.StatusPartial {
		t.Fatalf("status = %v, want PARTIAL after failing go-json fixture", got)
	}
}
