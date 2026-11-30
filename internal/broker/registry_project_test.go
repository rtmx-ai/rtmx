package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// commitFile adds rel under dir, commits, and returns the new HEAD.
func commitFile(t *testing.T, dir, rel, content string, mode os.FileMode) string {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", rel}, {"-c", "commit.gpgsign=false", "commit", "-m", "add " + rel}, {"rev-parse", "HEAD"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		if args[0] == "rev-parse" {
			return strings.TrimSpace(string(out))
		}
	}
	return ""
}

func TestRegistryScopesCommandByProjectDir(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")

	reg := Registry{Dir: t.TempDir()}
	if err := reg.RegisterProject(testRepoID, "rtmx", []string{"go", "test", "./..."}); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterProject(testRepoID, "rtmx-sync", []string{"python3", "-m", "pytest"}); err != nil {
		t.Fatal(err)
	}
	a, err := reg.Resolve(testRepoID, "rtmx")
	if err != nil {
		t.Fatal(err)
	}
	b, err := reg.Resolve(testRepoID, "rtmx-sync")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(a.Command, " ") != "go test ./..." || a.Dir != "rtmx" || a.Source != SourceRegistry {
		t.Fatalf("rtmx runner = %+v", a)
	}
	if strings.Join(b.Command, " ") != "python3 -m pytest" || b.Dir != "rtmx-sync" {
		t.Fatalf("rtmx-sync runner = %+v", b)
	}
	// The repository root was never registered: other projects do not leak into it.
	if _, err := reg.Resolve(testRepoID, ""); !errors.Is(err, ErrUnregistered) {
		t.Fatalf("root resolve err = %v, want ErrUnregistered", err)
	}
	if _, err := reg.Lookup(testRepoID); !errors.Is(err, ErrUnregistered) {
		t.Fatalf("legacy Lookup err = %v, want ErrUnregistered", err)
	}
}

func TestLegacyRootEntryResolvesWithEmptyDir(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")

	reg := Registry{Dir: t.TempDir()}
	// Written as the first 2.1.0-dev registry wrote it (2.0.x had no registry): no dir field.
	legacy := `{"repo_id":"` + testRepoID + `","command":["make","test"]}` + "\n"
	if err := os.WriteFile(filepath.Join(reg.Dir, testRepoID+".json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := reg.Resolve(testRepoID, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(r.Command, " ") != "make test" || r.Dir != "" {
		t.Fatalf("legacy runner = %+v", r)
	}
}

func TestProjectDirValidation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")

	for _, ok := range []string{"", "rtmx", "services/api", "a.b/c_d-e"} {
		if err := ValidateProjectDir(ok); err != nil {
			t.Errorf("ValidateProjectDir(%q) = %v, want ok", ok, err)
		}
	}
	for _, bad := range []string{"..", "../x", "/abs", "a//b", "a/../b", "./a", "a/.", ".git", "a/.git/b", `a\b`, "a b", "a\x00b", "~"} {
		if err := ValidateProjectDir(bad); err == nil {
			t.Errorf("ValidateProjectDir(%q) accepted", bad)
		}
	}
	reg := Registry{Dir: t.TempDir()}
	if err := reg.RegisterProject(testRepoID, "../escape", []string{"true"}); err == nil {
		t.Fatal("RegisterProject accepted a traversal directory")
	}
	if _, err := reg.Resolve(testRepoID, "/abs"); err == nil || errors.Is(err, ErrUnregistered) {
		t.Fatalf("Resolve of an absolute dir: err = %v, want a validation error", err)
	}
}

func TestRunExecutesInProjectDirAndSignsIt(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")
	skipWindowsPack(t)

	repo, _ := gitRepo(t)
	sha := commitFile(t, repo, "sub/proj/check.sh", "#!/bin/sh\npwd\n", 0o755)
	id, _ := RepoIdentity(repo)
	pack, err := PackCommit(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	reg := Registry{Dir: t.TempDir()}
	if err := reg.RegisterProject(id, "sub/proj", []string{"./check.sh"}); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &reg}
	res, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, RepoID: id, ProjectDir: "sub/proj", Pack: pack, Gate: GateResult{TestsPassed: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(strings.TrimSpace(string(res.Output)), "/sub/proj") {
		t.Fatalf("command ran in %q, want .../sub/proj", strings.TrimSpace(string(res.Output)))
	}
	if res.Attestation.ProjectDir != "sub/proj" {
		t.Fatalf("attestation project_dir = %q", res.Attestation.ProjectDir)
	}
	// The root of the same repository was never registered.
	if _, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, RepoID: id, Pack: pack, Gate: GateResult{TestsPassed: 1}}); !errors.Is(err, ErrUnregistered) {
		t.Fatalf("root run err = %v, want ErrUnregistered", err)
	}
}

func TestRunRefusesProjectDirSymlinkLeavingSnapshot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")
	skipWindowsPack(t)

	repo, _ := gitRepo(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(repo, "evil")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_ = commitFile(t, repo, "evil.txt", "x\n", 0o644) // the symlink is added and committed explicitly below
	c := exec.Command("git", "add", "evil")
	c.Dir = repo
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git add evil: %v\n%s", err, out)
	}
	c = exec.Command("git", "-c", "commit.gpgsign=false", "commit", "-m", "symlink")
	c.Dir = repo
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	c = exec.Command("git", "rev-parse", "HEAD")
	c.Dir = repo
	out, _ := c.Output()
	sha := strings.TrimSpace(string(out))

	id, _ := RepoIdentity(repo)
	pack, _ := PackCommit(repo, sha)
	reg := Registry{Dir: t.TempDir()}
	if err := reg.RegisterProject(id, "evil", []string{"true"}); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &reg}
	_, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, RepoID: id, ProjectDir: "evil", Pack: pack, Gate: GateResult{TestsPassed: 1}})
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("err = %v, want a refusal naming the escape", err)
	}
}
