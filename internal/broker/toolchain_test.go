package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076d: a toolchain the broker runs is a root-owned copy that no
// developer account can modify. These tests cover the copy; ownership is
// root's only when the test runs as root.

func fakeGoRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "libexec")
	for p, mode := range map[string]os.FileMode{
		"bin/go":                        0o775, // group-writable, as some package managers leave it
		"pkg/tool/darwin_arm64/compile": 0o755,
		"src/fmt/print.go":              0o666,
		"VERSION":                       0o644,
	} {
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("go", filepath.Join(root, "bin", "golink")); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestProvisionToolchainCopiesAndRemovesGroupWorldWrite(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}

	src := fakeGoRoot(t)
	dst := filepath.Join(t.TempDir(), "toolchain", "go")
	if err := ProvisionToolchain(src, dst); err != nil {
		t.Fatal(err)
	}
	err := filepath.Walk(dst, func(p string, fi os.FileInfo, err error) error {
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
	if fi, err := os.Stat(filepath.Join(dst, "bin", "go")); err != nil || fi.Mode().Perm()&0o111 == 0 {
		t.Fatalf("the go binary must stay executable: %v", err)
	}
	if target, err := os.Readlink(filepath.Join(dst, "bin", "golink")); err != nil || target != "go" {
		t.Fatalf("symlinks must be preserved as links: %q, %v", target, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "src", "fmt", "print.go")); err != nil {
		t.Fatalf("source tree not copied: %v", err)
	}
}

func TestProvisionToolchainReplacesAnExistingCopyAndRefusesAnEmptySource(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}

	dst := filepath.Join(t.TempDir(), "go")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "stale"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ProvisionToolchain(fakeGoRoot(t), dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "stale")); err == nil {
		t.Error("an upgrade must replace the old copy, not merge into it")
	}
	if err := ProvisionToolchain(filepath.Join(t.TempDir(), "missing"), dst); err == nil {
		t.Error("a missing source must be an error")
	}
	if _, err := os.Stat(filepath.Join(dst, "bin", "go")); err != nil {
		t.Errorf("a failed provision must leave the previous copy intact: %v", err)
	}
	empty := t.TempDir()
	if err := ProvisionToolchain(empty, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Error("a source with no bin/go is not a Go root")
	}
}

func TestDetectGoRootFindsTheRootBehindASymlinkedBinary(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX symlinks")
	}

	root := fakeGoRoot(t)
	shim := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(shim, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "bin", "go"), filepath.Join(shim, "go")); err != nil {
		t.Fatal(err)
	}
	got, err := DetectGoRoot([]string{filepath.Join(shim, "go")})
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(root)
	if got != want {
		t.Fatalf("GOROOT = %s, want %s", got, want)
	}
	if _, err := DetectGoRoot([]string{filepath.Join(shim, "nothing")}); err == nil {
		t.Fatal("no candidate must be an error")
	}
}
