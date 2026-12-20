package broker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

type brokerHostFixture struct {
	Release         string `json:"release"`
	MissingAccount  bool   `json:"missing_account"`
	MissingManifest bool   `json:"missing_manifest"`
	SocketMode      string `json:"socket_mode"`
}

func loadBrokerHostFixture(t *testing.T, release string) brokerHostFixture {
	t.Helper()
	path := filepath.Join("testdata", "host-state", "upgrade", release, "fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("broker %s fixture missing: %v", release, err)
	}
	var f brokerHostFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.Release != release {
		t.Fatalf("fixture release = %q, want %q", f.Release, release)
	}
	return f
}

func TestHostStateFixtureBroker201And203Exist(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	f201 := loadBrokerHostFixture(t, "2.0.1")
	if !f201.MissingAccount || !f201.MissingManifest {
		t.Fatalf("2.0.1 fixture = %+v, want missing account and manifest", f201)
	}
	f203 := loadBrokerHostFixture(t, "2.0.3")
	if f203.SocketMode != "0660" {
		t.Fatalf("2.0.3 fixture socket_mode = %q, want 0660", f203.SocketMode)
	}

	root, paths, src := applyTestInstall(t)
	srcPath := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(srcPath, src, 0o755); err != nil {
		t.Fatal(err)
	}

	if f201.MissingManifest {
		if err := os.Remove(resolvePath(root, paths.ManifestPath)); err != nil {
			t.Fatal(err)
		}
	}
	d201 := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup: func(string) error {
			if f201.MissingAccount {
				return os.ErrNotExist
			}
			return nil
		},
	})
	if d201.Health == HealthHealthy {
		t.Fatal("2.0.1 fixture should not diagnose healthy")
	}
	if !d201.HasFinding("missing-account") || !d201.HasFinding("legacy") {
		t.Fatalf("2.0.1 findings = %v", d201.Findings)
	}

	if runtime.GOOS != "windows" && f203.SocketMode == "0660" {
		seedSocket(t, root, paths, 0o660)
		d203 := DiagnoseBroker(DiagnoseOptions{
			Root:            root,
			Paths:           paths,
			SocketReachable: true,
			AccountLookup:   func(string) error { return nil },
		})
		if !d203.HasFinding("socket") {
			t.Fatalf("2.0.3 findings = %v", d203.Findings)
		}
	}

	if err := RepairInstall(InstallLayout{
		Root:         root,
		SourceBinary: srcPath,
		Paths:        paths,
	}); err != nil {
		t.Fatalf("repair from host-state fixtures: %v", err)
	}
	after := DiagnoseBroker(DiagnoseOptions{
		Root:            root,
		Paths:           paths,
		SocketReachable: true,
		AccountLookup:   func(string) error { return nil },
	})
	if after.Health != HealthHealthy {
		t.Fatalf("health after repair = %q; findings=%v", after.Health, after.Findings)
	}
}
