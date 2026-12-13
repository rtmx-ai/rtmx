//go:build !windows

package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076b, the review's proof of concept, inverted: repository test code
// opens the signing key. These tests need uid 0 (a process cannot change uid
// without it) and are skipped, loudly, otherwise. CI runs them under sudo; on a
// workstation: go test -c -o /tmp/broker.test ./internal/broker && sudo
// /tmp/broker.test -test.run Isolation -test.v

func needRoot(t *testing.T) *RunAs {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("SKIPPED: needs root to drop to the runner account; this is the isolation proof, run it under sudo")
	}
	for _, name := range []string{"nobody", "daemon"} {
		if u, err := user.Lookup(name); err == nil {
			if r, err := LookupRunner(u.Username); err == nil {
				return r
			}
		}
	}
	t.Skip("no unprivileged account available to act as the runner")
	return nil
}

// openDir makes a root-owned directory the runner can traverse (like /tmp or
// the real work dir) outside the test's possibly private TMPDIR.
func openDir(t *testing.T) string {
	t.Helper()
	d, err := os.MkdirTemp("/tmp", "rtmx-iso-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(d, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func isolatedCfg(t *testing.T, as *RunAs, command []string) (Config, Request, string) {
	t.Helper()
	root := openDir(t)
	key := filepath.Join(root, "verify.key")
	if err := os.WriteFile(key, []byte("not-a-real-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "readable"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	id, sha, pack := runFixture(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	return Config{WorkDir: work, Key: priv, Command: command, RunAs: as}, okReq(id, sha, pack), root
}

func keyProbe(root string) []string {
	script := fmt.Sprintf(`
echo "uid=$(id -u)"
cat %[1]s/readable >/dev/null 2>&1 && echo "control=readable" || echo "control=blocked"
if cat %[1]s/verify.key >/dev/null 2>&1; then echo "key=LEAKED"; else echo "key=denied"; fi
`, root)
	return []string{"sh", "-c", script}
}

func TestIsolationCodeUnderTestCannotReadTheSigningKey(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b") // AC1: inverted PoC — key path denied under runner
	skipWindowsPack(t)
	as := needRoot(t)

	cfg, req, root := isolatedCfg(t, as, nil)
	cfg.Command = keyProbe(root)
	res, err := cfg.Run(req)
	if err != nil {
		t.Fatalf("isolated run failed: %v", err)
	}
	out := string(res.Output)
	for _, want := range []string{"control=readable", "key=denied"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q (control proves the failure is the key's mode, not traversal):\n%s", want, out)
		}
	}
	if strings.Contains(out, "uid=0") || strings.Contains(out, "LEAKED") {
		t.Fatalf("test code ran as root or read the key:\n%s", out)
	}
}

func TestIsolationControlWithoutARunnerAccountTheKeyLeaks(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	skipWindowsPack(t)
	needRoot(t)

	// The same probe with no runner account, as root: proves the probe can see a
	// leak, so the denial above means something.
	cfg, req, root := isolatedCfg(t, nil, nil)
	cfg.Command = keyProbe(root)
	res, err := cfg.Run(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Output), "key=LEAKED") {
		t.Fatalf("the probe cannot detect a leak:\n%s", res.Output)
	}
}

func TestIsolationRunnerCannotWriteTheDaemonsDirectoriesOrOtherRunsState(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	skipWindowsPack(t)
	as := needRoot(t)

	cfg, req, root := isolatedCfg(t, as, nil)
	cfg.Command = []string{"sh", "-c", fmt.Sprintf(
		`touch %[1]s/planted 2>/dev/null && echo "planted=YES" || echo "planted=no"; echo "groups=$(id -G)"`, root)}
	res, err := cfg.Run(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Output), "planted=no") {
		t.Fatalf("the runner wrote into the daemon's directory:\n%s", res.Output)
	}
	if _, err := os.Stat(filepath.Join(root, "planted")); err == nil {
		t.Fatal("file planted by the runner exists")
	}
}

func TestIsolationRunStateIsOwnedByTheRunnerAndRemoved(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	skipWindowsPack(t)
	as := needRoot(t)

	cfg, req, _ := isolatedCfg(t, as, []string{"sh", "-c", `echo hi > "$HOME/f" && echo "home=$HOME"`})
	res, err := cfg.Run(req)
	if err != nil {
		t.Fatalf("runner could not use its state directory: %v", err)
	}
	if !strings.Contains(string(res.Output), "home=") {
		t.Fatalf("no output: %s", res.Output)
	}
	if got := leftovers(t, cfg.WorkDir); len(got) != 0 {
		t.Fatalf("run state left behind: %v", got)
	}
}
