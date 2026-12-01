//go:build windows

package broker

import (
	"fmt"
	"os"
	"syscall"
)

func boundedSysProcAttr(as *RunAs) *syscall.SysProcAttr { return as.sysProcAttr() }

func cleanupRunProcesses(pid int, _ *RunAs) {
	if pid <= 0 {
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

func killRunnerProcesses(uid uint32) error {
	if uid == 0 {
		return fmt.Errorf("broker: refusing to sweep processes for uid 0")
	}
	return nil
}
