package broker

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestDefaultPackagePathsIncludeRegistryDir(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	if DefaultPackagePaths().RegistryDir == "" {
		t.Fatal("PackagePaths.RegistryDir is empty")
	}
}

// Without an explicit command the service runs in registry mode: it must not
// bake a machine-wide command (the 2.0.x default was `go test ./...`).
func TestLaunchdPlistDefaultsToRegistryModeWithoutBakedCommand(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	plist := RenderLaunchdPlist(PackagePaths{
		VerifyBinary: "/usr/local/libexec/rtmx/verify", SocketPath: "/var/run/rtmx/verify.sock",
		KeyPath: "/var/lib/rtmx/verify.key", RegistryDir: "/etc/rtmx/projects.d",
	}, nil)
	if !strings.Contains(plist, "--registry") || !strings.Contains(plist, "/etc/rtmx/projects.d") {
		t.Fatalf("plist lacks registry mode:\n%s", plist)
	}
	for _, banned := range []string{"--command", "go</string>", "./...</string>"} {
		if strings.Contains(plist, banned) {
			t.Fatalf("plist bakes a machine-wide command (%q):\n%s", banned, plist)
		}
	}
}

func TestLaunchdPlistExplicitCommandStillHonoredForFleetPins(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	plist := RenderLaunchdPlist(PackagePaths{VerifyBinary: "/v", SocketPath: "/s", KeyPath: "/k", RegistryDir: "/r"}, []string{"make", "verify"})
	if !strings.Contains(plist, "--command") || strings.Contains(plist, "--registry") {
		t.Fatalf("explicit command should select fixed-command mode:\n%s", plist)
	}
}

func TestSystemdUnitDefaultsToRegistryMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	unit := RenderSystemdUnit(PackagePaths{
		VerifyBinary: "/usr/bin/verify", SocketPath: "/run/rtmx/verify.sock",
		KeyPath: "/var/lib/rtmx/verify.key", RegistryDir: "/etc/rtmx/projects.d",
	}, nil)
	if !strings.Contains(unit, "--registry /etc/rtmx/projects.d") {
		t.Fatalf("unit lacks registry mode:\n%s", unit)
	}
	if strings.Contains(unit, "--command") || strings.Contains(unit, "go test") {
		t.Fatalf("unit bakes a machine-wide command:\n%s", unit)
	}
}
