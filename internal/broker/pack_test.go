package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func skipWindowsPack(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("pack transport is exercised on unix; windows broker transport is not part of 2.1")
	}
}

func TestRepoIdentityIsRootCommit(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	dir, first := gitRepo(t)
	id, err := RepoIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id != first {
		t.Fatalf("RepoIdentity = %s, want root commit %s", id, first)
	}
	// A later commit does not change identity.
	if err := os.WriteFile(filepath.Join(dir, "more.txt"), []byte("more\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "more.txt"}, {"-c", "commit.gpgsign=false", "commit", "-m", "two"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	id2, err := RepoIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	if id2 != first {
		t.Fatalf("identity changed after a new commit: %s != %s", id2, first)
	}
}

// The elevated register child runs as root against a developer-owned
// repository. Git refuses that ("dubious ownership"), so identity lookup must
// not depend on safe.directory in the caller's config.
func TestRepoIdentityWorksOnRepoOwnedByAnotherUser(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	dir, first := gitRepo(t)
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	id, err := RepoIdentity(dir)
	if err != nil {
		t.Fatalf("RepoIdentity on foreign-owned repo: %v", err)
	}
	if id != first {
		t.Fatalf("RepoIdentity = %s, want %s", id, first)
	}
}

func TestPackCommitCarriesSnapshotNotHistory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	dir, sha := gitRepo(t)
	pack, err := PackCommit(dir, sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(pack) == 0 {
		t.Fatal("empty pack")
	}
	work, err := materializePack(t.TempDir(), sha, pack)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "ok.sh")); err != nil {
		t.Fatalf("snapshot missing ok.sh: %v", err)
	}
	head := strings.TrimSpace(gitOut(t, work, "rev-parse", "HEAD"))
	if head != sha {
		t.Fatalf("materialized HEAD = %s, want %s", head, sha)
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// The broker's WorkDir is empty in production: nothing in it is a git repo.
// A pack must be enough to verify a project.
func TestRunFromPackWorksWithEmptyWorkDir(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	pack, err := PackCommit(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	cfg := Config{WorkDir: empty, Command: okCommand(), Key: priv}
	res, err := cfg.Run(Request{
		RequirementID: "REQ-X-001",
		CommitSHA:     sha,
		RepoID:        sha,
		Pack:          pack,
		Gate:          GateResult{TestsPassed: 1},
	})
	if err != nil {
		t.Fatalf("run from pack with empty workdir: %v", err)
	}
	if res.Attestation == nil || res.Attestation.CommitSHA != sha || res.Attestation.RepoID != sha {
		t.Fatalf("attestation = %+v", res.Attestation)
	}
	entries, err := os.ReadDir(empty)
	if err != nil {
		t.Fatal(err)
	}
	// The persistent runner state (HOME, caches) is intentional and lives in
	// .runner; every per-run snapshot directory must be gone.
	for _, e := range entries {
		if e.Name() != ".runner" {
			t.Fatalf("per-run directory was not cleaned up: %v", entries)
		}
	}
}

func TestRunFromPackRejectsTamperedPack(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	pack, err := PackCommit(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte{}, pack...)
	tampered[len(tampered)/2] ^= 0xff
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Command: okCommand(), Key: priv}
	if _, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, Pack: tampered, Gate: GateResult{TestsPassed: 1}}); err == nil {
		t.Fatal("tampered pack was accepted")
	}
}

// A pack for commit A must not be accepted as evidence for commit B.
func TestRunFromPackRejectsShaNotInPack(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	pack, err := PackCommit(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Repeat("a", 40)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Command: okCommand(), Key: priv}
	if _, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: other, Pack: pack, Gate: GateResult{TestsPassed: 1}}); err == nil {
		t.Fatal("pack accepted for a commit it does not contain")
	}
}

func TestRunFromPackRejectsOversizePack(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Command: okCommand(), Key: priv, MaxPackBytes: 16}
	big := make([]byte, 64)
	if _, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: strings.Repeat("b", 40), Pack: big, Gate: GateResult{TestsPassed: 1}}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("err = %v, want too-large rejection", err)
	}
}
