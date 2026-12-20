package broker

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076b: the daemon must not execute repository code as the account
// that owns the signing key. The unsafe configuration is never the default.

func TestDaemonRefusesToStartWithoutARunnerAccount(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b") // AC2: registry and catalog modes refuse same-user start
	rtmx.Req(t, "REQ-GO-095")

	for name, cfg := range map[string]ServeConfig{
		"registry": {RegistryDir: "/etc/rtmx/projects.d"},
		"catalog":  {RegistryDir: "/etc/rtmx/projects.d", CatalogDir: "/etc/rtmx/catalog.d"},
		"fixed":    {Command: []string{"true"}},
	} {
		_, err := validateIsolation(cfg, 0)
		if err == nil {
			t.Errorf("%s: started with no runner account and no explicit opt-out", name)
			continue
		}
		for _, want := range []string{"--runner-user", "--unsafe-same-user-runner", "signing key"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error should mention %q: %v", name, want, err)
			}
		}
	}
}

func TestRunnerAccountNeedsARootDaemon(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")

	_, err := validateIsolation(ServeConfig{RunnerUser: "rtmx-runner"}, 501)
	if err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("a non-root daemon cannot drop to another account; got %v", err)
	}
	got, err := validateIsolation(ServeConfig{RunnerUser: "rtmx-runner"}, 0)
	if err != nil || got != IsolationRunnerAccount {
		t.Fatalf("root daemon with a runner account = %q, %v", got, err)
	}
}

func TestUnsafeSameUserIsExplicitAndReported(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")

	got, err := validateIsolation(ServeConfig{Command: []string{"true"}, AllowSameUserRunner: true}, 501)
	if err != nil || got != IsolationSameUser {
		t.Fatalf("explicit opt-out = %q, %v", got, err)
	}
	if _, err := validateIsolation(ServeConfig{RunnerUser: "x", AllowSameUserRunner: true}, 0); err == nil {
		t.Fatal("a runner account and the unsafe flag together are contradictory")
	}
}

func TestLookupRunnerRefusesRootAndUnknownAccounts(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	if runtime.GOOS == "windows" {
		t.Skip("no runner accounts on Windows")
	}

	if _, err := LookupRunner("root"); err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("root as the runner defeats the point: %v", err)
	}
	if _, err := LookupRunner("rtmx-no-such-account-xyz"); err == nil {
		t.Fatal("an unknown account must be refused")
	}
	if _, err := LookupRunner(""); err == nil {
		t.Fatal("an empty name must be refused")
	}
}

func TestRunnerMustNotOwnTheSigningKey(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b") // AC3: key not runner-owned / not group-world readable path
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ownership")
	}

	key := filepath.Join(t.TempDir(), "verify.key")
	if err := os.WriteFile(key, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	me := uint32(os.Getuid())
	if err := checkKeyNotRunnerOwned(key, &RunAs{Name: "same", UID: me}); err == nil || !strings.Contains(err.Error(), "owns the signing key") {
		t.Fatalf("a runner that owns the key must be refused: %v", err)
	}
	if err := checkKeyNotRunnerOwned(key, &RunAs{Name: "other", UID: me + 1}); err != nil {
		t.Fatalf("a different account is fine: %v", err)
	}
}

func TestIsolationRequiresASubmittedSnapshot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	skipWindowsPack(t)

	// With a runner account the broker never runs git or tests inside a repo it
	// was handed a path to; it only works from the submitted snapshot.
	cfg, req := stateCfg(t, okCommand())
	cfg.RunAs = &RunAs{Name: "x", UID: uint32(os.Getuid()) + 1, GID: 1}
	req.Pack = nil
	if _, err := cfg.Run(req); err == nil || !strings.Contains(err.Error(), "snapshot") {
		t.Fatalf("isolated runs need a submitted snapshot: %v", err)
	}
}

func TestChownRefusesIdsThatDoNotFitTheSyscall(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX ownership")
	}

	// chown takes int; an id that would wrap negative must be an error, not a
	// silent chown to the wrong account.
	dir := t.TempDir()
	for name, as := range map[string]*RunAs{
		"uid": {Name: "x", UID: 1<<31 + 5, GID: 20},
		"gid": {Name: "x", UID: 501, GID: 1<<31 + 5},
	} {
		if err := as.chown(dir); err == nil || !strings.Contains(err.Error(), "range") {
			t.Errorf("%s: out-of-range id accepted: %v", name, err)
		}
	}
	if err := (*RunAs)(nil).chown(dir); err != nil {
		t.Errorf("a nil runner is a no-op: %v", err)
	}
}
