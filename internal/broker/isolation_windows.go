//go:build windows

package broker

import "syscall"

// The runner-account design (REQ-MONO-076) does not cover Windows; the daemon
// there runs only with the explicit same-user opt-out.
func (r *RunAs) sysProcAttr() *syscall.SysProcAttr { return nil }
func fileOwner(path string) (uint32, bool)         { return 0, false }
func (r *RunAs) chown(path string) error           { return nil }
