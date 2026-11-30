package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076b: what the installer writes puts the isolation in place.

func TestDefaultLayoutHasADistinctRunnerAccount(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	if runtime.GOOS == "windows" {
		t.Skip("the runner-account design does not cover Windows")
	}

	p := DefaultPackagePaths()
	if p.RunnerAccount != "rtmx-runner" {
		t.Fatalf("runner account = %q, want rtmx-runner", p.RunnerAccount)
	}
	if p.RunnerAccount == p.VerifierAccount {
		t.Fatal("the runner must not be the account that owns verifier state")
	}
}

func TestRenderedUnitsRunAsRootAndNameTheRunner(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")

	p := DefaultPackagePaths()
	p.RunnerAccount = "rtmx-runner"
	plist := RenderLaunchdPlist(p, nil)
	if strings.Contains(plist, "<key>UserName</key>") || strings.Contains(plist, "<key>GroupName</key>") {
		t.Errorf("launchd daemon must run as root:\n%s", plist)
	}
	if !strings.Contains(plist, "<string>--runner-user</string>\n\t\t<string>rtmx-runner</string>") {
		t.Errorf("launchd plist must pass --runner-user rtmx-runner:\n%s", plist)
	}
	unit := RenderSystemdUnit(p, nil)
	if strings.Contains(unit, "\nUser=") || strings.Contains(unit, "\nGroup=") {
		t.Errorf("systemd daemon must run as root:\n%s", unit)
	}
	if !strings.Contains(unit, "--runner-user rtmx-runner") {
		t.Errorf("systemd unit must pass --runner-user rtmx-runner:\n%s", unit)
	}
	// A fleet-pinned fixed command is isolated the same way.
	if !strings.Contains(RenderSystemdUnit(p, []string{"make", "test"}), "--runner-user rtmx-runner") {
		t.Error("fixed-command mode must also name the runner")
	}
}

func TestInstallStagesARootOwnedToolchainCopyAndPutsItOnThePath(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076d")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX toolchain provisioning")
	}

	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "verify")
	if err := os.WriteFile(src, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := InstallPlan{Layout: InstallLayout{Root: root, SourceBinary: src, Paths: DefaultPackagePaths(), GoRoot: fakeGoRoot(t)}}
	if err := plan.Apply(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(resolvePath(root, filepath.Join(ToolchainDir, "go", "bin", "go"))); err != nil {
		t.Fatalf("toolchain copy missing: %v", err)
	}
	if !strings.Contains(runnerPath(), GoToolchainBin) {
		t.Fatalf("the runner PATH must include the provisioned toolchain %s: %s", GoToolchainBin, runnerPath())
	}
}
