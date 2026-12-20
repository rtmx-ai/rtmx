package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076c: every run gets state of its own that no other run can read,
// and that is gone when the run ends. Runs are serialized, because two runs
// under one account could read each other while they overlap.

func stateCfg(t *testing.T, command []string) (Config, Request) {
	t.Helper()
	id, sha, pack := runFixture(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	return Config{WorkDir: t.TempDir(), Key: priv, Command: command}, okReq(id, sha, pack)
}

func leftovers(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func TestEachRunStartsWithEmptyStateAndLeavesNone(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076c") // AC3: per-run state removed on success
	rtmx.Req(t, "REQ-GO-096")
	skipWindowsPack(t)

	// Fails when HOME already holds something, so a second run sees a clean slate
	// only if state is not shared.
	script := `test -z "$(ls -A "$HOME")" && touch "$HOME/mark" "$TMPDIR/mark" "$GOCACHE/mark"`
	cfg, req := stateCfg(t, []string{"sh", "-c", script})
	for i := 1; i <= 2; i++ {
		if _, err := cfg.Run(req); err != nil {
			t.Fatalf("run %d did not start with empty state: %v", i, err)
		}
		if got := leftovers(t, cfg.WorkDir); len(got) != 0 {
			t.Fatalf("after run %d the work dir still holds %v", i, got)
		}
	}
}

func TestStateIsRemovedWhenTheCommandFails(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076c") // AC3: per-run state removed on failure
	skipWindowsPack(t)

	cfg, req := stateCfg(t, []string{"sh", "-c", `touch "$HOME/secret"; exit 3`})
	if _, err := cfg.Run(req); err == nil {
		t.Fatal("a failing command must fail the run")
	}
	if got := leftovers(t, cfg.WorkDir); len(got) != 0 {
		t.Fatalf("a failed run left %v behind", got)
	}
}

func TestOneRunsStateIsNotVisibleToAnotherRepository(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076c") // AC2: cache from one run not seen by another repo
	skipWindowsPack(t)

	// The first run leaves a file in HOME; the removal must take it.
	cfg, req := stateCfg(t, []string{"sh", "-c", `echo token > "$HOME/token"`})
	if _, err := cfg.Run(req); err != nil {
		t.Fatal(err)
	}
	cfg.Command = []string{"sh", "-c", `test ! -e "$HOME/token"`}
	if _, err := cfg.Run(req); err != nil {
		t.Fatalf("the next run could see the previous run's HOME: %v", err)
	}
}

func TestRunsAreSerialized(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076c") // AC1: concurrent runs cannot share state (serialized)
	skipWindowsPack(t)

	log := filepath.Join(t.TempDir(), "log")
	script := `echo start >> ` + log + `; sleep 0.3; echo end >> ` + log
	cfg, req := stateCfg(t, []string{"sh", "-c", script})

	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cfg.Run(req); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	raw, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(raw))
	want := strings.Fields("start end start end start end")
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("runs overlapped: %v", got)
	}
}
