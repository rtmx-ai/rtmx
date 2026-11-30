package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// One broker run executes the whole suite; signing N requirements must not
// cost N runs.
func TestRunBatchSignsEveryRequirementFromOneRun(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	id, _ := RepoIdentity(repo)
	pack, _ := PackCommit(repo, sha)

	counter := filepath.Join(t.TempDir(), "runs")
	// The registered command appends one line per execution.
	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(id, []string{"/bin/sh", "-c", "echo run >> " + counter}); err != nil {
		t.Fatal(err)
	}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &reg}
	res, err := cfg.Run(Request{
		RequirementIDs: []string{"REQ-A-001", "REQ-A-002", "REQ-A-003"},
		CommitSHA:      sha, RepoID: id, Pack: pack,
		Gate: GateResult{TestsPassed: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Attestations) != 3 {
		t.Fatalf("attestations = %d, want 3", len(res.Attestations))
	}
	seen := map[string]bool{}
	for _, a := range res.Attestations {
		seen[a.RequirementID] = true
		if err := attestation.Verify(pub, *a); err != nil {
			t.Fatalf("%s: %v", a.RequirementID, err)
		}
		if a.OutputHash != res.Attestations[0].OutputHash {
			t.Fatal("batch attestations disagree on the run's output hash")
		}
	}
	for _, want := range []string{"REQ-A-001", "REQ-A-002", "REQ-A-003"} {
		if !seen[want] {
			t.Fatalf("missing attestation for %s", want)
		}
	}
	raw, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "run"); n != 1 {
		t.Fatalf("command executed %d times, want exactly 1", n)
	}
	if res.Attestation == nil || res.Attestation.RequirementID != "REQ-A-001" {
		t.Fatalf("single-attestation field must mirror the first record, got %+v", res.Attestation)
	}
}

func TestRunBatchRejectsDuplicateAndEmptyIDs(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	id, _ := RepoIdentity(repo)
	pack, _ := PackCommit(repo, sha)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Command: okCommand()}
	for name, ids := range map[string][]string{
		"duplicate": {"REQ-A-001", "REQ-A-001"},
		"empty id":  {"REQ-A-001", " "},
	} {
		_, err := cfg.Run(Request{RequirementIDs: ids, CommitSHA: sha, RepoID: id, Pack: pack, Gate: GateResult{TestsPassed: 1}})
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

func TestClientSubmitBatchThroughSocket(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	repo, sha := gitRepo(t)
	id, _ := RepoIdentity(repo)
	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(id, okCommand()); err != nil {
		t.Fatal(err)
	}
	sock, pub := startRegistryBroker(t, reg)
	recs, err := Client{SocketPath: sock, RepoDir: repo}.SubmitBatch([]string{"REQ-A-001", "REQ-A-002"}, sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %d", len(recs))
	}
	for _, r := range recs {
		if err := attestation.Verify(pub, *r); err != nil {
			t.Fatalf("%s: %v", r.RequirementID, err)
		}
	}
}
