package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	csvMergeDriverName   = "rtmx-csv"
	csvMergeDriverValue  = "rtmx git-driver %O %A %B %L %P"
	csvMergeDriverTitle  = "RTMX req_id-keyed CSV merge"
	gitattributesRelPath = ".gitattributes"
)

func csvMergeAttributePaths(dbRelPath string) []string {
	paths := []string{
		dbRelPath,
		".rtmx/database.csv",
		"docs/rtm_database.csv",
		"rtm_database.csv",
		"system/rtm_database.csv",
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		p = filepath.ToSlash(strings.TrimSpace(p))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func csvMergeAttributeLine(path string) string {
	return path + " merge=" + csvMergeDriverName
}

// registerCSVMergeDriver writes .gitattributes and local git config so Git
// invokes rtmx git-driver for RTM CSV paths. Safe to call more than once.
func registerCSVMergeDriver(cwd, dbRelPath string, isGitRepo, dryRun bool) error {
	if !isGitRepo {
		return nil
	}

	attrPath := filepath.Join(cwd, gitattributesRelPath)
	existing := ""
	if data, err := os.ReadFile(attrPath); err == nil {
		existing = string(data)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("read .gitattributes: %w", err)
	}

	var missing []string
	for _, path := range csvMergeAttributePaths(dbRelPath) {
		line := csvMergeAttributeLine(path)
		if !gitattributesHasLine(existing, line) {
			missing = append(missing, line)
		}
	}

	if len(missing) > 0 && !dryRun {
		var b strings.Builder
		b.WriteString(existing)
		if existing != "" && !strings.HasSuffix(existing, "\n") {
			b.WriteByte('\n')
		}
		if existing != "" && !strings.Contains(existing, "RTMX CSV merge driver") {
			b.WriteString("# RTMX CSV merge driver (REQ-MONO-079b)\n")
		} else if existing == "" {
			b.WriteString("# RTMX CSV merge driver (REQ-MONO-079b)\n")
		}
		for _, line := range missing {
			b.WriteString(line)
			b.WriteByte('\n')
		}
		if err := os.WriteFile(attrPath, []byte(b.String()), 0o644); err != nil {
			return fmt.Errorf("write .gitattributes: %w", err)
		}
	}

	if dryRun {
		return nil
	}

	if err := gitConfigLocal(cwd, "merge."+csvMergeDriverName+".name", csvMergeDriverTitle); err != nil {
		return err
	}
	if err := gitConfigLocal(cwd, "merge."+csvMergeDriverName+".driver", csvMergeDriverValue); err != nil {
		return err
	}
	return nil
}

func gitattributesHasLine(content, line string) bool {
	for _, existing := range strings.Split(content, "\n") {
		if strings.TrimSpace(existing) == line {
			return true
		}
	}
	return false
}

func gitConfigLocal(cwd, key, value string) error {
	cmd := exec.Command("git", "config", "--local", key, value)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git config %s: %w\n%s", key, err, out)
	}
	return nil
}
