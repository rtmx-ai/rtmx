package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// A verify run rewrites files under the project's RTM directory (verify.meta,
// the database, attestations) before it asks the broker to attest. Those
// writes must not count as "uncommitted changes", in a monorepo subdirectory
// as much as at a repository root; git reports paths relative to the
// repository root, the exemption is relative to the project.

func trackedFixture(t *testing.T) (root, project, db string) {
	t.Helper()
	root = t.TempDir()
	project = filepath.Join(root, "proj")
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = root
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for rel, body := range map[string]string{
		"proj/.rtmx/database.csv":            "req_id\n",
		"proj/.rtmx/verify.meta":             "one\n",
		"proj/.rtmx/attestations/REQ-A.json": "{}\n",
		"proj/main.go":                       "package main\n",
		"sibling/other.txt":                  "x\n",
	} {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("config", "user.email", "t@example.com")
	git("config", "user.name", "t")
	git("add", "-A")
	git("-c", "commit.gpgsign=false", "commit", "-q", "-m", "init")
	return root, project, filepath.Join(project, ".rtmx", "database.csv")
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTrackedChangesIgnoresRTMDirWritesInAMonorepoSubdirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")

	root, project, db := trackedFixture(t)
	write(t, filepath.Join(project, ".rtmx", "verify.meta"), "two\n")
	write(t, filepath.Join(project, ".rtmx", "database.csv"), "req_id\nREQ-A\n")
	write(t, filepath.Join(project, ".rtmx", "attestations", "REQ-A.json"), "{\"a\":1}\n")
	got, err := trackedChanges(project, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("RTM directory writes counted as uncommitted changes: %v", got)
	}

	// Source in the project still counts, and so does a file outside it: the
	// broker verifies the whole commit.
	write(t, filepath.Join(project, "main.go"), "package main // edited\n")
	write(t, filepath.Join(root, "sibling", "other.txt"), "y\n")
	got, _ = trackedChanges(project, db)
	joined := strings.Join(got, ",")
	if len(got) != 2 || !strings.Contains(joined, "main.go") || !strings.Contains(joined, "other.txt") {
		t.Fatalf("want main.go and other.txt reported, got %v", got)
	}
}

// The "enable the broker" hint is for broker failures. Telling someone with a
// dirty tree to install the broker sends them the wrong way.
func TestBrokerSetupHintOnlyForBrokerFailures(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "")
	write(t, filepath.Join(f.dir, "ok_test.go"), "package a\nfunc TestOK(t *testing.T) {}\n")
	gitRun(t, f.dir, "add", "-A")
	gitRun(t, f.dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "add test")
	b := withBroker(t)
	withVerifyFlags(t, true, false, false)
	db := refuseDB(t, f, [3]string{"REQ-OK", "ok_test.go", "TestOK"})

	// Clean tree, unreachable broker: the hint applies.
	_, out := runPhase(t, f, db, []VerificationResult{newlyComplete("REQ-OK")})
	if b.calls != 1 || !strings.Contains(out, "rtmx broker repair") {
		t.Fatalf("broker failure should print the setup hint (calls=%d):\n%s", b.calls, out)
	}

	// Dirty tracked file: the broker is never contacted and the hint is absent.
	write(t, filepath.Join(f.dir, "README"), "changed\n")
	_, out = runPhase(t, f, db, []VerificationResult{newlyComplete("REQ-OK")})
	if b.calls != 1 {
		t.Fatalf("broker contacted despite uncommitted changes (calls=%d)", b.calls)
	}
	if !strings.Contains(out, "commit first") {
		t.Fatalf("expected the commit-first reason:\n%s", out)
	}
	if strings.Contains(out, "rtmx broker repair") {
		t.Fatalf("setup hint printed for a precondition failure:\n%s", out)
	}
}
