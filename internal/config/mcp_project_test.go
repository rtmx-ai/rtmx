package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func canonicalFileURI(path string) string {
	slash := filepath.ToSlash(path)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return "file://" + slash
}

func writeMCPProject(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n  schema: core\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dir, ".rtmx", "database.csv")
	if err := os.WriteFile(db, []byte("req_id\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestResolveMCPProjectFlagOverridesRootsAndCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	flagDir := t.TempDir()
	rootDir := t.TempDir()
	cwdDir := t.TempDir()
	flagDB := writeMCPProject(t, flagDir)
	writeMCPProject(t, rootDir)
	writeMCPProject(t, cwdDir)

	got, err := ResolveMCPProject(MCPProjectInput{
		ProjectFlag: flagDir,
		EnvProject:  cwdDir,
		Roots:       []string{rootDir},
		RootsSet:    true,
		Cwd:         cwdDir,
	})
	if err != nil {
		t.Fatalf("ResolveMCPProject: %v", err)
	}
	if got.Source != MCPBindProject {
		t.Errorf("source = %q, want %q", got.Source, MCPBindProject)
	}
	if !sameDir(t, got.Root, flagDir) {
		t.Errorf("root = %s, want %s", got.Root, flagDir)
	}
	if filepath.Clean(got.DBPath) != filepath.Clean(flagDB) {
		t.Errorf("db = %s, want %s", got.DBPath, flagDB)
	}
}

func TestResolveMCPProjectFailsClosedWithoutHomeFallback(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	home := t.TempDir()
	writeMCPProject(t, home)
	empty := t.TempDir()
	t.Setenv("HOME", home)

	_, err := ResolveMCPProject(MCPProjectInput{Cwd: empty})
	if err == nil {
		t.Fatal("expected fail-closed error")
	}
	if !strings.Contains(err.Error(), empty) {
		t.Errorf("error %q should name cwd %s", err, empty)
	}
	if !strings.Contains(err.Error(), "--project") {
		t.Errorf("error %q should mention --project", err)
	}
	if strings.Contains(err.Error(), home) {
		t.Errorf("error %q fell back to HOME %s", err, home)
	}
}

func TestResolveMCPProjectAncestorFromSubdirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	root := t.TempDir()
	rootDB := writeMCPProject(t, root)
	sub := filepath.Join(root, "pkg", "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveMCPProject(MCPProjectInput{Cwd: sub})
	if err != nil {
		t.Fatalf("ResolveMCPProject: %v", err)
	}
	if got.Source != MCPBindCwd {
		t.Errorf("source = %q, want %q", got.Source, MCPBindCwd)
	}
	if !sameDir(t, got.Root, root) {
		t.Errorf("root = %s, want %s", got.Root, root)
	}
	if filepath.Clean(got.DBPath) != filepath.Clean(rootDB) {
		t.Errorf("db = %s, want %s", got.DBPath, rootDB)
	}
}

func TestResolveMCPProjectUsesFileURIRoots(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	rootDir := t.TempDir()
	cwdDir := t.TempDir()
	rootDB := writeMCPProject(t, rootDir)
	writeMCPProject(t, cwdDir)

	got, err := ResolveMCPProject(MCPProjectInput{
		Roots:    []string{canonicalFileURI(rootDir)},
		RootsSet: true,
		Cwd:      cwdDir,
	})
	if err != nil {
		t.Fatalf("ResolveMCPProject: %v", err)
	}
	if got.Source != MCPBindRoots {
		t.Errorf("source = %q, want %q", got.Source, MCPBindRoots)
	}
	if filepath.Clean(got.DBPath) != filepath.Clean(rootDB) {
		t.Errorf("db = %s, want %s", got.DBPath, rootDB)
	}
}

func TestResolveMCPProjectAcceptsNonCanonicalWindowsFileURI(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")
	if runtime.GOOS != "windows" {
		t.Skip("non-canonical file://C:/ URIs are Windows-specific")
	}

	rootDir := t.TempDir()
	cwdDir := t.TempDir()
	rootDB := writeMCPProject(t, rootDir)
	writeMCPProject(t, cwdDir)

	got, err := ResolveMCPProject(MCPProjectInput{
		Roots:    []string{"file://" + filepath.ToSlash(rootDir)},
		RootsSet: true,
		Cwd:      cwdDir,
	})
	if err != nil {
		t.Fatalf("ResolveMCPProject: %v", err)
	}
	if got.Source != MCPBindRoots {
		t.Errorf("source = %q, want %q", got.Source, MCPBindRoots)
	}
	if filepath.Clean(got.DBPath) != filepath.Clean(rootDB) {
		t.Errorf("db = %s, want %s", got.DBPath, rootDB)
	}
}

func TestResolveMCPProjectEnvOverridesRootsAndCwd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	envDir := t.TempDir()
	rootDir := t.TempDir()
	cwdDir := t.TempDir()
	envDB := writeMCPProject(t, envDir)
	writeMCPProject(t, rootDir)
	writeMCPProject(t, cwdDir)

	got, err := ResolveMCPProject(MCPProjectInput{
		EnvProject: envDir,
		Roots:      []string{rootDir},
		RootsSet:   true,
		Cwd:        cwdDir,
	})
	if err != nil {
		t.Fatalf("ResolveMCPProject: %v", err)
	}
	if got.Source != MCPBindEnv {
		t.Errorf("source = %q, want %q", got.Source, MCPBindEnv)
	}
	if !sameDir(t, got.Root, envDir) {
		t.Errorf("root = %s, want %s", got.Root, envDir)
	}
	if filepath.Clean(got.DBPath) != filepath.Clean(envDB) {
		t.Errorf("db = %s, want %s", got.DBPath, envDB)
	}
}

func TestResolveMCPProjectUsesGetwdWhenCwdEmpty(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	root := t.TempDir()
	writeMCPProject(t, root)
	t.Chdir(root)

	got, err := ResolveMCPProject(MCPProjectInput{})
	if err != nil {
		t.Fatalf("ResolveMCPProject: %v", err)
	}
	if got.Source != MCPBindCwd {
		t.Errorf("source = %q, want %q", got.Source, MCPBindCwd)
	}
	if !sameDir(t, got.Root, root) {
		t.Errorf("root = %s, want %s", got.Root, root)
	}
}

func TestResolveMCPProjectRelativeFlagAndSkipsBadRoots(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	parent := t.TempDir()
	rel := filepath.Join(parent, "proj")
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMCPProject(t, rel)

	got, err := ResolveMCPProject(MCPProjectInput{
		ProjectFlag: "proj",
		Cwd:         parent,
	})
	if err != nil {
		t.Fatalf("relative --project: %v", err)
	}
	if !sameDir(t, got.Root, rel) {
		t.Errorf("root = %s, want %s", got.Root, rel)
	}

	got, err = ResolveMCPProject(MCPProjectInput{
		Roots:    []string{"", "file://", filepath.Join(parent, "missing"), rel},
		RootsSet: true,
		Cwd:      parent,
	})
	if err != nil {
		t.Fatalf("roots skip: %v", err)
	}
	if got.Source != MCPBindRoots {
		t.Errorf("source = %q, want %q", got.Source, MCPBindRoots)
	}
}

func TestBindMCPProjectDirRejectsMissingAndNonDirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	dir := t.TempDir()
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveMCPProject(MCPProjectInput{ProjectFlag: file, Cwd: dir}); err == nil {
		t.Fatal("expected error for non-directory --project")
	}
	if _, err := ResolveMCPProject(MCPProjectInput{ProjectFlag: filepath.Join(dir, "missing"), Cwd: dir}); err == nil {
		t.Fatal("expected error for missing --project")
	}
	if _, err := bindMCPProjectDir("", dir, MCPBindProject); err == nil {
		t.Fatal("expected error for empty project directory")
	}
}

func TestObservableMCPBindSourceLabels(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	cases := map[string]string{
		MCPBindProject:        MCPBindSourceFlag,
		MCPBindEnv:            MCPBindSourceEnv,
		MCPBindRoots:          MCPBindSourceRoots,
		MCPBindCwd:            MCPBindSourceAncestor,
		MCPBindSourceFlag:     MCPBindSourceFlag,
		MCPBindSourceAncestor: MCPBindSourceAncestor,
	}
	for in, want := range cases {
		if got := ObservableMCPBindSource(in); got != want {
			t.Errorf("ObservableMCPBindSource(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatMCPBindingNamesRootDBAndSource(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	got := FormatMCPBinding(&MCPProjectBinding{
		Root:   "/proj",
		DBPath: "/proj/.rtmx/database.csv",
		Source: MCPBindProject,
	})
	if got != "project: /proj database: /proj/.rtmx/database.csv source: flag" {
		t.Fatalf("FormatMCPBinding = %q", got)
	}
	if FormatMCPBinding(nil) != "" {
		t.Fatal("nil binding should format empty")
	}
}

func TestMCPRootToDirParsesFileURIAndPlainPath(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	got, err := mcpRootToDir("file:///tmp/rtmx-proj")
	if err != nil {
		t.Fatal(err)
	}
	if got == "" {
		t.Fatal("empty path from file URI")
	}
	plain, err := mcpRootToDir("/tmp/plain")
	if err != nil {
		t.Fatal(err)
	}
	if plain != "/tmp/plain" {
		t.Errorf("plain path = %q", plain)
	}
	if _, err := mcpRootToDir("   "); err == nil {
		t.Fatal("expected empty root error")
	}
	if runtime.GOOS == "windows" {
		for _, uri := range []string{"file:///C:/rtmx-proj", "file://C:/rtmx-proj"} {
			win, err := mcpRootToDir(uri)
			if err != nil {
				t.Fatalf("%s: %v", uri, err)
			}
			if !strings.Contains(strings.ToLower(filepath.ToSlash(win)), "c:/rtmx-proj") {
				t.Errorf("%s -> %q", uri, win)
			}
		}
	}
}
