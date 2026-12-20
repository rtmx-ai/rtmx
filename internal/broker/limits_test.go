package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-077b: the broker bounds execution time and output size, terminates
// the runner process group (and sweeps rtmx-runner UID when running isolated),
// and fails closed without signing an attestation.

func TestBrokerEnforcesTimeoutOutputCapAndRunnerContainment(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077b")
	rtmx.Req(t, "REQ-GO-100")
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)

	t.Run("timeout_kills_process_group_and_refuses_to_sign", func(t *testing.T) {
		cat := catalogWith(t, CatalogEntry{
			Name:    "hang",
			Detect:  []string{"ok.sh"},
			Command: []string{"sh", "-c", "sleep 30 & wait"},
		})
		cfg := Config{
			WorkDir:    t.TempDir(),
			Key:        priv,
			Registry:   &Registry{Dir: t.TempDir()},
			Catalog:    &cat,
			RunTimeout: 250 * time.Millisecond,
		}
		start := time.Now()
		res, err := cfg.Run(okReq(id, sha, pack))
		elapsed := time.Since(start)
		if err == nil {
			t.Fatalf("hanging command succeeded with attestation %+v", res)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "timed out") {
			t.Fatalf("expected timeout error, got: %v", err)
		}
		if elapsed > 5*time.Second {
			t.Fatalf("timeout took %v (background child was probably not killed)", elapsed)
		}
	})

	t.Run("output_cap_terminates_and_bounds_memory", func(t *testing.T) {
		cat := catalogWith(t, CatalogEntry{
			Name:    "noisy",
			Detect:  []string{"ok.sh"},
			Command: []string{"sh", "-c", "yes 0123456789abcdef0123456789abcdef | head -n 4000"},
		})
		cfg := Config{
			WorkDir:        t.TempDir(),
			Key:            priv,
			Registry:       &Registry{Dir: t.TempDir()},
			Catalog:        &cat,
			MaxOutputBytes: 1024,
			RunTimeout:     10 * time.Second,
		}
		res, err := cfg.Run(okReq(id, sha, pack))
		if err == nil {
			t.Fatalf("excessive output succeeded with attestation %+v", res)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "output") || !strings.Contains(strings.ToLower(err.Error()), "limit") {
			t.Fatalf("expected output limit error, got: %v", err)
		}
	})

	t.Run("cgroup_memory_and_pids_defaults_are_wired", func(t *testing.T) {
		// Portable: Config carries MaxMemoryBytes/MaxPIDs into runLimits; Linux
		// applies them via cgroup v2 when available, other OS soft-skip.
		if DefaultMaxMemoryBytes <= 0 || DefaultMaxPIDs <= 0 {
			t.Fatal("cgroup defaults must be positive")
		}
		cat := catalogWith(t, CatalogEntry{
			Name: "ok", Detect: []string{"ok.sh"}, Command: okCommand(),
		})
		cfg := Config{
			WorkDir:        t.TempDir(),
			Key:            priv,
			Registry:       &Registry{Dir: t.TempDir()},
			Catalog:        &cat,
			MaxMemoryBytes: 32 << 20,
			MaxPIDs:        16,
			RunTimeout:     5 * time.Second,
		}
		res, err := cfg.Run(okReq(id, sha, pack))
		if err != nil {
			t.Fatalf("bounded run failed: %v", err)
		}
		if res == nil {
			t.Fatal("expected attestation on a successful bounded run")
		}
	})

	t.Run("runspace_disk_quota_stops_disk_flood", func(t *testing.T) {
		cat := catalogWith(t, CatalogEntry{
			Name:    "diskhog",
			Detect:  []string{"ok.sh"},
			Command: []string{"sh", "-c", "dd if=/dev/zero of=blob.bin bs=1024 count=128 2>/dev/null; sleep 1"},
		})
		cfg := Config{
			WorkDir:          t.TempDir(),
			Key:              priv,
			Registry:         &Registry{Dir: t.TempDir()},
			Catalog:          &cat,
			MaxRunSpaceBytes: 32 * 1024,
			RunTimeout:       10 * time.Second,
			quotaPollPeriod:  25 * time.Millisecond,
		}
		res, err := cfg.Run(okReq(id, sha, pack))
		if err == nil {
			t.Fatalf("disk-flooding command succeeded with attestation %+v", res)
		}
		if !strings.Contains(strings.ToLower(err.Error()), "runspace") || !strings.Contains(strings.ToLower(err.Error()), "limit") {
			t.Fatalf("expected runSpace quota error, got: %v", err)
		}
	})
}

func TestCappedBufferBoundsMemoryAndTriggersCancelOnce(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077b")

	var cancels atomic.Int32
	b := newCappedBuffer(10, func() { cancels.Add(1) })
	if n, err := b.Write([]byte("12345")); err != nil || n != 5 {
		t.Fatalf("first write: n=%d err=%v", n, err)
	}
	if b.Exceeded() {
		t.Fatal("exceeded prematurely")
	}
	if _, err := b.Write([]byte("6789012345")); err == nil {
		t.Fatal("write past limit must return an error")
	}
	if _, err := b.Write([]byte("more")); err == nil {
		t.Fatal("subsequent writes past limit must return an error")
	}
	if !b.Exceeded() {
		t.Fatal("expected Exceeded() == true")
	}
	if got := len(b.Bytes()); got > 10 {
		t.Fatalf("buffer retained %d bytes, limit was 10", got)
	}
	if cancels.Load() != 1 {
		t.Fatalf("cancel fired %d times, want 1", cancels.Load())
	}
}

func TestKillRunnerProcessesRefusesUIDZero(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077b")

	if err := killRunnerProcesses(0); err == nil {
		t.Fatal("killRunnerProcesses(0) must refuse to sweep root")
	}
}
