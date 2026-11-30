package test

// Tests for the CI and release requirements whose evidence is configuration:
// workflows, GoReleaser, scripts and the Makefile. Each test parses the real
// file and, where it can be done hermetically, executes the same script the
// pipeline runs against the built binary. Substring greps alone are not used as
// evidence (REQ-MONO-072m: COMPLETE needs a test that verifies the requirement).

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

type ghStep struct {
	Name  string         `yaml:"name"`
	Uses  string         `yaml:"uses"`
	Run   string         `yaml:"run"`
	If    string         `yaml:"if"`
	Shell string         `yaml:"shell"`
	With  map[string]any `yaml:"with"`
}

type ghJob struct {
	Name        string            `yaml:"name"`
	Needs       any               `yaml:"needs"`
	If          string            `yaml:"if"`
	Permissions map[string]string `yaml:"permissions"`
	Strategy    struct {
		Matrix map[string]any `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []ghStep `yaml:"steps"`
}

type ghWorkflow struct {
	Name        string            `yaml:"name"`
	On          map[string]any    `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Jobs        map[string]ghJob  `yaml:"jobs"`
}

func repoRootDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(wd)
	if _, err := os.Stat(filepath.Join(root, "cmd", "rtmx")); err != nil {
		root = wd
	}
	return root
}

func loadWorkflow(t *testing.T, name string) ghWorkflow {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRootDir(t), ".github", "workflows", name))
	if err != nil {
		t.Fatalf("read workflow %s: %v", name, err)
	}
	var wf ghWorkflow
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("parse workflow %s: %v", name, err)
	}
	return wf
}

func (wf ghWorkflow) job(t *testing.T, id string) ghJob {
	t.Helper()
	j, ok := wf.Jobs[id]
	if !ok {
		t.Fatalf("workflow %q has no job %q", wf.Name, id)
	}
	return j
}

func (j ghJob) step(t *testing.T, name string) ghStep {
	t.Helper()
	for _, s := range j.Steps {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("job %q has no step %q", j.Name, name)
	return ghStep{}
}

// stepIndex returns the index of the first step whose run or uses contains sub,
// or -1.
func (j ghJob) stepIndex(sub string) int {
	for i, s := range j.Steps {
		if strings.Contains(s.Run, sub) || strings.Contains(s.Uses, sub) {
			return i
		}
	}
	return -1
}

func needsBash(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("executes the pipeline's bash step")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
}

func needsTool(t *testing.T, tool string) {
	t.Helper()
	if _, err := exec.LookPath(tool); err != nil {
		t.Skipf("%s not available", tool)
	}
}

// runStepScript runs a workflow step's run script the way GitHub does (bash -e,
// plus pipefail when the step asks for the bash shell).
func runStepScript(t *testing.T, dir string, step ghStep, env ...string) (string, error) {
	t.Helper()
	args := []string{"-e"}
	if step.Shell == "bash" {
		args = append(args, "-o", "pipefail")
	}
	args = append(args, "-c", step.Run)
	c := exec.Command("bash", args...)
	c.Dir = dir
	c.Env = append(os.Environ(), env...)
	out, err := c.CombinedOutput()
	return string(out), err
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	// Replace, never write through: dst may be a symlink to a running binary.
	if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
}

func copyTree(t *testing.T, src, dst string, skip map[string]bool) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if rel != "." && skip[d.Name()] {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		copyFile(t, p, filepath.Join(dst, rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// projectCopy returns a scratch project whose RTM files are copies (so scripts
// may write them) and whose other top-level entries are symlinks to the repo, so
// test references still resolve.
func projectCopy(t *testing.T) string {
	t.Helper()
	root := repoRootDir(t)
	dst := t.TempDir()
	skip := map[string]bool{".git": true, "bin": true, "dist": true, "node_modules": true, ".build": true, ".rtmx": true, "rtmx.yaml": true}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if skip[e.Name()] {
			continue
		}
		if err := os.Symlink(filepath.Join(root, e.Name()), filepath.Join(dst, e.Name())); err != nil {
			t.Skipf("cannot symlink repo entries: %v", err)
		}
	}
	copyFile(t, filepath.Join(root, "rtmx.yaml"), filepath.Join(dst, "rtmx.yaml"))
	copyTree(t, filepath.Join(root, ".rtmx"), filepath.Join(dst, ".rtmx"), map[string]bool{"backups": true})
	return dst
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRootDir(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// ---------------------------------------------------------------------------

// REQ-CI-002: the PR workflow posts the RTM diff and the health status.
func TestCIPRDiff(t *testing.T) {
	rtmx.Req(t, "REQ-CI-002")

	wf := loadWorkflow(t, "rtmx-pr.yml")
	job := wf.job(t, "diff-check")

	t.Run("triggers_on_rtm_changes", func(t *testing.T) {
		pr, ok := wf.On["pull_request"].(map[string]any)
		if !ok {
			t.Fatalf("on.pull_request missing: %v", wf.On)
		}
		paths := fmt.Sprint(pr["paths"])
		for _, want := range []string{".rtmx/database.csv", "rtmx.yaml", ".rtmx/requirements/**"} {
			if !strings.Contains(paths, want) {
				t.Errorf("pull_request paths %v must include %s", pr["paths"], want)
			}
		}
		if wf.Permissions["pull-requests"] != "write" {
			t.Errorf("permissions.pull-requests = %q, want write to post a comment", wf.Permissions["pull-requests"])
		}
	})

	t.Run("posts_diff_and_health_comment", func(t *testing.T) {
		step := job.step(t, "Comment PR with diff")
		if !strings.HasPrefix(step.Uses, "actions/github-script@") {
			t.Fatalf("comment step uses %q", step.Uses)
		}
		script := fmt.Sprint(step.With["script"])
		for _, want := range []string{"## RTM Changes", "Health Status", "rtm-diff.md", "createComment", "updateComment"} {
			if !strings.Contains(script, want) {
				t.Errorf("comment script is missing %q", want)
			}
		}
	})

	// Execute the diff and health steps with the built binary. The health step
	// must yield one status value that the comment script knows how to render;
	// the earlier workflow passed a flag rtmx does not have, so every comment
	// said "unknown".
	t.Run("diff_and_health_steps_work_with_the_binary", func(t *testing.T) {
		needsBash(t)
		needsTool(t, "jq")
		bin := buildGoBinary(t, "./cmd/rtmx", "rtmx")
		dir := projectCopy(t)
		copyFile(t, bin, filepath.Join(dir, "bin", "rtmx"))
		if err := os.Chmod(filepath.Join(dir, "bin", "rtmx"), 0o755); err != nil {
			t.Fatal(err)
		}

		// A base that differs from the current database in one status.
		db, err := os.ReadFile(filepath.Join(dir, ".rtmx", "database.csv"))
		if err != nil {
			t.Fatal(err)
		}
		base := strings.Replace(string(db), ",COMPLETE,", ",PARTIAL,", 1)
		if base == string(db) {
			t.Fatal("fixture has no COMPLETE row to alter")
		}
		if err := os.WriteFile(filepath.Join(dir, "base-rtm.csv"), []byte(base), 0o644); err != nil {
			t.Fatal(err)
		}

		out := filepath.Join(t.TempDir(), "github_output")
		if err := os.WriteFile(out, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		env := "GITHUB_OUTPUT=" + out

		if log, err := runStepScript(t, dir, job.step(t, "Run diff"), env); err != nil {
			t.Fatalf("diff step failed: %v\n%s", err, log)
		}
		md, err := os.ReadFile(filepath.Join(dir, "rtm-diff.md"))
		if err != nil || len(strings.TrimSpace(string(md))) == 0 {
			t.Fatalf("diff step wrote no markdown (%v)", err)
		}
		if !strings.Contains(string(md), "REQ-") {
			t.Errorf("diff markdown does not name a requirement:\n%s", md)
		}

		if log, err := runStepScript(t, dir, job.step(t, "Run health check"), env); err != nil {
			t.Fatalf("health step failed: %v\n%s", err, log)
		}
		raw, _ := os.ReadFile(out)
		var status string
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			if strings.HasPrefix(line, "status=") {
				if status != "" {
					t.Fatalf("health step wrote more than one status line:\n%s", raw)
				}
				status = strings.TrimPrefix(line, "status=")
			} else if line != "" && !strings.HasPrefix(line, "diff_generated=") {
				t.Fatalf("GITHUB_OUTPUT has a malformed line %q:\n%s", line, raw)
			}
		}
		icons := regexp.MustCompile(`'(\w+)':\s*'\[(?:PASS|WARN|FAIL)\]'`).FindAllStringSubmatch(fmt.Sprint(job.step(t, "Comment PR with diff").With["script"]), -1)
		known := map[string]bool{}
		for _, m := range icons {
			known[m[1]] = true
		}
		if !known[status] {
			t.Errorf("health status %q is not rendered by the comment script (knows %v)", status, known)
		}
	})
}

// REQ-CI-003: the build fails below 80% marker compliance.
func TestCIMarkerCompliance(t *testing.T) {
	rtmx.Req(t, "REQ-CI-003")

	wf := loadWorkflow(t, "ci.yml")
	job := wf.job(t, "marker-compliance")
	step := job.step(t, "Check marker compliance")
	for _, want := range []string{"THRESHOLD=80", `-lt "$THRESHOLD"`, "exit 1", "rtmx\\.Req(t,"} {
		if !strings.Contains(step.Run, want) {
			t.Errorf("compliance step is missing %q", want)
		}
	}

	needsBash(t)
	t.Run("passes_for_this_repository", func(t *testing.T) {
		if out, err := runStepScript(t, repoRootDir(t), step); err != nil {
			t.Fatalf("this repository fails its own compliance gate: %v\n%s", err, out)
		}
	})
	t.Run("fails_below_the_threshold", func(t *testing.T) {
		dir := t.TempDir()
		for _, d := range []string{"internal", "test", "pkg"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		// Five test files, one marked: 20%.
		for i := 0; i < 5; i++ {
			body := "package a\n\nfunc TestX(t *testing.T) {}\n"
			if i == 0 {
				body = "package a\n\nfunc TestX(t *testing.T) {\n\trtmx.Req(t, \"REQ-X-001\")\n}\n"
			}
			if err := os.WriteFile(filepath.Join(dir, "internal", fmt.Sprintf("f%d_test.go", i)), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := runStepScript(t, dir, step)
		if err == nil {
			t.Fatalf("20%% compliance passed the gate:\n%s", out)
		}
		if !strings.Contains(out, "below") {
			t.Errorf("gate output does not explain the failure:\n%s", out)
		}
	})
}

// REQ-CI-005: vulnerability and static security scanning run in CI.
func TestCISecurity(t *testing.T) {
	rtmx.Req(t, "REQ-CI-005")

	wf := loadWorkflow(t, "ci.yml")

	sec := wf.job(t, "security")
	if i := sec.stepIndex("govulncheck ./..."); i < 0 {
		t.Error("security job does not run govulncheck over the module")
	}
	if i, j := sec.stepIndex("go install golang.org/x/vuln/cmd/govulncheck"), sec.stepIndex("govulncheck ./..."); i < 0 || j < i {
		t.Error("govulncheck must be installed before it runs")
	}

	cq := wf.job(t, "codeql")
	init := cq.stepIndex("github/codeql-action/init")
	analyze := cq.stepIndex("github/codeql-action/analyze")
	if init < 0 || analyze < 0 || analyze < init {
		t.Fatalf("codeql job must run init then analyze (init=%d analyze=%d)", init, analyze)
	}
	if got := fmt.Sprint(cq.Steps[init].With["languages"]); !strings.Contains(got, "go") {
		t.Errorf("codeql languages = %q, want go", got)
	}
	if cq.Permissions["security-events"] != "write" {
		t.Errorf("codeql needs security-events: write, has %v", cq.Permissions)
	}

	// Scanning is not only per-PR: a scheduled run catches new advisories.
	if _, ok := wf.On["schedule"]; !ok {
		t.Error("ci.yml has no schedule trigger for periodic vulnerability scans")
	}
}

// REQ-E2E-001: CI smoke-tests the compiled binary against the repo's own RTM
// database. The test runs the pipeline's smoke script.
func TestBinarySmokeTest(t *testing.T) {
	rtmx.Req(t, "REQ-E2E-001")

	wf := loadWorkflow(t, "ci.yml")
	job := wf.job(t, "smoke-test")
	build := job.stepIndex("go build -o rtmx ./cmd/rtmx")
	smoke := -1
	for i, s := range job.Steps {
		if s.Name == "Smoke test core commands" {
			smoke = i
		}
	}
	if build < 0 || smoke < build {
		t.Fatalf("smoke job must build the binary before the smoke step (build=%d smoke=%d)", build, smoke)
	}
	step := job.step(t, "Smoke test core commands")
	for _, cmd := range []string{"./rtmx version", "./rtmx status", "./rtmx backlog", "./rtmx health", "./rtmx deps", "./rtmx cycles", "./rtmx context"} {
		if !strings.Contains(step.Run, cmd) {
			t.Errorf("smoke script does not exercise %q", cmd)
		}
	}

	t.Run("script_passes_against_the_repo_database", func(t *testing.T) {
		needsBash(t)
		needsTool(t, "jq")
		needsTool(t, "git")
		bin := buildGoBinary(t, "./cmd/rtmx", "rtmx")
		dir := projectCopy(t)
		copyFile(t, bin, filepath.Join(dir, "rtmx"))
		if err := os.Chmod(filepath.Join(dir, "rtmx"), 0o755); err != nil {
			t.Fatal(err)
		}
		// CI runs in a git checkout.
		e2eGit(t, dir, "init", "-q")
		if out, err := runStepScript(t, dir, step); err != nil {
			t.Fatalf("smoke script failed: %v\n%s", err, out)
		}
	})
}

// REQ-E2E-002: CI runs Python tests with --rtmx-output and verifies the result
// file with the Go CLI.
func TestCrossLangE2E(t *testing.T) {
	rtmx.Req(t, "REQ-E2E-002")

	job := loadWorkflow(t, "ci.yml").job(t, "cross-language-e2e")
	if job.stepIndex("actions/setup-python") < 0 {
		t.Error("no Python setup step")
	}
	build := job.stepIndex("go build -o rtmx ./cmd/rtmx")
	pytest := job.stepIndex("--rtmx-output=")
	verify := job.stepIndex("./rtmx verify --results")
	if build < 0 || pytest < 0 || verify < 0 || build >= verify || pytest >= verify {
		t.Fatalf("order must be build and pytest before verify (build=%d pytest=%d verify=%d)", build, pytest, verify)
	}
	re := regexp.MustCompile(`--rtmx-output=(\S+)`)
	m := re.FindStringSubmatch(job.Steps[pytest].Run)
	if m == nil {
		t.Fatal("pytest step has no --rtmx-output path")
	}
	if !strings.Contains(job.Steps[verify].Run, "--results "+m[1]) {
		t.Errorf("verify reads a different file than pytest writes (%s):\n%s", m[1], job.Steps[verify].Run)
	}
	// A results file alone cannot set COMPLETE (REQ-MONO-069e): CI must not try.
	if strings.Contains(job.Steps[verify].Run, "--update") && !strings.Contains(job.Steps[verify].Run, "--dry-run") {
		t.Error("cross-language verify must be --dry-run: results alone cannot set COMPLETE")
	}
}

type goreleaserConfig struct {
	Version int `yaml:"version"`
	Builds  []struct {
		ID     string   `yaml:"id"`
		Main   string   `yaml:"main"`
		Env    []string `yaml:"env"`
		Goos   []string `yaml:"goos"`
		Goarch []string `yaml:"goarch"`
	} `yaml:"builds"`
	Archives []struct {
		NameTemplate string   `yaml:"name_template"`
		Formats      []string `yaml:"formats"`
	} `yaml:"archives"`
	Nfpms []struct {
		Formats []string `yaml:"formats"`
	} `yaml:"nfpms"`
	Sboms []struct {
		Artifacts string   `yaml:"artifacts"`
		Cmd       string   `yaml:"cmd"`
		Args      []string `yaml:"args"`
	} `yaml:"sboms"`
	Changelog struct {
		Disable bool `yaml:"disable"`
	} `yaml:"changelog"`
	Release struct {
		Header string `yaml:"header"`
	} `yaml:"release"`
}

func loadGoreleaser(t *testing.T) goreleaserConfig {
	t.Helper()
	var cfg goreleaserConfig
	if err := yaml.Unmarshal([]byte(readRepoFile(t, ".goreleaser.yaml")), &cfg); err != nil {
		t.Fatalf("parse .goreleaser.yaml: %v", err)
	}
	return cfg
}

func goreleaserCheck(t *testing.T) {
	t.Helper()
	needsTool(t, "goreleaser")
	c := exec.Command("goreleaser", "check")
	c.Dir = repoRootDir(t)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("goreleaser check: %v\n%s", err, out)
	}
}

// REQ-E2E-003: CI runs a goreleaser snapshot that validates the release
// configuration and checks the artifacts it names.
func TestReleaseSnapshot(t *testing.T) {
	rtmx.Req(t, "REQ-E2E-003")

	job := loadWorkflow(t, "ci.yml").job(t, "release-dry-run")
	i := job.stepIndex("goreleaser/goreleaser-action")
	if i < 0 {
		t.Fatal("no goreleaser step")
	}
	args := fmt.Sprint(job.Steps[i].With["args"])
	for _, want := range []string{"release", "--snapshot", "--clean", "--skip="} {
		if !strings.Contains(args, want) {
			t.Errorf("goreleaser args %q missing %q", args, want)
		}
	}
	for _, skipped := range []string{"sign", "publish"} {
		if !strings.Contains(args, skipped) {
			t.Errorf("a snapshot must skip %s (no secrets in CI): %q", skipped, args)
		}
	}
	if job.stepIndex("install.sh | sh -s -- -b /usr/local/bin") < 0 || job.stepIndex("anchore/syft") < 0 {
		t.Error("snapshot must install syft before goreleaser runs (SBOMs)")
	}
	if s, g := job.stepIndex("anchore/syft"), i; s > g {
		t.Error("syft is installed after goreleaser")
	}

	// The artifact checks name files the configuration must produce.
	verify := job.step(t, "Verify artifacts").Run
	cfg := loadGoreleaser(t)
	if len(cfg.Archives) == 0 || !strings.Contains(cfg.Archives[0].NameTemplate, ".ProjectName") ||
		!strings.Contains(cfg.Archives[0].NameTemplate, ".Os") || !strings.Contains(cfg.Archives[0].NameTemplate, ".Arch") {
		t.Fatalf("archive name_template cannot yield rtmx_*_linux_amd64: %+v", cfg.Archives)
	}
	if !strings.Contains(verify, "rtmx_*_linux_amd64.tar.gz") || !contains(cfg.Archives[0].Formats, "tar.gz") {
		t.Error("verify step expects a tar.gz archive the config does not produce")
	}
	hasDeb := false
	for _, n := range cfg.Nfpms {
		hasDeb = hasDeb || contains(n.Formats, "deb")
	}
	if !strings.Contains(verify, "linux_amd64.deb") || !hasDeb {
		t.Error("verify step expects a .deb the config does not produce")
	}
	if !strings.Contains(verify, "checksums.txt") {
		t.Error("verify step does not check checksums.txt")
	}

	t.Run("goreleaser_check", goreleaserCheck)
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// REQ-E2E-004: CI tests the install script's syntax and error handling.
func TestInstallScript(t *testing.T) {
	rtmx.Req(t, "REQ-E2E-004")

	job := loadWorkflow(t, "ci.yml").job(t, "install-script-test")
	syntax := job.step(t, "Validate script syntax")
	if !strings.Contains(syntax.Run, "bash -n scripts/install.sh") {
		t.Errorf("syntax step = %q", syntax.Run)
	}
	errs := job.step(t, "Test error handling").Run
	if !strings.Contains(errs, "RTMX_VERSION=v999.999.999") || !strings.Contains(errs, "exit 1") {
		t.Errorf("error-handling step must require failure for an unknown version:\n%s", errs)
	}

	script := readRepoFile(t, "scripts/install.sh")
	if !strings.Contains(script, "\nset -e") {
		t.Error("install.sh must stop on error (set -e)")
	}
	if !strings.Contains(script, "RTMX_VERSION") {
		t.Error("install.sh does not honor RTMX_VERSION, so the error-handling step tests nothing")
	}

	t.Run("script_has_valid_syntax", func(t *testing.T) {
		needsBash(t)
		c := exec.Command("bash", "-n", "scripts/install.sh")
		c.Dir = repoRootDir(t)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("bash -n scripts/install.sh: %v\n%s", err, out)
		}
	})
}

// REQ-REL-002: each release includes an SPDX JSON SBOM.
func TestSBOMGeneration(t *testing.T) {
	rtmx.Req(t, "REQ-REL-002")

	cfg := loadGoreleaser(t)
	if len(cfg.Sboms) == 0 {
		t.Fatal(".goreleaser.yaml has no sboms section")
	}
	for _, s := range cfg.Sboms {
		if s.Artifacts == "" {
			t.Error("sboms entry must say which artifacts it covers")
		}
		// GoReleaser's default generator is syft with --output spdx-json. A custom
		// command or arguments must keep that format.
		if s.Cmd != "" && s.Cmd != "syft" {
			t.Errorf("sboms cmd = %q; only syft is known to emit SPDX JSON here", s.Cmd)
		}
		if len(s.Args) > 0 && !strings.Contains(strings.Join(s.Args, " "), "spdx-json") {
			t.Errorf("custom sboms args %v do not select spdx-json", s.Args)
		}
	}

	rel := loadWorkflow(t, "release.yml").job(t, "goreleaser")
	syft := rel.stepIndex("anchore/syft")
	gr := rel.stepIndex("goreleaser/goreleaser-action")
	if syft < 0 || gr < 0 || syft > gr {
		t.Errorf("release must install syft before goreleaser (syft=%d goreleaser=%d)", syft, gr)
	}
}

// REQ-REL-003: release notes carry verification instructions and curated
// highlights.
func TestReleaseNotes(t *testing.T) {
	rtmx.Req(t, "REQ-REL-003")

	cfg := loadGoreleaser(t)
	for _, want := range []string{"Verify Your Download", "gpg --verify checksums.txt.sig checksums.txt", "sha256sum -c"} {
		if !strings.Contains(cfg.Release.Header, want) {
			t.Errorf("release header is missing %q", want)
		}
	}
	if !cfg.Changelog.Disable {
		t.Error("GoReleaser's generated changelog must be disabled in favor of curated notes")
	}

	rel := loadWorkflow(t, "release.yml").job(t, "goreleaser")
	notes := rel.stepIndex("scripts/github-release-notes.sh")
	gr := rel.stepIndex("goreleaser/goreleaser-action")
	if notes < 0 || gr < 0 || notes > gr {
		t.Fatalf("release notes must be built before goreleaser runs (notes=%d goreleaser=%d)", notes, gr)
	}
	if args := fmt.Sprint(rel.Steps[gr].With["args"]); !strings.Contains(args, "--release-notes") {
		t.Errorf("goreleaser args %q do not use the curated notes", args)
	}

	t.Run("script_builds_notes_from_the_changelog", func(t *testing.T) {
		needsBash(t)
		changelog := readRepoFile(t, "CHANGELOG.md")
		m := regexp.MustCompile(`(?m)^## \[(\d+\.\d+\.\d+)\]`).FindStringSubmatch(changelog)
		if m == nil {
			t.Fatal("CHANGELOG.md has no released version section")
		}
		run := func(version string) (string, error) {
			c := exec.Command("bash", "scripts/github-release-notes.sh", version)
			c.Dir = repoRootDir(t)
			out, err := c.CombinedOutput()
			return string(out), err
		}
		out, err := run("v" + m[1])
		if err != nil {
			t.Fatalf("notes for %s: %v\n%s", m[1], err, out)
		}
		for _, want := range []string{"## Verify Your Download", "gpg --verify", "## [" + m[1] + "]"} {
			if !strings.Contains(out, want) {
				t.Errorf("notes for %s are missing %q", m[1], want)
			}
		}
		if out, err := run("v999.0.0"); err == nil {
			t.Errorf("a version with no changelog section must fail the release:\n%s", out)
		}
	})
}

// REQ-GO-043: releases are produced by GoReleaser on a version tag.
func TestGoReleaserBuild(t *testing.T) {
	rtmx.Req(t, "REQ-GO-043")

	cfg := loadGoreleaser(t)
	if cfg.Version != 2 {
		t.Errorf("goreleaser config version = %d, want 2", cfg.Version)
	}
	var found bool
	for _, b := range cfg.Builds {
		if b.ID != "rtmx" {
			continue
		}
		found = true
		if b.Main != "./cmd/rtmx" {
			t.Errorf("rtmx build main = %q", b.Main)
		}
		if _, err := os.Stat(filepath.Join(repoRootDir(t), "cmd", "rtmx")); err != nil {
			t.Errorf("build main does not exist: %v", err)
		}
		if !contains(b.Env, "CGO_ENABLED=0") {
			t.Errorf("rtmx build env %v must set CGO_ENABLED=0 for static cross-compiled binaries", b.Env)
		}
	}
	if !found {
		t.Fatal("no build with id rtmx")
	}

	wf := loadWorkflow(t, "release.yml")
	push, ok := wf.On["push"].(map[string]any)
	if !ok || !strings.Contains(fmt.Sprint(push["tags"]), "v*") {
		t.Errorf("release must trigger on v* tags: %v", wf.On)
	}
	if wf.Permissions["contents"] != "write" {
		t.Errorf("release needs contents: write to publish, has %v", wf.Permissions)
	}
	job := wf.job(t, "goreleaser")
	i := job.stepIndex("goreleaser/goreleaser-action")
	if i < 0 {
		t.Fatal("release workflow does not run goreleaser")
	}
	if args := fmt.Sprint(job.Steps[i].With["args"]); !strings.HasPrefix(args, "release --clean") {
		t.Errorf("goreleaser args = %q, want a clean release", args)
	}
	if fmt.Sprint(job.Steps[i].With["version"]) == "" {
		t.Error("goreleaser version is not pinned")
	}

	t.Run("goreleaser_check", goreleaserCheck)
}

// REQ-GO-002: the CLI builds for every target platform. The default run checks
// that GoReleaser, the Makefile and the CI matrix all cover the five targets;
// RTMX_CROSS_BUILD=1 also compiles each one (about a minute of CPU, so it is
// opt-in under the org's CI cross-compilation limits).
func TestPlatformTargets(t *testing.T) {
	rtmx.Req(t, "REQ-GO-002")

	targets := [][2]string{
		{"linux", "amd64"}, {"linux", "arm64"},
		{"darwin", "amd64"}, {"darwin", "arm64"},
		{"windows", "amd64"},
	}

	cfg := loadGoreleaser(t)
	for _, b := range cfg.Builds {
		if b.ID != "rtmx" {
			continue
		}
		for _, tg := range targets {
			if !contains(b.Goos, tg[0]) || !contains(b.Goarch, tg[1]) {
				t.Errorf("goreleaser rtmx build does not cover %s/%s (goos %v goarch %v)", tg[0], tg[1], b.Goos, b.Goarch)
			}
		}
	}

	mk := readRepoFile(t, "Makefile")
	for _, tg := range targets {
		want := fmt.Sprintf("GOOS=%s GOARCH=%s go build", tg[0], tg[1])
		if !strings.Contains(mk, want) {
			t.Errorf("Makefile build-all does not build %s/%s", tg[0], tg[1])
		}
	}

	matrix := loadWorkflow(t, "ci.yml").job(t, "build-matrix").Strategy.Matrix
	for _, tg := range targets {
		if !strings.Contains(fmt.Sprint(matrix["goos"]), tg[0]) || !strings.Contains(fmt.Sprint(matrix["goarch"]), tg[1]) {
			t.Errorf("CI build matrix does not cover %s/%s: %v", tg[0], tg[1], matrix)
		}
	}

	if os.Getenv("RTMX_CROSS_BUILD") != "1" {
		t.Log("set RTMX_CROSS_BUILD=1 to compile every target")
		return
	}
	for _, tg := range targets {
		tg := tg
		t.Run(tg[0]+"_"+tg[1], func(t *testing.T) {
			c := exec.Command("go", "build", "-o", filepath.Join(t.TempDir(), "rtmx"), "./cmd/rtmx")
			c.Dir = repoRootDir(t)
			c.Env = append(os.Environ(), "GOOS="+tg[0], "GOARCH="+tg[1], "CGO_ENABLED=0")
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("build %s/%s: %v\n%s", tg[0], tg[1], err, out)
			}
		})
	}
}

// REQ-E2E-001: copyFile must replace the destination, never write through a
// symlink. In CI the repo root holds the freshly built ./rtmx, and projectCopy
// links it into the scratch tree; writing through that link overwrites the
// running binary ("text file busy").
func TestCopyFileDoesNotWriteThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "scratch", "bin")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot symlink: %v", err)
	}
	src := filepath.Join(dir, "src")
	if err := os.WriteFile(src, []byte("replacement"), 0o644); err != nil {
		t.Fatal(err)
	}
	copyFile(t, src, link)
	if got, _ := os.ReadFile(target); string(got) != "original" {
		t.Errorf("copyFile wrote through the symlink: target is now %q", got)
	}
	if got, _ := os.ReadFile(link); string(got) != "replacement" {
		t.Errorf("destination holds %q, want the copied content", got)
	}
}
