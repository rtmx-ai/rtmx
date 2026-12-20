package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func rtmxModuleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestPackageUpgradeHookRepairsLegacyFixtureToHealthy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071i")

	rootMod := rtmxModuleRoot(t)
	postinstall, err := os.ReadFile(filepath.Join(rootMod, "packaging", "nfpm", "postinstall.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(postinstall), "broker repair") {
		t.Fatalf("deb/rpm postinstall must invoke broker repair, got:\n%s", postinstall)
	}
	goreleaser, err := os.ReadFile(filepath.Join(rootMod, ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(goreleaser), `"broker", "repair"`) && !strings.Contains(string(goreleaser), "broker repair") {
		t.Fatal("Homebrew post_install must invoke broker repair")
	}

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
		t.Fatalf("hook repair path: %v", err)
	}

	after := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup:   func(string) error { return nil },
	})
	if after.Health != HealthHealthy {
		t.Fatalf("health after hook repair = %q, want %q; findings=%v", after.Health, HealthHealthy, after.Findings)
	}
}
