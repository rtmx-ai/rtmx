package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076d: a tool or admin path is trusted only if it, every ancestor
// directory, and every symlink on the way are owned by a trusted account and
// not writable by group or others. Tests use the current user as the
// "developer" (untrusted) and bound the ancestor walk at a temp directory so
// they behave the same wherever the temp directory lives.

func skipIfNoOwners(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ownership model")
	}
}

func mkdir(t *testing.T, p string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func mkfile(t *testing.T, p string, mode os.FileMode) string {
	t.Helper()
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

// policyTrustingMe trusts the test user, standing in for root, and stops the
// ancestor walk at base.
func policyTrustingMe(base string) TrustPolicy {
	return TrustPolicy{TrustedUIDs: []uint32{uint32(os.Getuid())}, StopAt: base}
}

func TestTrustAcceptsAnOwnedNonWritableChain(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipIfNoOwners(t)

	base := t.TempDir()
	tool := mkfile(t, filepath.Join(mkdir(t, filepath.Join(base, "a", "b"), 0o755), "go"), 0o755)
	if err := policyTrustingMe(base).CheckPath("tool", tool); err != nil {
		t.Fatalf("trusted chain refused: %v", err)
	}
}

func TestTrustRefusesAnUntrustedOwnerNamingPathAndRemedy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipIfNoOwners(t)

	base := t.TempDir()
	tool := mkfile(t, filepath.Join(mkdir(t, filepath.Join(base, "bin"), 0o755), "go"), 0o755)
	// Nobody is trusted: the current user stands for the developer.
	err := TrustPolicy{TrustedUIDs: []uint32{4242424}, StopAt: base}.CheckPath("tool", tool)
	if err == nil {
		t.Fatal("a developer-owned tool was accepted")
	}
	msg := err.Error()
	if !strings.Contains(msg, tool) || !strings.Contains(msg, "owned by") || !strings.Contains(msg, "root") {
		t.Fatalf("error should name the path, the owner problem, and the remedy: %s", msg)
	}
}

func TestTrustRefusesGroupOrWorldWritableFileAndAncestors(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d") // AC1: tool from user-writable directory is refused
	skipIfNoOwners(t)

	base := t.TempDir()
	p := policyTrustingMe(base)

	// The file itself.
	dir := mkdir(t, filepath.Join(base, "f"), 0o755)
	if err := p.CheckPath("tool", mkfile(t, filepath.Join(dir, "go"), 0o775)); err == nil {
		t.Error("group-writable tool accepted")
	}
	// The directory that holds it.
	dir = mkdir(t, filepath.Join(base, "d"), 0o775)
	if err := p.CheckPath("tool", mkfile(t, filepath.Join(dir, "go"), 0o755)); err == nil {
		t.Error("tool in a group-writable directory accepted")
	}
	// A distant ancestor: the developer can rename the whole subtree.
	top := mkdir(t, filepath.Join(base, "top"), 0o755)
	inner := mkdir(t, filepath.Join(top, "x", "y"), 0o755)
	tool := mkfile(t, filepath.Join(inner, "go"), 0o755)
	if err := p.CheckPath("tool", tool); err != nil {
		t.Fatalf("precondition: %v", err)
	}
	if err := os.Chmod(top, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckPath("tool", tool); err == nil {
		t.Error("tool under a world-writable ancestor accepted")
	}
}

func TestTrustFollowsSymlinksAndChecksEveryHop(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d") // AC2: user-owned symlink into user-owned prefix is refused
	skipIfNoOwners(t)

	base := t.TempDir()
	p := policyTrustingMe(base)

	// Homebrew shape: a link in one directory to a file in another.
	bin := mkdir(t, filepath.Join(base, "bin"), 0o755)
	cellar := mkdir(t, filepath.Join(base, "cellar", "go"), 0o755)
	target := mkfile(t, filepath.Join(cellar, "go"), 0o755)
	link := filepath.Join(bin, "go")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckPath("tool", link); err != nil {
		t.Fatalf("clean link chain refused: %v", err)
	}

	// The link's directory is writable: the developer can repoint it.
	if err := os.Chmod(bin, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckPath("tool", link); err == nil {
		t.Error("link in a world-writable directory accepted")
	}
	if err := os.Chmod(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	// The target's directory is writable: the developer can swap the target.
	if err := os.Chmod(cellar, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckPath("tool", link); err == nil {
		t.Error("link to a file in a world-writable directory accepted")
	}
}

func TestTrustRefusesMissingPathsAndLoops(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipIfNoOwners(t)

	base := t.TempDir()
	p := policyTrustingMe(base)
	if err := p.CheckPath("tool", filepath.Join(base, "missing")); err == nil {
		t.Error("a missing path was accepted")
	}
	a, b := filepath.Join(base, "a"), filepath.Join(base, "b")
	if err := os.Symlink(b, a); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a, b); err != nil {
		t.Fatal(err)
	}
	if err := p.CheckPath("tool", a); err == nil {
		t.Error("a symlink loop was accepted")
	}
}

func TestTrustDefaultsToRootOnly(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipIfNoOwners(t)

	if os.Getuid() == 0 {
		t.Skip("running as root: the current user is trusted")
	}
	base := t.TempDir()
	tool := mkfile(t, filepath.Join(base, "go"), 0o755)
	if err := (TrustPolicy{StopAt: base}).CheckPath("tool", tool); err == nil {
		t.Fatal("the zero policy must trust root only, not the current user")
	}
}
