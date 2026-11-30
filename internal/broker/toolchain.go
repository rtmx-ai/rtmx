package broker

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// ToolchainDir is where the installer places root-owned toolchain copies the
// daemon may execute. A developer cannot modify anything under it, so a
// toolchain here cannot be swapped for one that rewrites test results
// (REQ-MONO-076d).
const ToolchainDir = "/opt/rtmx/toolchain"

// GoToolchainBin is the bin directory of the provisioned Go toolchain.
var GoToolchainBin = filepath.Join(ToolchainDir, "go", "bin")

// DetectGoRoot returns the GOROOT behind the first candidate go binary that
// exists, following symlinks (Homebrew's bin/go is a link into libexec).
func DetectGoRoot(candidates []string) (string, error) {
	for _, c := range candidates {
		real, err := filepath.EvalSymlinks(c)
		if err != nil {
			continue
		}
		root := filepath.Dir(filepath.Dir(real))
		if isGoRoot(root) {
			return root, nil
		}
	}
	return "", fmt.Errorf("broker: no Go installation found (looked at %v); pass --go-root", candidates)
}

func isGoRoot(root string) bool {
	fi, err := os.Stat(filepath.Join(root, "bin", "go"))
	return err == nil && !fi.IsDir()
}

// ProvisionToolchain copies the tree at src to dst, replacing any previous copy
// atomically, preserving symlinks and executability, and removing group and
// world write permission. When run as root the copy is owned by root. A failure
// leaves the previous copy in place.
func ProvisionToolchain(src, dst string) error {
	if runtime.GOOS == "windows" {
		return fmt.Errorf("broker: toolchain provisioning is not supported on Windows")
	}
	if !isGoRoot(src) {
		return fmt.Errorf("broker: %s has no bin/go; it is not a Go root", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".new"
	_ = os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return fmt.Errorf("broker: copy toolchain: %w", err)
	}
	old := dst + ".old"
	_ = os.RemoveAll(old)
	if _, err := os.Lstat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			_ = os.RemoveAll(tmp)
			return err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(old, dst)
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

func copyTree(src, dst string) error {
	root := os.Geteuid() == 0
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.Symlink(target, out); err != nil {
				return err
			}
			if root {
				return os.Lchown(out, 0, 0)
			}
			return nil
		case info.IsDir():
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
		case info.Mode().IsRegular():
			if err := copyFile(path, out, info.Mode()); err != nil {
				return err
			}
		default:
			return nil // sockets, devices: not part of a toolchain
		}
		if root {
			return os.Chown(out, 0, 0)
		}
		return nil
	})
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	perm := mode.Perm() &^ 0o022
	if perm&0o400 == 0 {
		perm |= 0o400
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, perm) // umask-proof
}
