package broker

import (
	"errors"
	"fmt"
	"os"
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
	ReasonNoAttestation         Reason = "no_attestation"
	ReasonNoPublicKey           Reason = "no_public_key"
	ReasonBadSignature          Reason = "bad_signature"
	ReasonLegacyAttestation     Reason = "legacy_attestation"
	ReasonWrongRepo             Reason = "wrong_repo"
	ReasonWrongProject          Reason = "wrong_project"
	ReasonCommitNotInHistory    Reason = "commit_not_in_history"
	ReasonCommandMismatch       Reason = "command_mismatch"
	ReasonStoreError            Reason = "store_error"
	ReasonRepoUnknown           Reason = "repo_unknown"
	ReasonUnsupportedSchema     Reason = "unsupported_schema"
	ReasonUnknownKey            Reason = "unknown_key"
	ReasonKeyRevoked            Reason = "key_revoked"
	ReasonTierExceedsKeyCeiling Reason = "tier_exceeds_key_ceiling"
	ReasonTierNotAccepted       Reason = "tier_not_accepted"
	ReasonLegacyTier            Reason = "legacy_tier"
	ReasonUntrustedPolicy       Reason = "untrusted_policy"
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
	case ReasonUnknownKey:
		return "the signing key_id is not registered in the machine or org trust-root keyring"
	case ReasonKeyRevoked:
		return "the signing key has been revoked; re-attest with an active verifier key"
	case ReasonTierExceedsKeyCeiling:
		return "the record claims a tier above its signing key's authorized ceiling"
	case ReasonTierNotAccepted:
		return "the record's execution tier is excluded by accepted_tiers policy; re-attest in an accepted tier (e.g. local-isolated or ci)"
	case ReasonLegacyTier:
		return "pre-v2 (legacy) records do not satisfy tiered required policy by default; re-attest with rtmx v2.2+"
	case ReasonUntrustedPolicy:
		return "the machine policy file is writable by non-administrators or fails TrustPolicy; fix ownership and permissions"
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
	// was evaluated: 0 for v0, 1 for v1, 2 for v2 (REQ-MONO-075c, REQ-MONO-077d).
	SchemaVersion int
	// Tier is the resolved assurance tier (legacy, local-dev, local-isolated,
	// local-container, or ci).
	Tier attestation.Tier
	// KeyID is the signing key identifier (empty for pre-v2 records).
	KeyID string
}

// Summary counts attestation outcomes over COMPLETE rows.
type Summary struct {
	Attested       int
	Unattested     int
	ByReason       map[Reason]int
	ByTier         map[attestation.Tier]int
	PolicyWarnings []string
}

// Evaluator applies the attestation rule to a database (REQ-MONO-069f/072i/077e/077k).
type Evaluator struct {
	ProjectDir    string
	Store         attestation.Store
	PublicKeyPath string // "" = DefaultPublicKeyPath
	RegistryDir   string // "" = DefaultRegistryDir; used only to cross-check the command
	CatalogDir    string // "" = DefaultCatalogDir; cross-check when no registry entry exists
	Mode          Mode
	// Policy supplies an in-memory trust-root keyring and accepted_tiers policy
	// (e.g. signed org policy from rtmx-sync or tests). When nil, Evaluator
	// loads PolicyPath (if set or if DefaultPolicyPath exists) and otherwise
	// falls back to PublicKeyPath as a single local key.
	Policy *Policy
	// PolicyPath overrides the machine policy file path (validated via TrustPolicy).
	PolicyPath string
	// PolicyTrust is the TrustPolicy applied to PolicyPath. Nil checks 0o022
	// permissions only (production callers may pass a root-only TrustPolicy).
	PolicyTrust *TrustPolicy
	// RequestedTiers is an optional narrowing list from rtmx.yaml or CLI flags.
	// It may tighten accepted_tiers but can NEVER loosen past admin policy
	// (REQ-MONO-077e AC1).
	RequestedTiers []attestation.Tier
	// Exempt, when set, marks rows that cannot be attested because they have
	// no test of their own (derived parents, REQ-MONO-072n). Exempt rows pass
	// through unchanged and are not counted in the summary.
	Exempt func(*database.Requirement) bool
}

func (e Evaluator) resolvePolicy() (*Policy, error) {
	if e.Policy != nil {
		if err := e.Policy.Compile(); err != nil {
			return nil, err
		}
		return e.Policy, nil
	}
	if e.PolicyPath != "" {
		return LoadPolicy(e.PolicyPath, e.PolicyTrust)
	}
	// If the caller explicitly pinned PublicKeyPath (e.g. CI or tests), honor it
	// directly unless an explicit PolicyPath was also passed.
	if e.PublicKeyPath == "" {
		defPolicy := DefaultPolicyPath()
		if _, err := os.Stat(defPolicy); err == nil {
			return LoadPolicy(defPolicy, e.PolicyTrust)
		}
	}
	pubPath := e.PublicKeyPath
	if pubPath == "" {
		pubPath = DefaultPublicKeyPath()
	}
	pub, err := LoadPublicKey(pubPath)
	if err != nil {
		return nil, err
	}
	return SingleKeyPolicy(pub), nil
}

// Evaluate returns the effective status of every requirement. Non-COMPLETE
// rows pass through. In ModeRequired a COMPLETE row without a verifying,
// repository-bound, tier-accepted attestation becomes PARTIAL; in ModeAdvisory
// it keeps its status and carries the reason. The CSV is never modified.
func (e Evaluator) Evaluate(db *database.Database) (map[string]Effective, Summary) {
	out := make(map[string]Effective, db.Len())
	sum := Summary{
		ByReason: map[Reason]int{},
		ByTier:   map[attestation.Tier]int{},
	}

	pol, polErr := e.resolvePolicy()
	var allowedTiers map[attestation.Tier]bool
	if pol != nil {
		allowedTiers, sum.PolicyWarnings = ResolveAcceptedTiers(pol.EffectiveAdminTiers(), e.RequestedTiers)
	} else {
		allowedTiers, sum.PolicyWarnings = ResolveAcceptedTiers(DefaultAcceptedTiers(), e.RequestedTiers)
	}

	repoID, repoErr := RepoIdentity(e.ProjectDir)
	prefix, _ := ProjectPrefix(e.ProjectDir)
	var expected []string
	if repoErr == nil {
		expected = e.expectedCommand(repoID, prefix)
	}

	for _, req := range db.All() {
		eff := Effective{ReqID: req.ReqID, CSV: req.Status, Effective: req.Status}
		if req.Status == database.StatusComplete && (e.Exempt == nil || !e.Exempt(req)) {
			eff.Reason, eff.SchemaVersion, eff.Tier, eff.KeyID = e.reasonFor(
				req.ReqID, pol, polErr, allowedTiers, repoID, repoErr, prefix, expected,
			)
			if eff.Reason == "" {
				sum.Attested++
				if eff.Tier != "" {
					sum.ByTier[eff.Tier]++
				}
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

func (e Evaluator) reasonFor(
	reqID string,
	pol *Policy,
	polErr error,
	allowedTiers map[attestation.Tier]bool,
	repoID string,
	repoErr error,
	prefix string,
	expected []string,
) (Reason, int, attestation.Tier, string) {
	rec, err := e.Store.Load(reqID)
	if err != nil {
		return ReasonStoreError, 0, "", ""
	}
	if rec == nil {
		return ReasonNoAttestation, 0, "", ""
	}
	ver := attestation.SchemaVersion(*rec)
	if ver < 0 {
		return ReasonUnsupportedSchema, 0, "", rec.KeyID
	}
	tier := attestation.RecordTier(*rec)

	if polErr != nil {
		if errors.Is(polErr, ErrUntrustedPolicy) {
			return ReasonUntrustedPolicy, ver, tier, rec.KeyID
		}
		return ReasonNoPublicKey, ver, tier, rec.KeyID
	}

	var verifiedScope string
	if ver == 2 {
		if tier == "" {
			return ReasonBadSignature, ver, "", rec.KeyID
		}
		entry := pol.LookupKey(rec.KeyID)
		if entry == nil {
			return ReasonUnknownKey, ver, tier, rec.KeyID
		}
		if entry.Status == KeyStatusRevoked {
			return ReasonKeyRevoked, ver, tier, rec.KeyID
		}
		if err := attestation.Verify(entry.pub, *rec); err != nil {
			if errors.Is(err, attestation.ErrUnsupportedSchema) {
				return ReasonUnsupportedSchema, 0, "", rec.KeyID
			}
			return ReasonBadSignature, ver, tier, rec.KeyID
		}
		tierRank, _ := attestation.TierRank(tier)
		maxRank, _ := attestation.TierRank(entry.MaxTier)
		if tierRank > maxRank {
			return ReasonTierExceedsKeyCeiling, ver, tier, rec.KeyID
		}
		verifiedScope = entry.Scope
	} else {
		// v0 / v1 legacy records: verify against any key in the keyring.
		matchedActive := false
		matchedRevoked := false
		for i := range pol.Keys {
			k := &pol.Keys[i]
			if err := attestation.Verify(k.pub, *rec); err == nil {
				if k.Status == KeyStatusRevoked {
					matchedRevoked = true
				} else {
					matchedActive = true
					verifiedScope = k.Scope
					break
				}
			}
		}
		if matchedRevoked && !matchedActive {
			return ReasonKeyRevoked, ver, tier, ""
		}
		if !matchedActive {
			return ReasonBadSignature, ver, tier, ""
		}
	}

	if rec.RepoID == "" {
		return ReasonLegacyAttestation, ver, tier, rec.KeyID
	}
	if repoErr != nil {
		return ReasonRepoUnknown, ver, tier, rec.KeyID
	}
	if rec.RepoID != repoID {
		return ReasonWrongRepo, ver, tier, rec.KeyID
	}
	// A record with no project_dir predates project binding and stays valid;
	// one that names a project must name this one (REQ-MONO-073c).
	if rec.ProjectDir != "" && rec.ProjectDir != prefix {
		return ReasonWrongProject, ver, tier, rec.KeyID
	}
	if _, err := runGit(e.ProjectDir, nil, "merge-base", "--is-ancestor", rec.CommitSHA, "HEAD"); err != nil {
		return ReasonCommitNotInHistory, ver, tier, rec.KeyID
	}
	// Key-scoped expectedCommand (REQ-MONO-077e AC4): cross-check against this
	// machine's local registry/catalog only for records signed by a local key.
	// CI and org trust roots execute under their own wrapper commands.
	if verifiedScope == KeyScopeLocal && len(expected) > 0 && rec.Command != strings.Join(expected, " ") {
		return ReasonCommandMismatch, ver, tier, rec.KeyID
	}
	// Tier acceptance policy (REQ-MONO-077e AC2, REQ-MONO-077l AC2).
	if !allowedTiers[tier] {
		if tier == attestation.TierLegacy {
			return ReasonLegacyTier, ver, tier, rec.KeyID
		}
		return ReasonTierNotAccepted, ver, tier, rec.KeyID
	}
	return "", ver, tier, rec.KeyID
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
