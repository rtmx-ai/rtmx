package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// The broker does not manage language toolchains. A Python project's
// dependencies belong to the repository (a virtual environment built from its
// own hash-locked requirements, inside the run), so the broker has no
// machine-level Python to install, provision, or detect (REQ-MONO-076e).

func pytestProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pytest.ini"), []byte("[pytest]\ntestpaths = tests\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBrokerHasNoMachineToolchainCommand(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e") // AC1: no language toolchain provisioning command
	rtmx.Req(t, "REQ-GO-098")

	for _, c := range newBrokerCmd().Commands() {
		if c.Name() == "provision-python" {
			t.Fatal("the broker must not install a machine-level Python; the repository owns its toolchain")
		}
	}
}

func TestPythonProjectIsNotGivenAMachineInterpreter(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	if name, _ := detectRegisterCommand(pytestProject(t)); name != "" {
		t.Fatalf("detected %q for a Python project; the broker must not choose an interpreter", name)
	}
}

func TestPythonRegisterErrorAsksForTheRepositoryCommand(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e") // AC2: register without command asks for repo command after --

	f := newAttestFixture(t, "required")
	if err := os.WriteFile(filepath.Join(f.dir, "pytest.ini"), []byte("[pytest]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", t.TempDir())
	if err == nil {
		t.Fatal("register without a command for a Python project must fail")
	}
	if strings.Contains(err.Error(), "provision") {
		t.Fatalf("the error points at a removed command: %v", err)
	}
	if strings.Contains(err.Error(), "<repo-venv>") {
		t.Fatalf("the error must not tell users to point at an untracked repo venv: %v", err)
	}
	if !strings.Contains(err.Error(), "--") {
		t.Fatalf("the error must say to pass the repository's own command after --: %v", err)
	}
}
