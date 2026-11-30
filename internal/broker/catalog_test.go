package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func catalogWith(t *testing.T, entries ...CatalogEntry) Catalog {
	t.Helper()
	c := Catalog{Dir: filepath.Join(t.TempDir(), "catalog.d")}
	for _, e := range entries {
		if err := c.Add(e); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func runFixture(t *testing.T) (id, sha string, pack []byte) {
	t.Helper()
	repo, sha := gitRepo(t)
	id, err := RepoIdentity(repo)
	if err != nil {
		t.Fatal(err)
	}
	pack, err = PackCommit(repo, sha)
	if err != nil {
		t.Fatal(err)
	}
	return id, sha, pack
}

func okReq(id, sha string, pack []byte) Request {
	return Request{RequirementID: "REQ-X-001", CommitSHA: sha, RepoID: id, Pack: pack, Gate: GateResult{TestsPassed: 1}}
}

func TestCatalogResolvesRunnerForUnregisteredRepo(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	cat := catalogWith(t, CatalogEntry{Name: "shell", Detect: []string{"ok.sh"}, Command: okCommand()})
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &Registry{Dir: t.TempDir()}, Catalog: &cat}
	res, err := cfg.Run(okReq(id, sha, pack))
	if err != nil {
		t.Fatalf("unregistered repo with a matching catalog entry failed: %v", err)
	}
	if res.Attestation.Command != strings.Join(okCommand(), " ") {
		t.Fatalf("attested command = %q, want the catalog command", res.Attestation.Command)
	}
}

func TestRegistryEntryOverridesCatalog(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	cat := catalogWith(t, CatalogEntry{Name: "shell", Detect: []string{"ok.sh"}, Command: []string{"false"}})
	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(id, okCommand()); err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &reg, Catalog: &cat}
	res, err := cfg.Run(okReq(id, sha, pack))
	if err != nil {
		t.Fatalf("registry entry did not win over the catalog: %v", err)
	}
	if res.Attestation.Command != strings.Join(okCommand(), " ") {
		t.Fatalf("attested command = %q", res.Attestation.Command)
	}
}

func TestCatalogNoMatchFailsClosed(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	marker := filepath.Join(t.TempDir(), "ran")
	cat := catalogWith(t, CatalogEntry{Name: "other", Detect: []string{"Cargo.toml"}, Command: []string{"touch", marker}})
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &Registry{Dir: t.TempDir()}, Catalog: &cat}
	_, err := cfg.Run(okReq(id, sha, pack))
	if !errors.Is(err, ErrUnregistered) || !strings.Contains(err.Error(), "rtmx broker register") {
		t.Fatalf("err = %v, want ErrUnregistered with registration instructions", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatal("a non-matching catalog entry's command was executed")
	}
}

func TestRegistryOnlyModeIgnoresCatalog(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	cat := catalogWith(t, CatalogEntry{Name: "shell", Detect: []string{"ok.sh"}, Command: okCommand()})
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: t.TempDir(), Key: priv, Registry: &Registry{Dir: t.TempDir()}, Catalog: &cat, RegistryOnly: true}
	_, err := cfg.Run(okReq(id, sha, pack))
	if !errors.Is(err, ErrUnregistered) || !strings.Contains(err.Error(), "registry-only") {
		t.Fatalf("err = %v, want ErrUnregistered naming registry-only", err)
	}
}

func TestCatalogRefusesWritableDirectoryAndEntries(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")
	if runtime.GOOS == "windows" {
		t.Skip("unix permission model")
	}
	snap := t.TempDir()
	if err := os.WriteFile(filepath.Join(snap, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat := catalogWith(t, CatalogEntry{Name: "go", Detect: []string{"go.mod"}, Command: []string{"true"}})

	if err := os.Chmod(cat.Dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cat.Match(snap, ""); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("writable catalog dir: err = %v", err)
	}
	if err := os.Chmod(cat.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(cat.Dir, "go.json"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cat.Match(snap, ""); err == nil || !strings.Contains(err.Error(), "writable") {
		t.Fatalf("writable catalog entry: err = %v", err)
	}
}

func TestCatalogRejectsUnsafeEntries(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")

	cat := Catalog{Dir: t.TempDir()}
	for name, e := range map[string]CatalogEntry{
		"abs detect":       {Name: "a", Detect: []string{"/etc/passwd"}, Command: []string{"true"}},
		"traversal detect": {Name: "b", Detect: []string{"../x"}, Command: []string{"true"}},
		"no detect":        {Name: "c", Command: []string{"true"}},
		"no command":       {Name: "d", Detect: []string{"go.mod"}},
		"bad name":         {Name: "../e", Detect: []string{"go.mod"}, Command: []string{"true"}},
		"bad env key":      {Name: "f", Detect: []string{"go.mod"}, Command: []string{"true"}, Env: map[string]string{"A=B": "x"}},
	} {
		if err := cat.Add(e); err == nil {
			t.Errorf("%s: Add accepted %+v", name, e)
		}
	}
}

func TestCatalogDetectorCannotFollowSymlinkOutOfSnapshot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(snap, "proj")); err != nil {
		t.Skip(err)
	}
	cat := catalogWith(t, CatalogEntry{Name: "go", Detect: []string{"go.mod"}, Command: []string{"true"}})
	if _, ok, err := cat.Match(snap, "proj"); ok || err == nil {
		t.Fatalf("match followed a symlink out of the snapshot: ok=%v err=%v", ok, err)
	}
}

func TestCatalogMatchesProjectSubdirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073b")

	snap := t.TempDir()
	if err := os.MkdirAll(filepath.Join(snap, "rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snap, "rtmx", "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cat := catalogWith(t, CatalogEntry{Name: "go", Detect: []string{"go.mod"}, Command: []string{"go", "test", "./..."}})
	if _, ok, _ := cat.Match(snap, ""); ok {
		t.Fatal("root matched although go.mod is only in the subdirectory")
	}
	r, ok, err := cat.Match(snap, "rtmx")
	if err != nil || !ok {
		t.Fatalf("subdirectory did not match: ok=%v err=%v", ok, err)
	}
	if r.Dir != "rtmx" || r.Source != SourceCatalog || strings.Join(r.Command, " ") != "go test ./..." {
		t.Fatalf("runner = %+v", r)
	}
}

func TestDefaultCatalogCoversGoAndIsNotOverwritten(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")

	cat := Catalog{Dir: filepath.Join(t.TempDir(), "catalog.d")}
	if err := cat.WriteDefaults(); err != nil {
		t.Fatal(err)
	}
	snap := t.TempDir()
	if err := os.WriteFile(filepath.Join(snap, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, ok, err := cat.Match(snap, "")
	if err != nil || !ok || r.Command[0] != "go" {
		t.Fatalf("default catalog did not match a Go module: %+v ok=%v err=%v", r, ok, err)
	}
	// An administrator edits the Go entry; a later upgrade must keep the edit.
	if err := cat.Add(CatalogEntry{Name: "go", Detect: []string{"go.mod"}, Command: []string{"make", "check"}}); err != nil {
		t.Fatal(err)
	}
	if err := cat.WriteDefaults(); err != nil {
		t.Fatal(err)
	}
	r, _, _ = cat.Match(snap, "")
	if strings.Join(r.Command, " ") != "make check" {
		t.Fatalf("WriteDefaults overwrote an administrator's edit: %v", r.Command)
	}
}
