//go:build !windows

package broker

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const maxSymlinkHops = 40

func splitPath(p string) []string { return strings.Split(filepath.ToSlash(p), "/") }

// CheckPath returns nil when path is trusted under p, else an error that names
// the offending node and the remedy. kind is "tool", "registry", or "catalog".
func (p TrustPolicy) CheckPath(kind, path string) error {
	stop := p.StopAt
	if stop != "" {
		if real, err := filepath.EvalSymlinks(stop); err == nil {
			stop = real
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// "/" is a node too.
	if fi, err := os.Lstat("/"); err == nil {
		if err := p.checkNode(kind, path, "/", fi, stop); err != nil {
			return err
		}
	}
	resolved := "/"
	pending := splitPath(abs)
	hops := 0
	for len(pending) > 0 {
		c := pending[0]
		pending = pending[1:]
		switch c {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, c)
		fi, err := os.Lstat(next)
		if err != nil {
			return fmt.Errorf("broker: %s %s cannot be checked: %w", kind, path, err)
		}
		if err := p.checkNode(kind, path, next, fi, stop); err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if hops++; hops > maxSymlinkHops {
				return fmt.Errorf("broker: %s %s has too many symbolic links (a loop?)", kind, path)
			}
			target, err := os.Readlink(next)
			if err != nil {
				return err
			}
			if filepath.IsAbs(target) {
				resolved = "/"
			}
			pending = append(splitPath(target), pending...)
			continue
		}
		resolved = next
	}
	return nil
}

func (p TrustPolicy) checkNode(kind, path, node string, fi os.FileInfo, stop string) error {
	if !underStop(stop, node) {
		return nil
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("broker: %s %s: cannot read the owner of %s", kind, path, node)
	}
	if !p.trustedUID(st.Uid) {
		return fmt.Errorf("broker: %s %s is not trustworthy: %s is owned by uid %d, not root. "+
			"The broker only runs what root owns and no developer account can modify; "+
			"install it somewhere root-owned (`rtmx broker install` provisions a root-owned toolchain)", kind, path, node, st.Uid)
	}
	// A symlink's own mode bits are meaningless; the directory holding it is
	// checked as an ancestor, and that is what decides who can repoint it.
	if fi.Mode()&os.ModeSymlink == 0 && fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("broker: %s %s is not trustworthy: %s is writable by group or others (mode %o), "+
			"so a developer account could replace what the broker is about to run; make it root-owned and not group- or world-writable",
			kind, path, node, fi.Mode().Perm())
	}
	return nil
}
