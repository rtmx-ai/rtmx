package cmd

import (
	"bytes"
	"crypto/ed25519"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/spf13/cobra"
)

// EnvCISigningKey is the path to an Ed25519 private key used by CI to sign
// attestations (REQ-MONO-069h). Never read from the repository tree.
const EnvCISigningKey = "RTMX_CI_SIGNING_KEY"

var (
	ciAttestKeyPath    string
	ciAttestCommand    string
	ciAttestOutputFile string
	ciAttestCommit     string
)

func newBrokerCIAttestCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ci-attest REQ-ID [REQ-ID...]",
		Short: "Sign attestations in CI using the same payload rules as the local broker",
		Long: `Produce attestation records for the given requirements on a clean CI runner
(REQ-MONO-069h). The signed fields match the local broker: requirement id,
commit SHA, configured test command, and output hash.

The signing key comes from --key or RTMX_CI_SIGNING_KEY (a file path outside
the repository). Repository files never supply the key.

  rtmx broker ci-attest REQ-A REQ-B --command "go test ./..." --key "$CI_KEY"

Records are written under <rtm-dir>/attestations/<REQ-ID>.json.`,
		Args: cobra.MinimumNArgs(1),
		RunE: runBrokerCIAttest,
	}
	cmd.Flags().StringVar(&ciAttestKeyPath, "key", "", "Ed25519 private key file (default: RTMX_CI_SIGNING_KEY)")
	cmd.Flags().StringVar(&ciAttestCommand, "command", "", "configured test command whose output is hashed (required unless --output-file supplies captured output and --command is set)")
	cmd.Flags().StringVar(&ciAttestOutputFile, "output-file", "", "use this file as command output instead of running --command")
	cmd.Flags().StringVar(&ciAttestCommit, "commit", "", "commit SHA to attest (default: HEAD)")
	return cmd
}

func runBrokerCIAttest(cmd *cobra.Command, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := config.LoadFromDir(cwd)
	if err != nil {
		return err
	}
	dbPath := cfg.DatabasePath(cwd)
	keyPath := strings.TrimSpace(ciAttestKeyPath)
	if keyPath == "" {
		keyPath = strings.TrimSpace(os.Getenv(EnvCISigningKey))
	}
	if keyPath == "" {
		return fmt.Errorf("ci-attest: provide --key or set %s to a private key path outside the repository", EnvCISigningKey)
	}
	// Refuse keys that live inside the project tree (074b precursor / 069h).
	absKey, err := filepath.Abs(keyPath)
	if err != nil {
		return err
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(absKey); err == nil {
		absKey = resolved
	}
	if resolved, err := filepath.EvalSymlinks(absCwd); err == nil {
		absCwd = resolved
	}
	if rel, err := filepath.Rel(absCwd, absKey); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("ci-attest: signing key must not live inside the repository (%s)", keyPath)
	}
	priv, err := loadCIPrivateKey(absKey)
	if err != nil {
		return err
	}

	command := strings.TrimSpace(ciAttestCommand)
	if command == "" {
		return fmt.Errorf("ci-attest: --command is required (must match the configured test command)")
	}
	argv := strings.Fields(command)
	if len(argv) == 0 {
		return fmt.Errorf("ci-attest: --command is empty")
	}

	commit := strings.TrimSpace(ciAttestCommit)
	if commit == "" {
		commit = gitHead(cwd)
	}
	if commit == "" {
		return fmt.Errorf("ci-attest: no commit SHA (pass --commit or run inside a git repository)")
	}

	var output []byte
	if ciAttestOutputFile != "" {
		output, err = os.ReadFile(ciAttestOutputFile)
		if err != nil {
			return fmt.Errorf("ci-attest: read --output-file: %w", err)
		}
	} else {
		c := exec.Command(argv[0], argv[1:]...)
		c.Dir = cwd
		output, err = c.CombinedOutput()
		if err != nil {
			return fmt.Errorf("ci-attest: command failed: %w\n%s", err, output)
		}
	}

	signer := broker.CISigner{Key: priv, Command: argv}
	store := attestation.Store{Dir: attestationDir(dbPath)}
	for _, id := range args {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		rec, err := signer.SignRun(id, commit, output)
		if err != nil {
			return err
		}
		if err := store.Save(*rec); err != nil {
			return err
		}
		cmd.Printf("attested %s (commit %s)\n", id, commit[:12])
	}
	return nil
}

func loadCIPrivateKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("ci-attest: read key: %w", err)
	}
	switch len(raw) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	}
	// Allow a trailing newline on an otherwise raw key file. Do not trim a
	// 32-byte seed or 64-byte private key: those bytes may themselves be
	// whitespace and are part of the key material.
	trimmed := bytes.TrimSpace(raw)
	switch len(trimmed) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(trimmed), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(trimmed), nil
	default:
		return nil, fmt.Errorf("ci-attest: key %s: want %d-byte seed or %d-byte private key, got %d bytes", path, ed25519.SeedSize, ed25519.PrivateKeySize, len(raw))
	}
}
