package broker

import (
	"os"
	"path/filepath"
	"strings"
)

// filterLocalDevPath returns only PATH directories that are not world-writable
// (mode & 0o002 == 0). Used in admin-opted-in local-dev mode where developer-
// managed 0755/0775 prefixes (e.g. Homebrew) are permitted while key isolation
// via rtmx-runner remains enforced (REQ-MONO-077f).
func filterLocalDevPath(rawPath string) string {
	var kept []string
	for _, dir := range filepath.SplitList(rawPath) {
		if dir == "" {
			continue
		}
		fi, err := os.Stat(dir)
		if err != nil || !fi.IsDir() {
			continue
		}
		if fi.Mode().Perm()&0o002 != 0 {
			continue
		}
		kept = append(kept, dir)
	}
	return strings.Join(kept, string(os.PathListSeparator))
}
