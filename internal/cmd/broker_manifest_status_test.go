package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestBrokerStatusReportsLegacyInstallWithoutManifest(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071f")

	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho broker\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := broker.DefaultPackagePaths()
	plan := broker.InstallPlan{Layout: broker.InstallLayout{
		Root:         root,
		SourceBinary: src,
		Paths:        paths,
	}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}

	f := workspaceFixture(t)
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", root)
	t.Setenv("RTMX_VERIFIER_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))
	out, _ := runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if !strings.Contains(out, "install: current") {
		t.Fatalf("fresh install should report current:\n%s", out)
	}

	manifest := filepath.Join(root, strings.TrimPrefix(paths.ManifestPath, "/"))
	if paths.ManifestPath != "" && filepath.IsAbs(paths.ManifestPath) {
		// DESTDIR staging strips the leading separator; join from the staged root.
		rel := strings.TrimPrefix(filepath.ToSlash(paths.ManifestPath), "/")
		if vol := filepath.VolumeName(paths.ManifestPath); vol != "" {
			rel = strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(paths.ManifestPath), vol), "/")
		}
		manifest = filepath.Join(root, filepath.FromSlash(rel))
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	out, _ = runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if !strings.Contains(out, "install: legacy") {
		t.Fatalf("missing manifest should report legacy:\n%s", out)
	}
	if _, err := runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir()); err == nil {
		t.Fatal("legacy install must exit non-zero")
	}
}

func stagedPath(root, abs string) string {
	rel := strings.TrimPrefix(filepath.ToSlash(abs), "/")
	if vol := filepath.VolumeName(abs); vol != "" {
		rel = strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(abs), vol), "/")
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

func TestBrokerStatusHealthyInstallExitsZero(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071g")

	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(src, []byte("#!/bin/sh\necho broker\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := broker.DefaultPackagePaths()
	plan := broker.InstallPlan{Layout: broker.InstallLayout{
		Root:         root,
		SourceBinary: src,
		Paths:        paths,
	}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	sockFile := stagedPath(root, paths.SocketPath)
	if err := os.MkdirAll(filepath.Dir(sockFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sockFile, []byte{}, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sockFile, 0o666); err != nil {
		t.Fatal(err)
	}

	f := workspaceFixture(t)
	t.Setenv("RTMX_BROKER_INSTALL_ROOT", root)
	t.Setenv("RTMX_VERIFIER_SOCKET", startRealDaemon(t))
	out, err := runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if err != nil {
		t.Fatalf("healthy status exit: %v\n%s", err, out)
	}
	if !strings.Contains(out, "health: healthy") {
		t.Fatalf("healthy install should report healthy:\n%s", out)
	}
}

func TestBrokerStatusDoesNotRequestElevation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071g")

	calls := 0
	old := broker.ElevateOS
	broker.ElevateOS = func([]string) error {
		calls++
		return nil
	}
	t.Cleanup(func() { broker.ElevateOS = old })

	f := workspaceFixture(t)
	t.Setenv("RTMX_VERIFIER_SOCKET", filepath.Join(t.TempDir(), "missing.sock"))
	out, err := runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if err == nil {
		t.Fatalf("unhealthy status should exit non-zero:\n%s", out)
	}
	if calls != 0 {
		t.Fatalf("broker status requested elevation %d time(s):\n%s", calls, out)
	}
}
