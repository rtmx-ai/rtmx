//go:build !windows

package broker

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// checkLocalDevExecutable verifies an executable in admin-opted-in local-dev
// mode (REQ-MONO-077f):
//  1. Refuses world-writable files or ancestors (mode & 0o002 != 0).
//  2. Diagnoses inaccessible 0750/0700 ancestor directories (such as a user's
//     home directory containing ~/.local/bin, ~/.pyenv, ~/.cargo, or ~/.nvm)
//     when running as an unprivileged runner account, naming the blocked
//     ancestor and recommending a 0755 prefix or the ci tier — never chmod 755 ~.
func checkLocalDevExecutable(exe string, as *RunAs) error {
	if exe == "" || !filepath.IsAbs(exe) {
		return nil
	}
	if err := diagnoseRunnerAccess(exe, as); err != nil {
		return err
	}
	resolved := "/"
	pending := splitPath(filepath.Clean(exe))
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
			return fmt.Errorf("broker: local-dev tool %s cannot be checked: %w", exe, err)
		}
		if fi.Mode()&os.ModeSymlink == 0 && fi.Mode().Perm()&0o002 != 0 {
			return fmt.Errorf("broker: local-dev tool %s is world-writable at %s (mode %04o); refusing", exe, next, fi.Mode().Perm())
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if hops++; hops > maxSymlinkHops {
				return fmt.Errorf("broker: local-dev tool %s has too many symbolic links", exe)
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

// diagnoseRunnerAccess walks every ancestor directory of path and reports an
// actionable error if an unprivileged runner account (as) cannot traverse it
// (for example, a 0750 or 0700 home directory). Never suggests chmod 755 ~.
func diagnoseRunnerAccess(path string, as *RunAs) error {
	if as == nil || path == "" || !filepath.IsAbs(path) {
		return nil
	}
	// Walk ancestors of the cleaned path (and of its resolved symlink target
	// when reachable) from root downward so the first blocked ancestor is named.
	checkChain := func(target string) error {
		cur := "/"
		parts := splitPath(filepath.Clean(target))
		for i, seg := range parts {
			if seg == "" || seg == "." {
				continue
			}
			cur = filepath.Join(cur, seg)
			isFinal := i == len(parts)-1
			fi, err := os.Stat(cur)
			if err != nil {
				continue
			}
			st, ok := fi.Sys().(*syscall.Stat_t)
			if !ok {
				continue
			}
			if !fi.IsDir() {
				if isFinal && !runnerCanExecuteFile(st, fi.Mode().Perm(), as) {
					return fmt.Errorf("broker: runner account %q (uid %d) cannot execute %s (mode %04o); "+
						"install the tool under a 0755 prefix (such as Homebrew or an admin-staged directory) or run verification in the ci tier",
						as.Name, as.UID, cur, fi.Mode().Perm())
				}
				continue
			}
			if !runnerCanTraverseDir(st, fi.Mode().Perm(), as) {
				return fmt.Errorf("broker: runner account %q (uid %d) cannot traverse ancestor directory %s (mode %04o) to reach %s; "+
					"home-directory tool installs (~/.local/bin, ~/.pyenv, ~/.cargo, ~/.nvm) are unreachable to the isolated runner. "+
					"Install the tool under a 0755 shared prefix (such as Homebrew or an admin-staged directory) or verify in the ci tier (do not widen permissions on your home directory)",
					as.Name, as.UID, cur, fi.Mode().Perm(), path)
			}
		}
		return nil
	}
	if err := checkChain(path); err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		if err := checkChain(real); err != nil {
			return err
		}
	}
	return nil
}

func runnerCanTraverseDir(st *syscall.Stat_t, perm os.FileMode, as *RunAs) bool {
	if st.Uid == as.UID {
		return perm&0o100 != 0
	}
	if st.Gid == as.GID {
		return perm&0o010 != 0
	}
	return perm&0o001 != 0
}

func runnerCanExecuteFile(st *syscall.Stat_t, perm os.FileMode, as *RunAs) bool {
	if st.Uid == as.UID {
		return perm&0o100 != 0
	}
	if st.Gid == as.GID {
		return perm&0o010 != 0
	}
	return perm&0o001 != 0
}
