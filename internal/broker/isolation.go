package broker

import (
	"fmt"
	"os/user"
	"strconv"
)

// Isolation describes how the daemon contains repository test code.
type Isolation string

const (
	// IsolationRunnerAccount: the daemon runs as root, owns the signing key, and
	// executes everything repository-controlled as an unprivileged account that
	// cannot read the key (REQ-MONO-076).
	IsolationRunnerAccount Isolation = "runner-account"
	// IsolationSameUser: repository code runs as the account that owns the
	// signing key and can read it. Only for single-user machines that accept
	// that, by an explicit flag.
	IsolationSameUser Isolation = "same-user"
)

// RunAs is the unprivileged account that executes repository-controlled code.
type RunAs struct {
	Name string
	UID  uint32
	GID  uint32
}

// LookupRunner resolves the runner account by name. Root is refused: running
// repository code as root would defeat the isolation entirely.
func LookupRunner(name string) (*RunAs, error) {
	if name == "" {
		return nil, fmt.Errorf("broker: runner account name is required")
	}
	u, err := user.Lookup(name)
	if err != nil {
		return nil, fmt.Errorf("broker: runner account %q: %w (create an unprivileged account, for example with `sudo rtmx broker install`)", name, err)
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("broker: runner account %q has a non-numeric uid %q", name, u.Uid)
	}
	gid, err := strconv.ParseUint(u.Gid, 10, 32)
	if err != nil {
		return nil, fmt.Errorf("broker: runner account %q has a non-numeric gid %q", name, u.Gid)
	}
	if uid == 0 {
		return nil, fmt.Errorf("broker: runner account %q is root; repository code must not run as root", name)
	}
	return &RunAs{Name: name, UID: uint32(uid), GID: uint32(gid)}, nil
}

// validateIsolation decides whether the daemon may start and with which
// isolation. The unsafe configuration is never the default: with no runner
// account the daemon refuses unless the operator opts out explicitly.
func validateIsolation(cfg ServeConfig, euid int) (Isolation, error) {
	switch {
	case cfg.RunnerUser != "" && cfg.AllowSameUserRunner:
		return "", fmt.Errorf("broker: --runner-user and --unsafe-same-user-runner contradict each other; pick one")
	case cfg.RunnerUser != "":
		if euid != 0 {
			return "", fmt.Errorf("broker: --runner-user needs the daemon to run as root (it drops to %q for repository code); "+
				"run the daemon as root, or on a single-user machine pass --unsafe-same-user-runner", cfg.RunnerUser)
		}
		return IsolationRunnerAccount, nil
	case cfg.AllowSameUserRunner:
		return IsolationSameUser, nil
	}
	return "", fmt.Errorf("broker: refusing to start without a runner account. Repository test code would run as the account " +
		"that owns the signing key and could read it (REQ-MONO-076). Run the daemon as root with --runner-user <account>, " +
		"or pass --unsafe-same-user-runner to accept that risk on a single-user machine")
}

// checkKeyNotRunnerOwned refuses a runner account that owns the signing key:
// it could read the key regardless of its mode.
func checkKeyNotRunnerOwned(keyPath string, as *RunAs) error {
	if keyPath == "" || as == nil {
		return nil
	}
	uid, ok := fileOwner(keyPath)
	if ok && uid == as.UID {
		return fmt.Errorf("broker: runner account %q owns the signing key %s; the runner must be a different, unprivileged account", as.Name, keyPath)
	}
	return nil
}
