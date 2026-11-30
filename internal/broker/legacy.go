package broker

import (
	"os"
	"path/filepath"
)

// legacyOwnerUID is the account that created the legacy directories: the
// installer ran as root. A variable so tests can stand in for root.
var legacyOwnerUID uint32

// legacyVerifyBinaries lists where earlier releases installed the daemon.
// 2.1.0 and 2.1.1 put it under /usr/local/libexec on macOS, which is
// Homebrew's prefix on Intel Macs: creating that directory as root made
// `brew upgrade` refuse to run, because brew could no longer write its own
// prefix.
func legacyVerifyBinaries(goos string) []string {
	if goos == "darwin" {
		return []string{"/usr/local/libexec/rtmx/verify"}
	}
	return nil
}

// removeLegacyInstall removes a daemon installed at an old location, after the
// service has moved to the current one, and the directories the installer
// created for it if they are now empty. It removes only what the installer
// wrote: the binary, the rtmx directory, and the libexec directory when the
// installing account owns it (otherwise Homebrew does, and it stays). The
// current daemon is never removed, even if it is at an old location.
func removeLegacyInstall(goos, root string, current PackagePaths) ([]string, error) {
	var removed []string
	for _, legacy := range legacyVerifyBinaries(goos) {
		if legacy == current.VerifyBinary {
			continue
		}
		bin := resolvePath(root, legacy)
		fi, err := os.Lstat(bin)
		if err != nil || fi.IsDir() {
			continue
		}
		if err := os.Remove(bin); err != nil {
			return removed, err
		}
		removed = append(removed, legacy)

		own := filepath.Dir(bin) // .../libexec/rtmx: always the installer's
		if err := os.Remove(own); err != nil {
			continue // not empty: leave it and everything above
		}
		removed = append(removed, filepath.Dir(legacy))
		parent := filepath.Dir(own) // .../libexec: shared with Homebrew unless we made it
		if uid, ok := ownerUID(parent); ok && uid == legacyOwnerUID {
			if err := os.Remove(parent); err == nil {
				removed = append(removed, filepath.Dir(filepath.Dir(legacy)))
			}
		}
	}
	return removed, nil
}

// RemoveLegacyInstall is removeLegacyInstall for this OS and the live system.
func RemoveLegacyInstall(current PackagePaths) ([]string, error) {
	return removeLegacyInstall(osName, "", current)
}
