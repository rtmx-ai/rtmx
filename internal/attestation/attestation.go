// Package attestation signs and verifies verification runs (REQ-MONO-069a, REQ-MONO-077d).
package attestation

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Tier classifies the execution assurance level of an attestation (REQ-MONO-077d).
type Tier string

const (
	// TierLegacy classifies pre-v2 (v0/v1) attestations. It is never signable
	// in v2 and ranks strictly below every v2 execution tier (REQ-MONO-077l).
	TierLegacy Tier = "legacy"
	// TierLocalDev is an admin-opted-in developer-host execution mode that keeps
	// rtmx-runner key isolation while permitting 0755/0775 host tools (REQ-MONO-077f).
	TierLocalDev Tier = "local-dev"
	// TierLocalIsolated runs under root-owned TrustPolicy with strict PATH/env
	// hardening and rtmx-runner isolation (REQ-MONO-076d, REQ-MONO-077a).
	TierLocalIsolated Tier = "local-isolated"
	// TierLocalContainer runs inside a root-trusted OCI container pinned by
	// image digest (REQ-MONO-077h).
	TierLocalContainer Tier = "local-container"
	// TierCI is produced by an authorized CI/org signing key (REQ-MONO-074).
	TierCI Tier = "ci"
)

var tierRankMap = map[Tier]int{
	TierLegacy:         0,
	TierLocalDev:       1,
	TierLocalIsolated:  2,
	TierLocalContainer: 3,
	TierCI:             4,
}

// TierRank returns the total-order rank of t (higher = stronger assurance).
func TierRank(t Tier) (int, bool) {
	r, ok := tierRankMap[Tier(strings.ToLower(strings.TrimSpace(string(t))))]
	return r, ok
}

// IsSignedV2Tier reports whether t is a valid signed tier in rtmx.attestation/v2.
// TierLegacy is never signable in v2.
func IsSignedV2Tier(t Tier) bool {
	switch Tier(strings.ToLower(strings.TrimSpace(string(t)))) {
	case TierLocalDev, TierLocalIsolated, TierLocalContainer, TierCI:
		return true
	default:
		return false
	}
}

// EnvDigest is one typed canonical digest entry inside environment_digest (REQ-MONO-077d).
type EnvDigest struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Digest string `json:"digest"`
}

var (
	sha256DigestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	keyIDRe        = regexp.MustCompile(`^[a-zA-Z0-9._:/-]{1,128}$`)
)

// ValidEnvDigestKind reports whether kind is allowed by verification-attestation-v2.json.
func ValidEnvDigestKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "argv", "env", "tool", "lockfile", "image", "policy", "broker":
		return true
	default:
		return false
	}
}

// KeyID returns the canonical key identifier for an Ed25519 public key:
// "ed25519:" followed by the first 16 lowercase hex chars of SHA-256(pub).
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return "ed25519:" + hex.EncodeToString(sum[:])[:16]
}

// HashDigest returns "sha256:<hex>" over data.
func HashDigest(data []byte) string {
	return "sha256:" + HashOutput(data)
}

// HashArgv returns a canonical "sha256:<hex>" digest over command argv.
func HashArgv(argv []string) string {
	return HashDigest([]byte(strings.Join(argv, "\x00")))
}

// HashEnvMap returns a canonical "sha256:<hex>" digest over sorted key=value pairs.
func HashEnvMap(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(env[k])
		b.WriteByte('\n')
	}
	return HashDigest([]byte(b.String()))
}

// Record is one verification-attestation object (v0, v1, or v2).
type Record struct {
	RequirementID string `json:"requirement_id"`
	CommitSHA     string `json:"commit_sha"`
	Command       string `json:"command"`
	OutputHash    string `json:"output_hash"`
	Signature     string `json:"signature"`
	// RepoID binds the attestation to one repository (REQ-MONO-072i). Empty on
	// legacy records, which readers report as legacy.
	RepoID string `json:"repo_id,omitempty"`
	// ProjectDir binds the attestation to one project inside the repository
	// (a directory relative to the repository root). Empty for a root-scoped
	// project and on records written before project directories existed
	// (REQ-MONO-073c).
	ProjectDir string `json:"project_dir,omitempty"`
	// Schema names the record schema and is covered by the signature, so a
	// record cannot be relabeled by adding, removing, or editing it. Empty on
	// records written before the marker existed, which verify as v0
	// (REQ-MONO-075c).
	Schema string `json:"schema,omitempty"`
	// Tier, KeyID, and EnvironmentDigest are mandatory in rtmx.attestation/v2
	// and omitted in v0/v1 (REQ-MONO-077d).
	Tier              Tier        `json:"tier,omitempty"`
	KeyID             string      `json:"key_id,omitempty"`
	EnvironmentDigest []EnvDigest `json:"environment_digest,omitempty"`
}

// Payload is the signed bytes for v0, v1, or v2 records.
type Payload struct {
	RequirementID string `json:"requirement_id"`
	CommitSHA     string `json:"commit_sha"`
	Command       string `json:"command"`
	OutputHash    string `json:"output_hash"`
	// RepoID, ProjectDir, and Schema are ordered after the core four so v0/v1
	// canonical bytes are unchanged for records that never had them.
	RepoID            string      `json:"repo_id,omitempty"`
	ProjectDir        string      `json:"project_dir,omitempty"`
	Schema            string      `json:"schema,omitempty"`
	Tier              Tier        `json:"tier,omitempty"`
	KeyID             string      `json:"key_id,omitempty"`
	EnvironmentDigest []EnvDigest `json:"environment_digest,omitempty"`
}

// Schema markers (REQ-MONO-075c, REQ-MONO-077d).
const (
	SchemaV1 = "rtmx.attestation/v1"
	SchemaV2 = "rtmx.attestation/v2"
)

var (
	errInvalidKey = errors.New("attestation: invalid key")
	errVerify     = errors.New("attestation: signature verification failed")

	// ErrUnsupportedSchema means the record names a schema newer than this
	// reader understands. It is refused, never guessed at.
	ErrUnsupportedSchema = errors.New("attestation: unsupported record schema; upgrade rtmx to read it")
)

// SchemaVersion reports the schema generation of a record: 0 for a legacy
// record with no marker, 1 for SchemaV1, 2 for SchemaV2, and -1 for anything else.
func SchemaVersion(rec Record) int {
	switch rec.Schema {
	case "":
		return 0
	case SchemaV1:
		return 1
	case SchemaV2:
		return 2
	default:
		return -1
	}
}

// RecordTier returns the assurance tier of rec. v0 and v1 records always map
// to TierLegacy; v2 records return their signed tier (empty if malformed).
func RecordTier(rec Record) Tier {
	switch SchemaVersion(rec) {
	case 0, 1:
		return TierLegacy
	case 2:
		t := Tier(strings.ToLower(strings.TrimSpace(string(rec.Tier))))
		if IsSignedV2Tier(t) {
			return t
		}
		return ""
	default:
		return ""
	}
}

func normalizeEnvDigests(in []EnvDigest) ([]EnvDigest, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("attestation: v2 environment_digest must be non-empty")
	}
	out := make([]EnvDigest, len(in))
	for i, d := range in {
		kind := strings.ToLower(strings.TrimSpace(d.Kind))
		name := strings.TrimSpace(d.Name)
		digest := strings.ToLower(strings.TrimSpace(d.Digest))
		if !ValidEnvDigestKind(kind) {
			return nil, fmt.Errorf("attestation: invalid environment_digest kind %q", d.Kind)
		}
		if !sha256DigestRe.MatchString(digest) {
			return nil, fmt.Errorf("attestation: invalid environment_digest digest %q", d.Digest)
		}
		out[i] = EnvDigest{Kind: kind, Name: name, Digest: digest}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Digest < out[j].Digest
	})
	return out, nil
}

// CanonicalJSON returns the deterministic JSON of the signed fields.
func CanonicalJSON(p Payload) ([]byte, error) {
	p.RequirementID = strings.TrimSpace(p.RequirementID)
	p.CommitSHA = strings.ToLower(strings.TrimSpace(p.CommitSHA))
	p.Command = strings.TrimSpace(p.Command)
	p.OutputHash = strings.ToLower(strings.TrimSpace(p.OutputHash))
	p.RepoID = strings.ToLower(strings.TrimSpace(p.RepoID))
	p.ProjectDir = strings.TrimSpace(p.ProjectDir) // case-sensitive: it is a path
	p.Schema = strings.TrimSpace(p.Schema)
	if p.RequirementID == "" || p.CommitSHA == "" || p.Command == "" || p.OutputHash == "" {
		return nil, fmt.Errorf("attestation: incomplete payload")
	}
	if p.Schema == SchemaV2 {
		p.Tier = Tier(strings.ToLower(strings.TrimSpace(string(p.Tier))))
		if !IsSignedV2Tier(p.Tier) {
			return nil, fmt.Errorf("attestation: invalid v2 tier %q", p.Tier)
		}
		p.KeyID = strings.TrimSpace(p.KeyID)
		if !keyIDRe.MatchString(p.KeyID) {
			return nil, fmt.Errorf("attestation: invalid v2 key_id %q", p.KeyID)
		}
		digests, err := normalizeEnvDigests(p.EnvironmentDigest)
		if err != nil {
			return nil, err
		}
		p.EnvironmentDigest = digests
	} else {
		if p.Tier != "" || p.KeyID != "" || len(p.EnvironmentDigest) > 0 {
			return nil, fmt.Errorf("attestation: v2 fields require schema %q", SchemaV2)
		}
	}
	return json.Marshal(p)
}

// HashOutput returns the lowercase hex SHA-256 of output.
func HashOutput(output []byte) string {
	sum := sha256.Sum256(output)
	return hex.EncodeToString(sum[:])
}

// Sign returns a v1 Record whose signature covers requirement id, commit SHA,
// configured command, and output hash (REQ-MONO-069a AC1).
func Sign(priv ed25519.PrivateKey, p Payload) (*Record, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errInvalidKey
	}
	p.Schema = SchemaV1 // v1 signer stamps SchemaV1
	p.Tier = ""
	p.KeyID = ""
	p.EnvironmentDigest = nil
	body, err := CanonicalJSON(p)
	if err != nil {
		return nil, err
	}
	sig := ed25519.Sign(priv, body)
	return &Record{
		RequirementID: strings.TrimSpace(p.RequirementID),
		CommitSHA:     strings.ToLower(strings.TrimSpace(p.CommitSHA)),
		Command:       strings.TrimSpace(p.Command),
		OutputHash:    strings.ToLower(strings.TrimSpace(p.OutputHash)),
		Signature:     base64.StdEncoding.EncodeToString(sig),
		RepoID:        strings.ToLower(strings.TrimSpace(p.RepoID)),
		ProjectDir:    strings.TrimSpace(p.ProjectDir),
		Schema:        p.Schema,
	}, nil
}

// SignV2 returns a rtmx.attestation/v2 Record covering tier, key_id, and
// sorted typed environment_digest entries (REQ-MONO-077d).
func SignV2(priv ed25519.PrivateKey, p Payload) (*Record, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errInvalidKey
	}
	p.Schema = SchemaV2
	if strings.TrimSpace(p.KeyID) == "" {
		p.KeyID = KeyID(priv.Public().(ed25519.PublicKey))
	}
	digests, err := normalizeEnvDigests(p.EnvironmentDigest)
	if err != nil {
		return nil, err
	}
	p.EnvironmentDigest = digests
	body, err := CanonicalJSON(p)
	if err != nil {
		return nil, err
	}
	sig := ed25519.Sign(priv, body)
	return &Record{
		RequirementID:     strings.TrimSpace(p.RequirementID),
		CommitSHA:         strings.ToLower(strings.TrimSpace(p.CommitSHA)),
		Command:           strings.TrimSpace(p.Command),
		OutputHash:        strings.ToLower(strings.TrimSpace(p.OutputHash)),
		Signature:         base64.StdEncoding.EncodeToString(sig),
		RepoID:            strings.ToLower(strings.TrimSpace(p.RepoID)),
		ProjectDir:        strings.TrimSpace(p.ProjectDir),
		Schema:            SchemaV2,
		Tier:              Tier(strings.ToLower(strings.TrimSpace(string(p.Tier)))),
		KeyID:             strings.TrimSpace(p.KeyID),
		EnvironmentDigest: digests,
	}, nil
}

// RevisionEvent is the forge revision metadata used to pin a verify run
// (REQ-MONO-066e). Only CommitSHA is required for binding.
type RevisionEvent struct {
	Forge     string
	Ref       string
	CommitSHA string
	Paths     []string
}

// SignForRevision signs a verify run bound to the commit SHA named by the
// revision event, even when local HEAD differs (REQ-MONO-066e).
func SignForRevision(priv ed25519.PrivateKey, requirementID, command, outputHash string, event RevisionEvent) (*Record, error) {
	return Sign(priv, Payload{
		RequirementID: requirementID,
		CommitSHA:     event.CommitSHA,
		Command:       command,
		OutputHash:    outputHash,
	})
}

// Verify checks the signature with the public key only (supports v0, v1, v2).
func Verify(pub ed25519.PublicKey, rec Record) error {
	if len(pub) != ed25519.PublicKeySize {
		return errInvalidKey
	}
	if SchemaVersion(rec) < 0 {
		return fmt.Errorf("%w (schema %q)", ErrUnsupportedSchema, rec.Schema)
	}
	return verifyPayload(pub, rec)
}

// VerifyV1Only models a 2.1.x reader that understands only v0 and v1 records;
// any schema >= v2 is refused with ErrUnsupportedSchema (REQ-MONO-077d AC4).
func VerifyV1Only(pub ed25519.PublicKey, rec Record) error {
	if len(pub) != ed25519.PublicKeySize {
		return errInvalidKey
	}
	if rec.Schema != "" && rec.Schema != SchemaV1 {
		return fmt.Errorf("%w (schema %q)", ErrUnsupportedSchema, rec.Schema)
	}
	return verifyPayload(pub, rec)
}

func verifyPayload(pub ed25519.PublicKey, rec Record) error {
	sig, err := base64.StdEncoding.DecodeString(rec.Signature)
	if err != nil {
		return fmt.Errorf("attestation: decode signature: %w", err)
	}
	body, err := CanonicalJSON(Payload{
		RequirementID:     rec.RequirementID,
		CommitSHA:         rec.CommitSHA,
		Command:           rec.Command,
		OutputHash:        rec.OutputHash,
		RepoID:            rec.RepoID,
		ProjectDir:        rec.ProjectDir,
		Schema:            rec.Schema,
		Tier:              rec.Tier,
		KeyID:             rec.KeyID,
		EnvironmentDigest: rec.EnvironmentDigest,
	})
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, body, sig) {
		return errVerify
	}
	return nil
}
