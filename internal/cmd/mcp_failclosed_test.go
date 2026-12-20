package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func executeMCPHTTP(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := createMCPTestCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(append([]string{"mcp-server"}, args...))
	done := make(chan error, 1)
	go func() { done <- cmd.Execute() }()
	select {
	case err := <-done:
		return buf.String(), err
	case <-time.After(2 * time.Second):
		t.Fatal("mcp-server started instead of failing closed")
		return buf.String(), nil
	}
}

func TestMCPFailsClosedWhenNothingResolvable(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	empty := t.TempDir()
	t.Chdir(empty)

	out, err := executeMCPHTTP(t, "--host", "127.0.0.1", "--port", "39991")
	if err == nil {
		t.Fatal("expected non-zero exit when no project can be resolved")
	}
	msg := err.Error() + out
	if !strings.Contains(msg, empty) {
		t.Fatalf("error should name cwd %s, got %q", empty, msg)
	}
	if !strings.Contains(msg, "--project") {
		t.Fatalf("error should mention --project, got %q", msg)
	}
	if strings.Contains(out, "Database:") {
		t.Fatalf("database was opened: %q", out)
	}
	if _, statErr := os.Stat(filepath.Join(empty, ".rtmx", "database.csv")); statErr == nil {
		t.Fatal("fail-closed start must not create a database")
	}
}

func TestMCPDoesNotFallBackToHome(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	home := setupMCPTestProject(t, testDBHeader)
	empty := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(empty)

	out, err := executeMCPHTTP(t, "--host", "127.0.0.1", "--port", "39992")
	if err == nil {
		t.Fatal("expected fail-closed exit instead of falling back to HOME")
	}
	if strings.Contains(err.Error()+out, filepath.Join(home, ".rtmx", "database.csv")) {
		t.Fatalf("fell back to HOME database: %v %s", err, out)
	}
	if !strings.Contains(err.Error(), empty) || !strings.Contains(err.Error(), "--project") {
		t.Fatalf("error should name cwd and --project, got %v", err)
	}
}

func TestMCPStdioFailsClosedWithoutRootsOrConfig(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	empty := t.TempDir()
	stderr, err := runMCPStdioEOF(t, empty)
	if err == nil {
		t.Fatal("expected stdio server to exit non-zero when nothing resolves")
	}
	msg := err.Error() + stderr
	if !strings.Contains(msg, empty) {
		t.Fatalf("error should name cwd %s, got %q", empty, msg)
	}
	if !strings.Contains(msg, "--project") {
		t.Fatalf("error should mention --project, got %q", msg)
	}
	if strings.Contains(stderr, filepath.Join(empty, ".rtmx", "database.csv")) {
		t.Fatalf("stdio opened a database under cwd: %q", stderr)
	}
}
