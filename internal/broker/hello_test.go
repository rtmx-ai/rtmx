package broker

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-075f: the daemon identifies itself; clients warn on a mismatch.

func TestHelloReportsVersionWireVersionsAndMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	old := BuildVersion
	BuildVersion = "9.9.9-test"
	t.Cleanup(func() { BuildVersion = old })

	cases := map[string]struct {
		cfg  ServeConfig
		mode string
	}{
		"fixed":            {ServeConfig{Command: okCommand()}, ModeFixed},
		"registry":         {ServeConfig{RegistryDir: t.TempDir(), RegistryOnly: true, CatalogDir: t.TempDir()}, ModeRegistry},
		"registry-nocat":   {ServeConfig{RegistryDir: t.TempDir()}, ModeRegistry},
		"registry+catalog": {ServeConfig{RegistryDir: t.TempDir(), CatalogDir: t.TempDir()}, ModeRegistryCatalog},
	}
	for name, tc := range cases {
		sock, _ := startServeBroker(t, tc.cfg)
		st, err := Hello(sock)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if st.Legacy || st.Version != "9.9.9-test" || st.Mode != tc.mode {
			t.Errorf("%s: %+v, want version 9.9.9-test mode %s", name, st, tc.mode)
		}
		if len(st.SupportedVersions) != 2 || st.SupportedVersions[0] != 0 || st.SupportedVersions[1] != 1 {
			t.Errorf("%s: supported = %v, want [0 1]", name, st.SupportedVersions)
		}
	}
}

func TestHelloIsRefusedAtV0AndForUnknownOps(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	sock, _ := startFixedBroker(t)
	for name, raw := range map[string]string{
		"hello at v0":   `{"op":"hello"}`,
		"unknown op":    `{"v":1,"op":"reboot"}`,
		"unknown op v0": `{"op":"reboot","requirement_id":"R","commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
	} {
		resp := exchange(t, sock, raw)
		if resp == nil || resp["ok"] != false || resp["code"] != "bad_request" {
			t.Errorf("%s: %v", name, resp)
		}
	}
}

func TestHelloAgainstALegacyDaemonReportsLegacy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	// A daemon that predates hello ignores op and v, and fails for want of a
	// commit, in the v0 shape.
	d := startFakeDaemon(t, func(map[string]any) any {
		return map[string]any{"ok": false, "error": "broker: requirement id is required"}
	})
	st, err := Hello(d.sock)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Legacy || st.Version != "" {
		t.Fatalf("%+v, want Legacy", st)
	}
}

func TestHelloReportsAnUnreachableBroker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	if _, err := Hello(shortSock(t, "none")); err == nil {
		t.Fatal("expected an error for a missing socket")
	}
}

func TestCompatibilityWarningsNameTheRepair(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	cases := []struct {
		name string
		st   DaemonStatus
		want string // substring of the warning; "" = no warning
	}{
		{"current", DaemonStatus{Version: "2.1.0", SupportedVersions: []int{0, 1}, Mode: ModeRegistry}, ""},
		{"legacy", DaemonStatus{Legacy: true, SupportedVersions: []int{0}}, "rtmx broker upgrade"},
		{"older", DaemonStatus{Version: "2.0.9", SupportedVersions: []int{0}, Mode: ModeRegistry}, "rtmx broker upgrade"},
		{"newer", DaemonStatus{Version: "3.0.0", SupportedVersions: []int{1, 2}, Mode: ModeRegistry}, "upgrade rtmx"},
	}
	for _, tc := range cases {
		got := tc.st.Compatibility()
		if tc.want == "" && got != "" {
			t.Errorf("%s: unexpected warning %q", tc.name, got)
		}
		if tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("%s: warning %q should mention %q", tc.name, got, tc.want)
		}
	}
}

func TestVersionIsNeverTakenFromTheClient(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	// A client cannot make the daemon claim a version: hello takes no input
	// other than v and op, and the answer comes from the build.
	sock, _ := startFixedBroker(t)
	resp := exchange(t, sock, `{"v":1,"op":"hello","daemon":{"version":"evil","mode":"fixed"}}`)
	d, _ := resp["daemon"].(map[string]any)
	if d == nil || d["version"] == "evil" {
		t.Fatalf("daemon identity was influenced by the request: %v", resp)
	}
}
