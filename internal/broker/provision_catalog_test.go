package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestDefaultPackagePathsIncludeCatalogDir(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")

	if got := DefaultPackagePaths().CatalogDir; got == "" || got != DefaultCatalogDir() {
		t.Fatalf("PackagePaths.CatalogDir = %q, want %q", got, DefaultCatalogDir())
	}
}

func TestServiceUnitsPassTheCatalogInRegistryMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")

	p := PackagePaths{VerifyBinary: "/v", SocketPath: "/s", KeyPath: "/k", RegistryDir: "/etc/rtmx/projects.d", CatalogDir: "/etc/rtmx/catalog.d"}
	plist := RenderLaunchdPlist(p, nil)
	unit := RenderSystemdUnit(p, nil)
	if !strings.Contains(plist, "--catalog") || !strings.Contains(plist, "/etc/rtmx/catalog.d") {
		t.Fatalf("plist lacks the catalog:\n%s", plist)
	}
	if !strings.Contains(unit, "--catalog /etc/rtmx/catalog.d") {
		t.Fatalf("unit lacks the catalog:\n%s", unit)
	}
	// A fleet pin (fixed command) runs no catalog.
	if pinned := RenderLaunchdPlist(p, []string{"make", "verify"}); strings.Contains(pinned, "--catalog") {
		t.Fatalf("fixed-command mode must not enable the catalog:\n%s", pinned)
	}
}

func TestInstallWritesDefaultCatalogAndKeepsAdminEdits(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")
	if runtime.GOOS == "windows" {
		t.Skip("catalog layout is exercised on unix")
	}

	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := DefaultPackagePaths()
	plan := InstallPlan{Layout: InstallLayout{Root: root, SourceBinary: src, Paths: paths}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	cat := Catalog{Dir: resolvePath(root, paths.CatalogDir)}
	snap := t.TempDir()
	if err := os.WriteFile(filepath.Join(snap, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, ok, err := cat.Match(snap, "")
	if err != nil || !ok || r.Command[0] != "go" {
		t.Fatalf("fresh install has no Go catalog entry: %+v ok=%v err=%v", r, ok, err)
	}

	// Admin edit survives an upgrade (a second Apply).
	if err := cat.Add(CatalogEntry{Name: "go", Detect: []string{"go.mod"}, Command: []string{"make", "check"}}); err != nil {
		t.Fatal(err)
	}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	r, _, _ = cat.Match(snap, "")
	if strings.Join(r.Command, " ") != "make check" {
		t.Fatalf("upgrade overwrote an administrator's catalog edit: %v", r.Command)
	}
}

func TestInstallWithFixedCommandWritesNoCatalog(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")
	if runtime.GOOS == "windows" {
		t.Skip("unix layout")
	}
	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "verify")
	_ = os.WriteFile(src, []byte("#!/bin/sh\n"), 0o755)
	paths := DefaultPackagePaths()
	plan := InstallPlan{Layout: InstallLayout{Root: root, SourceBinary: src, Paths: paths, Command: []string{"make", "verify"}}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(resolvePath(root, paths.CatalogDir)); err == nil {
		t.Fatal("a fleet-pinned install must not create a catalog")
	}
}
