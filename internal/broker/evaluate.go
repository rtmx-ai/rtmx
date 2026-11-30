package broker

import (
	"errors"
	"fmt"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
)

// Mode selects how readers treat a COMPLETE row without a valid attestation.
type Mode string

const (
	// ModeAdvisory keeps the CSV status and reports unattested rows. It is the
	// 2.1 default so existing projects are not silently demoted on upgrade.
	ModeAdvisory Mode = "advisory"
	// ModeRequired counts a COMPLETE row only with a verifying attestation.
	ModeRequired Mode = "required"
)

// ParseMode parses verify.attestation; empty means ModeAdvisory.
func ParseMode(s string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(ModeAdvisory):
		return ModeAdvisory, nil
	case string(ModeRequired):
		return ModeRequired, nil
	}
	return "", fmt.Errorf("verify.attestation: unknown mode %q (want advisory or required)", s)
}

// Reason says why a COMPLETE row is not attested. Empty means attested.
type Reason string

const (
	ReasonNoAttestation      Reason = "no_attestation"
	ReasonNoPublicKey        Reason = "no_public_key"
	ReasonBadSignature       Reason = "bad_signature"
	ReasonLegacyAttestation  Reason = "legacy_attestation"
	ReasonWrongRepo          Reason = "wrong_repo"
	ReasonWrongProject       Reason = "wrong_project"
	ReasonCommitNotInHistory Reason = "commit_not_in_history"
	ReasonCommandMismatch    Reason = "command_mismatch"
	ReasonStoreError         Reason = "store_error"
	ReasonRepoUnknown        Reason = "repo_unknown"
	ReasonUnsupportedSchema  Reason = "unsupported_schema"
)

// Remedy is the one-line fix shown next to a reason.
func (r Reason) Remedy() string {
	switch r {
	case ReasonNoAttestation:
		return "run `rtmx verify --update --attest` on a committed tree"
	case ReasonNoPublicKey:
		return "run `rtmx broker upgrade` so the verifier publishes its public key"
	case ReasonBadSignature:
		return "re-attest with `rtmx verify --update --attest`; the signature does not match the verifier key"
	case ReasonLegacyAttestation:
		return "re-attest with `rtmx verify --update --attest` (record predates repository binding)"
	case ReasonWrongRepo:
		return "the attestation was made for a different repository; re-attest here"
	case ReasonWrongProject:
		return "the attestation was made for a different project in this repository; re-attest from this project's directory"
	case ReasonCommitNotInHistory:
		return "the attested commit is not in this branch's history; re-attest"
	case ReasonCommandMismatch:
		return "the attested command differs from the registered one; re-attest"
	case ReasonRepoUnknown:
		return "this directory is not a git repository with commits"
	case ReasonUnsupportedSchema:
		return "the record uses a newer schema than this rtmx reads; upgrade rtmx"
	default:
		return "check .rtmx/attestations"
	}
}

// Effective is the evaluated status of one requirement.
type Effective struct {
	ReqID     string
	CSV       database.Status
	Effective database.Status
	Reason    Reason
	// SchemaVersion is the schema generation of the attestation record that
	// was evaluated: 0 for a legacy record (and when there is no record),
	// 1 for rtmx.attestation/v1 (REQ-MONO-075c).
	SchemaVersion int
}

// Summary counts attestation outcomes over COMPLETE rows.
type Summary struct {
	Attested   int
	Unattested int
	ByReason   map[Reason]int
}

// Evaluator applies the attestation rule to a database (REQ-MONO-069f/072i).
type Evaluator struct {
	ProjectDir    string
	Store         attestation.Store
	PublicKeyPath string // "" = DefaultPublicKeyPath
	RegistryDir   string // "" = DefaultRegistryDir; used only to cross-check the command
	CatalogDir    string // "" = DefaultCatalogDir; cross-check when no registry entry exists
	Mode          Mode
	// Exempt, when set, marks rows that cannot be attested because they have
	// no test of their own (derived parents, REQ-MONO-072n). Exempt rows pass
	// through unchanged and are not counted in the summary.
	Exempt func(*database.Requirement) bool
}

// Evaluate returns the effective status of every requirement. Non-COMPLETE
// rows pass through. In ModeRequired a COMPLETE row without a verifying,
// repository-bound attestation becomes PARTIAL; in ModeAdvisory it keeps its
// status and carries the reason. The CSV is never modified.
func (e Evaluator) Evaluate(db *database.Database) (map[string]Effective, Summary) {
	out := make(map[string]Effective, db.Len())
	sum := Summary{ByReason: map[Reason]int{}}

	pubPath := e.PublicKeyPath
	if pubPath == "" {
		pubPath = DefaultPublicKeyPath()
	}
	pub, pubErr := LoadPublicKey(pubPath)

	repoID, repoErr := RepoIdentity(e.ProjectDir)
	prefix, _ := ProjectPrefix(e.ProjectDir)
	var expected []string
	if repoErr == nil {
		expected = e.expectedCommand(repoID, prefix)
	}

	for _, req := range db.All() {
		eff := Effective{ReqID: req.ReqID, CSV: req.Status, Effective: req.Status}
		if req.Status == database.StatusComplete && !(e.Exempt != nil && e.Exempt(req)) {
			eff.Reason, eff.SchemaVersion = e.reasonFor(req.ReqID, pub, pubErr, repoID, repoErr, prefix, expected)
			if eff.Reason == "" {
				sum.Attested++
			} else {
				sum.Unattested++
				sum.ByReason[eff.Reason]++
				if e.Mode == ModeRequired {
					eff.Effective = database.StatusPartial
				}
			}
		}
		out[req.ReqID] = eff
	}
	return out, sum
}

func (e Evaluator) reasonFor(reqID string, pub []byte, pubErr error, repoID string, repoErr error, prefix string, expected []string) (Reason, int) {
	rec, err := e.Store.Load(reqID)
	if err != nil {
		return ReasonStoreError, 0
	}
	if rec == nil {
		return ReasonNoAttestation, 0
	}
	ver := max(attestation.SchemaVersion(*rec), 0)
	if pubErr != nil {
		return ReasonNoPublicKey, ver
	}
	if err := attestation.Verify(pub, *rec); err != nil {
		if errors.Is(err, attestation.ErrUnsupportedSchema) {
			return ReasonUnsupportedSchema, 0
		}
		return ReasonBadSignature, ver
	}
	if rec.RepoID == "" {
		return ReasonLegacyAttestation, ver
	}
	if repoErr != nil {
		return ReasonRepoUnknown, ver
	}
	if rec.RepoID != repoID {
		return ReasonWrongRepo, ver
	}
	// A record with no project_dir predates project binding and stays valid;
	// one that names a project must name this one (REQ-MONO-073c).
	if rec.ProjectDir != "" && rec.ProjectDir != prefix {
		return ReasonWrongProject, ver
	}
	if _, err := runGit(e.ProjectDir, nil, "merge-base", "--is-ancestor", rec.CommitSHA, "HEAD"); err != nil {
		return ReasonCommitNotInHistory, ver
	}
	if len(expected) > 0 && rec.Command != strings.Join(expected, " ") {
		return ReasonCommandMismatch, ver
	}
	return "", ver
}

// expectedCommand is the command an administrator chose for this project: the
// registry entry when there is one, else the catalog entry that matches the
// project. It returns nil when neither is readable (a CI machine), which skips
// the cross-check; the signature still binds the command.
func (e Evaluator) expectedCommand(repoID, prefix string) []string {
	regDir := e.RegistryDir
	if regDir == "" {
		regDir = DefaultRegistryDir()
	}
	if r, err := (Registry{Dir: regDir}).Resolve(repoID, prefix); err == nil {
		return r.Command
	}
	catDir := e.CatalogDir
	if catDir == "" {
		catDir = DefaultCatalogDir()
	}
	root, err := RepoRoot(e.ProjectDir)
	if err != nil {
		return nil
	}
	if r, ok, err := (Catalog{Dir: catDir}).Match(root, prefix); err == nil && ok {
		return r.Command
	}
	return nil
}

// Environment overrides for the verifier public key and registry. CI machines
// carry only the public key; tests point at fixtures.
const (
	EnvVerifierPubKey   = "RTMX_VERIFIER_PUBKEY"
	EnvVerifierRegistry = "RTMX_VERIFIER_REGISTRY"
	EnvVerifierCatalog  = "RTMX_VERIFIER_CATALOG"
)

// ApplyView evaluates db and rewrites the in-memory status of COMPLETE rows
// that fail evaluation (ModeRequired only). It returns the per-requirement
// outcomes for COMPLETE rows and the summary. Callers must use it only on
// read-only paths: never before db.Save.
func (e Evaluator) ApplyView(db *database.Database) (map[string]Effective, Summary) {
	effective, sum := e.Evaluate(db)
	complete := make(map[string]Effective, len(effective))
	for id, eff := range effective {
		if eff.CSV != database.StatusComplete {
			continue
		}
		complete[id] = eff
		if eff.Effective != eff.CSV {
			if req := db.Get(id); req != nil {
				req.Status = eff.Effective
			}
		}
	}
	return complete, sum
}
