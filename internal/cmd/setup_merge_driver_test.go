package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func resetSetupFlags() {
	setupDryRun = false
	setupMinimal = true
	setupForce = false
	setupSkipAgents = true
	setupSkipMakefile = true
	setupBranch = false
	setupPR = false
}

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=rtmx-test",
		"GIT_AUTHOR_EMAIL=rtmx-test@example.test",
		"GIT_COMMITTER_NAME=rtmx-test",
		"GIT_COMMITTER_EMAIL=rtmx-test@example.test",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	gitCmd(t, dir, "init")
	gitCmd(t, dir, "config", "user.name", "rtmx-test")
	gitCmd(t, dir, "config", "user.email", "rtmx-test@example.test")
}

func buildRTMX(t *testing.T, moduleRoot string) string {
	t.Helper()
	name := "rtmx"
	if runtime.GOOS == "windows" {
		name = "rtmx.exe"
	}
	out := filepath.Join(t.TempDir(), name)
	cmd := exec.Command("go", "build", "-o", out, "./cmd/rtmx")
	cmd.Dir = moduleRoot
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build rtmx: %v\n%s", err, output)
	}
	return out
}

// TestSetupRegistersCSVMergeDriver REQ-MONO-079b AC1.
func TestSetupRegistersCSVMergeDriver(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079b")

	dir := t.TempDir()
	initGitRepo(t, dir)

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	moduleRoot := filepath.Clean(filepath.Join(origDir, "..", ".."))
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		resetSetupFlags()
	})
	resetSetupFlags()

	if err := setupCmd.RunE(setupCmd, []string{}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	attrs, err := os.ReadFile(filepath.Join(dir, ".gitattributes"))
	if err != nil {
		t.Fatalf("setup should write .gitattributes: %v", err)
	}
	if !strings.Contains(string(attrs), "merge=rtmx-csv") {
		t.Fatalf(".gitattributes missing merge=rtmx-csv:\n%s", attrs)
	}

	driver := strings.TrimSpace(gitCmd(t, dir, "config", "--local", "--get", "merge.rtmx-csv.driver"))
	if !strings.Contains(driver, "git-driver") {
		t.Fatalf("git config merge driver = %q", driver)
	}

	dbPath := filepath.Join(dir, ".rtmx", "database.csv")
	if _, err := os.Stat(dbPath); err != nil {
		dbPath = filepath.Join(dir, "docs", "rtm_database.csv")
	}
	rel, err := filepath.Rel(dir, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	attr := gitCmd(t, dir, "check-attr", "merge", "--", rel)
	if !strings.Contains(attr, "rtmx-csv") {
		t.Fatalf("configured CSV path is not assigned the merge driver: %s", attr)
	}

	baseCSV, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	gitCmd(t, dir, "add", "-A")
	gitCmd(t, dir, "commit", "-m", "base")

	gitCmd(t, dir, "checkout", "-b", "ours")
	oursCSV := append(append([]byte{}, baseCSV...), []byte("REQ-OURS-001,SW,Feature,Ours add,Works,test.go,TestOurs,Unit Test,MISSING,HIGH,1,,,,,,,,,\n")...)
	if err := os.WriteFile(dbPath, oursCSV, 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, dir, "add", rel)
	gitCmd(t, dir, "commit", "-m", "ours add")

	gitCmd(t, dir, "checkout", "-b", "theirs", "HEAD~1")
	theirsCSV := append(append([]byte{}, baseCSV...), []byte("REQ-THEIRS-001,SW,Feature,Theirs add,Works,test.go,TestTheirs,Unit Test,MISSING,HIGH,1,,,,,,,,,\n")...)
	if err := os.WriteFile(dbPath, theirsCSV, 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, dir, "add", rel)
	gitCmd(t, dir, "commit", "-m", "theirs add")

	bin := buildRTMX(t, moduleRoot)
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))

	gitCmd(t, dir, "checkout", "ours")
	gitCmd(t, dir, "merge", "theirs", "-m", "merge disjoint csv rows")

	merged, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(merged)
	if strings.Contains(text, "<<<<<<<") {
		t.Fatalf("merge left conflict markers:\n%s", text)
	}
	if !strings.Contains(text, "REQ-OURS-001") || !strings.Contains(text, "REQ-THEIRS-001") {
		t.Fatalf("driver merge missed a disjoint row:\n%s", text)
	}
}

// TestSetupMergeDriverIdempotent REQ-MONO-079b AC2.
func TestSetupMergeDriverIdempotent(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079b")

	dir := t.TempDir()
	initGitRepo(t, dir)

	origDir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origDir)
		resetSetupFlags()
	})
	resetSetupFlags()

	if err := setupCmd.RunE(setupCmd, []string{}); err != nil {
		t.Fatalf("first setup: %v", err)
	}
	if err := setupCmd.RunE(setupCmd, []string{}); err != nil {
		t.Fatalf("second setup: %v", err)
	}

	attrs, err := os.ReadFile(filepath.Join(dir, ".gitattributes"))
	if err != nil {
		t.Fatal(err)
	}
	count := strings.Count(string(attrs), "merge=rtmx-csv")
	if count == 0 {
		t.Fatalf("expected merge driver attributes, got:\n%s", attrs)
	}
	lines := map[string]int{}
	for _, line := range strings.Split(string(attrs), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		lines[line]++
		if lines[line] > 1 {
			t.Fatalf("duplicate .gitattributes line %q:\n%s", line, attrs)
		}
	}

	driver := strings.TrimSpace(gitCmd(t, dir, "config", "--local", "--get-all", "merge.rtmx-csv.driver"))
	if strings.Count(driver, "git-driver") != 1 {
		t.Fatalf("re-running setup duplicated git config: %q", driver)
	}
}
