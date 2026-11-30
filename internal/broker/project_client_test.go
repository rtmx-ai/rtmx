package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestProjectPrefixAndRepoRoot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")

	repo, _ := gitRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "sub", "proj"), 0o755); err != nil {
		t.Fatal(err)
	}
	if p, err := ProjectPrefix(repo); err != nil || p != "" {
		t.Fatalf("root prefix = %q, %v", p, err)
	}
	if p, err := ProjectPrefix(filepath.Join(repo, "sub", "proj")); err != nil || p != "sub/proj" {
		t.Fatalf("subdir prefix = %q, %v", p, err)
	}
	root, err := RepoRoot(filepath.Join(repo, "sub"))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(repo)
	got, _ := filepath.EvalSymlinks(root)
	if got != want {
		t.Fatalf("RepoRoot = %q, want %q", got, want)
	}
}

func TestClientSendsProjectDirAndMonorepoProjectsVerifySeparately(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")

	repo, _ := gitRepo(t)
	commitFile(t, repo, "alpha/check.sh", "#!/bin/sh\necho alpha\n", 0o755)
	sha := commitFile(t, repo, "beta/check.sh", "#!/bin/sh\necho beta\n", 0o755)
	id, _ := RepoIdentity(repo)
	reg := Registry{Dir: t.TempDir()}
	for _, d := range []string{"alpha", "beta"} {
		if err := reg.RegisterProject(id, d, []string{"./check.sh"}); err != nil {
			t.Fatal(err)
		}
	}
	sock, pub := startRegistryBroker(t, reg)
	for _, d := range []string{"alpha", "beta"} {
		recs, err := Client{SocketPath: sock, RepoDir: filepath.Join(repo, d)}.SubmitBatch([]string{"REQ-X-001"}, sha)
		if err != nil {
			t.Fatalf("%s: %v", d, err)
		}
		if recs[0].ProjectDir != d {
			t.Fatalf("%s: record project_dir = %q", d, recs[0].ProjectDir)
		}
		if !strings.Contains(string(mustOutput(t, sock, repo, d, sha)), d) {
			t.Fatalf("%s did not run its own command", d)
		}
		_ = pub
	}
}

// mustOutput resubmits to read the command output (SubmitBatch returns records only).
func mustOutput(t *testing.T, sock, repo, dir, sha string) []byte {
	t.Helper()
	res, err := Client{SocketPath: sock, RepoDir: filepath.Join(repo, dir)}.SubmitCommit("REQ-X-001", sha)
	if err != nil {
		t.Fatal(err)
	}
	return res.Output
}

func TestDaemonResolvesCatalogForUnregisteredProjectOverSocket(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")

	repo, _ := gitRepo(t)
	commitFile(t, repo, "svc/marker.txt", "x\n", 0o644)
	sha := commitFile(t, repo, "svc/run.sh", "#!/bin/sh\necho svc-ok\n", 0o755)
	cat := catalogWith(t, CatalogEntry{Name: "svc", Detect: []string{"marker.txt", "run.sh"}, Command: []string{"./run.sh"}})
	sock, _ := startServeBroker(t, ServeConfig{RegistryDir: t.TempDir(), CatalogDir: cat.Dir})
	res, err := Client{SocketPath: sock, RepoDir: filepath.Join(repo, "svc")}.SubmitCommit("REQ-X-001", sha)
	if err != nil {
		t.Fatalf("catalog project over the socket: %v", err)
	}
	if !strings.Contains(string(res.Output), "svc-ok") || res.Attestation.ProjectDir != "svc" {
		t.Fatalf("output %q, record %+v", res.Output, res.Attestation)
	}

	// Registry-only daemon refuses the same project.
	sock2, _ := startServeBroker(t, ServeConfig{RegistryDir: t.TempDir(), CatalogDir: cat.Dir, RegistryOnly: true})
	if _, err := (Client{SocketPath: sock2, RepoDir: filepath.Join(repo, "svc")}).SubmitCommit("REQ-X-001", sha); err == nil || !strings.Contains(err.Error(), "registry-only") {
		t.Fatalf("registry-only daemon: err = %v", err)
	}
}
