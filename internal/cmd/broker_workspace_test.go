package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// workspaceFixture is a monorepo: alpha and beta are Go projects, gamma has no
// recognizable build file. The root rtmx.yaml lists all three.
func workspaceFixture(t *testing.T) *attestFixture {
	t.Helper()
	f := newAttestFixture(t, "")
	for _, d := range []string{"alpha", "beta", "gamma"} {
		must(t, os.MkdirAll(filepath.Join(f.dir, d), 0o755))
	}
	must(t, os.WriteFile(filepath.Join(f.dir, "alpha", "go.mod"), []byte("module alpha\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(f.dir, "beta", "go.mod"), []byte("module beta\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(f.dir, "gamma", "notes.txt"), []byte("n\n"), 0o644))
	yaml := "rtmx:\n  database: .rtmx/database.csv\n  workspace:\n    projects:\n" +
		"      - name: alpha\n        path: ./alpha\n" +
		"      - name: beta\n        path: ./beta\n" +
		"      - name: gamma\n        path: ./gamma\n"
	must(t, os.WriteFile(filepath.Join(f.dir, "rtmx.yaml"), []byte(yaml), 0o644))
	return f
}

func TestBrokerRegisterSubdirScopesEntry(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073d")

	f := workspaceFixture(t)
	reg := t.TempDir()
	if out, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", reg, "--subdir", "alpha", "--", "make", "test"); err != nil {
		t.Fatalf("register --subdir: %v\n%s", err, out)
	}
	r, err := broker.Registry{Dir: reg}.Resolve(f.repoID, "alpha")
	if err != nil || strings.Join(r.Command, " ") != "make test" || r.Dir != "alpha" {
		t.Fatalf("alpha runner = %+v, %v", r, err)
	}
	// Registering from inside a subdirectory scopes to it without a flag.
	if out, err := runBrokerCmd(t, filepath.Join(f.dir, "beta"), "register", "--registry-dir", reg); err != nil {
		t.Fatalf("register from beta/: %v\n%s", err, out)
	}
	r, err = broker.Registry{Dir: reg}.Resolve(f.repoID, "beta")
	if err != nil || r.Command[0] != "go" {
		t.Fatalf("beta runner = %+v, %v", r, err)
	}
	// The repository root was never registered.
	if _, err := (broker.Registry{Dir: reg}).Resolve(f.repoID, ""); err == nil {
		t.Fatal("registering a subdirectory also registered the repository root")
	}
	// A traversal --subdir is refused.
	if _, err := runBrokerCmd(t, f.dir, "register", "--registry-dir", reg, "--subdir", "../x", "--", "true"); err == nil {
		t.Fatal("--subdir ../x accepted")
	}
}

func TestBrokerRegisterWorkspaceRegistersEveryDetectableProject(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073d")

	f := workspaceFixture(t)
	reg := t.TempDir()
	out, err := runBrokerCmd(t, f.dir, "register", "--workspace", "--registry-dir", reg)
	if err != nil {
		t.Fatalf("register --workspace: %v\n%s", err, out)
	}
	for _, d := range []string{"alpha", "beta"} {
		r, err := broker.Registry{Dir: reg}.Resolve(f.repoID, d)
		if err != nil || r.Command[0] != "go" {
			t.Fatalf("%s not registered: %+v %v\n%s", d, r, err, out)
		}
	}
	if _, err := (broker.Registry{Dir: reg}).Resolve(f.repoID, "gamma"); err == nil {
		t.Fatal("an undetectable project was registered with a guessed command")
	}
	if !strings.Contains(out, "gamma") || !strings.Contains(out, "skipped") || !strings.Contains(out, "--subdir gamma") {
		t.Fatalf("output must list gamma as skipped with the explicit command:\n%s", out)
	}

	// Idempotent: a second run leaves every entry byte-identical.
	before := map[string]string{}
	entries, _ := os.ReadDir(reg)
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(reg, e.Name()))
		before[e.Name()] = string(b)
	}
	if _, err := runBrokerCmd(t, f.dir, "register", "--workspace", "--registry-dir", reg); err != nil {
		t.Fatal(err)
	}
	entries, _ = os.ReadDir(reg)
	if len(entries) != len(before) {
		t.Fatalf("second run changed the number of entries: %d != %d", len(entries), len(before))
	}
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(reg, e.Name()))
		if before[e.Name()] != string(b) {
			t.Fatalf("second run rewrote %s", e.Name())
		}
	}
}

func TestBrokerRegisterWorkspaceSingleElevation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073d")
	if broker.IsPrivileged() {
		t.Skip("already privileged: no elevation to count")
	}

	f := workspaceFixture(t)
	calls := 0
	var argv []string
	old := broker.ElevateOS
	broker.ElevateOS = func(a []string) error { calls++; argv = a; return nil }
	t.Cleanup(func() { broker.ElevateOS = old })

	out, err := runBrokerCmd(t, f.dir, "register", "--workspace")
	if err != nil {
		t.Fatalf("register --workspace: %v\n%s", err, out)
	}
	if calls != 1 {
		t.Fatalf("elevations = %d, want exactly 1 for the whole workspace", calls)
	}
	joined := strings.Join(argv, " ")
	if !strings.Contains(joined, "register") || !strings.Contains(joined, "--workspace") {
		t.Fatalf("elevated command = %q", joined)
	}
	// The plan is shown before the prompt so the user knows what they approve.
	for _, want := range []string{"alpha", "beta", "go test", "gamma"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan output missing %q:\n%s", want, out)
		}
	}
}

func TestBrokerRegisterWorkspaceNeedsAWorkspace(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073d")

	f := newAttestFixture(t, "")
	if out, err := runBrokerCmd(t, f.dir, "register", "--workspace", "--registry-dir", t.TempDir()); err == nil {
		t.Fatalf("--workspace without a workspace definition succeeded:\n%s", out)
	}
}

func TestBrokerStatusReportsCatalogCoverage(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")

	f := workspaceFixture(t)
	reg := t.TempDir()
	cat := broker.Catalog{Dir: filepath.Join(t.TempDir(), "catalog.d")}
	must(t, cat.WriteDefaults())
	t.Setenv("RTMX_VERIFIER_SOCKET", f.dir+"/none.sock")
	status := func(dir string) string {
		out, _ := runBrokerCmd(t, dir, "status", "--registry-dir", reg, "--catalog-dir", cat.Dir)
		return out
	}

	// alpha has go.mod and no registry entry: it verifies through the catalog.
	out := status(filepath.Join(f.dir, "alpha"))
	if !strings.Contains(out, "catalog") || !strings.Contains(out, "go test") || !strings.Contains(out, "alpha") {
		t.Fatalf("alpha should resolve through the catalog:\n%s", out)
	}
	// gamma matches nothing.
	out = status(filepath.Join(f.dir, "gamma"))
	if !strings.Contains(out, "none") || !strings.Contains(out, "rtmx broker register") {
		t.Fatalf("gamma should report no runner with the remedy:\n%s", out)
	}
	// An explicit registry entry wins and is reported as such.
	must(t, broker.Registry{Dir: reg}.RegisterProject(f.repoID, "alpha", []string{"make", "check"}))
	out = status(filepath.Join(f.dir, "alpha"))
	if !strings.Contains(out, "registry") || !strings.Contains(out, "make check") {
		t.Fatalf("alpha should now resolve through the registry:\n%s", out)
	}
}

func TestBrokerStatusNeverElevates(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073f")

	f := workspaceFixture(t)
	calls := 0
	old := broker.ElevateOS
	broker.ElevateOS = func([]string) error { calls++; return nil }
	t.Cleanup(func() { broker.ElevateOS = old })
	t.Setenv("RTMX_VERIFIER_SOCKET", f.dir+"/none.sock")
	_, _ = runBrokerCmd(t, f.dir, "status", "--registry-dir", t.TempDir(), "--catalog-dir", t.TempDir())
	if calls != 0 {
		t.Fatalf("status elevated %d time(s)", calls)
	}
}
