package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

const testRepoID = "0123456789abcdef0123456789abcdef01234567"

func TestRegistryRegisterAndLookup(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	reg := Registry{Dir: filepath.Join(t.TempDir(), "projects.d")}
	if err := reg.Register(testRepoID, []string{"python3", "-m", "pytest", "-q"}); err != nil {
		t.Fatal(err)
	}
	got, err := reg.Lookup(testRepoID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, " ") != "python3 -m pytest -q" {
		t.Fatalf("Lookup = %v", got)
	}
}

func TestRegistryUnregisteredFailsClosedWithInstructions(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	reg := Registry{Dir: t.TempDir()}
	_, err := reg.Lookup(testRepoID)
	if !errors.Is(err, ErrUnregistered) {
		t.Fatalf("err = %v, want ErrUnregistered", err)
	}
	if !strings.Contains(err.Error(), "rtmx broker register") {
		t.Fatalf("error lacks registration instructions: %v", err)
	}
}

func TestRegistryRejectsBadInput(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(testRepoID, nil); err == nil {
		t.Fatal("empty command accepted")
	}
	for _, bad := range []string{"", "../escape", "not-a-sha", "ABC"} {
		if err := reg.Register(bad, []string{"true"}); err == nil {
			t.Fatalf("repo id %q accepted", bad)
		}
		if _, err := reg.Lookup(bad); err == nil || errors.Is(err, ErrUnregistered) {
			t.Fatalf("lookup of invalid id %q: err = %v, want a validation error", bad, err)
		}
	}
}

// The developer (and therefore the agent) must not be able to edit what the
// verifier runs. A registry entry that group or world can write is refused.
func TestRegistryRefusesWritableEntries(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")
	if runtime.GOOS == "windows" {
		t.Skip("unix permission model")
	}
	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(testRepoID, []string{"true"}); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(reg.Dir, testRepoID+".json")
	if err := os.Chmod(entry, 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Lookup(testRepoID); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("err = %v, want a writable-entry refusal", err)
	}
	if err := os.Chmod(entry, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(reg.Dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Lookup(testRepoID); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("err = %v, want a writable-directory refusal", err)
	}
}

func TestRegistryEntryIdentityMustMatchFileName(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	dir := t.TempDir()
	other := strings.Repeat("a", 40)
	body := `{"repo_id":"` + other + `","command":["true"]}`
	if err := os.WriteFile(filepath.Join(dir, testRepoID+".json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Registry{Dir: dir}).Lookup(testRepoID); err == nil {
		t.Fatal("entry whose repo_id differs from its file name was accepted")
	}
}

func TestRunUsesRegisteredCommandNotClientOrBaked(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	id, err := RepoIdentity(repo)
	if err != nil {
		t.Fatal(err)
	}
	pack, err := PackCommit(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(id, okCommand()); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	// The baked Command would fail; only the registry command succeeds.
	cfg := Config{WorkDir: t.TempDir(), Command: []string{"false"}, Key: priv, Registry: &reg}
	res, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, RepoID: id, Pack: pack, Gate: GateResult{TestsPassed: 1}})
	if err != nil {
		t.Fatalf("registered project failed: %v", err)
	}
	if res.Attestation.Command != strings.Join(okCommand(), " ") {
		t.Fatalf("attested command = %q, want the registered command", res.Attestation.Command)
	}
}

func TestRunWithRegistryRefusesUnregisteredRepo(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	id, _ := RepoIdentity(repo)
	pack, _ := PackCommit(repo, sha)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Command: okCommand(), Key: priv, Registry: &Registry{Dir: t.TempDir()}}
	_, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, RepoID: id, Pack: pack, Gate: GateResult{TestsPassed: 1}})
	if !errors.Is(err, ErrUnregistered) {
		t.Fatalf("err = %v, want ErrUnregistered (no fallback to the baked command)", err)
	}
}

func TestRunWithRegistryRequiresRepoID(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")
	skipWindowsPack(t)

	repo, sha := gitRepo(t)
	pack, _ := PackCommit(repo, sha)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Command: okCommand(), Key: priv, Registry: &Registry{Dir: t.TempDir()}}
	if _, err := cfg.Run(Request{RequirementID: "REQ-X-001", CommitSHA: sha, Pack: pack, Gate: GateResult{TestsPassed: 1}}); err == nil {
		t.Fatal("request without repo_id was accepted in registry mode")
	}
}
