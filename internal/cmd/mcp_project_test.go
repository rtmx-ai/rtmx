package cmd

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func runMCPStdioEOF(t *testing.T, dir string, args ...string) (stderr string, err error) {
	t.Helper()
	t.Chdir(dir)

	oldStdin := os.Stdin
	r, w, pipeErr := os.Pipe()
	if pipeErr != nil {
		t.Fatalf("pipe: %v", pipeErr)
	}
	_ = w.Close()
	os.Stdin = r
	defer func() {
		os.Stdin = oldStdin
		_ = r.Close()
	}()

	oldStderr := os.Stderr
	stderrR, stderrW, pipeErr := os.Pipe()
	if pipeErr != nil {
		t.Fatalf("stderr pipe: %v", pipeErr)
	}
	os.Stderr = stderrW
	defer func() { os.Stderr = oldStderr }()

	cmd := createMCPTestCmd()
	cmd.SetOut(new(bytes.Buffer))
	cmd.SetArgs(append([]string{"mcp-server", "--stdio"}, args...))
	err = cmd.Execute()

	_ = stderrW.Close()
	out, _ := io.ReadAll(stderrR)
	_ = stderrR.Close()
	return string(out), err
}

func TestMCPProjectFlagOverridesCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	alpha := setupMCPTestProject(t, testDBHeader)
	beta := setupMCPTestProject(t, testDBHeader)
	alphaDB := filepath.Join(alpha, ".rtmx", "database.csv")
	betaDB := filepath.Join(beta, ".rtmx", "database.csv")

	stderr, err := runMCPStdioEOF(t, beta, "--project", alpha)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server --project: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(stderr, alphaDB) {
		t.Fatalf("expected database %s in stderr, got %q", alphaDB, stderr)
	}
	if strings.Contains(stderr, betaDB) {
		t.Fatalf("cwd database %s leaked into stderr: %q", betaDB, stderr)
	}
}

func TestMCPRTMXProjectEnvOverridesCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	alpha := setupMCPTestProject(t, testDBHeader)
	beta := setupMCPTestProject(t, testDBHeader)
	alphaDB := filepath.Join(alpha, ".rtmx", "database.csv")
	betaDB := filepath.Join(beta, ".rtmx", "database.csv")

	t.Setenv("RTMX_PROJECT", alpha)
	stderr, err := runMCPStdioEOF(t, beta)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server RTMX_PROJECT: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(stderr, alphaDB) {
		t.Fatalf("expected database %s in stderr, got %q", alphaDB, stderr)
	}
	if strings.Contains(stderr, betaDB) {
		t.Fatalf("cwd database %s leaked into stderr: %q", betaDB, stderr)
	}
}

func TestMCPProjectFlagOverridesRTMXProject(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	alpha := setupMCPTestProject(t, testDBHeader)
	beta := setupMCPTestProject(t, testDBHeader)
	alphaDB := filepath.Join(alpha, ".rtmx", "database.csv")
	betaDB := filepath.Join(beta, ".rtmx", "database.csv")

	t.Setenv("RTMX_PROJECT", beta)
	stderr, err := runMCPStdioEOF(t, beta, "--project", alpha)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server --project over env: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(stderr, alphaDB) {
		t.Fatalf("expected database %s in stderr, got %q", alphaDB, stderr)
	}
	if strings.Contains(stderr, betaDB) {
		t.Fatalf("env database %s leaked into stderr: %q", betaDB, stderr)
	}
}

func TestMCPServerHasProjectFlag(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")
	if mcpServerCmd.Flags().Lookup("project") == nil {
		t.Fatal("mcp-server should have --project flag")
	}
}
