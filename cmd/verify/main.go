// Command verify is the packaged verification broker daemon (REQ-MONO-069).
// It ships in the same rtmx release archive / Homebrew formula as the CLI.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/rtmx-ai/rtmx/internal/broker"
)

func main() {
	var (
		socket           = flag.String("socket", broker.DefaultBrokerSocket(), "unix socket path")
		key              = flag.String("key", broker.DefaultPackagePaths().KeyPath, "ed25519 private key path")
		workdir          = flag.String("workdir", "/var/lib/rtmx/work", "directory for per-run snapshots")
		registry         = flag.String("registry", "", "admin-owned directory of per-project verification commands (registry mode)")
		catalog          = flag.String("catalog", "", "admin-owned directory of default runners for projects with no registry entry (registry mode only)")
		regOnly          = flag.Bool("registry-only", false, "disable the catalog: only registered projects verify")
		runner           = flag.String("runner-user", "", "unprivileged account that executes repository code; the daemon must run as root to drop to it")
		unsafe           = flag.Bool("unsafe-same-user-runner", false, "run repository code as the key owner (it can read the signing key); single-user machines only")
		runTimeout       = flag.Duration("run-timeout", broker.DefaultRunTimeout, "maximum duration for a single verification run")
		maxOutputBytes   = flag.Int("max-output-bytes", broker.DefaultMaxOutputBytes, "maximum combined stdout/stderr bytes captured per run")
		maxRunSpaceBytes = flag.Int64("max-runspace-bytes", broker.DefaultMaxRunSpaceBytes, "maximum total bytes inside per-run snapshot directory")
		maxRunSpaceFiles = flag.Int("max-runspace-files", broker.DefaultMaxRunSpaceFiles, "maximum total filesystem entries inside per-run snapshot directory")
		allowLocalDev    = flag.Bool("allow-local-dev", false, "opt into local-dev execution tier (permits 0755/0775 host tools while keeping rtmx-runner key isolation; stamps tier: local-dev)")
	)
	var command multiFlag
	flag.Var(&command, "command", "fixed broker-owned test argv for every repo (repeatable; fleet pin; excludes --registry)")
	flag.Parse()

	cmd := []string(command)
	if *registry != "" && len(cmd) > 0 {
		fmt.Fprintln(os.Stderr, "verify: --registry and --command are mutually exclusive")
		os.Exit(2)
	}
	if *registry == "" && (*catalog != "" || *regOnly) {
		fmt.Fprintln(os.Stderr, "verify: --catalog and --registry-only need --registry")
		os.Exit(2)
	}
	if *registry == "" && len(cmd) == 0 {
		fmt.Fprintln(os.Stderr, "verify: pass --registry <dir> (per-project commands) or --command (fixed fleet command)")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := broker.Serve(ctx, broker.ServeConfig{
		SocketPath:   *socket,
		KeyPath:      *key,
		WorkDir:      *workdir,
		Command:      cmd,
		RegistryDir:  *registry,
		CatalogDir:   *catalog,
		RegistryOnly: *regOnly,

		RunnerUser:          *runner,
		AllowSameUserRunner: *unsafe,
		RunTimeout:          *runTimeout,
		MaxOutputBytes:      *maxOutputBytes,
		MaxRunSpaceBytes:    *maxRunSpaceBytes,
		MaxRunSpaceFiles:    *maxRunSpaceFiles,
		AllowLocalDev:       *allowLocalDev,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "verify: %v\n", err)
		os.Exit(1)
	}
}

type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, " ") }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}
