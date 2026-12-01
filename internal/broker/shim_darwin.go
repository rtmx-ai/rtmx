//go:build darwin

package broker

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// resolveShimTarget checks whether exe is one of macOS's /usr/bin Xcode shims
// (which hardlink to a single stub and delegate via xcode-select to a tool
// under CommandLineTools or Xcode.app). If so, it returns the backing binary's
// path so TrustPolicy can verify the real target is not developer-writable
// (REQ-MONO-077a). A variable so unit tests can substitute a fake resolver.
var resolveShimTarget = defaultResolveMacOSShim

func defaultResolveMacOSShim(exe string) (string, bool, error) {
	clean := filepath.Clean(exe)
	if filepath.Dir(clean) != "/usr/bin" {
		return "", false, nil
	}
	fi, err := os.Stat(clean)
	if err != nil {
		return "", false, nil
	}
	// All macOS /usr/bin Xcode shims share the same underlying stub inode
	// (typically /usr/bin/git, /usr/bin/python3, /usr/bin/cc, etc.). Compare
	// against /usr/bin/git to avoid spawning xcrun for non-shim tools.
	ref, err := os.Stat("/usr/bin/git")
	if err != nil || !os.SameFile(fi, ref) {
		return "", false, nil
	}
	cmd := exec.Command("/usr/bin/xcrun", "--find", filepath.Base(clean))
	// Strip DEVELOPER_DIR so xcrun reports the system-selected toolchain.
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return "", true, err
	}
	return strings.TrimSpace(string(out)), true, nil
}
