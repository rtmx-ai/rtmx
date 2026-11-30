package broker

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
)

// DefaultMaxPackBytes caps a submitted snapshot. Streaming transport for very
// large trees is a follow-up; the cap keeps a hostile client from exhausting
// the verifier's disk or memory.
const DefaultMaxPackBytes = 256 << 20

var shaPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// gitEnv is the environment for git subprocesses that touch untrusted data.
// It removes ambient configuration (hooks, filters, credential helpers).
func gitEnv() []string {
	return append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
	)
}

func runGit(dir string, stdin []byte, args ...string) ([]byte, error) {
	return runGitAs(dir, stdin, nil, args...)
}

// runGitAs runs git as the runner account when one is given: unpacking an
// untrusted pack is itself an attack surface, so it never runs as the signer.
func runGitAs(dir string, stdin []byte, as *RunAs, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	cmd.SysProcAttr = as.sysProcAttr()
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// RepoIdentity returns the stable identity of the repository at dir: its root
// commit SHA (the smallest when history has several roots). It does not change
// when commits are added (REQ-MONO-072i).
func RepoIdentity(dir string) (string, error) {
	// Registration runs elevated (root) against a developer-owned repository,
	// which git rejects as "dubious ownership". This is a read-only rev-list
	// with hooks and fsmonitor disabled by runGit, so trusting the directory
	// for this one command (command-line config only, never persisted) is safe.
	out, err := runGit(dir, nil, "-c", "safe.directory=*", "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		return "", fmt.Errorf("broker: repository identity: %w", err)
	}
	roots := strings.Fields(string(out))
	if len(roots) == 0 {
		return "", fmt.Errorf("broker: repository has no commits")
	}
	sort.Strings(roots)
	return roots[0], nil
}

// ProjectPrefix returns dir's path relative to its repository root, with no
// trailing slash ("" at the root). It names the project inside a monorepo
// (REQ-MONO-073c).
func ProjectPrefix(dir string) (string, error) {
	out, err := runGit(dir, nil, "-c", "safe.directory=*", "rev-parse", "--show-prefix")
	if err != nil {
		return "", fmt.Errorf("broker: project directory: %w", err)
	}
	return strings.TrimSuffix(strings.TrimSpace(string(out)), "/"), nil
}

// RepoRoot returns the top-level directory of the repository containing dir.
func RepoRoot(dir string) (string, error) {
	out, err := runGit(dir, nil, "-c", "safe.directory=*", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("broker: repository root: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// PackCommit builds a git pack holding exactly commit sha and the objects of
// its tree: a snapshot, not history. Git's content addressing makes the SHA
// self-authenticating, so the broker needs no read access to the developer's
// working tree.
func PackCommit(dir, sha string) ([]byte, error) {
	if !shaPattern.MatchString(sha) {
		return nil, fmt.Errorf("broker: invalid commit sha %q", sha)
	}
	listing, err := runGit(dir, nil, "rev-list", "--objects", "-1", sha)
	if err != nil {
		return nil, err
	}
	var ids bytes.Buffer
	for _, line := range strings.Split(string(listing), "\n") {
		if f := strings.Fields(line); len(f) > 0 {
			ids.WriteString(f[0])
			ids.WriteByte('\n')
		}
	}
	return runGit(dir, ids.Bytes(), "pack-objects", "--stdout", "-q")
}

// materializePack creates a fresh per-run repository under base, loads pack
// into it, and checks out sha detached. The caller removes the returned dir.
// Object hashes are verified by git while unpacking, so a tampered pack fails,
// and sha must name a commit actually present in the pack.
func materializePack(base, sha string, pack []byte) (string, error) {
	return materializePackAs(base, sha, pack, nil)
}

func materializePackAs(base, sha string, pack []byte, as *RunAs) (string, error) {
	if !shaPattern.MatchString(sha) {
		return "", fmt.Errorf("broker: invalid commit sha %q", sha)
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, "run-")
	if err != nil {
		return "", err
	}
	if err := as.chown(dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	fail := func(err error) (string, error) {
		_ = os.RemoveAll(dir)
		return "", err
	}
	if _, err := runGitAs(dir, nil, as, "init", "-q"); err != nil {
		return fail(err)
	}
	if _, err := runGitAs(dir, pack, as, "unpack-objects", "-q"); err != nil {
		return fail(fmt.Errorf("broker: unpack submitted snapshot: %w", err))
	}
	kind, err := runGitAs(dir, nil, as, "cat-file", "-t", sha)
	if err != nil || strings.TrimSpace(string(kind)) != "commit" {
		return fail(fmt.Errorf("broker: commit %s is not in the submitted snapshot", sha))
	}
	if _, err := runGitAs(dir, nil, as, "checkout", "-q", "--detach", "-f", sha); err != nil {
		return fail(fmt.Errorf("broker: checkout %s: %w", sha, err))
	}
	return dir, nil
}
