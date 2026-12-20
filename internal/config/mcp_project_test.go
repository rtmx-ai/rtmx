package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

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
