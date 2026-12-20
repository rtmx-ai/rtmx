package broker

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

// EnsureOptions controls automatic broker enablement (REQ-MONO-069j / 071i).
type EnsureOptions struct {
	SocketPath string
	Prefix     string // Homebrew Cellar / package prefix for --prefix
	Binary     string // packaged verify binary for --binary
	MarkerDir  string
	// Elevate is optional; defaults to ElevateOS.
	Elevate ElevateFunc
	// Reachable overrides SocketReachable in tests.
	Reachable func(socketPath string) bool
	// Health overrides DiagnoseBroker in tests. Production leaves it nil and
	// classifies the live install (REQ-MONO-071i).
	Health func() string
	// ExecRTMX runs `rtmx broker repair` when already privileged.
	// Defaults to exec of os.Executable().
	ExecRTMX func(args []string) error
	// PreferUpgrade is retained for 069j callers; repair is the 071i path.
	PreferUpgrade bool
	// SkipElevate refuses elevation (tests / ConnectWithoutAdmin paths).
	SkipElevate bool
}

var ensureOnce sync.Mutex

// EnsureBrokerInstalled repairs the packaged broker when it is unreachable
// or classified degraded/broken. A healthy broker never elevates. Elevation
// happens at most once per process and is suppressed for attemptCooldown
// after a failed attempt (REQ-MONO-069j / REQ-MONO-071i).
func EnsureBrokerInstalled(opts EnsureOptions) error {
	ensureOnce.Lock()
	defer ensureOnce.Unlock()

	sock := opts.SocketPath
	if sock == "" {
		sock = DefaultBrokerSocket()
	}
	reach := opts.Reachable
	if reach == nil {
		reach = SocketReachable
	}
	health := opts.Health
	if health == nil {
		health = func() string {
			return DiagnoseBroker(DiagnoseOptions{
				SocketReachable: reach(sock),
			}).Health
		}
	}
	if health() == HealthHealthy {
		return nil
	}
	if opts.SkipElevate {
		return fmt.Errorf("verify: local broker not healthy at %s; run `%s`", sock, BrokerRepairHint)
	}

	marker := AttemptMarkerPath(opts.MarkerDir)
	if recentAttempt(marker) {
		return fmt.Errorf("verify: broker still unhealthy at %s after a recent repair attempt; run `%s` or wait and retry", sock, BrokerRepairHint)
	}

	args := []string{"broker", "repair", "--yes"}
	if opts.Prefix != "" {
		args = append(args, "--prefix", opts.Prefix)
	}
	if opts.Binary != "" {
		args = append(args, "--binary", opts.Binary)
	}

	elevate := opts.Elevate
	if elevate == nil {
		elevate = ElevateOS
	}
	run := opts.ExecRTMX
	if run == nil {
		run = execSelf
	}

	var err error
	if IsPrivileged() {
		err = run(args)
	} else {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			markAttempt(marker)
			return fmt.Errorf("verify: locate rtmx for elevated broker repair: %w", exeErr)
		}
		err = elevate(append([]string{exe}, args...))
	}
	markAttempt(marker)
	if err != nil {
		return fmt.Errorf("verify: automatic broker repair failed: %w (hint: `%s`)", err, BrokerRepairHint)
	}

	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if health() == HealthHealthy {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("verify: broker repaired but not healthy at %s; check `rtmx broker status`", sock)
}

func execSelf(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
