package broker

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestRepairConvergesLegacyFixturesToHealthy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071h")

	root, paths, src := applyTestInstall(t)
	srcPath := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(srcPath, src, 0o755); err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS != "windows" {
		sockDir := filepath.Dir(resolvePath(root, paths.SocketPath))
		if err := os.RemoveAll(sockDir); err != nil {
			t.Fatal(err)
		}
		seedSocket(t, root, paths, 0o660)
	}
	if unit := unitPathFor(paths); unit != "" {
		staged := resolvePath(root, unit)
		if err := os.WriteFile(staged, []byte("stale unit\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(resolvePath(root, paths.ManifestPath)); err != nil {
		t.Fatal(err)
	}

	before := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup:   func(string) error { return nil },
	})
	if before.Health == HealthHealthy {
		t.Fatalf("legacy fixture should not start healthy: %v", before.Findings)
	}

	if err := RepairInstall(InstallLayout{
		Root:         root,
		SourceBinary: srcPath,
		Paths:        paths,
	}); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if runtime.GOOS != "windows" {
		sock := resolvePath(root, paths.SocketPath)
		fi, err := os.Stat(sock)
		if err != nil {
			t.Fatalf("socket missing after repair: %v", err)
		}
		if fi.Mode().Perm() == 0o660 {
			t.Fatalf("socket mode %04o still blocks the developer", fi.Mode().Perm())
		}
	}

	after := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup:   func(string) error { return nil },
	})
	if after.Health != HealthHealthy {
		t.Fatalf("health after repair = %q, want %q; findings=%v", after.Health, HealthHealthy, after.Findings)
	}
}

func TestRepairPreservesSigningKeyBytesAndPublicKey(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071h")

	root, paths, src := applyTestInstall(t)
	srcPath := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(srcPath, src, 0o755); err != nil {
		t.Fatal(err)
	}
	keyPath := resolvePath(root, paths.KeyPath)
	before, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	privBefore, err := LoadKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	pubBefore := privBefore.Public().(ed25519.PublicKey)
	if err := WritePublicKey(PublicKeyPath(keyPath), privBefore); err != nil {
		t.Fatal(err)
	}
	pubFileBefore, err := os.ReadFile(PublicKeyPath(keyPath))
	if err != nil {
		t.Fatal(err)
	}

	if err := RepairInstall(InstallLayout{
		Root:         root,
		SourceBinary: srcPath,
		Paths:        paths,
	}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("repair changed signing key bytes")
	}
	privAfter, err := LoadKey(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	pubAfter := privAfter.Public().(ed25519.PublicKey)
	if !bytes.Equal(pubAfter, pubBefore) {
		t.Fatal("repair changed the public key")
	}
	pubFileAfter, err := os.ReadFile(PublicKeyPath(keyPath))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pubFileAfter, pubFileBefore) {
		t.Fatal("repair changed the published public key")
	}
}

func TestRepairSecondRunReportsNoChanges(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071h")

	root, paths, src := applyTestInstall(t)
	srcPath := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(srcPath, src, 0o755); err != nil {
		t.Fatal(err)
	}
	layout := InstallLayout{Root: root, SourceBinary: srcPath, Paths: paths}
	if _, err := RepairInstallReport(layout); err != nil {
		t.Fatal(err)
	}
	second, err := RepairInstallReport(layout)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Changes) != 0 {
		t.Fatalf("second repair reported changes: %v", second.Changes)
	}
}

func TestRotateKeyRetainsOldPublicKeyForVerify(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071h")

	dir := t.TempDir()
	keyPath := filepath.Join(dir, "verify.key")
	pubPath := PublicKeyPath(keyPath)
	policyPath := filepath.Join(dir, "policy.json")
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, priv, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WritePublicKey(pubPath, priv); err != nil {
		t.Fatal(err)
	}
	oldPub := priv.Public().(ed25519.PublicKey)

	oldID, newID, err := RotateKey(keyPath, pubPath, policyPath)
	if err != nil {
		t.Fatal(err)
	}
	if oldID == "" || newID == "" || oldID == newID {
		t.Fatalf("rotation ids old=%q new=%q", oldID, newID)
	}
	retained := RetainedPublicKeyPath(keyPath, oldID)
	got, err := LoadPublicKey(retained)
	if err != nil {
		t.Fatalf("retained public key missing: %v", err)
	}
	if !bytes.Equal(got, oldPub) {
		t.Fatal("retained public key does not match the pre-rotation key")
	}
	pol, err := LoadPolicy(policyPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	entry := pol.LookupKey(oldID)
	if entry == nil {
		t.Fatal("rotated-out key missing from policy")
	}
	if entry.Status != KeyStatusRetained {
		t.Fatalf("old key status = %q, want %q", entry.Status, KeyStatusRetained)
	}
	rec, err := attestation.Sign(priv, attestation.Payload{
		RequirementID: "REQ-MONO-071h",
		CommitSHA:     "abc123",
		Command:       "go test ./...",
		OutputHash:    attestation.HashOutput([]byte("ok")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := attestation.Verify(got, *rec); err != nil {
		t.Fatalf("retained public key did not verify a prior attestation: %v", err)
	}
}
