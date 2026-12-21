package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// InstallLayout is a DESTDIR-style layout used by rtmx broker install/upgrade.
// Root defaults to filesystem root; tests pass a temp dir.
type InstallLayout struct {
	Root         string // empty = /
	SourceBinary string // packaged verify binary to copy
	Command      []string
	Paths        PackagePaths
	// GoRoot, when set, is copied to a root-owned toolchain the daemon will run
	// (REQ-MONO-076d). The daemon refuses developer-writable tools, so without a
	// provisioned copy it can only run what the operating system ships.
	GoRoot string
}

// InstallPlan is the privileged enablement step (REQ-MONO-069j).
type InstallPlan struct {
	Layout InstallLayout
}

func resolvePath(root, abs string) string {
	if root == "" {
		return abs
	}
	// DESTDIR-style staging: strip volume (C:) and leading separators so
	// filepath.Join(root, ...) never produces root\C:\... on Windows.
	path := abs
	if vol := filepath.VolumeName(path); vol != "" {
		path = path[len(vol):]
	} else if len(path) >= 2 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) && path[1] == ':' {
		// Drive letter when filepath is unix-flavored (local tests / cross builds).
		path = path[2:]
	}
	path = strings.ReplaceAll(path, `\`, "/")
	path = strings.TrimLeft(path, "/")
	return filepath.Join(root, filepath.FromSlash(path))
}

// RenderLaunchdPlist returns a LaunchDaemon plist with resolved paths.
func RenderLaunchdPlist(p PackagePaths, command []string) string {
	args := []string{p.VerifyBinary, "--socket", p.SocketPath, "--key", p.KeyPath, "--workdir", "/var/lib/rtmx/work"}
	if len(command) == 0 {
		// Registry mode: the command is per project and admin-owned
		// (REQ-MONO-071j); nothing machine-wide is baked into the unit.
		args = append(args, "--registry", p.RegistryDir)
		if p.CatalogDir != "" {
			args = append(args, "--catalog", p.CatalogDir)
		}
	} else {
		for _, c := range command {
			args = append(args, "--command", c)
		}
	}
	if p.RunnerAccount != "" {
		args = append(args, "--runner-user", p.RunnerAccount)
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>com.rtmx.verify</string>
	<key>ProgramArguments</key>
	<array>
`)
	for _, a := range args {
		b.WriteString("\t\t<string>")
		b.WriteString(html.EscapeString(a))
		b.WriteString("</string>\n")
	}
	b.WriteString(`	</array>
	<key>WorkingDirectory</key>
	<string>/var/lib/rtmx/work</string>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardOutPath</key>
	<string>/var/lib/rtmx/verify.stdout.log</string>
	<key>StandardErrorPath</key>
	<string>/var/lib/rtmx/verify.stderr.log</string>
</dict>
</plist>
`)
	return b.String()
}

// RenderSystemdUnit returns a systemd unit with resolved paths.
func RenderSystemdUnit(p PackagePaths, command []string) string {
	exec := fmt.Sprintf("%s --socket %s --key %s --workdir /var/lib/rtmx/work", p.VerifyBinary, p.SocketPath, p.KeyPath)
	if len(command) == 0 {
		exec += " --registry " + p.RegistryDir
		if p.CatalogDir != "" {
			exec += " --catalog " + p.CatalogDir
		}
	} else {
		for _, c := range command {
			exec += " --command " + c
		}
	}
	if p.RunnerAccount != "" {
		exec += " --runner-user " + p.RunnerAccount
	}
	return fmt.Sprintf(`[Unit]
Description=RTMX verification broker
After=network.target

[Service]
Type=simple
StateDirectory=rtmx
ExecStart=%s
Restart=on-failure
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
`, exec)
}

// Apply writes key, binary, and service unit under Layout.Root (testable without sudo).
// Real machines use Root="" so paths are absolute system locations. When Root is
// empty, Apply also creates the verifier OS account and runtime directories
// (REQ-MONO-069b / 069j); DESTDIR tests with a non-empty Root skip that.
func (p InstallPlan) Apply() error {
	paths := p.Layout.Paths
	if paths.VerifyBinary == "" {
		paths = DefaultPackagePaths()
		p.Layout.Paths = paths
	}
	if p.Layout.SourceBinary == "" {
		return fmt.Errorf("broker install: source verify binary is required (shipped in the rtmx package)")
	}
	live := p.Layout.Root == ""
	if live {
		// The daemon runs as root and owns the key; the runner account is the
		// unprivileged identity repository code runs as (REQ-MONO-076b).
		if err := EnsureVerifierAccount(paths.RunnerAccount); err != nil {
			return err
		}
		if err := EnsureRuntimeDirs(paths); err != nil {
			return err
		}
	} else if err := ensureStagedRuntimeDirs(p.Layout.Root, paths); err != nil {
		return err
	}
	raw, err := os.ReadFile(p.Layout.SourceBinary)
	if err != nil {
		return fmt.Errorf("broker install: read package binary: %w", err)
	}
	binDest := resolvePath(p.Layout.Root, paths.VerifyBinary)
	if err := os.MkdirAll(filepath.Dir(binDest), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(binDest, raw, 0o755); err != nil {
		return err
	}

	if live {
		// The daemon runs as root: if a developer can replace its binary, they
		// have root and the key. Refuse a path they can write.
		if err := (TrustPolicy{}).CheckPath("daemon binary", binDest); err != nil {
			return fmt.Errorf("broker install: %w", err)
		}
	}

	keyDest := resolvePath(p.Layout.Root, paths.KeyPath)
	if err := os.MkdirAll(filepath.Dir(keyDest), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(keyDest); os.IsNotExist(err) {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		if err := os.WriteFile(keyDest, priv, 0o600); err != nil {
			return err
		}
	}
	if err := EnsurePrivateKeyMode600(keyDest); err != nil {
		return err
	}
	if live {
		if err := ChownRuntimePaths(paths); err != nil {
			return err
		}
	}

	if p.Layout.GoRoot != "" {
		dst := resolvePath(p.Layout.Root, filepath.Join(ToolchainDir, "go"))
		if err := ProvisionToolchain(p.Layout.GoRoot, dst); err != nil {
			return fmt.Errorf("broker install: %w", err)
		}
	}

	if p.Layout.GoRoot != "" {
		dst := resolvePath(p.Layout.Root, filepath.Join(ToolchainDir, "go"))
		if err := ProvisionToolchain(p.Layout.GoRoot, dst); err != nil {
			return fmt.Errorf("broker install: %w", err)
		}
	}

	// Registry mode ships the default catalog; a fleet-pinned fixed command
	// runs no catalog. Existing entries are never overwritten, so upgrade and
	// repair keep administrator edits (REQ-MONO-073f).
	if len(p.Layout.Command) == 0 && paths.CatalogDir != "" {
		if err := (Catalog{Dir: resolvePath(p.Layout.Root, paths.CatalogDir)}).WriteDefaults(); err != nil {
			return fmt.Errorf("broker install: default catalog: %w", err)
		}
	}

	switch runtime.GOOS {
	case "darwin":
		body := RenderLaunchdPlist(paths, p.Layout.Command)
		plist := resolvePath(p.Layout.Root, paths.LaunchdPlist)
		if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(plist, []byte(body), 0o644); err != nil {
			return err
		}
	case "windows":
		dst := paths.WindowsServiceJSON
		if dst == "" {
			dst = filepath.Join(filepath.Dir(paths.VerifyBinary), "verify-service.json")
		}
		dst = resolvePath(p.Layout.Root, dst)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		contract := fmt.Sprintf("{\"name\":\"rtmx-verify\",\"executable\":%q,\"serviceAccount\":%q,\"startType\":\"automatic\"}\n",
			paths.VerifyBinary, paths.VerifierAccount)
		if err := os.WriteFile(dst, []byte(contract), 0o644); err != nil {
			return err
		}
	default:
		unit := RenderSystemdUnit(paths, p.Layout.Command)
		dst := resolvePath(p.Layout.Root, paths.SystemdUnit)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(unit), 0o644); err != nil {
			return err
		}
	}

	if err := WriteInstallManifest(p.Layout.Root, paths, p.Layout.Command); err != nil {
		return fmt.Errorf("broker install: manifest: %w", err)
	}
	if err := repairSocketMode(p.Layout.Root, paths); err != nil {
		return err
	}
	return nil
}

func ensureStagedRuntimeDirs(root string, paths PackagePaths) error {
	for _, dir := range runtimeDirs(paths) {
		staged := resolvePath(root, dir)
		if err := os.MkdirAll(staged, 0o755); err != nil {
			return fmt.Errorf("broker install: mkdir %s: %w", staged, err)
		}
	}
	return nil
}

func repairSocketMode(root string, paths PackagePaths) error {
	if runtime.GOOS == "windows" || paths.SocketPath == "" {
		return nil
	}
	sock := resolvePath(root, paths.SocketPath)
	if _, err := os.Stat(sock); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return os.Chmod(sock, 0o666)
}

// BrokerInstallHint is the user-facing message when the broker is missing.
const BrokerInstallHint = "sudo rtmx broker install"

// BrokerRepairHint is the 071g remediation when the broker is unhealthy.
const BrokerRepairHint = "rtmx broker repair"
