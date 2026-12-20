package cmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/output"
	"github.com/rtmx-ai/rtmx/internal/refs"
	"github.com/spf13/cobra"
)

// envVerifierSocket points the CLI at a specific broker socket (tests, CI,
// non-default installs). An explicit socket never triggers elevation.
const envVerifierSocket = "RTMX_VERIFIER_SOCKET"

// envAirGap forces local-broker-only attestation (REQ-MONO-069i).
const envAirGap = "RTMX_AIRGAP"

var verifyAttest bool

// verifyAirgap selects the AirGapClient submitter (flag; also config/env).
var verifyAirgap bool

// verifyAllowUnknownRef lets a COMPLETE be recorded for a test reference in a
// language rtmx cannot check; the override is written to the row's notes
// (REQ-MONO-072d). It never rescues a missing file or function.
var verifyAllowUnknownRef bool

// brokerSubmitter is the broker client surface verify needs; tests and the
// air-gapped selector can substitute it.
type brokerSubmitter interface {
	SubmitBatch(requirementIDs []string, commitSHA string) ([]*attestation.Record, error)
}

// airGapEnv reports RTMX_AIRGAP truthy values.
func airGapEnv() bool {
	v := strings.TrimSpace(os.Getenv(envAirGap))
	return v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
}

// airGapSelected reports whether verify must stay on the local broker only
// (flag, env, or verify.airgap in config) — REQ-MONO-069i.
func airGapSelected(cfg *config.Config) bool {
	if verifyAirgap || airGapEnv() {
		return true
	}
	return cfg != nil && cfg.RTMX.Verify.Airgap
}

// newBrokerSubmitter builds the client. When elevate is false the socket is
// pinned so the client can never prompt for an administrator password
// (advisory mode, REQ-MONO-069j steady state). When elevate is true and no
// socket override is set, a missing broker may elevate once.
// When --airgap or RTMX_AIRGAP is set, wraps in AirGapClient (REQ-MONO-069i).
// Config verify.airgap is applied in attestRequirements via wrapAirGapSubmitter.
var newBrokerSubmitter = func(repoDir string, elevate bool) brokerSubmitter {
	c := broker.Client{RepoDir: repoDir}
	switch {
	case os.Getenv(envVerifierSocket) != "":
		c.SocketPath = os.Getenv(envVerifierSocket)
	case !elevate:
		c.SocketPath = broker.DefaultBrokerSocket()
	}
	if verifyAirgap || airGapEnv() {
		return &broker.AirGapClient{Local: c}
	}
	return c
}

// wrapAirGapSubmitter wraps a local submitter for air-gap mode when config
// enables it without the flag/env already wrapping the factory.
func wrapAirGapSubmitter(s brokerSubmitter) brokerSubmitter {
	if _, ok := s.(*broker.AirGapClient); ok {
		return s
	}
	if c, ok := s.(broker.Client); ok {
		return &broker.AirGapClient{Local: c}
	}
	return s
}

// attestPhase is the outcome of the attestation phase for one verify run.
type attestPhase struct {
	// attested lists requirements whose attestation was obtained and stored.
	attested map[string]bool
	// failed maps requirement id to the reason it could not be attested.
	failed map[string]error
	// backfillFailed is true when --attest rows could not be attested.
	backfillFailed bool
}

// trackedChanges lists modified tracked files outside the RTM directory. The
// broker verifies a commit, so what was tested must be what is committed.
func trackedChanges(projectDir, dbPath string) ([]string, error) {
	c := exec.Command("git", "status", "--porcelain", "--untracked-files=no")
	c.Dir = projectDir
	out, err := c.Output()
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(projectDir, filepath.Dir(dbPath))
	if err != nil {
		rel = "."
	}
	rel = filepath.ToSlash(rel)
	dbBase := filepath.Base(dbPath)
	// git prints paths relative to the repository root; the exemptions below
	// are relative to the project. In a monorepo subdirectory they differ, so
	// translate: a path outside the project is never exempt, because the broker
	// verifies the whole commit.
	prefix, _ := broker.ProjectPrefix(projectDir)
	var changed []string
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[3:])
		if i := strings.Index(path, " -> "); i >= 0 {
			path = path[i+4:]
		}
		path = strings.Trim(path, `"`)
		if prefix != "" {
			inside, ok := strings.CutPrefix(path, prefix+"/")
			if !ok {
				changed = append(changed, path)
				continue
			}
			path = inside
		}
		if rel != "." && (path == rel || strings.HasPrefix(path, rel+"/")) {
			continue
		}
		if rel == "." && (path == dbBase || strings.HasPrefix(path, "attestations/")) {
			continue
		}
		changed = append(changed, filepath.ToSlash(filepath.Join(prefix, path)))
	}
	return changed, nil
}

// preconditionError is a failure that happens before the broker is contacted
// (no commit, uncommitted changes). The broker-setup hint does not apply to it.
type preconditionError struct{ error }

func (e preconditionError) Unwrap() error { return e.error }

// attestRequirements asks the broker to verify HEAD once and sign each id. It
// stores verified records under the project's attestation directory. Any
// precondition or broker failure is returned per requirement.
// When airgap is true, the submitter is wrapped so attestation never dials
// outbound (REQ-MONO-069i).
func attestRequirements(projectDir, dbPath string, ids []string, elevate, airgap bool) map[string]error {
	failed := func(err error) map[string]error {
		m := make(map[string]error, len(ids))
		for _, id := range ids {
			m[id] = err
		}
		return m
	}
	if _, err := broker.RepoIdentity(projectDir); err != nil {
		return failed(preconditionError{fmt.Errorf("%s", broker.ReasonRepoUnknown.Remedy())})
	}
	head := gitHead(projectDir)
	if head == "" {
		return failed(preconditionError{fmt.Errorf("%s", broker.ReasonRepoUnknown.Remedy())})
	}
	changed, err := trackedChanges(projectDir, dbPath)
	if err != nil {
		return failed(fmt.Errorf("check working tree: %w", err))
	}
	if len(changed) > 0 {
		sort.Strings(changed)
		return failed(preconditionError{fmt.Errorf("uncommitted changes in %d tracked file(s) (e.g. %s); attestation verifies a commit, so commit first", len(changed), changed[0])})
	}
	// Tell the user early when the daemon and this rtmx do not match; the run
	// continues, because most mismatches still work and the notice says how to
	// repair the rest.
	sock := os.Getenv(envVerifierSocket)
	if sock == "" {
		sock = broker.DefaultBrokerSocket()
	}
	if w := brokerCompatNotice(sock); w != "" {
		_, _ = fmt.Fprintf(brokerNoticeWriter, "warning: %s\n", w)
	}
	submitter := newBrokerSubmitter(projectDir, elevate)
	if airgap {
		submitter = wrapAirGapSubmitter(submitter)
	}
	recs, err := submitter.SubmitBatch(ids, head)
	if err != nil {
		return failed(err)
	}
	repoID, _ := broker.RepoIdentity(projectDir)
	pubPath := os.Getenv(envVerifierPubKey)
	if pubPath == "" {
		pubPath = broker.DefaultPublicKeyPath()
	}
	pub, pubErr := broker.LoadPublicKey(pubPath)
	store := attestation.Store{Dir: attestationDir(dbPath)}
	byID := map[string]*attestation.Record{}
	for _, r := range recs {
		byID[r.RequirementID] = r
	}
	out := map[string]error{}
	for _, id := range ids {
		rec := byID[id]
		switch {
		case rec == nil:
			out[id] = fmt.Errorf("broker returned no attestation for %s", id)
		case rec.CommitSHA != head || rec.RepoID != repoID:
			out[id] = fmt.Errorf("broker attested a different commit or repository than requested")
		case pubErr == nil && attestation.Verify(pub, *rec) != nil:
			out[id] = fmt.Errorf("broker signature does not verify against %s", pubPath)
		default:
			if err := store.Save(*rec); err != nil {
				out[id] = err
			}
		}
	}
	return out
}

func gitHead(dir string) string {
	c := exec.Command("git", "rev-parse", "HEAD")
	c.Dir = dir
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// runAttestPhase attests newly COMPLETE requirements (and, with --attest, any
// COMPLETE row lacking a valid attestation). In required mode a requirement
// that cannot be attested is recorded PARTIAL instead of COMPLETE. In advisory
// mode it keeps COMPLETE and is reported as unattested. results is mutated.
func runAttestPhase(cmd *cobra.Command, cfg *config.Config, cwd, dbPath string, db *database.Database,
	results []VerificationResult, fromResults bool) (*attestPhase, error) {
	phase := &attestPhase{attested: map[string]bool{}, failed: map[string]error{}}
	if verifyDryRun || (!verifyUpdate && !verifyAttest) {
		return phase, nil
	}
	mode, err := broker.ParseMode(cfg.RTMX.Verify.Attestation)
	if err != nil {
		return nil, err
	}

	var ids []string
	seen := map[string]bool{}
	newly := map[string]int{}
	for i, r := range results {
		if verifyUpdate && r.Updated && r.NewStatus == database.StatusComplete {
			ids = append(ids, r.ReqID)
			seen[r.ReqID] = true
			newly[r.ReqID] = i
		}
	}
	backfill := map[string]bool{}
	if verifyAttest {
		ev, err := newEvaluator(cfg, cwd, dbPath)
		if err != nil {
			return nil, err
		}
		eff, _ := ev.Evaluate(db)
		var more []string
		for id, e := range eff {
			if e.CSV == database.StatusComplete && e.Reason != "" && !seen[id] {
				more = append(more, id)
			}
		}
		sort.Strings(more)
		for _, id := range more {
			ids = append(ids, id)
			backfill[id] = true
		}
	}
	// REQ-MONO-072d: a requirement whose test reference does not resolve is
	// never recorded COMPLETE and never reaches the broker, in any mode.
	root := config.ProjectRoot(cwd)
	resolver := refs.Resolver{Root: root, Fallbacks: config.ResolverFallbacks(root)}
	refused := map[string]bool{}
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		req := db.Get(id)
		if req == nil {
			kept = append(kept, id)
			continue
		}
		if refs.IsParent(req) {
			// A derived parent has no test of its own; its children carry the
			// attestations (REQ-MONO-072n).
			continue
		}
		if err := resolver.Refuse(req, verifyAllowUnknownRef); err != nil {
			refused[id] = true
			phase.failed[id] = err
			if backfill[id] {
				phase.backfillFailed = true
			}
			cmd.Printf("  %s %s refused: %v\n", output.Color("!", output.Yellow), id, err)
			if i, ok := newly[id]; ok {
				results[i].NewStatus = database.StatusPartial
				results[i].Updated = results[i].PreviousStatus != database.StatusPartial
				cmd.Printf("    tests passed but %s is recorded PARTIAL: its test reference does not resolve\n", id)
			}
			continue
		}
		if _, ok := newly[id]; ok && verifyAllowUnknownRef && resolver.Resolve(req).Class == refs.ClassUnknown {
			req.Notes = appendNote(req.Notes, fmt.Sprintf("unchecked_test_reference: COMPLETE recorded with --allow-unknown-reference on %s", time.Now().UTC().Format("2006-01-02")))
		}
		kept = append(kept, id)
	}
	ids = kept
	if len(ids) == 0 {
		return phase, nil
	}

	// Elevation is allowed only when attestation is the point: required mode
	// or an explicit --attest. Advisory best-effort never prompts.
	elevate := mode == broker.ModeRequired || verifyAttest
	cmd.Printf("\nAttesting %d requirement(s) with the verification broker...\n", len(ids))
	outcome := attestRequirements(cwd, dbPath, ids, elevate, airGapSelected(cfg))
	for _, id := range ids {
		err := outcome[id]
		if err == nil {
			phase.attested[id] = true
			cmd.Printf("  %s %s attested\n", output.Color("✓", output.Green), id)
			continue
		}
		phase.failed[id] = err
		if backfill[id] {
			phase.backfillFailed = true
		}
		cmd.Printf("  %s %s not attested: %v\n", output.Color("!", output.Yellow), id, err)
		if i, ok := newly[id]; ok && mode == broker.ModeRequired && !fromResults {
			results[i].NewStatus = database.StatusPartial
			results[i].Updated = results[i].PreviousStatus != database.StatusPartial
			cmd.Printf("    tests passed but %s is recorded PARTIAL: verify.attestation is required\n", id)
		}
	}
	if len(phase.failed) > len(refused) {
		brokerFailures := 0
		for id, err := range phase.failed {
			var pre preconditionError
			if !refused[id] && !errors.As(err, &pre) {
				brokerFailures++
			}
		}
		if brokerFailures > 0 {
			cmd.Println("  Enable the broker with `rtmx broker install`; register this repository with `rtmx broker register`.")
		}
		if mode == broker.ModeAdvisory {
			cmd.Printf("  %d requirement(s) are COMPLETE but unattested (advisory).\n", len(phase.failed)-len(refused))
		}
	}
	return phase, nil
}

// appendNote adds a provenance entry to a row's notes without clobbering them.
func appendNote(existing, note string) string {
	if strings.TrimSpace(existing) == "" {
		return note
	}
	return existing + "; " + note
}
