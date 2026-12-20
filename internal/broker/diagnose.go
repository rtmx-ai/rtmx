package broker

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

// Broker health classes reported by unprivileged `rtmx broker status`
// (REQ-MONO-071g).
const (
	HealthHealthy  = "healthy"
	HealthDegraded = "degraded"
	HealthBroken   = "broken"
)

const brokerRepairRemedy = "rtmx broker repair"

// Finding is one diagnosed problem and the command that repairs it.
type Finding struct {
	Code    string
	Message string
	Remedy  string
}

// BrokerDiagnosis is the unprivileged health report for an install.
type BrokerDiagnosis struct {
	Health   string
	Findings []Finding
}

// DiagnoseOptions selects the install to inspect. Tests pass Root and
// AccountLookup; production leaves both empty and reads the live machine.
type DiagnoseOptions struct {
	Root            string
	Paths           PackagePaths
	SocketReachable bool
	AccountLookup   func(string) error
	PackageBinary   string
}

// HasFinding reports whether code is present.
func (d BrokerDiagnosis) HasFinding(code string) bool {
	for _, f := range d.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

// Remedy is the repair command named by the findings, or empty when healthy.
func (d BrokerDiagnosis) Remedy() string {
	if len(d.Findings) == 0 {
		return ""
	}
	return d.Findings[0].Remedy
}

func (d *BrokerDiagnosis) add(code, message string) {
	d.Findings = append(d.Findings, Finding{
		Code:    code,
		Message: message,
		Remedy:  brokerRepairRemedy,
	})
}

func defaultAccountLookup(name string) error {
	if name == "" {
		return nil
	}
	_, err := user.Lookup(name)
	return err
}

func diagnoseAccountName(paths PackagePaths) string {
	if runtime.GOOS == "windows" {
		return paths.VerifierAccount
	}
	if paths.RunnerAccount != "" {
		return paths.RunnerAccount
	}
	return paths.VerifierAccount
}

// DiagnoseBroker classifies an install without elevation (REQ-MONO-071g).
func DiagnoseBroker(opts DiagnoseOptions) BrokerDiagnosis {
	paths := opts.Paths
	if paths.VerifyBinary == "" {
		paths = DefaultPackagePaths()
	}
	d := BrokerDiagnosis{Health: HealthHealthy}

	lookup := opts.AccountLookup
	if lookup == nil && opts.Root == "" {
		lookup = defaultAccountLookup
	}
	if lookup != nil {
		name := diagnoseAccountName(paths)
		if err := lookup(name); err != nil {
			d.add("missing-account", fmt.Sprintf("verifier account %s is missing", name))
		}
	}

	if ClassifyInstall(opts.Root, paths) == InstallLegacy {
		d.add("legacy", "install manifest is missing")
	}

	if !opts.SocketReachable {
		d.add("unreachable", "broker service is not reachable")
	}

	if runtime.GOOS != "windows" && paths.SocketPath != "" {
		sock := resolvePath(opts.Root, paths.SocketPath)
		if fi, err := os.Stat(sock); err == nil {
			mode := fi.Mode().Perm()
			if mode&0o004 == 0 || mode == 0o660 {
				d.add("socket", fmt.Sprintf("socket mode %04o blocks the developer", mode))
			}
		}
	}

	if paths.KeyPath != "" {
		key := resolvePath(opts.Root, paths.KeyPath)
		if readable, err := PrivateKeyReadableByOthers(key); err == nil && readable {
			d.add("key", "signing key is readable by group or others")
		} else if err == nil {
			if fi, statErr := os.Stat(key); statErr == nil && runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
				d.add("key", fmt.Sprintf("signing key mode %04o, want 0600", fi.Mode().Perm()))
			}
		}
	}

	if m, err := LoadInstallManifest(opts.Root, paths); err == nil {
		if paths.VerifyBinary != "" {
			if digest, digErr := digestInstalledFile(opts.Root, paths.VerifyBinary); digErr == nil && m.VerifyBinaryDigest != "" && digest != m.VerifyBinaryDigest {
				d.add("unit-drift", "installed verify binary does not match the manifest")
			}
		}
		if unit := unitPathFor(paths); unit != "" {
			if digest, digErr := digestInstalledFile(opts.Root, unit); digErr == nil && m.UnitDigest != "" && digest != m.UnitDigest {
				d.add("unit-drift", "unit or plist does not match the manifest")
			}
		}
		if opts.PackageBinary != "" {
			if body, err := os.ReadFile(opts.PackageBinary); err == nil {
				if installed, digErr := digestInstalledFile(opts.Root, paths.VerifyBinary); digErr == nil && FileDigest(body) != installed {
					d.add("stale-binary", "installed verify binary is stale versus the package")
				}
			}
		}
	}

	for _, dir := range runtimeDirs(paths) {
		staged := resolvePath(opts.Root, dir)
		if _, err := os.Stat(staged); err != nil {
			// DESTDIR installs create the key directory; missing live runtime
			// dirs are a finding. Skip when the parent tree was never staged.
			if opts.Root != "" {
				if _, rootErr := os.Stat(opts.Root); rootErr != nil {
					continue
				}
			}
			if ClassifyInstall(opts.Root, paths) != InstallAbsent {
				d.add("missing-runtime", fmt.Sprintf("runtime directory %s is missing", dir))
				break
			}
		}
	}

	if len(d.Findings) == 0 {
		d.Health = HealthHealthy
		return d
	}
	if onlyDegraded(d.Findings) {
		d.Health = HealthDegraded
		return d
	}
	d.Health = HealthBroken
	return d
}

func onlyDegraded(findings []Finding) bool {
	if len(findings) == 0 {
		return false
	}
	for _, f := range findings {
		if f.Code != "stale-binary" && f.Code != "unit-drift" {
			return false
		}
	}
	return true
}

func runtimeDirs(paths PackagePaths) []string {
	var dirs []string
	if paths.KeyPath != "" {
		dirs = append(dirs, filepath.Dir(paths.KeyPath))
	}
	if paths.SocketPath != "" && runtime.GOOS != "windows" {
		dirs = append(dirs, filepath.Dir(paths.SocketPath))
	}
	return dirs
}
