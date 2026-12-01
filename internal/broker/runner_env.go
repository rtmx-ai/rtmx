package broker

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// standardToolDirs are searched after the daemon's own PATH so a launchd or
// systemd unit with a minimal PATH still finds the usual toolchain locations.
var standardToolDirs = []string{GoToolchainBin, "/usr/local/bin", "/opt/homebrew/bin", "/usr/local/go/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}

// runSpace is the state of one run: the snapshot, HOME, caches, and temp. It
// is created for the run and removed when the run ends, so nothing a run
// writes (credentials it finds, caches it poisons) is visible to the next one
// (REQ-MONO-076c).
type runSpace struct {
	Root  string // removed on Close
	State string // HOME, caches, temp
}

func newRunSpace(workDir string, as *RunAs) (*runSpace, error) {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp(workDir, "run-") // mode 0700
	if err != nil {
		return nil, err
	}
	state := filepath.Join(root, "state")
	// Ownership goes to the runner before anything is created inside, so the
	// daemon never has to touch what the runner writes.
	if err := as.chown(root); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := os.Mkdir(state, 0o700); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	if err := as.chown(state); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	return &runSpace{Root: root, State: state}, nil
}

// Close removes everything the run wrote. os.RemoveAll uses unlinkat on Unix,
// so a symlink the run planted is unlinked, not followed.
func (s *runSpace) Close() error { return os.RemoveAll(s.Root) }

// runnerPath is the daemon's PATH (administrator-controlled) followed by the
// standard toolchain directories, de-duplicated, order preserved.
func runnerPath() string {
	seen := map[string]bool{}
	var parts []string
	add := func(p string) {
		if p != "" && !seen[p] {
			seen[p] = true
			parts = append(parts, p)
		}
	}
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		add(p)
	}
	if runtime.GOOS != "windows" {
		for _, p := range standardToolDirs {
			add(p)
		}
	}
	return strings.Join(parts, string(filepath.ListSeparator))
}

// filterTrustedPath drops any PATH entry that fails trust.CheckPath, so in
// strict mode child processes (sh -c, make, go invoking git/cc) can never
// resolve developer-writable binaries from PATH (REQ-MONO-077a).
func filterTrustedPath(pathList string, trust *TrustPolicy) string {
	if trust == nil {
		return pathList
	}
	var kept []string
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			continue
		}
		if err := trust.CheckPath("path", dir); err != nil {
			continue
		}
		kept = append(kept, dir)
	}
	return strings.Join(kept, string(filepath.ListSeparator))
}

// isDeniedExtraEnv reports whether a registry or catalog Env entry attempts to
// override a security-critical loader, toolchain, or PATH variable
// (REQ-MONO-077a).
func isDeniedExtraEnv(name string) bool {
	u := strings.ToUpper(name)
	switch u {
	case "PATH", "DEVELOPER_DIR", "GOTOOLCHAIN":
		return true
	}
	return strings.HasPrefix(u, "LD_") || strings.HasPrefix(u, "DYLD_")
}

// runnerEnv builds the complete environment for a runner. Nothing is inherited
// from the client or from the daemon process except the daemon's PATH:
// HOME, caches, and temp live under state, and extra (from the registry or
// catalog entry, both admin-owned) is applied last (REQ-MONO-073e). Under a
// TrustPolicy, untrusted directories are stripped from PATH and security-
// sensitive variables are denied in extra (REQ-MONO-077a).
func runnerEnv(state string, extra map[string]string, as *RunAs, trust *TrustPolicy) ([]string, error) {
	return runnerEnvForMode(state, extra, as, trust, false)
}

func runnerEnvForMode(state string, extra map[string]string, as *RunAs, trust *TrustPolicy, localDev bool) ([]string, error) {
	for k := range extra {
		if k == "" || strings.ContainsAny(k, "=\x00") {
			return nil, fmt.Errorf("broker: invalid environment variable name %q", k)
		}
		if isDeniedExtraEnv(k) {
			return nil, fmt.Errorf("broker: environment variable %q may not be overridden by a runner entry", k)
		}
	}
	dirs := map[string]string{
		"HOME":           filepath.Join(state, "home"),
		"TMPDIR":         filepath.Join(state, "tmp"),
		"GOCACHE":        filepath.Join(state, "gocache"),
		"GOPATH":         filepath.Join(state, "gopath"),
		"XDG_CACHE_HOME": filepath.Join(state, "cache"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
		// The daemon creates these as root; the runner must own them to use them.
		if err := as.chown(d); err != nil {
			return nil, err
		}
	}
	pathVal := filterTrustedPath(runnerPath(), trust)
	if localDev {
		pathVal = filterLocalDevPath(runnerPath())
	}
	env := map[string]string{"PATH": pathVal, "LANG": "C.UTF-8"}
	for k, v := range dirs {
		env[k] = v
	}
	for k, v := range extra {
		env[k] = v
	}
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out, nil
}

// lookPathIn resolves file against the given PATH list (not the process's). A
// name with a path separator is returned as given: it is relative to the
// command's working directory, or absolute. On Windows a name with no extension
// is also tried with each PATHEXT extension, so "cmd" finds cmd.exe.
func lookPathIn(file, pathList string) (string, error) {
	var exts []string
	if runtime.GOOS == "windows" {
		exts = parsePathExt(os.Getenv("PATHEXT"))
	}
	return lookPathExts(file, pathList, exts)
}

// parsePathExt splits a PATHEXT value, defaulting to the Windows standard.
func parsePathExt(v string) []string {
	if strings.TrimSpace(v) == "" {
		v = ".COM;.EXE;.BAT;.CMD"
	}
	var out []string
	for _, e := range strings.Split(v, ";") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func lookPathExts(file, pathList string, exts []string) (string, error) {
	if strings.ContainsRune(file, '/') || (runtime.GOOS == "windows" && strings.ContainsRune(file, '\\')) {
		return file, nil
	}
	names := []string{file}
	if filepath.Ext(file) == "" {
		for _, e := range exts {
			names = append(names, file+e)
		}
	}
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			continue
		}
		for _, name := range names {
			p := filepath.Join(dir, name)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && (runtime.GOOS == "windows" || fi.Mode()&0o111 != 0) {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("broker: %q not found on the broker's PATH", file)
}

// lookPathTrusted is lookPathIn that, under a trust policy, skips candidates a
// developer could have planted or modified and keeps looking, so a writable
// directory early on PATH cannot choose the tool (REQ-MONO-076d). When every
// candidate is untrusted the trust failure is reported, not "not found".
func lookPathTrusted(file, pathList string, trust *TrustPolicy) (string, error) {
	if trust == nil || strings.ContainsRune(file, '/') {
		return lookPathIn(file, pathList)
	}
	var firstErr error
	for _, dir := range filepath.SplitList(pathList) {
		p, err := lookPathIn(file, dir)
		if err != nil {
			continue
		}
		if err := trust.CheckPath("tool", p); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		return p, nil
	}
	if firstErr != nil {
		return "", firstErr
	}
	return "", fmt.Errorf("broker: %q not found on the broker's PATH", file)
}

// validateExecutable enforces TrustPolicy on the resolved executable
// (REQ-MONO-077a):
//   - Absolute executables must pass TrustPolicy (owner, ancestors, symlinks),
//     plus shebang interpreter and macOS /usr/bin Xcode-shim checks.
//   - Relative executables (in-commit repo scripts such as ./scripts/test.sh)
//     must resolve strictly inside runDir with no symlink escape out of the
//     snapshot, and any shebang interpreter they name must pass TrustPolicy.
func validateExecutable(exe, runDir, pathList string, trust *TrustPolicy) error {
	if trust == nil {
		return nil
	}
	if !filepath.IsAbs(exe) {
		resolved, err := resolveInside(runDir, exe)
		if err != nil {
			return fmt.Errorf("broker: relative executable %q: %w", exe, err)
		}
		return checkShebang(resolved, pathList, trust)
	}
	if err := trust.CheckPath("tool", exe); err != nil {
		return err
	}
	if err := checkShebang(exe, pathList, trust); err != nil {
		return err
	}
	if target, isShim, err := resolveShimTarget(exe); isShim {
		if err != nil {
			return fmt.Errorf("broker: could not resolve shim target for %s: %w", exe, err)
		}
		if target == "" {
			return fmt.Errorf("broker: empty shim target for %s", exe)
		}
		if err := trust.CheckPath("tool shim target", target); err != nil {
			return err
		}
	}
	return nil
}

func checkShebang(exe, pathList string, trust *TrustPolicy) error {
	interp, arg, ok := parseShebang(exe)
	if !ok {
		return nil
	}
	if err := trust.CheckPath("tool interpreter", interp); err != nil {
		return err
	}
	// "#!/usr/bin/env <tool>" delegates to PATH: check the delegated tool too.
	if filepath.Base(interp) == "env" && arg != "" && !strings.HasPrefix(arg, "-") {
		resolved, err := lookPathTrusted(arg, pathList, trust)
		if err != nil {
			return fmt.Errorf("broker: shebang env target %q: %w", arg, err)
		}
		if err := trust.CheckPath("tool interpreter", resolved); err != nil {
			return err
		}
	}
	return nil
}

// parseShebang reads the first 512 bytes of exe and returns the interpreter
// path and optional first argument when the file starts with "#!".
func parseShebang(exe string) (interp, arg string, ok bool) {
	f, err := os.Open(exe)
	if err != nil {
		return "", "", false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 512)
	n, _ := f.Read(buf)
	if n < 3 || buf[0] != '#' || buf[1] != '!' {
		return "", "", false
	}
	line := string(buf[2:n])
	if i := strings.IndexAny(line, "\r\n"); i >= 0 {
		line = line[:i]
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", "", false
	}
	if len(fields) >= 2 {
		return fields[0], fields[1], true
	}
	return fields[0], "", true
}
