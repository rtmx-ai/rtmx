package broker

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

// Default execution bounds for one broker run (REQ-MONO-077b).
// All are administrator-configurable on the daemon and never client-supplied.
const (
	DefaultRunTimeout       = 10 * time.Minute
	DefaultMaxOutputBytes   = 16 << 20  // 16 MiB
	DefaultMaxRunSpaceBytes = 512 << 20 // 512 MiB
	DefaultMaxRunSpaceFiles = 10000
)

// runLimits holds administrator-configured resource bounds for one run.
type runLimits struct {
	Timeout          time.Duration
	MaxOutputBytes   int
	MaxRunSpaceBytes int64
	MaxRunSpaceFiles int
	MaxMemoryBytes   int64 // cgroup memory.max; zero → DefaultMaxMemoryBytes
	MaxPIDs          int   // cgroup pids.max; zero → DefaultMaxPIDs
	quotaPollPeriod  time.Duration // optional override for fast unit tests
}

var errOutputLimitExceeded = errors.New("broker: command output exceeded limit")

// cappedBuffer captures up to limit bytes safely across concurrent writers.
// Once limit would be exceeded, it records the breach, invokes cancel once,
// and stops buffering so daemon memory remains strictly bounded.
type cappedBuffer struct {
	mu       sync.Mutex
	limit    int
	buf      bytes.Buffer
	exceeded bool
	cancel   func()
}

func newCappedBuffer(limit int, cancel func()) *cappedBuffer {
	if limit <= 0 {
		limit = DefaultMaxOutputBytes
	}
	return &cappedBuffer{limit: limit, cancel: cancel}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	if c.exceeded {
		c.mu.Unlock()
		return 0, errOutputLimitExceeded
	}
	rem := c.limit - c.buf.Len()
	if len(p) > rem {
		if rem > 0 {
			_, _ = c.buf.Write(p[:rem])
		}
		c.exceeded = true
		cancel := c.cancel
		c.cancel = nil
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return 0, errOutputLimitExceeded
	}
	n, err := c.buf.Write(p)
	c.mu.Unlock()
	return n, err
}

func (c *cappedBuffer) Exceeded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exceeded
}

func (c *cappedBuffer) Bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]byte, c.buf.Len())
	copy(out, c.buf.Bytes())
	return out
}

// checkRunSpaceQuota walks dir and returns an error if total regular-file bytes
// exceed maxBytes or total entries exceed maxFiles. Walk errors from transient
// files disappearing during a live build are ignored.
func checkRunSpaceQuota(dir string, maxBytes int64, maxFiles int) error {
	var totalBytes int64
	var totalFiles int
	var exceeded error
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		totalFiles++
		if maxFiles > 0 && totalFiles > maxFiles {
			exceeded = fmt.Errorf("broker: runSpace file count exceeded limit (%d)", maxFiles)
			return fs.SkipAll
		}
		if !d.IsDir() && d.Type()&fs.ModeSymlink == 0 {
			if info, ierr := d.Info(); ierr == nil {
				totalBytes += info.Size()
				if maxBytes > 0 && totalBytes > maxBytes {
					exceeded = fmt.Errorf("broker: runSpace disk usage exceeded limit (%d bytes)", maxBytes)
					return fs.SkipAll
				}
			}
		}
		return nil
	})
	return exceeded
}

// runCommandBounded executes exe with args under runDir, env, and runAs,
// enforcing timeout, maxOutputBytes, and runSpace disk/file quotas, and
// cleaning up the process group (and any setsid-escaped processes owned by
// runAs) on every exit (REQ-MONO-077b).
func runCommandBounded(exe string, args []string, runDir string, env []string, as *RunAs, lim runLimits) ([]byte, error) {
	if lim.Timeout <= 0 {
		lim.Timeout = DefaultRunTimeout
	}
	if lim.MaxOutputBytes <= 0 {
		lim.MaxOutputBytes = DefaultMaxOutputBytes
	}
	if lim.MaxRunSpaceBytes <= 0 {
		lim.MaxRunSpaceBytes = DefaultMaxRunSpaceBytes
	}
	if lim.MaxRunSpaceFiles <= 0 {
		lim.MaxRunSpaceFiles = DefaultMaxRunSpaceFiles
	}
	pollPeriod := lim.quotaPollPeriod
	if pollPeriod <= 0 {
		pollPeriod = 250 * time.Millisecond
	}

	ctx, cancel := context.WithTimeout(context.Background(), lim.Timeout)
	defer cancel()

	outBuf := newCappedBuffer(lim.MaxOutputBytes, cancel)
	cmd := exec.Command(exe, args...)
	cmd.Dir = runDir
	cmd.Env = env
	cmd.SysProcAttr = boundedSysProcAttr(as)
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("broker: configured command failed: %w", err)
	}
	pid := cmd.Process.Pid

	cg, cgErr := startRunCgroup(pid, lim)
	if cgErr != nil {
		cleanupRunProcesses(pid, as)
		_ = cmd.Wait()
		return nil, cgErr
	}
	defer func() {
		cg.destroy()
	}()

	// Always sweep the process group and runner UID when returning, even after
	// a passing exit, so a setsid/double-forked child cannot outlive the run.
	defer cleanupRunProcesses(pid, as)

	var quotaMu sync.Mutex
	var quotaErr error
	monitorDone := make(chan struct{})
	if runDir != "" {
		go func() {
			ticker := time.NewTicker(pollPeriod)
			defer ticker.Stop()
			for {
				select {
				case <-monitorDone:
					return
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := checkRunSpaceQuota(runDir, lim.MaxRunSpaceBytes, lim.MaxRunSpaceFiles); err != nil {
						quotaMu.Lock()
						if quotaErr == nil {
							quotaErr = err
						}
						quotaMu.Unlock()
						cancel()
						return
					}
				}
			}
		}()
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var runErr error
	var timedOut bool
	select {
	case runErr = <-done:
		close(monitorDone)
	case <-ctx.Done():
		close(monitorDone)
		quotaMu.Lock()
		qErr := quotaErr
		quotaMu.Unlock()
		timedOut = !outBuf.Exceeded() && qErr == nil && errors.Is(ctx.Err(), context.DeadlineExceeded)
		cleanupRunProcesses(pid, as)
		runErr = <-done
	}

	out := outBuf.Bytes()
	quotaMu.Lock()
	qErr := quotaErr
	quotaMu.Unlock()
	if qErr != nil {
		return out, qErr
	}
	if outBuf.Exceeded() {
		return out, fmt.Errorf("broker: command output exceeded limit (%d bytes)", lim.MaxOutputBytes)
	}
	if timedOut {
		return out, fmt.Errorf("broker: configured command timed out after %s", lim.Timeout)
	}
	// Final synchronous quota check in case a fast command exited between ticks.
	if runDir != "" {
		if err := checkRunSpaceQuota(runDir, lim.MaxRunSpaceBytes, lim.MaxRunSpaceFiles); err != nil {
			return out, err
		}
	}
	if runErr != nil {
		return out, fmt.Errorf("broker: configured command failed: %w\n%s", runErr, out)
	}
	return out, nil
}
