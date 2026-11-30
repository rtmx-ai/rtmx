package cmd

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func runBrokerCmd(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	root := newTestRootCmd()
	root.AddCommand(newBrokerCmdForTest())
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs(append([]string{"broker"}, args...))
	err := root.Execute()
	return buf.String(), err
}

func TestBrokerRegisterRecordsRootCommitAndCommand(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	f := newAttestFixture(t, "required")
	reg := t.TempDir()
	out, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", reg, "--", "go", "test", "./...")
	if err != nil {
		t.Fatalf("register: %v\n%s", err, out)
	}
	argv, err := broker.Registry{Dir: reg}.Lookup(f.repoID)
	if err != nil {
		t.Fatalf("lookup: %v\n%s", err, out)
	}
	if strings.Join(argv, " ") != "go test ./..." {
		t.Fatalf("argv = %v", argv)
	}
	if !strings.Contains(out, f.repoID) {
		t.Fatalf("output should name the repo identity:\n%s", out)
	}
}

func TestBrokerRegisterRequiresCommandWhenUndetectable(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	f := newAttestFixture(t, "required")
	// The fixture has no go.mod/package.json/etc, so nothing can be detected.
	if _, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", t.TempDir()); err == nil {
		t.Fatal("register without a command or detectable test runner must fail")
	}
}

func TestBrokerStatusReportsRegistrationAndPublicKey(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	f := newAttestFixture(t, "required")
	reg := t.TempDir()
	t.Setenv("RTMX_VERIFIER_SOCKET", f.dir+"/none.sock")
	out, _ := runBrokerCmd(t, f.dir, "status", "--registry-dir", reg)
	if !strings.Contains(out, "not registered") {
		t.Fatalf("status should report this repository is not registered:\n%s", out)
	}
	if !strings.Contains(out, "public key") {
		t.Fatalf("status should report the public key:\n%s", out)
	}
	if _, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", reg, "--", "true"); err != nil {
		t.Fatal(err)
	}
	out, _ = runBrokerCmd(t, f.dir, "status", "--registry-dir", reg)
	if !strings.Contains(out, "registered") || strings.Contains(out, "not registered") {
		t.Fatalf("status should report registered:\n%s", out)
	}
}
