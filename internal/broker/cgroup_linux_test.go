//go:build linux

package broker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestWriteCgroupLimitsWritesMemoryAndPIDs(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077b") // AC3: cgroup memory/pids bounds (soft-skip if unavailable)

	dir := t.TempDir()
	if err := writeCgroupLimits(dir, 64<<20, 32); err != nil {
		t.Fatal(err)
	}
	mem, err := os.ReadFile(filepath.Join(dir, "memory.max"))
	if err != nil {
		t.Fatal(err)
	}
	if string(mem) != "67108864" {
		t.Fatalf("memory.max = %q", mem)
	}
	pids, err := os.ReadFile(filepath.Join(dir, "pids.max"))
	if err != nil {
		t.Fatal(err)
	}
	if string(pids) != "32" {
		t.Fatalf("pids.max = %q", pids)
	}
}

func TestStartRunCgroupUsesOverrideRoot(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077b") // AC3: cgroup memory/pids bounds (soft-skip if unavailable)

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "cgroup.controllers"), []byte("memory pids\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTMX_CGROUP_ROOT", root)

	cg, err := startRunCgroup(os.Getpid(), runLimits{MaxMemoryBytes: 8 << 20, MaxPIDs: 8})
	if err != nil {
		t.Fatal(err)
	}
	if cg == nil {
		// Migration into a fake cgroup.procs may soft-skip; limits write still ran if mkdir worked.
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if e.IsDir() && len(e.Name()) > 8 {
				mem, _ := os.ReadFile(filepath.Join(root, e.Name(), "memory.max"))
				if string(mem) == "8388608" {
					return
				}
			}
		}
		t.Fatal("expected a run cgroup directory with memory.max under override root")
	}
	defer cg.destroy()
	mem, err := os.ReadFile(filepath.Join(cg.path, "memory.max"))
	if err != nil {
		t.Fatal(err)
	}
	if string(mem) != "8388608" {
		t.Fatalf("memory.max = %q", mem)
	}
}
