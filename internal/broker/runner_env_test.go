package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// The runner's environment is built by the broker. Nothing from the client's
// process, launchd's minimal environment, or the repository reaches it.
func TestRunnerEnvironmentIsBrokerOwned(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073e")
	skipWindowsPack(t)

	t.Setenv("RTMX_TEST_CLIENT_SECRET", "leaked")
	t.Setenv("HOME", "/client/home")
	t.Setenv("GOFLAGS", "-mod=client")

	id, sha, pack := runFixture(t)
	cat := catalogWith(t, CatalogEntry{
		Name:    "env",
		Detect:  []string{"ok.sh"},
		Command: []string{"sh", "-c", `printf 'HOME=%s\nSECRET=%s\nGOFLAGS=%s\nGOCACHE=%s\nPATHSET=%s\n' "$HOME" "$RTMX_TEST_CLIENT_SECRET" "$GOFLAGS" "$GOCACHE" "${PATH:+yes}"`},
		Env:     map[string]string{"GOFLAGS": "-buildvcs=false"},
	})
	work := t.TempDir()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	cfg := Config{WorkDir: work, Key: priv, Registry: &Registry{Dir: t.TempDir()}, Catalog: &cat}
	res, err := cfg.Run(okReq(id, sha, pack))
	if err != nil {
		t.Fatal(err)
	}
	out := string(res.Output)
	for _, want := range []string{"SECRET=\n", "GOFLAGS=-buildvcs=false", "PATHSET=yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("runner output missing %q:\n%s", want, out)
		}
	}
	// State is per run, under the broker's work dir (REQ-MONO-076c).
	for key, leaf := range map[string]string{"HOME": "home", "GOCACHE": "gocache"} {
		var val string
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, key+"=") {
				val = strings.TrimPrefix(line, key+"=")
			}
		}
		if !strings.HasPrefix(val, work+string(filepath.Separator)) || !strings.HasSuffix(val, filepath.Join("state", leaf)) {
			t.Errorf("%s = %q, want a per-run state path under %s", key, val, work)
		}
	}
	if strings.Contains(out, "leaked") || strings.Contains(out, "/client/home") || strings.Contains(out, "-mod=client") {
		t.Errorf("client environment reached the runner:\n%s", out)
	}
}

func TestRunnerResolvesArgv0FromBrokerPath(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073e")
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX /bin and /usr/bin; Windows resolution is covered by TestLookPathTriesExtensionsWhenTheNameHasNone")
	}

	dir := t.TempDir()
	if got, err := lookPathIn("sh", dir+string(filepath.ListSeparator)+"/bin"+string(filepath.ListSeparator)+"/usr/bin"); err != nil || got == "" {
		t.Fatalf("lookPathIn(sh) = %q, %v", got, err)
	}
	if _, err := lookPathIn("definitely-not-a-tool-xyz", "/bin"+string(filepath.ListSeparator)+"/usr/bin"); err == nil {
		t.Fatal("lookPathIn found a tool that does not exist")
	}
	// A path with a separator is used as given (relative to the working directory).
	if got, err := lookPathIn("./ok.sh", "/bin"); err != nil || got != "./ok.sh" {
		t.Fatalf("lookPathIn(./ok.sh) = %q, %v", got, err)
	}
}

func TestRunnerEnvRejectsMalformedEntries(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073e")

	if _, err := runnerEnv(t.TempDir(), map[string]string{"": "x"}, nil, nil); err == nil {
		t.Fatal("empty variable name accepted")
	}
	if _, err := runnerEnv(t.TempDir(), map[string]string{"A=B": "x"}, nil, nil); err == nil {
		t.Fatal("variable name containing = accepted")
	}
}

// REQ-MONO-073e: on Windows an executable is found by trying the PATHEXT
// extensions, so the catalog's "cmd" resolves to cmd.exe. The extension list is
// a parameter so this runs everywhere.
func TestLookPathTriesExtensionsWhenTheNameHasNone(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073e")

	dir := t.TempDir()
	tool := filepath.Join(dir, "tool.EXE")
	if err := os.WriteFile(tool, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := lookPathExts("tool", dir, []string{".COM", ".EXE"})
	if err != nil || got != tool {
		t.Fatalf("lookPathExts(tool) = %q, %v; want %q", got, err, tool)
	}
	if _, err := lookPathExts("tool", dir, nil); err == nil {
		t.Error("without extensions an extensionless name must not match tool.EXE")
	}
	// A name that already carries an extension is tried as given first.
	if got, err := lookPathExts("tool.EXE", dir, []string{".COM"}); err != nil || got != tool {
		t.Errorf("lookPathExts(tool.EXE) = %q, %v", got, err)
	}
}

func TestPathExtsDefaultsAndParses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073e")

	if got := parsePathExt(""); len(got) == 0 || got[0] != ".COM" {
		t.Errorf("default PATHEXT = %v", got)
	}
	got := parsePathExt(".EXE;.cmd;;")
	if len(got) != 2 || got[0] != ".EXE" || got[1] != ".cmd" {
		t.Errorf("parsePathExt = %v", got)
	}
}
