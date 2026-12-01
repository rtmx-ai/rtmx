//go:build !windows

package broker

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
)

// boundedSysProcAttr puts the child in its own process group (Setpgid: true)
// alongside any RunAs credentials so the whole process tree can be terminated
// cleanly on timeout or exit (REQ-MONO-077b).
func boundedSysProcAttr(as *RunAs) *syscall.SysProcAttr {
	attr := as.sysProcAttr()
	if attr == nil {
		attr = &syscall.SysProcAttr{}
	}
	attr.Setpgid = true
	return attr
}

// cleanupRunProcesses kills the runner's process group and, when running as
// root with a dedicated RunAs account, sweeps every remaining process owned by
// that UID so setsid()/double-forked descendants cannot survive the run.
func cleanupRunProcesses(pid int, as *RunAs) {
	if pid > 0 {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	if as != nil && as.UID != 0 && os.Geteuid() == 0 {
		_ = killRunnerProcesses(as.UID)
	}
}

// killRunnerProcesses sends SIGKILL to every process owned by uid. It refuses
// uid 0 so it can never target root processes.
func killRunnerProcesses(uid uint32) error {
	if uid == 0 {
		return fmt.Errorf("broker: refusing to sweep processes for uid 0")
	}
	if runtime.GOOS == "linux" {
		return killRunnerProcessesProc(uid)
	}
	// On macOS/BSD, /usr/bin/pkill -KILL -u <uid> terminates every process
	// owned by the runner account (including setsid/double-forked children).
	// Exit status 1 means no processes matched, which is the clean steady state.
	cmd := exec.Command("/usr/bin/pkill", "-KILL", "-u", strconv.FormatUint(uint64(uid), 10))
	_ = cmd.Run()
	return nil
}

// killRunnerProcessesProc scans /proc on Linux to SIGKILL any remaining process
// owned by uid without spawning an external binary.
func killRunnerProcessesProc(uid uint32) error {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return err
	}
	self := os.Getpid()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 || pid == self {
			continue
		}
		fi, err := os.Stat("/proc/" + e.Name())
		if err != nil {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || st.Uid != uid {
			continue
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	return nil
}
