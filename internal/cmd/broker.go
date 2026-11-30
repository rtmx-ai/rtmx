package cmd

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/spf13/cobra"
)

var (
	brokerSourceBinary string
	brokerPrefix       string
	brokerGoRoot       string

	brokerPythonRoot   string
	brokerRequirements string
)

// brokerPythonExe is the provisioned interpreter registered Python commands
// name. A variable so tests can stand in for the root-owned path.
var brokerPythonExe = broker.PythonToolchainExe

const brokerLong = `The verification broker ships inside the rtmx package. Enabling or
reloading it requires administrator rights (REQ-MONO-069j): create the
verifier account, install the LaunchDaemon/systemd unit, and place the
signing key.

Package post-install hooks and the first rtmx verify with a missing broker
elevate once automatically. Steady-state verify does not prompt.

  rtmx broker install    # elevates if needed
  rtmx broker upgrade
  rtmx broker register   # allow the broker to verify this repository
  rtmx broker status`

var brokerRegistryDir string

func init() {
	// The CLI and the daemon report versions on the same footing; the daemon
	// build stamps broker.BuildVersion itself at link time.
	broker.BuildVersion = Version
}

// brokerNoticeWriter receives daemon/CLI mismatch warnings. Stderr, so they
// never mix with machine-readable stdout.
var brokerNoticeWriter io.Writer = os.Stderr

// brokerCompatNotice asks the daemon at sock who it is and returns a warning
// when it is older or newer than this rtmx supports. It returns "" when the
// daemon matches or cannot be reached: reachability is reported elsewhere.
func brokerCompatNotice(sock string) string {
	if !broker.SocketReachable(sock) {
		return ""
	}
	st, err := broker.Hello(sock)
	if err != nil {
		return ""
	}
	return st.Compatibility()
}

// brokerCatalogDir overrides the catalog directory for status (tests, fleets).
var brokerCatalogDir string

func newBrokerCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "broker",
		Short: "Install and manage the packaged verification broker",
		Long:  brokerLong,
	}
	install := &cobra.Command{
		Use:   "install",
		Short: "Enable the packaged broker (requires administrator)",
		RunE:  runBrokerInstall,
	}
	upgrade := &cobra.Command{
		Use:   "upgrade",
		Short: "Replace the broker binary from the rtmx package and reload the service",
		// repair is the same operation: reinstall from this package, keep the
		// signing key and admin edits (REQ-MONO-075f).
		Aliases: []string{"repair"},
		RunE:    runBrokerInstall, // same Apply path; reloads after
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "Show broker reachability, public key, and this repository's registration",
		RunE:  runBrokerStatus,
	}
	register := &cobra.Command{
		Use:   "register [-- test command...]",
		Short: "Allow the broker to verify this repository (requires administrator)",
		Long: `Record this repository's identity (its root commit) and the test command the
broker runs, in the administrator-owned registry. The broker only runs
commands an administrator registered; a repository's own files can never
choose what the broker executes (REQ-MONO-072i).

The command defaults to the detected test runner; pass one after -- to
override:

  rtmx broker register -- go test ./...

In a monorepo, a project is a directory inside one repository. Register from
inside it, or name it with --subdir. --workspace registers every project listed
under rtmx.workspace.projects in rtmx.yaml with a single administrator prompt.

Repositories you never register still verify when the broker's default-runner
catalog (installed with the broker) recognizes the project; registering pins a
specific command instead.`,
		RunE: runBrokerRegister,
	}
	install.Flags().StringVar(&brokerSourceBinary, "binary", "", "path to packaged verify binary (default: discover next to rtmx)")
	upgrade.Flags().StringVar(&brokerSourceBinary, "binary", "", "path to packaged verify binary (default: discover next to rtmx)")
	for _, c := range []*cobra.Command{install, upgrade} {
		c.Flags().StringVar(&brokerGoRoot, "go-root", "", "GOROOT to copy into the root-owned toolchain the daemon runs (default: detected from go on PATH)")
	}
	provisionPython := &cobra.Command{
		Use:   "provision-python",
		Short: "Install the root-owned Python the broker runs for Python projects (requires administrator)",
		Long: `Copy a relocatable Python to ` + broker.PythonToolchainDir + ` and install the packages
named by a hash-locked requirements file into the copy. The broker runs Python
projects only with this interpreter, because a Python found on a developer PATH
(or a package manager's prefix) can be modified by the developer being verified.

The Python must be relocatable, such as python-build-standalone:

  uv python install 3.12 --install-dir ~/.rtmx-python
  rtmx broker provision-python --python-root ~/.rtmx-python/cpython-3.12.*-* \
      --requirements requirements-ci.txt

Every requirement must be an exact pin with a --hash (pip-compile
--generate-hashes). Only wheels are installed, so no package code runs as
root during provisioning. Then register the project:

  rtmx broker register    # in the Python project`,
		RunE: runBrokerProvisionPython,
	}
	provisionPython.Flags().StringVar(&brokerPythonRoot, "python-root", "", "directory of a relocatable Python (contains bin/python3)")
	provisionPython.Flags().StringVar(&brokerRequirements, "requirements", "", "hash-locked requirements file to install into the toolchain")
	root.PersistentFlags().StringVar(&brokerPrefix, "prefix", "", "package prefix that stages libexec/share (Homebrew Cellar)")
	for _, c := range []*cobra.Command{register, status} {
		c.Flags().StringVar(&brokerRegistryDir, "registry-dir", "", "registry directory (default: "+broker.DefaultRegistryDir()+")")
	}
	register.Flags().String("repo", "", "repository to register (default: current directory)")
	register.Flags().String("subdir", "", "project directory inside the repository (default: where --repo sits in the repository)")
	register.Flags().Bool("workspace", false, "register every project listed in the workspace with one elevation")
	status.Flags().StringVar(&brokerCatalogDir, "catalog-dir", "", "default-runner catalog directory (default: "+broker.DefaultCatalogDir()+")")
	root.AddCommand(install, upgrade, status, register, provisionPython)
	return root
}

func newBrokerCmdForTest() *cobra.Command {
	brokerRegistryDir, brokerPrefix, brokerSourceBinary, brokerCatalogDir, brokerGoRoot = "", "", "", "", ""
	brokerPythonRoot, brokerRequirements = "", ""
	return newBrokerCmd()
}

func init() {
	rootCmd.AddCommand(newBrokerCmd())
}

func registryDirOrDefault() string {
	if brokerRegistryDir != "" {
		return brokerRegistryDir
	}
	return broker.DefaultRegistryDir()
}

// reportDaemonIdentity prints what the daemon says about itself and, when it
// does not match this rtmx, a warning that names the repair. It needs no
// privilege (REQ-MONO-075f).
func reportDaemonIdentity(cmd *cobra.Command, sock string) {
	st, err := broker.Hello(sock)
	if err != nil {
		cmd.Printf("daemon: could not identify (%v)\n", err)
		return
	}
	if st.Legacy {
		cmd.Println("daemon: older (does not report its version)")
	} else {
		versions := make([]string, len(st.SupportedVersions))
		for i, v := range st.SupportedVersions {
			versions[i] = fmt.Sprint(v)
		}
		iso := st.Isolation
		if iso == "" {
			iso = "unknown"
		}
		cmd.Printf("daemon: version %s, protocol %s, mode %s, isolation %s\n", st.Version, strings.Join(versions, ", "), st.Mode, iso)
	}
	if w := st.IsolationWarning(); w != "" {
		cmd.Printf("warning: %s\n", w)
	}
	if w := st.Compatibility(); w != "" {
		cmd.Printf("warning: %s\n", w)
	}
}

func runBrokerStatus(cmd *cobra.Command, _ []string) error {
	sock := os.Getenv(envVerifierSocket)
	if sock == "" {
		sock = broker.DefaultBrokerSocket()
	}
	reachable := broker.SocketReachable(sock)
	if reachable {
		cmd.Printf("broker: reachable at %s\n", sock)
		reportDaemonIdentity(cmd, sock)
	} else {
		cmd.Printf("broker: not reachable at %s\n", sock)
		cmd.Printf("install with: %s\n", broker.BrokerInstallHint)
	}
	pubPath := os.Getenv(envVerifierPubKey)
	if pubPath == "" {
		pubPath = broker.DefaultPublicKeyPath()
	}
	if _, err := broker.LoadPublicKey(pubPath); err != nil {
		cmd.Printf("public key: missing at %s (restart the broker to publish it: rtmx broker upgrade)\n", pubPath)
	} else {
		cmd.Printf("public key: %s\n", pubPath)
	}
	reportProjectResolution(cmd)
	if !reachable {
		return NewExitError(1, "broker not installed or not running")
	}
	return nil
}

// detectRegisterCommand picks a default broker command only when a build file
// proves the runner. DetectTestCommand falls back to `go test` for any
// directory, which would register a wrong command for a non-Go project.
func detectRegisterCommand(dir string) (string, []string) {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return "go", []string{"test", "./..."}
	}
	if isPythonProject(dir) {
		// Only the provisioned interpreter is runnable by the daemon: a PATH
		// pytest is developer-writable and refused (REQ-MONO-076d/e).
		if fi, err := os.Stat(brokerPythonExe); err == nil && !fi.IsDir() {
			return brokerPythonExe, []string{"-m", "pytest", "-q"}
		}
		return "", nil
	}
	if name, rest := DetectTestCommand(dir); name != "go" {
		return name, rest
	}
	return "", nil
}

// isPythonProject reports whether dir carries a Python test configuration.
func isPythonProject(dir string) bool {
	for _, f := range []string{"pytest.ini", "pyproject.toml", "setup.py", "setup.cfg", "tox.ini", "conftest.py"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	return false
}

func runBrokerProvisionPython(cmd *cobra.Command, _ []string) error {
	if brokerPythonRoot == "" || brokerRequirements == "" {
		return fmt.Errorf("both --python-root and --requirements are required (see `rtmx broker provision-python --help`)")
	}
	pyRoot, err := filepath.Abs(brokerPythonRoot)
	if err != nil {
		return err
	}
	lockPath, err := filepath.Abs(brokerRequirements)
	if err != nil {
		return err
	}
	lock, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	// Refuse an unauditable lock before asking for an administrator password.
	if _, err := broker.ParseHashedRequirements(string(lock)); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(pyRoot, "bin", "python3")); err != nil {
		return fmt.Errorf("%s has no bin/python3; pass the directory of a relocatable Python", pyRoot)
	}
	if !broker.IsPrivileged() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		args := []string{exe, "broker", "provision-python", "--python-root", pyRoot, "--requirements", lockPath}
		if err := broker.ElevateOS(args); err != nil {
			return fmt.Errorf("%w\n(provisioning needs administrator rights; run: sudo rtmx broker provision-python --python-root %s --requirements %s)", err, pyRoot, lockPath)
		}
		return nil
	}
	if err := broker.ProvisionPython(pyRoot, broker.PythonToolchainDir, string(lock)); err != nil {
		return err
	}
	cmd.Printf("python toolchain installed at %s\n", broker.PythonToolchainDir)
	cmd.Println("register a Python project with: rtmx broker register   (run inside the project)")
	return nil
}

func runBrokerRegister(cmd *cobra.Command, args []string) error {
	repo, _ := cmd.Flags().GetString("repo")
	if repo == "" {
		repo = "."
	}
	repo, err := filepath.Abs(repo)
	if err != nil {
		return err
	}
	if ws, _ := cmd.Flags().GetBool("workspace"); ws {
		if len(args) > 0 {
			return fmt.Errorf("--workspace detects each project's command; do not pass one after --")
		}
		return runBrokerRegisterWorkspace(cmd, repo)
	}
	subdir, _ := cmd.Flags().GetString("subdir")
	root, id, dir, err := projectTarget(repo, subdir)
	if err != nil {
		return err
	}
	argv := args
	if len(argv) == 0 {
		name, rest := detectRegisterCommand(filepath.Join(root, filepath.FromSlash(dir)))
		if name == "" && isPythonProject(filepath.Join(root, filepath.FromSlash(dir))) {
			return fmt.Errorf("%s is a Python project, and the broker runs Python only from its root-owned toolchain; run `rtmx broker provision-python --python-root <relocatable python> --requirements <hash-locked file>` first", filepath.Join(root, filepath.FromSlash(dir)))
		}
		if name == "" {
			return fmt.Errorf("no test runner detected in %s; pass the command after --, as in `rtmx broker register -- go test ./...`", filepath.Join(root, filepath.FromSlash(dir)))
		}
		argv = append([]string{name}, rest...)
	}
	if brokerRegistryDir == "" && !broker.IsPrivileged() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		elevated := []string{exe, "broker", "register", "--repo", repo}
		if subdir != "" {
			elevated = append(elevated, "--subdir", subdir)
		}
		elevated = append(elevated, "--")
		elevated = append(elevated, argv...)
		if err := broker.ElevateOS(elevated); err != nil {
			return fmt.Errorf("%w\n(register needs administrator rights; run: sudo rtmx broker register --repo %s -- %s)",
				err, repo, strings.Join(argv, " "))
		}
		return nil
	}
	if err := (broker.Registry{Dir: registryDirOrDefault()}).RegisterProject(id, dir, argv); err != nil {
		return err
	}
	if dir == "" {
		cmd.Printf("registered %s: %s\n", id, strings.Join(argv, " "))
	} else {
		cmd.Printf("registered %s (project %s): %s\n", id, dir, strings.Join(argv, " "))
	}
	return nil
}

func runBrokerInstall(cmd *cobra.Command, _ []string) error {
	if !broker.IsPrivileged() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		args := []string{exe, "broker", cmd.Name()}
		if brokerPrefix != "" {
			args = append(args, "--prefix", brokerPrefix)
		}
		if brokerSourceBinary != "" {
			args = append(args, "--binary", brokerSourceBinary)
		}
		// Detect the Go install here, as the invoking user: the elevated child has
		// root's PATH, which usually lacks a Homebrew or user-installed go.
		if goRoot := resolveGoRoot(brokerGoRoot); goRoot != "" {
			args = append(args, "--go-root", goRoot)
		}
		if err := broker.ElevateOS(args); err != nil {
			return fmt.Errorf("%w\n(hint: %s)", err, broker.BrokerInstallHint)
		}
		// Elevated child must leave the broker reachable; do not report success otherwise.
		sock := broker.DefaultBrokerSocket()
		if err := waitBrokerReachable(sock, 10*time.Second); err != nil {
			return err
		}
		warnIfDaemonMismatched(cmd, sock)
		return nil
	}
	src, err := resolvePackagedVerifyBinary(brokerSourceBinary)
	if err != nil {
		return err
	}
	paths := broker.DefaultPackagePaths()
	goRoot := resolveGoRoot(brokerGoRoot)
	if goRoot == "" && brokerGoRoot == "" {
		cmd.PrintErrln("note: no Go installation found, so the daemon will run only operating-system tools; pass --go-root to provision one")
	}
	plan := broker.InstallPlan{Layout: broker.InstallLayout{
		SourceBinary: src,
		Paths:        paths,
		GoRoot:       goRoot,
	}}
	if err := plan.Apply(); err != nil {
		return fmt.Errorf("%w\n(hint: run as root/administrator: %s)", err, broker.BrokerInstallHint)
	}
	if err := enableBrokerService(paths); err != nil {
		return fmt.Errorf("broker files installed but service enable failed: %w", err)
	}
	if err := waitBrokerReachable(paths.SocketPath, 10*time.Second); err != nil {
		return fmt.Errorf("%w\n(check: id %s; launchctl print system/com.rtmx.verify or systemctl status rtmx-verify)",
			err, paths.RunnerAccount)
	}
	// The service now runs from the current location; remove a daemon an earlier
	// release left under the Homebrew prefix so brew can write it again.
	if removed, err := broker.RemoveLegacyInstall(paths); err != nil {
		cmd.PrintErrf("note: could not remove the previous daemon install: %v\n", err)
	} else if len(removed) > 0 {
		cmd.Printf("removed the previous daemon install: %s\n", strings.Join(removed, ", "))
	}
	cmd.Printf("broker installed: binary=%s key=%s socket=%s runner=%s\n",
		paths.VerifyBinary, paths.KeyPath, paths.SocketPath, paths.RunnerAccount)
	cmd.Println("steady-state rtmx verify connects without prompting for administrator credentials.")
	warnIfDaemonMismatched(cmd, paths.SocketPath)
	return nil
}

// warnIfDaemonMismatched is the post-install check: the daemon that answers on
// the socket must be the build just installed. A service that did not reload
// keeps serving the old one, which this catches and names the repair for.
func warnIfDaemonMismatched(cmd *cobra.Command, sock string) {
	if w := brokerCompatNotice(sock); w != "" {
		cmd.PrintErrf("warning: %s\n", w)
	}
}

func waitBrokerReachable(socket string, timeout time.Duration) error {
	if socket == "" {
		socket = broker.DefaultBrokerSocket()
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if broker.SocketReachable(socket) {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("broker install: service did not become reachable at %s", socket)
}

func resolvePackagedVerifyBinary(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if brokerPrefix != "" {
		candidate := filepath.Join(brokerPrefix, "libexec", "rtmx", "verify")
		if runtime.GOOS == "windows" {
			candidate += ".exe"
		}
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate, nil
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("broker: locate rtmx executable: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	candidates := []string{
		filepath.Join(dir, "verify"),
		filepath.Join(dir, "rtmx-verify"),
		filepath.Join(dir, "..", "libexec", "rtmx", "verify"),
		filepath.Join(dir, "..", "libexec", "verify"),
	}
	if runtime.GOOS == "windows" {
		for i, c := range candidates {
			candidates[i] = c + ".exe"
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("broker: packaged verify binary not found next to %s; reinstall rtmx or pass --binary", exe)
}

func enableBrokerService(paths broker.PackagePaths) error {
	switch runtime.GOOS {
	case "darwin":
		if paths.LaunchdPlist == "" {
			return nil
		}
		label := "system/" + strings.TrimSuffix(filepath.Base(paths.LaunchdPlist), ".plist")
		_ = exec.Command("launchctl", "bootout", label).Run()
		// A service an administrator disabled (for example to stop a daemon until
		// a fix shipped) will not bootstrap until it is enabled again.
		_ = exec.Command("launchctl", "enable", label).Run()
		out, err := exec.Command("launchctl", "bootstrap", "system", paths.LaunchdPlist).CombinedOutput()
		if err != nil {
			// Older macOS used load.
			out2, err2 := exec.Command("launchctl", "load", "-w", paths.LaunchdPlist).CombinedOutput()
			if err2 != nil {
				return fmt.Errorf("launchctl: %v (%s) / %v (%s)", err, out, err2, out2)
			}
		}
		return nil
	case "windows":
		return fmt.Errorf("windows service registration: use the packaged verify-service.json with sc.exe / service manager")
	default:
		if paths.SystemdUnit == "" {
			return nil
		}
		_ = exec.Command("systemctl", "daemon-reload").Run()
		out, err := exec.Command("systemctl", "enable", "--now", filepath.Base(paths.SystemdUnit)).CombinedOutput()
		if err != nil {
			return fmt.Errorf("systemctl: %v (%s)", err, out)
		}
		return nil
	}
}

func catalogDirOrDefault() string {
	if brokerCatalogDir != "" {
		return brokerCatalogDir
	}
	if d := os.Getenv(broker.EnvVerifierCatalog); d != "" {
		return d
	}
	return broker.DefaultCatalogDir()
}

// reportProjectResolution explains, without elevation, how the project in the
// current directory would verify: a registry entry, a catalog entry, or nothing
// (REQ-MONO-073f).
func reportProjectResolution(cmd *cobra.Command) {
	id, err := broker.RepoIdentity(".")
	if err != nil {
		return
	}
	dir, err := broker.ProjectPrefix(".")
	if err != nil {
		return
	}
	label := id
	if dir != "" {
		label = id + " (project " + dir + ")"
	}
	if r, err := (broker.Registry{Dir: registryDirOrDefault()}).Resolve(id, dir); err == nil {
		cmd.Printf("repository %s: registered\n", label)
		cmd.Printf("  runs (registry): %s\n", strings.Join(r.Command, " "))
		return
	}
	cmd.Printf("repository %s: not registered\n", label)
	root, err := broker.RepoRoot(".")
	if err == nil {
		if r, ok, err := (broker.Catalog{Dir: catalogDirOrDefault()}).Match(root, dir); err == nil && ok {
			cmd.Printf("  runs (catalog entry %s): %s\n", r.Name, strings.Join(r.Command, " "))
			return
		} else if err != nil {
			cmd.Printf("  catalog unavailable: %v\n", err)
		}
	}
	cmd.Printf("  runs: none; register it with `rtmx broker register` (no catalog entry matches this project)\n")
}

// resolveGoRoot returns the explicit GOROOT, or the one behind the go on PATH
// or in a standard location, or "" when there is none.
func resolveGoRoot(explicit string) string {
	if explicit != "" {
		return explicit
	}
	var candidates []string
	if p, err := exec.LookPath("go"); err == nil {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, "/opt/homebrew/bin/go", "/usr/local/go/bin/go", "/usr/local/bin/go")
	root, err := broker.DetectGoRoot(candidates)
	if err != nil {
		return ""
	}
	return root
}
