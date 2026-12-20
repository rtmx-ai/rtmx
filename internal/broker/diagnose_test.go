package broker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestDiagnoseReportsBrokenWhenVerifierAccountMissing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071g")

	root, paths, _ := applyTestInstall(t)
	d := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup: func(string) error {
			return os.ErrNotExist
		},
	})
	if d.Health != HealthBroken {
		t.Fatalf("health = %q, want %q; findings=%v", d.Health, HealthBroken, d.Findings)
	}
	if !d.HasFinding("missing-account") {
		t.Fatalf("missing-account finding absent: %v", d.Findings)
	}
	if d.Remedy() != "rtmx broker repair" {
		t.Fatalf("remedy = %q", d.Remedy())
	}
}

func seedSocket(t *testing.T, root string, paths PackagePaths, mode os.FileMode) {
	t.Helper()
	sock := resolvePath(root, paths.SocketPath)
	if err := os.MkdirAll(filepath.Dir(sock), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sock, []byte{}, mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(sock, mode); err != nil {
		t.Fatal(err)
	}
}

func TestDiagnoseReportsBrokenWhenSocketModeBlocksDeveloper(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071g")

	root, paths, _ := applyTestInstall(t)
	seedSocket(t, root, paths, 0o660)
	d := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup:   func(string) error { return nil },
	})
	if d.Health != HealthBroken {
		t.Fatalf("health = %q, want %q; findings=%v", d.Health, HealthBroken, d.Findings)
	}
	if !d.HasFinding("socket") {
		t.Fatalf("socket finding absent: %v", d.Findings)
	}
}

func TestDiagnoseReportsHealthyInstall(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071g")

	root, paths, _ := applyTestInstall(t)
	seedSocket(t, root, paths, 0o666)
	d := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup:   func(string) error { return nil },
	})
	if d.Health != HealthHealthy {
		t.Fatalf("health = %q, want %q; findings=%v", d.Health, HealthHealthy, d.Findings)
	}
	if len(d.Findings) != 0 {
		t.Fatalf("healthy install has findings: %v", d.Findings)
	}
}
