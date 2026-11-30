package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076e: a Python project is verified with a root-owned interpreter
// and a hash-locked set of packages, so neither the interpreter, the standard
// library, nor a package can be swapped by the developer being verified.

const goodLock = `# Hash-locked.
attrs==26.1.0 \
    --hash=sha256:aaaa \
    --hash=sha256:bbbb
    # via jsonschema
colorama==0.4.6 ; sys_platform == 'win32' \
    --hash=sha256:cccc
pytest==9.0.0 \
    --hash=sha256:dddd
`

func TestParseHashedRequirementsAcceptsALockFile(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	reqs, err := ParseHashedRequirements(goodLock)
	if err != nil {
		t.Fatal(err)
	}
	if len(reqs) != 3 {
		t.Fatalf("want 3 requirements, got %d: %v", len(reqs), reqs)
	}
	if reqs[0].Name != "attrs" || len(reqs[0].Hashes) != 2 {
		t.Errorf("first requirement parsed wrong: %+v", reqs[0])
	}
	if reqs[1].Name != "colorama" {
		t.Errorf("environment marker must not leak into the name: %+v", reqs[1])
	}
}

func TestParseHashedRequirementsRefusesAnythingNotPinnedAndHashed(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")

	cases := map[string]string{
		"no hash":              "pytest==9.0.0\n",
		"range not pin":        "pytest>=9 \\\n    --hash=sha256:aa\n",
		"editable":             "-e .\n",
		"include":              "-r other.txt\n",
		"index url":            "--index-url https://evil.example/simple\npytest==9.0.0 \\\n    --hash=sha256:aa\n",
		"extra index":          "--extra-index-url https://evil.example/simple\n",
		"find links":           "--find-links /tmp/wheels\n",
		"direct url":           "pytest @ https://evil.example/pytest.whl \\\n    --hash=sha256:aa\n",
		"vcs":                  "git+https://evil.example/x.git#egg=x\n",
		"empty":                "# only a comment\n",
		"hash without package": "    --hash=sha256:aa\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseHashedRequirements(body); err == nil {
				t.Fatalf("%s: a requirements file the administrator cannot audit must be refused", name)
			}
		})
	}
}

// fakePythonRoot builds a tree that behaves like a relocatable interpreter:
// it reports its own location as sys.prefix and records how pip was invoked.
// mode "prefix" is what a relocatable build prints; "framework" prints a fixed
// path elsewhere, as a macOS framework or Homebrew build does after a copy.
func fakePythonRoot(t *testing.T, mode string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "py")
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	prefix := `root=$(cd "$(dirname "$0")/.." && pwd -P)`
	if mode == "framework" {
		prefix = `root=/Library/Frameworks/Python.framework/Versions/3.14`
	}
	script := "#!/bin/sh\n" + prefix + `
case "$*" in
  *sys.prefix*) echo "$root"; exit 0 ;;
  *"-m pip"*)
    if [ -e "$(dirname "$0")/../FAIL_PIP" ]; then echo "pip: boom" >&2; exit 1; fi
    echo "$@" > "$(dirname "$0")/../pip-args"
    mkdir -p "$(dirname "$0")/../lib/python3/site-packages/attrs"
    echo "x" > "$(dirname "$0")/../lib/python3/site-packages/attrs/__init__.py"
    printf '#!/stale/shebang\n' > "$(dirname "$0")/pytest"
    chmod 777 "$(dirname "$0")/pytest"
    exit 0 ;;
  *compileall*) exit 0 ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(root, "bin", "python3.12"), []byte(script), 0o775); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("python3.12", filepath.Join(root, "bin", "python3")); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestProvisionPythonInstallsHashedPackagesIntoARootOwnedCopy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}

	src := fakePythonRoot(t, "prefix")
	dst := filepath.Join(t.TempDir(), "toolchain", "python")
	if err := ProvisionPython(src, dst, goodLock); err != nil {
		t.Fatal(err)
	}

	args, err := os.ReadFile(filepath.Join(dst, "pip-args"))
	if err != nil {
		t.Fatalf("pip was not run inside the copy: %v", err)
	}
	for _, want := range []string{"--require-hashes", "--only-binary=:all:", "--isolated", "--no-deps", "--no-compile"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("pip must run with %s (no source builds as root, no ambient config): %s", want, args)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "lib", "python3", "site-packages", "attrs", "__init__.py")); err != nil {
		t.Errorf("package missing from the copy: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "bin", "pytest")); err == nil {
		t.Error("console scripts pip wrote carry the staging path in their shebang and must be removed")
	}
	if _, err := os.Stat(filepath.Join(dst, "bin", "python3")); err != nil {
		t.Errorf("interpreter missing: %v", err)
	}
	err = filepath.Walk(dst, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink == 0 && fi.Mode().Perm()&0o022 != 0 {
			t.Errorf("%s is group/world writable (%o)", p, fi.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dst + ".new"); err == nil {
		t.Error("staging directory left behind")
	}
}

func TestProvisionPythonRefusesAnInterpreterThatIsNotRelocatable(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}

	src := fakePythonRoot(t, "framework")
	dst := filepath.Join(t.TempDir(), "toolchain", "python")
	err := ProvisionPython(src, dst, goodLock)
	if err == nil {
		t.Fatal("a copy that still loads its standard library from the original location is not root-owned in any useful sense")
	}
	for _, want := range []string{"relocat", "python-build-standalone"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error must say why and what to use instead (%q): %v", want, err)
		}
	}
	if _, statErr := os.Stat(dst); statErr == nil {
		t.Error("a refused interpreter must not be installed")
	}
}

func TestProvisionPythonRefusesASymlinkThatLeavesTheTree(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}

	src := fakePythonRoot(t, "prefix")
	if err := os.Symlink("/etc", filepath.Join(src, "lib-escape")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "toolchain", "python")
	err := ProvisionPython(src, dst, goodLock)
	if err == nil || !strings.Contains(err.Error(), "lib-escape") {
		t.Fatalf("a link out of the tree must be refused and named, got %v", err)
	}
	if _, statErr := os.Stat(dst); statErr == nil {
		t.Error("nothing may be installed when the tree is refused")
	}
}

func TestProvisionPythonKeepsThePreviousCopyWhenPipFails(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}

	dst := filepath.Join(t.TempDir(), "toolchain", "python")
	if err := ProvisionPython(fakePythonRoot(t, "prefix"), dst, goodLock); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dst, "previous")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	bad := fakePythonRoot(t, "prefix")
	if err := os.WriteFile(filepath.Join(bad, "FAIL_PIP"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	err := ProvisionPython(bad, dst, goodLock)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("pip's own message must reach the administrator, got %v", err)
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Error("a failed provision destroyed the working toolchain")
	}
	if _, statErr := os.Stat(dst + ".new"); statErr == nil {
		t.Error("staging directory left behind after failure")
	}
}

func TestProvisionPythonRefusesAnUnhashedLockBeforeTouchingAnything(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}

	dst := filepath.Join(t.TempDir(), "toolchain", "python")
	if err := ProvisionPython(fakePythonRoot(t, "prefix"), dst, "pytest==9.0.0\n"); err == nil {
		t.Fatal("an unhashed requirement lets the package index decide what runs as the verifier")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Error("nothing may be installed from a refused lock")
	}
}

func TestRunnerPathIncludesTheProvisionedPython(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}
	if !strings.Contains(runnerPath(), PythonToolchainBin) {
		t.Fatalf("the runner PATH must include %s: %s", PythonToolchainBin, runnerPath())
	}
}
