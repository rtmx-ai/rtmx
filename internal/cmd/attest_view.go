package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/output"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/spf13/cobra"
)

// Environment overrides for the verifier public key and registry. CI machines
// carry only the public key; tests point at fixtures (REQ-MONO-072i).
const (
	envVerifierPubKey   = broker.EnvVerifierPubKey
	envVerifierRegistry = broker.EnvVerifierRegistry
)

// attestationReport is the evaluated attestation state of a database.
type attestationReport struct {
	Mode    broker.Mode
	Summary broker.Summary
	// Effective holds per-requirement outcomes for COMPLETE rows.
	Effective map[string]broker.Effective
}

func attestationDir(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), "attestations")
}

func newEvaluator(cfg *config.Config, projectDir, dbPath string) (broker.Evaluator, error) {
	mode, err := broker.ParseMode(cfg.RTMX.Verify.Attestation)
	if err != nil {
		return broker.Evaluator{}, err
	}
	return broker.Evaluator{
		ProjectDir:    projectDir,
		Store:         attestation.Store{Dir: attestationDir(dbPath)},
		PublicKeyPath: os.Getenv(envVerifierPubKey),
		RegistryDir:   os.Getenv(envVerifierRegistry),
		CatalogDir:    os.Getenv(broker.EnvVerifierCatalog),
		Mode:          mode,
		Exempt:        refs.IsParent,
	}, nil
}

// applyAttestationView evaluates db and, in required mode, rewrites the
// in-memory status of unattested COMPLETE rows to PARTIAL. Use only on
// read-only paths (status, health, MCP reads); never before db.Save.
func applyAttestationView(cfg *config.Config, projectDir, dbPath string, db *database.Database) (*attestationReport, error) {
	ev, err := newEvaluator(cfg, projectDir, dbPath)
	if err != nil {
		return nil, err
	}
	effective, sum := ev.ApplyView(db)
	rep := &attestationReport{Mode: ev.Mode, Summary: sum, Effective: effective}
	return rep, nil
}

// printAttestationSummary prints a short, actionable summary. It prints
// nothing when every COMPLETE row is attested or there are none.
func printAttestationSummary(cmd *cobra.Command, rep *attestationReport) {
	if rep == nil || rep.Summary.Unattested == 0 {
		return
	}
	total := rep.Summary.Attested + rep.Summary.Unattested
	verb := "counted as COMPLETE (advisory)"
	if rep.Mode == broker.ModeRequired {
		verb = "NOT counted (required)"
	}
	cmd.Printf("\n%s %d of %d COMPLETE requirements have no valid verifier attestation; %s.\n",
		output.Color("Attestation:", output.Yellow), rep.Summary.Unattested, total, verb)
	reasons := make([]string, 0, len(rep.Summary.ByReason))
	for r := range rep.Summary.ByReason {
		reasons = append(reasons, string(r))
	}
	sort.Strings(reasons)
	for _, r := range reasons {
		n := rep.Summary.ByReason[broker.Reason(r)]
		cmd.Printf("  %-22s %d  -> %s\n", r, n, broker.Reason(r).Remedy())
	}
	if rep.Mode == broker.ModeAdvisory {
		cmd.Println("  Set verify.attestation: required in the RTMX config to stop counting unattested rows.")
	}
}

func attestationNote(rep *attestationReport) string {
	if rep == nil {
		return ""
	}
	return fmt.Sprintf("%s: %d attested, %d unattested", rep.Mode, rep.Summary.Attested, rep.Summary.Unattested)
}
