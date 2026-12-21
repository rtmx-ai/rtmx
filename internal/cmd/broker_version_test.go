package cmd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-075f: broker status shows the daemon's identity without sudo, and
// verify warns when the daemon is older or newer than this rtmx supports.

func shortSocket(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix socket protocol")
	}
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("rtmx-cmd-%d-%d.sock", os.Getpid(), time.Now().UnixNano()%1000000))
	t.Cleanup(func() { _ = os.Remove(sock) })
	return sock
}

func startRealDaemon(t *testing.T) string {
	t.Helper()
	sock := shortSocket(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = broker.Serve(ctx, broker.ServeConfig{SocketPath: sock, WorkDir: t.TempDir(), Command: []string{"true"}, Key: priv, AllowSameUserRunner: true})
	}()
	for i := 0; !broker.SocketReachable(sock); i++ {
		if i > 250 {
			t.Fatal("daemon never became reachable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return sock
}

// startLegacyDaemon answers like a broker that predates hello: it ignores op
// and v and fails for want of a commit.
func startLegacyDaemon(t *testing.T) string {
	t.Helper()
	sock := shortSocket(t)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				var req map[string]any
				_ = json.NewDecoder(conn).Decode(&req)
				_ = json.NewEncoder(conn).Encode(map[string]any{"ok": false, "error": "broker: requirement id is required"})
			}()
		}
	}()
	return sock
}

func TestBrokerStatusShowsDaemonIdentity(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	f := workspaceFixture(t)
	t.Setenv("RTMX_VERIFIER_SOCKET", startRealDaemon(t))
	out, err := runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if err != nil && !strings.Contains(out, "daemon: version ") {
		t.Fatalf("status failed: %v\n%s", err, out)
	}
	for _, want := range []string{"daemon: version " + broker.BuildVersion, "protocol 0, 1", "mode fixed"} {
		if !strings.Contains(out, want) {
			t.Errorf("status should print %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "speaks protocol") || strings.Contains(out, "older than this rtmx") {
		t.Errorf("a current daemon must not warn about its version:\n%s", out)
	}
	// This daemon was started with the unsafe opt-out, and status says so.
	if !strings.Contains(out, "isolation same-user") || !strings.Contains(out, "signing key") {
		t.Errorf("status should report the missing isolation:\n%s", out)
	}
}

func TestBrokerStatusWarnsAboutALegacyDaemonAndNamesTheRepair(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	f := workspaceFixture(t)
	t.Setenv("RTMX_VERIFIER_SOCKET", startLegacyDaemon(t))
	out, _ := runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if !strings.Contains(out, "daemon: older") {
		t.Errorf("status should say the daemon is older:\n%s", out)
	}
	if !strings.Contains(out, "warning:") || !strings.Contains(out, "rtmx broker upgrade") {
		t.Errorf("status should warn and name the repair:\n%s", out)
	}
}

func TestBrokerRepairYesAsRootNeedsNoPrompt(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071h")

	c := newBrokerCmdForTest()
	repair, _, err := c.Find([]string{"repair"})
	if err != nil || repair == nil {
		t.Fatalf("repair command: %v", err)
	}
	if repair.Flags().Lookup("yes") == nil {
		t.Fatal("broker repair is missing --yes")
	}
	if broker.IsPrivileged() {
		return
	}

	calls := 0
	var argv []string
	old := broker.ElevateOS
	broker.ElevateOS = func(a []string) error {
		calls++
		argv = a
		return nil
	}
	t.Cleanup(func() { broker.ElevateOS = old })

	_, _ = runBrokerCmd(t, t.TempDir(), "repair", "--yes")
	if calls != 1 {
		t.Fatalf("elevations = %d, want 1", calls)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "--yes") {
		t.Fatalf("elevated fleet repair missing --yes: %q", joined)
	}
}

func TestBrokerRepairIsAnAliasOfUpgrade(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	c := newBrokerCmd()
	got, _, err := c.Find([]string{"repair"})
	if err != nil || got == nil || got.Name() != "upgrade" {
		t.Fatalf("repair should resolve to upgrade: %v %v", got, err)
	}
}

func TestAttestWarnsWhenTheDaemonIsOlder(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	f := newAttestFixture(t, "")
	t.Setenv("RTMX_VERIFIER_SOCKET", startLegacyDaemon(t))
	var notice bytes.Buffer
	old := brokerNoticeWriter
	brokerNoticeWriter = &notice
	t.Cleanup(func() { brokerNoticeWriter = old })

	_ = attestRequirements(f.dir, f.dbPath, []string{"REQ-X-001"}, false, false)
	if !strings.Contains(notice.String(), "rtmx broker upgrade") {
		t.Fatalf("verify should warn about the older daemon and name the repair; got %q", notice.String())
	}
}

func TestAttestIsSilentWhenTheDaemonMatches(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	f := newAttestFixture(t, "")
	t.Setenv("RTMX_VERIFIER_SOCKET", startRealDaemon(t))
	var notice bytes.Buffer
	old := brokerNoticeWriter
	brokerNoticeWriter = &notice
	t.Cleanup(func() { brokerNoticeWriter = old })

	_ = attestRequirements(f.dir, f.dbPath, []string{"REQ-X-001"}, false, false)
	if notice.Len() != 0 {
		t.Fatalf("no notice expected for a matching daemon, got %q", notice.String())
	}
}

func TestPostInstallCheckWarnsWhenTheOldDaemonIsStillServing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	c := newBrokerCmd()
	var buf bytes.Buffer
	c.SetErr(&buf)
	c.SetOut(&buf)
	warnIfDaemonMismatched(c, startLegacyDaemon(t))
	if !strings.Contains(buf.String(), "rtmx broker upgrade") {
		t.Fatalf("post-install check should warn and name the repair: %q", buf.String())
	}
	buf.Reset()
	warnIfDaemonMismatched(c, startRealDaemon(t))
	if buf.Len() != 0 {
		t.Fatalf("matching daemon should not warn: %q", buf.String())
	}
}
