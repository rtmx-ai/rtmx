package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-069b: on macOS the daemon must not live under /usr/local, which is
// Homebrew's prefix on Intel Macs. The installer used to create
// /usr/local/libexec as root there, after which `brew upgrade` refused to run
// because it could not write its own prefix.

func TestDarwinDaemonLivesOutsideTheHomebrewPrefix(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")

	p := packagePathsFor("darwin")
	if p.VerifyBinary != "/opt/rtmx/libexec/verify" {
		t.Fatalf("darwin daemon = %q, want /opt/rtmx/libexec/verify", p.VerifyBinary)
	}
	if strings.HasPrefix(p.VerifyBinary, "/usr/local/") || strings.HasPrefix(p.VerifyBinary, "/opt/homebrew/") {
		t.Fatalf("daemon %q sits inside a Homebrew prefix", p.VerifyBinary)
	}
}

func TestLegacyDaemonPathsAreKnownOnlyWhereTheyExisted(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")

	if got := legacyVerifyBinaries("darwin"); len(got) != 1 || got[0] != "/usr/local/libexec/rtmx/verify" {
		t.Fatalf("darwin legacy = %v", got)
	}
	for _, goos := range []string{"linux", "windows"} {
		if got := legacyVerifyBinaries(goos); len(got) != 0 {
			t.Errorf("%s has no legacy daemon path, got %v", goos, got)
		}
	}
}

func legacyFixture(t *testing.T) (root string, current PackagePaths) {
	t.Helper()
	root = t.TempDir()
	legacy := filepath.Join(root, "usr", "local", "libexec", "rtmx", "verify")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("old daemon"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root, packagePathsFor("darwin")
}

func TestRemoveLegacyInstallRemovesTheOldDaemonAndItsEmptyDirectories(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ownership")
	}

	root, current := legacyFixture(t)
	// The directories were created by the installer, so they are owned by the
	// installing account (root in production, this user here).
	old := legacyOwnerUID
	legacyOwnerUID = uint32(os.Geteuid())
	t.Cleanup(func() { legacyOwnerUID = old })

	removed, err := removeLegacyInstall("darwin", root, current)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) == 0 {
		t.Fatal("nothing reported removed")
	}
	if _, err := os.Stat(filepath.Join(root, "usr", "local", "libexec")); err == nil {
		t.Error("the empty directory the installer created must go, or brew keeps refusing its own prefix")
	}
	if _, err := os.Stat(filepath.Join(root, "usr", "local")); err != nil {
		t.Error("only what the installer created may be removed, not /usr/local")
	}
}

func TestRemoveLegacyInstallLeavesADirectoryHomebrewOwns(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ownership")
	}

	root, current := legacyFixture(t)
	// A libexec owned by anyone but the installer is Homebrew's; leave it.
	old := legacyOwnerUID
	legacyOwnerUID = uint32(os.Geteuid()) + 1
	t.Cleanup(func() { legacyOwnerUID = old })

	if _, err := removeLegacyInstall("darwin", root, current); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "usr", "local", "libexec")); err != nil {
		t.Error("a directory not owned by the installer must be left alone")
	}
	if _, err := os.Stat(filepath.Join(root, "usr", "local", "libexec", "rtmx", "verify")); err == nil {
		t.Error("the old daemon binary is ours and must still be removed")
	}
}

func TestRemoveLegacyInstallKeepsOtherFilesInTheDirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ownership")
	}

	root, current := legacyFixture(t)
	other := filepath.Join(root, "usr", "local", "libexec", "other-tool")
	if err := os.WriteFile(other, []byte("not ours"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := legacyOwnerUID
	legacyOwnerUID = uint32(os.Geteuid())
	t.Cleanup(func() { legacyOwnerUID = old })

	if _, err := removeLegacyInstall("darwin", root, current); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("removed a file the installer never wrote")
	}
}

func TestRemoveLegacyInstallIsANoOpWhenThereIsNothingToMigrate(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")

	removed, err := removeLegacyInstall("darwin", t.TempDir(), packagePathsFor("darwin"))
	if err != nil || len(removed) != 0 {
		t.Fatalf("clean machine: removed=%v err=%v", removed, err)
	}
	if removed, err := removeLegacyInstall("linux", t.TempDir(), packagePathsFor("linux")); err != nil || len(removed) != 0 {
		t.Fatalf("linux: removed=%v err=%v", removed, err)
	}
}

func TestRemoveLegacyInstallNeverRemovesTheCurrentDaemon(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069b")

	root := t.TempDir()
	cur := packagePathsFor("darwin")
	cur.VerifyBinary = "/usr/local/libexec/rtmx/verify" // an operator pinned the old location
	bin := filepath.Join(root, "usr", "local", "libexec", "rtmx", "verify")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("daemon"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := removeLegacyInstall("darwin", root, cur); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatal("removed the daemon that is the current install")
	}
}
