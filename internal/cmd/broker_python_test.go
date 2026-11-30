package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076e: Python projects are verified with the provisioned,
// root-owned interpreter, never with whatever pytest is on a developer PATH.

func withProvisionedPython(t *testing.T, present bool) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "python3")
	if present {
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := brokerPythonExe
	brokerPythonExe = exe
	t.Cleanup(func() { brokerPythonExe = old })
	return exe
}

func pytestProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pytest.ini"), []byte("[pytest]\ntestpaths = tests\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDetectRegisterCommandUsesTheProvisionedPython(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	exe := withProvisionedPython(t, true)
	name, rest := detectRegisterCommand(pytestProject(t))
	if name != exe || strings.Join(rest, " ") != "-m pytest -q" {
		t.Fatalf("got %q %v, want the provisioned interpreter running pytest", name, rest)
	}
}

func TestDetectRegisterCommandDoesNotGuessPytestWithoutAProvisionedPython(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	withProvisionedPython(t, false)
	if name, _ := detectRegisterCommand(pytestProject(t)); name != "" {
		t.Fatalf("registered %q, but the daemon would refuse a PATH pytest as developer-writable", name)
	}
}

func TestBrokerRegisterOnAPythonProjectPointsAtProvisioning(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	withProvisionedPython(t, false)
	f := newAttestFixture(t, "required")
	if err := os.WriteFile(filepath.Join(f.dir, "pytest.ini"), []byte("[pytest]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "rtmx broker provision-python") {
		t.Fatalf("the error must name the next step, got %v", err)
	}
}

func TestProvisionPythonRefusesAnUnhashedLockBeforeElevating(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	dir := t.TempDir()
	lock := filepath.Join(dir, "requirements.txt")
	if err := os.WriteFile(lock, []byte("pytest>=8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "py", "bin")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "python3"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := runBrokerCmd(t, dir, "provision-python", "--python-root", filepath.Dir(root), "--requirements", lock)
	if err == nil || !strings.Contains(err.Error(), "exact pin") {
		t.Fatalf("the lock must be refused here, before an administrator prompt, got %v", err)
	}
}

func TestProvisionPythonNeedsBothFlags(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	if _, err := runBrokerCmd(t, t.TempDir(), "provision-python"); err == nil {
		t.Fatal("provision-python without --requirements and --python-root must fail")
	}
}
