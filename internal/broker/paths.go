package broker

import (
	"path/filepath"
	"runtime"
)

// PackagePaths are the on-disk locations for the verifier that ships inside
// the rtmx package (REQ-MONO-069b / 069j). Homebrew/Cellar may stage binaries
// under a prefix; install copies or links them into these system paths.
type PackagePaths struct {
	// VerifyBinary is the daemon executable (libexec).
	VerifyBinary string
	// KeyPath is the private signing key (mode 0600, verifier-owned).
	KeyPath string
	// SocketPath is the unix domain socket clients dial (non-Windows).
	SocketPath string
	// LaunchdPlist is the macOS LaunchDaemon path.
	LaunchdPlist string
	// SystemdUnit is the Linux systemd unit path.
	SystemdUnit string
	// WindowsServiceJSON is the Windows service contract path (share).
	WindowsServiceJSON string
	// VerifierAccount is the Windows service account. On Unix the daemon runs as
	// root (it owns the signing key) and VerifierAccount is unused.
	VerifierAccount string
	// RunnerAccount is the unprivileged account that executes repository test
	// code, so that code cannot read the signing key (REQ-MONO-076b).
	RunnerAccount string
	// RegistryDir holds admin-owned per-project verification commands.
	RegistryDir string
	// CatalogDir holds admin-owned default runners for unregistered projects
	// (REQ-MONO-073b).
	CatalogDir string
	// ManifestPath is the world-readable install manifest written by
	// broker install/upgrade/repair (REQ-MONO-071f). It holds no key material.
	ManifestPath string
}

// DefaultPackagePaths returns the production layout for the current OS.
func DefaultPackagePaths() PackagePaths { return packagePathsFor(osName) }

// osName is runtime.GOOS; a variable only so the name is in one place.
var osName = runtime.GOOS

func packagePathsFor(goos string) PackagePaths {
	p := PackagePaths{
		KeyPath:         "/var/lib/rtmx/verify.key",
		SocketPath:      "/run/rtmx/verify.sock",
		VerifierAccount: "rtmx-verify",
		RunnerAccount:   "rtmx-runner",
		RegistryDir:     DefaultRegistryDir(),
		CatalogDir:      DefaultCatalogDir(),
		ManifestPath:    "/var/lib/rtmx/install-manifest.json",
	}
	switch goos {
	case "darwin":
		// Not under /usr/local: that is Homebrew's prefix on Intel Macs, and a
		// root-owned /usr/local/libexec stops `brew upgrade` from running.
		p.VerifyBinary = "/opt/rtmx/libexec/verify"
		p.LaunchdPlist = "/Library/LaunchDaemons/com.rtmx.verify.plist"
		p.SocketPath = "/var/run/rtmx/verify.sock"
	case "windows":
		p.VerifyBinary = `C:\Program Files\RTMX\verify.exe`
		p.KeyPath = `C:\ProgramData\RTMX\verify.key`
		p.ManifestPath = `C:\ProgramData\RTMX\install-manifest.json`
		p.VerifierAccount = `NT SERVICE\rtmx`
		p.RunnerAccount = "" // not covered by the runner-account design
		p.SocketPath = `\\.\pipe\rtmx-verify`
	default: // linux and others (deb/rpm place verify in bindir)
		p.VerifyBinary = "/usr/bin/verify"
		p.SystemdUnit = "/etc/systemd/system/rtmx-verify.service"
	}
	return p
}

// DefaultBrokerSocket is the socket the install enables at boot.
func DefaultBrokerSocket() string {
	if runtime.GOOS == "darwin" {
		return "/var/run/rtmx/verify.sock"
	}
	if runtime.GOOS == "windows" {
		return `\\.\pipe\rtmx-verify`
	}
	return "/run/rtmx/verify.sock"
}

// StagedPaths returns Cellar/prefix-relative staging locations used by the
// Homebrew/nfpm package before privileged install.
func StagedPaths(prefix string) PackagePaths {
	return PackagePaths{
		VerifyBinary:       filepath.Join(prefix, "libexec", "rtmx", "verify"),
		KeyPath:            DefaultPackagePaths().KeyPath,
		SocketPath:         DefaultPackagePaths().SocketPath,
		LaunchdPlist:       filepath.Join(prefix, "share", "rtmx", "com.rtmx.verify.plist"),
		SystemdUnit:        filepath.Join(prefix, "share", "rtmx", "rtmx-verify.service"),
		WindowsServiceJSON: filepath.Join(prefix, "share", "rtmx", "verify-service.json"),
		VerifierAccount:    DefaultPackagePaths().VerifierAccount,
	}
}
