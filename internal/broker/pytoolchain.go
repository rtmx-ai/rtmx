package broker

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// PythonToolchainDir is where the installer places the root-owned Python the
// daemon may run for Python projects (REQ-MONO-076e). It holds a private copy
// of a relocatable interpreter plus the packages named by an administrator's
// hash-locked requirements file, so a developer cannot change the
// interpreter, the standard library, or a package to rewrite test results.
var PythonToolchainDir = filepath.Join(ToolchainDir, "python")

// PythonToolchainBin is the bin directory of the provisioned Python.
var PythonToolchainBin = filepath.Join(PythonToolchainDir, "bin")

// PythonToolchainExe is the interpreter a registered Python command names.
var PythonToolchainExe = filepath.Join(PythonToolchainBin, "python3")

// HashedRequirement is one pinned, hash-locked package from a lock file.
type HashedRequirement struct {
	Name    string
	Version string
	Marker  string // environment marker, e.g. "sys_platform == 'win32'"; may be empty
	Hashes  []string
}

// Line renders the requirement in the normalized form pip reads.
func (r HashedRequirement) Line() string {
	var b strings.Builder
	b.WriteString(r.Name + "==" + r.Version)
	if r.Marker != "" {
		b.WriteString(" ; " + r.Marker)
	}
	for _, h := range r.Hashes {
		b.WriteString(" \\\n    --hash=" + h)
	}
	return b.String()
}

var (
	pinnedRequirement = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[[A-Za-z0-9._,-]+\])?==([A-Za-z0-9][A-Za-z0-9._!+*-]*)$`)
	hashValue         = regexp.MustCompile(`^(sha256|sha384|sha512):[0-9a-fA-F]+$`)
)

// ParseHashedRequirements reads a pip lock file and accepts only what an
// administrator can audit at a glance: exact pins (name==version), each with
// at least one hash, and nothing that points pip anywhere else. Index
// options, includes, editable installs, URLs, and VCS references are refused,
// because each lets something other than the reviewed file decide what runs
// as the verifier.
func ParseHashedRequirements(text string) ([]HashedRequirement, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var logical []string
	var cur strings.Builder
	for _, raw := range strings.Split(text, "\n") {
		line := raw
		if i := strings.Index(line, " #"); i >= 0 {
			line = line[:i]
		}
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			line = ""
		}
		line = strings.TrimRight(line, " \t")
		if strings.HasSuffix(line, "\\") {
			cur.WriteString(strings.TrimSuffix(line, "\\"))
			cur.WriteString(" ")
			continue
		}
		cur.WriteString(line)
		if s := strings.TrimSpace(cur.String()); s != "" {
			logical = append(logical, s)
		}
		cur.Reset()
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		logical = append(logical, s)
	}

	var out []HashedRequirement
	for _, l := range logical {
		if strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "--hash=") {
			return nil, fmt.Errorf("broker: requirements line %q is an option; only pinned, hashed packages are allowed", l)
		}
		head, hashes, _ := strings.Cut(l, "--hash=")
		head = strings.TrimSpace(head)
		if head == "" {
			return nil, fmt.Errorf("broker: requirements line %q has a hash but no package", l)
		}
		var hs []string
		if hashes != "" {
			for _, h := range strings.Split("--hash="+hashes, "--hash=") {
				if h = strings.TrimSpace(h); h != "" {
					hs = append(hs, h)
				}
			}
		}
		spec, marker, _ := strings.Cut(head, ";")
		spec, marker = strings.TrimSpace(spec), strings.TrimSpace(marker)
		m := pinnedRequirement.FindStringSubmatch(spec)
		if m == nil {
			return nil, fmt.Errorf("broker: requirement %q is not an exact pin (name==version); URLs, VCS references, and version ranges are not allowed", spec)
		}
		if len(hs) == 0 {
			return nil, fmt.Errorf("broker: requirement %q has no --hash; every package must be hash-locked", spec)
		}
		for _, h := range hs {
			if !hashValue.MatchString(h) {
				return nil, fmt.Errorf("broker: requirement %q has a malformed hash %q", spec, h)
			}
		}
		out = append(out, HashedRequirement{Name: m[1], Version: m[2], Marker: marker, Hashes: hs})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("broker: the requirements file names no packages")
	}
	return out, nil
}

func isPythonRoot(root string) bool {
	fi, err := os.Stat(filepath.Join(root, "bin", "python3"))
	return err == nil && !fi.IsDir()
}

// ProvisionPython copies the relocatable Python tree at src to dst and
// installs the locked packages into the copy, replacing any previous copy
// atomically. A failure at any step leaves the previous copy in place.
//
// Packages come from wheels only (--only-binary): building a source
// distribution would run the package's own code as root. pip runs isolated,
// with no ambient configuration, and may only install what the lock names.
func ProvisionPython(src, dst, lock string) error {
	if runtime.GOOS == "windows" {
		return fmt.Errorf("broker: Python toolchain provisioning is not supported on Windows")
	}
	reqs, err := ParseHashedRequirements(lock)
	if err != nil {
		return err
	}
	if !isPythonRoot(src) {
		return fmt.Errorf("broker: %s has no bin/python3; it is not a Python root", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".new"
	_ = os.RemoveAll(tmp)
	fail := func(err error) error {
		_ = os.RemoveAll(tmp)
		return err
	}
	if err := copyTree(src, tmp); err != nil {
		return fail(fmt.Errorf("broker: copy python: %w", err))
	}
	if err := checkTreeLinks(tmp); err != nil {
		return fail(err)
	}
	py := filepath.Join(tmp, "bin", "python3")
	if err := checkRelocatable(py, tmp); err != nil {
		return fail(err)
	}

	scratch, err := os.MkdirTemp("", "rtmx-pip-")
	if err != nil {
		return fail(err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	var lockFile bytes.Buffer
	for _, r := range reqs {
		lockFile.WriteString(r.Line() + "\n")
	}
	lockPath := filepath.Join(scratch, "requirements.lock")
	if err := os.WriteFile(lockPath, lockFile.Bytes(), 0o600); err != nil {
		return fail(err)
	}

	before := binEntries(tmp)
	pip := exec.Command(py, "-m", "pip", "install",
		"--isolated", "--no-cache-dir", "--disable-pip-version-check",
		"--require-hashes", "--only-binary=:all:", "--no-deps", "--no-compile",
		"--break-system-packages", "-r", lockPath)
	pip.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + scratch, "LANG=C.UTF-8"}
	if out, err := pip.CombinedOutput(); err != nil {
		return fail(fmt.Errorf("broker: installing the locked packages failed: %w\n%s", err, strings.TrimSpace(string(out))))
	}
	// Console scripts embed the staging path in their shebang; the daemon runs
	// `python3 -m ...`, never a script, so they are removed rather than left
	// pointing at a path that no longer exists.
	for name := range binEntries(tmp) {
		if !before[name] {
			_ = os.Remove(filepath.Join(tmp, "bin", name))
		}
	}
	if err := stripGroupWorldWrite(tmp); err != nil {
		return fail(err)
	}

	old := dst + ".old"
	_ = os.RemoveAll(old)
	if _, err := os.Lstat(dst); err == nil {
		if err := os.Rename(dst, old); err != nil {
			return fail(err)
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(old, dst)
		return fail(err)
	}
	_ = os.RemoveAll(old)

	// Compile now, in the final location, so the recorded source paths are the
	// real ones and the runner (which cannot write here) never pays for it.
	// Best effort: an uncompiled package still imports.
	c := exec.Command(filepath.Join(dst, "bin", "python3"), "-m", "compileall", "-q", filepath.Join(dst, "lib"))
	c.Env = pip.Env
	_ = c.Run()
	return nil
}

func binEntries(root string) map[string]bool {
	out := map[string]bool{}
	entries, _ := os.ReadDir(filepath.Join(root, "bin"))
	for _, e := range entries {
		out[e.Name()] = true
	}
	return out
}

// checkRelocatable runs the copied interpreter and requires its prefix to be
// the copy. A macOS framework or Homebrew build keeps loading its standard
// library from the original, developer-writable location after a copy; such a
// copy would look root-owned while running code the developer can change.
func checkRelocatable(py, root string) error {
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	cmd := exec.Command(py, "-c", "import sys; print(sys.prefix)")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("broker: the copied interpreter does not run: %w", err)
	}
	got, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil || got != want {
		return fmt.Errorf("broker: this Python is not relocatable: after copying, it still loads its standard library from %s, which a developer account can modify; use a relocatable build such as python-build-standalone (for example `uv python install 3.12`) and pass its directory with --python-root",
			strings.TrimSpace(string(out)))
	}
	return nil
}

// checkTreeLinks refuses a symlink that leaves the tree. Inside the tree a
// link is the toolchain's own; outside it is a way to run something the copy
// does not contain and the administrator never reviewed.
func checkTreeLinks(root string) error {
	return filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}
		target, err := os.Readlink(p)
		if err != nil {
			return err
		}
		resolved := target
		if !filepath.IsAbs(target) {
			resolved = filepath.Join(filepath.Dir(p), target)
		}
		resolved = filepath.Clean(resolved)
		rel, err := filepath.Rel(root, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("broker: %s is a link to %s, outside the Python tree; refusing to provision it", p[len(root)+1:], target)
		}
		return nil
	})
}

// stripGroupWorldWrite removes group and world write from everything, and
// makes the tree root-owned when running as root.
func stripGroupWorldWrite(root string) error {
	asRoot := os.Geteuid() == 0
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if asRoot {
				return os.Lchown(p, 0, 0)
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if perm := info.Mode().Perm(); perm&0o022 != 0 {
			if err := os.Chmod(p, perm&^0o022); err != nil {
				return err
			}
		}
		if asRoot {
			return os.Chown(p, 0, 0)
		}
		return nil
	})
	return err
}
