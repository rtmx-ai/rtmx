package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076d: the trust policy is enforced where the broker acts on a
// path: the tool it is about to execute, and the admin-owned registry and
// catalog it reads.

// nobodyTrusted stands for "the developer owns everything here".
var nobodyTrusted = &TrustPolicy{TrustedUIDs: []uint32{4242424}}

func TestRunRefusesADeveloperOwnedToolAndExecutesNothing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	rtmx.Req(t, "REQ-GO-097")
	skipWindowsPack(t)
	skipIfNoOwners(t)

	id, sha, pack := runFixture(t)
	marker := filepath.Join(t.TempDir(), "ran")
	// An absolute, developer-owned tool.
	tool := mkfile(t, filepath.Join(t.TempDir(), "tool.sh"), 0o755)
	if err := os.WriteFile(tool, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Command: []string{tool}, Trust: nobodyTrusted}
	_, err := cfg.Run(okReq(id, sha, pack))
	if err == nil || !strings.Contains(err.Error(), "not trustworthy") {
		t.Fatalf("a developer-owned tool must be refused as untrustworthy, got %v", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("the refused tool ran anyway")
	}
}

func TestRunResolvesPathToolsThroughThePolicyToo(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipWindowsPack(t)
	skipIfNoOwners(t)

	id, sha, pack := runFixture(t)
	t.Setenv("PATH", "/bin:/usr/bin")
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Command: []string{"sh", "-c", "true"}, Trust: nobodyTrusted}
	if _, err := cfg.Run(okReq(id, sha, pack)); err == nil || !strings.Contains(err.Error(), "not trustworthy") {
		t.Fatalf("a PATH-resolved tool must be checked, got %v", err)
	}
}

func TestRunAllowsRootOwnedSystemToolsUnderTheDefaultPolicy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipWindowsPack(t)
	skipIfNoOwners(t)

	id, sha, pack := runFixture(t)
	t.Setenv("PATH", "/bin:/usr/bin")
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Command: []string{"sh", "-c", "true"}, Trust: &TrustPolicy{}}
	if _, err := cfg.Run(okReq(id, sha, pack)); err != nil {
		t.Fatalf("a root-owned system tool must be accepted: %v", err)
	}
}

func TestRelativeToolsFromTheSnapshotAreNotTrustChecked(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipWindowsPack(t)
	skipIfNoOwners(t)

	// ./ok.sh is repository content: it is the code under test, and the runner
	// account (076b) is what contains it, not the trust policy.
	id, sha, pack := runFixture(t)
	t.Setenv("PATH", "/bin:/usr/bin")
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Command: []string{"./ok.sh"}, Trust: &TrustPolicy{}}
	if _, err := cfg.Run(okReq(id, sha, pack)); err != nil {
		t.Fatalf("a snapshot-relative tool must not be trust checked: %v", err)
	}
}

func TestRegistryAndCatalogAreCheckedForOwnerAndAncestors(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d") // AC3: admin registry/catalog dirs checked for owner and write bits
	skipIfNoOwners(t)

	id, _, _ := runFixture(t)
	reg := Registry{Dir: filepath.Join(t.TempDir(), "projects.d"), Trust: nobodyTrusted}
	// Write without the policy (an administrator provisioning), read with it.
	if err := (Registry{Dir: reg.Dir}).Register(id, []string{"true"}); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Resolve(id, ""); err == nil || !strings.Contains(err.Error(), "not trustworthy") {
		t.Fatalf("a developer-owned registry must be refused, got %v", err)
	}

	cat := Catalog{Dir: filepath.Join(t.TempDir(), "catalog.d"), Trust: nobodyTrusted}
	if err := (Catalog{Dir: cat.Dir}).Add(CatalogEntry{Name: "shell", Detect: []string{"ok.sh"}, Command: okCommand()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cat.Match(t.TempDir(), ""); err == nil || !strings.Contains(err.Error(), "not trustworthy") {
		t.Fatalf("a developer-owned catalog must be refused, got %v", err)
	}
}

func TestPathSearchSkipsUntrustedDirectoriesAndFallsThrough(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	skipIfNoOwners(t)

	base := t.TempDir()
	// A developer-writable directory first on PATH holds a "go"; a trusted one
	// later holds the real one. The broker must run the real one, not fail and
	// not run the first.
	evil := mkdir(t, filepath.Join(base, "evil"), 0o777)
	mkfile(t, filepath.Join(evil, "go"), 0o755)
	good := mkdir(t, filepath.Join(base, "good"), 0o755)
	want := mkfile(t, filepath.Join(good, "go"), 0o755)

	policy := TrustPolicy{TrustedUIDs: []uint32{uint32(os.Getuid())}, StopAt: base}
	got, err := lookPathTrusted("go", evil+string(os.PathListSeparator)+good, &policy)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("resolved %s, want the trusted %s", got, want)
	}

	// Only the untrusted one exists: the error says why, not "not found".
	_, err = lookPathTrusted("go", evil, &policy)
	if err == nil || !strings.Contains(err.Error(), "not trustworthy") {
		t.Fatalf("an untrusted-only PATH must report the trust failure, got %v", err)
	}

	// No policy: first match wins, as before.
	got, err = lookPathTrusted("go", evil+string(os.PathListSeparator)+good, nil)
	if err != nil || !strings.HasPrefix(got, evil) {
		t.Fatalf("without a policy the first PATH match is used: %s, %v", got, err)
	}
}
