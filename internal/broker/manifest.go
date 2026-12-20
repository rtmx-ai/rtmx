package broker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// InstallManifestSchemaV1 is the on-disk marker for the install manifest
// written by broker install/upgrade/repair (REQ-MONO-071f).
const InstallManifestSchemaV1 = 1

// DefaultSocketMode is the unix socket mode the daemon sets after listen.
// Developers dial as their login user; the signing key is the privilege
// boundary, not the socket mode.
const DefaultSocketMode = "0666"

// InstallManifest is the non-secret record of installed broker state.
// Status can read it without privilege. It never contains key bytes.
type InstallManifest struct {
	SchemaVersion           int    `json:"schema_version"`
	RTMXVersion             string `json:"rtmx_version"`
	VerifierAccount         string `json:"verifier_account"`
	SocketPath              string `json:"socket_path"`
	SocketMode              string `json:"socket_mode"`
	UnitDigest              string `json:"unit_digest"`
	VerifyBinaryDigest      string `json:"verify_binary_digest"`
	ConfiguredCommandDigest string `json:"configured_command_digest"`
}

// FileDigest is the sha256 hex digest of installed file bytes.
func FileDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// CommandDigest is the sha256 of the configured verification command.
// Registry mode hashes the admin-owned registry and catalog paths; a
// fleet-pinned command hashes the command words.
func CommandDigest(command []string, paths PackagePaths) string {
	if len(command) > 0 {
		return FileDigest([]byte(strings.Join(command, "\x00")))
	}
	return FileDigest([]byte("registry\x00" + paths.RegistryDir + "\x00" + paths.CatalogDir))
}

func digestInstalledFile(root, abs string) (string, error) {
	if abs == "" {
		return "", fmt.Errorf("broker install: missing path for digest")
	}
	body, err := os.ReadFile(resolvePath(root, abs))
	if err != nil {
		return "", err
	}
	return FileDigest(body), nil
}

func verifierAccountFor(paths PackagePaths) string {
	if runtime.GOOS == "windows" {
		return paths.VerifierAccount
	}
	if paths.RunnerAccount != "" {
		return paths.RunnerAccount
	}
	return paths.VerifierAccount
}

func socketModeFor(root, socketPath string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	if socketPath == "" {
		return DefaultSocketMode
	}
	fi, err := os.Stat(resolvePath(root, socketPath))
	if err != nil {
		return DefaultSocketMode
	}
	return fmt.Sprintf("%04o", fi.Mode().Perm())
}

func unitPathFor(paths PackagePaths) string {
	switch runtime.GOOS {
	case "darwin":
		return paths.LaunchdPlist
	case "windows":
		if paths.WindowsServiceJSON != "" {
			return paths.WindowsServiceJSON
		}
		return filepath.Join(filepath.Dir(paths.VerifyBinary), "verify-service.json")
	default:
		return paths.SystemdUnit
	}
}

// WriteInstallManifest records installed state at ManifestPath. The file is
// mode 0644 so an unprivileged status command can read it.
func WriteInstallManifest(root string, paths PackagePaths, command []string) error {
	if paths.ManifestPath == "" {
		paths.ManifestPath = DefaultPackagePaths().ManifestPath
	}
	binDigest, err := digestInstalledFile(root, paths.VerifyBinary)
	if err != nil {
		return fmt.Errorf("verify binary digest: %w", err)
	}
	unitDigest, err := digestInstalledFile(root, unitPathFor(paths))
	if err != nil {
		return fmt.Errorf("unit digest: %w", err)
	}
	m := InstallManifest{
		SchemaVersion:           InstallManifestSchemaV1,
		RTMXVersion:             BuildVersion,
		VerifierAccount:         verifierAccountFor(paths),
		SocketPath:              paths.SocketPath,
		SocketMode:              socketModeFor(root, paths.SocketPath),
		UnitDigest:              unitDigest,
		VerifyBinaryDigest:      binDigest,
		ConfiguredCommandDigest: CommandDigest(command, paths),
	}
	body, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	dst := resolvePath(root, paths.ManifestPath)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dst, body, 0o644); err != nil {
		return err
	}
	return os.Chmod(dst, 0o644)
}

// Install class names reported when the manifest is present, missing on an
// existing broker, or the broker is not installed (REQ-MONO-071f).
const (
	InstallCurrent = "current"
	InstallLegacy  = "legacy"
	InstallAbsent  = "absent"
)

func installArtifactPresent(root string, paths PackagePaths) bool {
	for _, p := range []string{paths.VerifyBinary, paths.KeyPath, unitPathFor(paths)} {
		if p == "" {
			continue
		}
		if _, err := os.Stat(resolvePath(root, p)); err == nil {
			return true
		}
	}
	return false
}

// ClassifyInstall reports whether the machine has a current install manifest,
// a broker without a manifest (legacy), or no broker artifacts.
func ClassifyInstall(root string, paths PackagePaths) string {
	if paths.ManifestPath == "" {
		paths.ManifestPath = DefaultPackagePaths().ManifestPath
	}
	if _, err := os.Stat(resolvePath(root, paths.ManifestPath)); err == nil {
		return InstallCurrent
	}
	if installArtifactPresent(root, paths) {
		return InstallLegacy
	}
	return InstallAbsent
}

// LoadInstallManifest reads the install manifest. A missing file is an error.
func LoadInstallManifest(root string, paths PackagePaths) (InstallManifest, error) {
	var m InstallManifest
	if paths.ManifestPath == "" {
		paths.ManifestPath = DefaultPackagePaths().ManifestPath
	}
	body, err := os.ReadFile(resolvePath(root, paths.ManifestPath))
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(body, &m); err != nil {
		return m, err
	}
	return m, nil
}
