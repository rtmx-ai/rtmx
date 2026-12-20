package broker

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func applyTestInstall(t *testing.T) (root string, paths PackagePaths, src []byte) {
	t.Helper()
	root = t.TempDir()
	srcPath := filepath.Join(t.TempDir(), "verify")
	src = []byte("#!/bin/sh\necho broker\n")
	if err := os.WriteFile(srcPath, src, 0o755); err != nil {
		t.Fatal(err)
	}
	paths = DefaultPackagePaths()
	plan := InstallPlan{Layout: InstallLayout{
		Root:         root,
		SourceBinary: srcPath,
		Paths:        paths,
	}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	return root, paths, src
}

func TestInstallWritesWorldReadableManifestWithoutKeyBytes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071f")

	root, paths, _ := applyTestInstall(t)
	if paths.ManifestPath == "" {
		t.Fatal("PackagePaths.ManifestPath is empty")
	}
	manifest := resolvePath(root, paths.ManifestPath)
	info, err := os.Stat(manifest)
	if err != nil {
		t.Fatalf("manifest missing after install: %v", err)
	}
	if runtime.GOOS != "windows" {
		if info.Mode().Perm()&0o044 == 0 {
			t.Fatalf("manifest mode %o is not world-readable", info.Mode().Perm())
		}
	}
	body, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(resolvePath(root, paths.KeyPath))
	if err != nil {
		t.Fatal(err)
	}
	if len(key) == 0 {
		t.Fatal("install did not write a signing key")
	}
	if bytes.Contains(body, key) {
		t.Fatal("manifest contains signing key bytes")
	}
	if bytes.Contains(bytes.ToLower(body), []byte("private")) {
		t.Fatalf("manifest mentions private key material: %s", body)
	}

	for _, goos := range []string{"darwin", "linux", "windows"} {
		p := packagePathsFor(goos)
		if p.ManifestPath == "" {
			t.Fatalf("%s PackagePaths.ManifestPath is empty", goos)
		}
	}
}

func TestInstallManifestDigestsMatchFilesOnDisk(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071f")

	root, paths, src := applyTestInstall(t)
	m, err := LoadInstallManifest(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(resolvePath(root, paths.VerifyBinary))
	if err != nil {
		t.Fatal(err)
	}
	if string(bin) != string(src) {
		t.Fatal("installed binary does not match the package source")
	}
	if m.VerifyBinaryDigest != FileDigest(bin) {
		t.Fatalf("verify binary digest %q, want %q", m.VerifyBinaryDigest, FileDigest(bin))
	}
	unit, err := os.ReadFile(resolvePath(root, unitPathFor(paths)))
	if err != nil {
		t.Fatal(err)
	}
	if m.UnitDigest != FileDigest(unit) {
		t.Fatalf("unit digest %q, want %q", m.UnitDigest, FileDigest(unit))
	}
	wantCmd := CommandDigest(nil, paths)
	if m.ConfiguredCommandDigest != wantCmd {
		t.Fatalf("command digest %q, want %q", m.ConfiguredCommandDigest, wantCmd)
	}
}

func TestMissingManifestIsLegacyInstall(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071f")

	root, paths, _ := applyTestInstall(t)
	if got := ClassifyInstall(root, paths); got != InstallCurrent {
		t.Fatalf("fresh install class = %q, want %q", got, InstallCurrent)
	}
	if err := os.Remove(resolvePath(root, paths.ManifestPath)); err != nil {
		t.Fatal(err)
	}
	if got := ClassifyInstall(root, paths); got != InstallLegacy {
		t.Fatalf("broker without manifest class = %q, want %q", got, InstallLegacy)
	}
	empty := t.TempDir()
	if got := ClassifyInstall(empty, paths); got != InstallAbsent {
		t.Fatalf("empty tree class = %q, want %q", got, InstallAbsent)
	}
}
