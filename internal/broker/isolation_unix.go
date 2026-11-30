//go:build !windows

package broker

import (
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
	return os.Lchown(path, int(r.UID), int(r.GID))
}
