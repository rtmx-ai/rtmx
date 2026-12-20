//go:build linux

package broker

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
)

// Default memory/PID ceilings when the administrator does not set them
// (REQ-MONO-077b). Applied only when a writable cgroup v2 root is available.
const (
	DefaultMaxMemoryBytes int64 = 512 << 20 // 512 MiB
	DefaultMaxPIDs              = 256
)

var cgroupSeq atomic.Uint64

// runCgroup holds a per-run cgroup v2 directory created under the broker slice.
type runCgroup struct {
	path string
}

func cgroupRoot() string {
	if override := os.Getenv("RTMX_CGROUP_ROOT"); override != "" {
		return override
	}
	return "/sys/fs/cgroup"
}

// startRunCgroup creates a disposable cgroup, applies memory/pids ceilings, and
// moves pid into it. Returns nil when cgroup v2 is unavailable (non-root CI,
// containers without controllers) so disk quotas and process-group kill remain
// the portable containment path.
func startRunCgroup(pid int, lim runLimits) (*runCgroup, error) {
	root := cgroupRoot()
	if _, err := os.Stat(filepath.Join(root, "cgroup.controllers")); err != nil {
		return nil, nil
	}
	name := fmt.Sprintf("rtmx-run-%d-%d", os.Getpid(), cgroupSeq.Add(1))
	path := filepath.Join(root, name)
	if err := os.Mkdir(path, 0o755); err != nil {
		// Not privileged or parent is not a cgroup — soft skip.
		return nil, nil
	}
	mem := lim.MaxMemoryBytes
	if mem <= 0 {
		mem = DefaultMaxMemoryBytes
	}
	pids := lim.MaxPIDs
	if pids <= 0 {
		pids = DefaultMaxPIDs
	}
	if err := writeCgroupLimits(path, mem, pids); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(path, "cgroup.procs"), []byte(strconv.Itoa(pid)), 0o644); err != nil {
		_ = os.Remove(path)
		// Soft skip: some kernels refuse migration of the test process.
		return nil, nil
	}
	return &runCgroup{path: path}, nil
}

func writeCgroupLimits(path string, maxMemoryBytes int64, maxPIDs int) error {
	if err := os.WriteFile(filepath.Join(path, "memory.max"), []byte(strconv.FormatInt(maxMemoryBytes, 10)), 0o644); err != nil {
		return fmt.Errorf("broker: cgroup memory.max: %w", err)
	}
	if err := os.WriteFile(filepath.Join(path, "pids.max"), []byte(strconv.Itoa(maxPIDs)), 0o644); err != nil {
		return fmt.Errorf("broker: cgroup pids.max: %w", err)
	}
	return nil
}

func (c *runCgroup) destroy() {
	if c == nil || c.path == "" {
		return
	}
	// Best-effort: kill remaining procs then remove the directory.
	_ = os.WriteFile(filepath.Join(c.path, "cgroup.kill"), []byte("1"), 0o644)
	_ = os.Remove(c.path)
}
