package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	ra, _ := filepath.EvalSymlinks(a)
	rb, _ := filepath.EvalSymlinks(b)
	return ra == rb
}

func TestProjectRootIsTheConfigDirectoryFoundUpward(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ProjectRoot(sub); !sameDir(t, got, root) {
		t.Fatalf("ProjectRoot(%s) = %s, want %s", sub, got, root)
	}
}

func TestProjectRootForDotRtmxConfigIsItsParent(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".rtmx", "config.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ProjectRoot(root); !sameDir(t, got, root) {
		t.Fatalf("ProjectRoot = %s, want %s", got, root)
	}
}

func TestProjectRootWithoutConfigIsTheStartPath(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	dir := t.TempDir()
	if got := ProjectRoot(dir); got != dir {
		t.Fatalf("ProjectRoot = %s, want %s", got, dir)
	}
}

func TestWorkspaceRootsFindsEnclosingProject(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	ws := t.TempDir()
	proj := filepath.Join(ws, "child")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{ws, proj} {
		if err := os.WriteFile(filepath.Join(d, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := WorkspaceRoots(proj)
	if len(got) != 1 || !sameDir(t, got[0], ws) {
		t.Fatalf("WorkspaceRoots = %v, want [%s]", got, ws)
	}
	if got := WorkspaceRoots(ws); len(got) != 0 {
		t.Fatalf("top-level project has no enclosing workspace, got %v", got)
	}
}

func TestResolverFallbacksIncludeWorkspaceMemberRoots(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072a")

	ws := t.TempDir()
	member := filepath.Join(ws, "member")
	if err := os.MkdirAll(member, 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "rtmx:\n  database: .rtmx/database.csv\n  workspace:\n    projects:\n      - name: member\n        path: ./member\n"
	if err := os.WriteFile(filepath.Join(ws, "rtmx.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(member, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := ResolverFallbacks(ws)
	if len(got) != 1 || !sameDir(t, got[0], member) {
		t.Fatalf("ResolverFallbacks(workspace) = %v, want [%s]", got, member)
	}
	got = ResolverFallbacks(member)
	if len(got) != 1 || !sameDir(t, got[0], ws) {
		t.Fatalf("ResolverFallbacks(member) = %v, want [%s]", got, ws)
	}
}
