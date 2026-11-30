//go:build !windows

package broker

import (
	"fmt"
	"math"
	"os"
	"syscall"
)

// sysProcAttr runs the child as the runner account with no supplementary
// groups, so it holds none of the daemon's group memberships. A nil RunAs
// leaves the child on the daemon's own account.
func (r *RunAs) sysProcAttr() *syscall.SysProcAttr {
	if r == nil {
		return nil
	}
	return &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: r.UID, Gid: r.GID, Groups: []uint32{}}}
}

func fileOwner(path string) (uint32, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}

// chown hands a freshly created, still-empty directory to the runner.
func (r *RunAs) chown(path string) error {
	if r == nil {
		return nil
	}
	// Lchown takes int. An id above MaxInt32 would wrap on 32-bit platforms and
	// chown to the wrong account, so refuse it.
	if r.UID > math.MaxInt32 || r.GID > math.MaxInt32 {
		return fmt.Errorf("broker: runner account %q has an id out of range (uid %d, gid %d)", r.Name, r.UID, r.GID)
	}
	return os.Lchown(path, int(r.UID), int(r.GID))
}
