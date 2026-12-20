package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/attestation"
)

// PolicySchemaV1 is the schema marker for the administrator-controlled
// trust-root keyring and accepted_tiers policy file (REQ-MONO-077k, REQ-MONO-077e).
const PolicySchemaV1 = "rtmx.keyring/v1"

// EnvVerifierPolicy overrides the path to the machine policy/keyring file
// (primarily for CI and tests).
const EnvVerifierPolicy = "RTMX_VERIFIER_POLICY"

// ErrUntrustedPolicy indicates the machine policy file failed TrustPolicy or
// permissions checks and must not be trusted.
var ErrUntrustedPolicy = errors.New("broker: machine policy file is not trustworthy")

// Key scopes distinguish the local machine daemon key (checked against the
// local machine's registry expectedCommand) from org/CI trust roots
// (REQ-MONO-077e AC4).
const (
	KeyScopeLocal = "local"
	KeyScopeOrg   = "org"
	KeyScopeCI    = "ci"
)

// Key status values in the trust-root keyring (REQ-MONO-077k, REQ-MONO-077l).
const (
	KeyStatusActive   = "active"
	KeyStatusRevoked  = "revoked"
	KeyStatusRetained = "retained"
)

// DefaultPolicyPath is the root-owned machine policy and trust-root keyring.
func DefaultPolicyPath() string {
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\RTMX\policy.json`
	}
	return "/etc/rtmx/policy.json"
}

// DefaultAcceptedTiers returns the default tiers accepted in required mode.
// Both local-dev and legacy are excluded by default (REQ-MONO-077e, REQ-MONO-077l).
func DefaultAcceptedTiers() []attestation.Tier {
	return []attestation.Tier{
		attestation.TierCI,
		attestation.TierLocalContainer,
		attestation.TierLocalIsolated,
	}
}

// KeyEntry binds one key_id to its public key, maximum authorized tier,
// active/revoked status, and scope (REQ-MONO-077k).
type KeyEntry struct {
	KeyID     string           `json:"key_id"`
	PublicKey string           `json:"public_key"`
	MaxTier   attestation.Tier `json:"max_tier"`
	Status    string           `json:"status"`
	Scope     string           `json:"scope,omitempty"`
	Note      string           `json:"note,omitempty"`

	pub ed25519.PublicKey
}

// Policy is the administrator- or organization-controlled trust-root keyring
// and accepted_tiers policy (REQ-MONO-077k, REQ-MONO-077e).
type Policy struct {
	Schema        string             `json:"schema"`
	AcceptedTiers []attestation.Tier `json:"accepted_tiers,omitempty"`
	Keys          []KeyEntry         `json:"keys"`

	byID map[string]*KeyEntry
}

// Compile validates every key entry and indexes keys by key_id.
func (p *Policy) Compile() error {
	if p == nil {
		return fmt.Errorf("broker: nil policy")
	}
	if p.Schema != "" && p.Schema != PolicySchemaV1 {
		return fmt.Errorf("broker: unsupported policy schema %q (want %q)", p.Schema, PolicySchemaV1)
	}
	for _, t := range p.AcceptedTiers {
		if _, ok := attestation.TierRank(t); !ok {
			return fmt.Errorf("broker: unknown tier %q in policy accepted_tiers", t)
		}
	}
	p.byID = make(map[string]*KeyEntry, len(p.Keys))
	for i := range p.Keys {
		k := &p.Keys[i]
		k.KeyID = strings.TrimSpace(k.KeyID)
		if k.KeyID == "" {
			return fmt.Errorf("broker: policy key entry %d has empty key_id", i)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(k.PublicKey))
		if err != nil || len(raw) != ed25519.PublicKeySize {
			return fmt.Errorf("broker: policy key %q has invalid public_key", k.KeyID)
		}
		k.pub = ed25519.PublicKey(raw)
		if k.MaxTier == "" {
			k.MaxTier = attestation.TierLocalContainer
		}
		if !attestation.IsSignedV2Tier(k.MaxTier) {
			return fmt.Errorf("broker: policy key %q has invalid max_tier %q", k.KeyID, k.MaxTier)
		}
		k.Status = strings.ToLower(strings.TrimSpace(k.Status))
		if k.Status == "" {
			k.Status = KeyStatusActive
		}
		if k.Status != KeyStatusActive && k.Status != KeyStatusRevoked && k.Status != KeyStatusRetained {
			return fmt.Errorf("broker: policy key %q has invalid status %q", k.KeyID, k.Status)
		}
		k.Scope = strings.ToLower(strings.TrimSpace(k.Scope))
		if k.Scope == "" {
			k.Scope = KeyScopeOrg
		}
		p.byID[k.KeyID] = k
	}
	return nil
}

// LookupKey returns the keyring entry for keyID, or nil if unknown.
func (p *Policy) LookupKey(keyID string) *KeyEntry {
	if p == nil {
		return nil
	}
	if p.byID == nil {
		_ = p.Compile()
	}
	return p.byID[strings.TrimSpace(keyID)]
}

// EffectiveAdminTiers returns the policy's accepted_tiers or DefaultAcceptedTiers().
func (p *Policy) EffectiveAdminTiers() []attestation.Tier {
	if p == nil || len(p.AcceptedTiers) == 0 {
		return DefaultAcceptedTiers()
	}
	return p.AcceptedTiers
}

// SingleKeyPolicy synthesizes a machine-local keyring from a single verify.pub
// file (capped at local-container, scope=local, default accepted_tiers).
func SingleKeyPolicy(pub ed25519.PublicKey) *Policy {
	p := &Policy{
		Schema:        PolicySchemaV1,
		AcceptedTiers: DefaultAcceptedTiers(),
		Keys: []KeyEntry{
			{
				KeyID:     attestation.KeyID(pub),
				PublicKey: base64.StdEncoding.EncodeToString(pub),
				MaxTier:   attestation.TierLocalContainer,
				Status:    KeyStatusActive,
				Scope:     KeyScopeLocal,
			},
		},
	}
	_ = p.Compile()
	return p
}

// LoadPolicy reads and validates a machine policy file, refusing any file or
// directory that is group- or world-writable or fails TrustPolicy (REQ-MONO-077e AC3).
func LoadPolicy(path string, trust *TrustPolicy) (*Policy, error) {
	if err := checkAdminDir("policy", filepath.Dir(path), trust); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrUntrustedPolicy, err)
	}
	if err := checkAdminFile("policy", path, trust); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %v", ErrUntrustedPolicy, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("broker: parse policy %s: %w", path, err)
	}
	if err := p.Compile(); err != nil {
		return nil, err
	}
	return &p, nil
}

// WritePolicy writes a policy file atomically with mode 0644.
func WritePolicy(path string, p *Policy) error {
	if p.Schema == "" {
		p.Schema = PolicySchemaV1
	}
	if err := p.Compile(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeAdminFile(dir, path, append(body, '\n'))
}

// ResolveAcceptedTiers computes the effective accepted tier set. Neither
// repository configuration (rtmx.yaml) nor CLI flags may loosen adminAllowed;
// any requested tier outside adminAllowed is ignored with a warning, while
// tiers inside adminAllowed may narrow the set (REQ-MONO-077e AC1).
func ResolveAcceptedTiers(adminAllowed, requested []attestation.Tier) (map[attestation.Tier]bool, []string) {
	if len(adminAllowed) == 0 {
		adminAllowed = DefaultAcceptedTiers()
	}
	base := make(map[attestation.Tier]bool, len(adminAllowed))
	for _, t := range adminAllowed {
		norm := attestation.Tier(strings.ToLower(strings.TrimSpace(string(t))))
		if _, ok := attestation.TierRank(norm); ok {
			base[norm] = true
		}
	}
	if len(requested) == 0 {
		return base, nil
	}

	narrowed := make(map[attestation.Tier]bool, len(base))
	var warnings []string
	var validRequested int
	for _, t := range requested {
		norm := attestation.Tier(strings.ToLower(strings.TrimSpace(string(t))))
		if norm == "" {
			continue
		}
		if _, ok := attestation.TierRank(norm); !ok {
			warnings = append(warnings, fmt.Sprintf("unknown tier %q in requested accepted_tiers ignored", t))
			continue
		}
		if !base[norm] {
			warnings = append(warnings, fmt.Sprintf("requested tier %q exceeds administrator accepted_tiers policy and was ignored (cannot loosen policy)", norm))
			continue
		}
		narrowed[norm] = true
		validRequested++
	}
	// If every requested tier was disallowed (an attempted pure downgrade), keep
	// the intersection empty only if they didn't include any allowed tier; wait:
	// keeping base when validRequested == 0 ensures a repo trying to add ONLY
	// local-dev does not accidentally accept local-dev, AND also still enforces
	// admin policy cleanly. Returning narrowed (empty or subset) fails closed!
	// Even safer: if a repo asks for ["local-dev"], narrowed is empty (or base
	// excludes local-dev either way). Wait: what if a repo has `accepted_tiers: [local-dev, local-isolated]`?
	// Then `local-dev` is ignored with a warning and `narrowed` = `{local-isolated}`!
	// What if a repo asks ONLY for `["local-dev"]`? Ignoring `local-dev` leaves
	// no allowed override, so keeping `base` (which excludes `local-dev`) avoids
	// accidentally locking out valid `ci` records while still rejecting `local-dev`!
	if validRequested == 0 {
		return base, warnings
	}
	return narrowed, warnings
}

// RotateKey rotates the local daemon signing key at keyPath/pubPath and updates
// policyPath so the previous public key is marked revoked and the new key is
// registered as active (scope=local, max_tier=local-container) (REQ-MONO-077l AC3).
// RetainedPublicKeyPath is where rotation stores the previous public key so
// prior attestations can still verify (REQ-MONO-071h).
func RetainedPublicKeyPath(keyPath, keyID string) string {
	safe := strings.ReplaceAll(keyID, ":", "-")
	return filepath.Join(filepath.Dir(keyPath), "retained", safe+".pub")
}

func RotateKey(keyPath, pubPath, policyPath string) (oldKeyID, newKeyID string, err error) {
	return rotateKey(keyPath, pubPath, policyPath, false)
}

// RotateKeyRevoke rotates the daemon key and marks the previous key revoked
// (REQ-MONO-077l pre-076 compromise workflow).
func RotateKeyRevoke(keyPath, pubPath, policyPath string) (oldKeyID, newKeyID string, err error) {
	return rotateKey(keyPath, pubPath, policyPath, true)
}

func rotateKey(keyPath, pubPath, policyPath string, revokeOld bool) (oldKeyID, newKeyID string, err error) {
	if pubPath == "" {
		pubPath = PublicKeyPath(keyPath)
	}
	if policyPath == "" {
		policyPath = DefaultPolicyPath()
	}

	var oldPub ed25519.PublicKey
	if existing, rerr := LoadPublicKey(pubPath); rerr == nil {
		oldPub = existing
		oldKeyID = attestation.KeyID(oldPub)
	} else if existingPriv, kerr := LoadKey(keyPath); kerr == nil {
		oldPub = existingPriv.Public().(ed25519.PublicKey)
		oldKeyID = attestation.KeyID(oldPub)
	}

	newPub, newPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("broker: generate rotated key: %w", err)
	}
	newKeyID = attestation.KeyID(newPub)

	if err := os.MkdirAll(filepath.Dir(keyPath), 0o755); err != nil {
		return "", "", err
	}
	tmpKey, err := os.CreateTemp(filepath.Dir(keyPath), ".verify-key-*")
	if err != nil {
		return "", "", err
	}
	tmpKeyName := tmpKey.Name()
	if err := tmpKey.Chmod(0o600); err != nil {
		_ = tmpKey.Close()
		_ = os.Remove(tmpKeyName)
		return "", "", err
	}
	if _, err := tmpKey.Write(newPriv); err != nil {
		_ = tmpKey.Close()
		_ = os.Remove(tmpKeyName)
		return "", "", err
	}
	if err := tmpKey.Close(); err != nil {
		_ = os.Remove(tmpKeyName)
		return "", "", err
	}
	if err := os.Rename(tmpKeyName, keyPath); err != nil {
		_ = os.Remove(tmpKeyName)
		return "", "", err
	}
	if err := WritePublicKey(pubPath, newPriv); err != nil {
		return "", "", err
	}
	if oldKeyID != "" && oldPub != nil {
		if err := writeRetainedPublicKey(RetainedPublicKeyPath(keyPath, oldKeyID), oldPub); err != nil {
			return "", "", err
		}
	}

	var pol *Policy
	if existing, perr := LoadPolicy(policyPath, nil); perr == nil {
		pol = existing
	} else if errors.Is(perr, os.ErrNotExist) {
		pol = &Policy{
			Schema:        PolicySchemaV1,
			AcceptedTiers: DefaultAcceptedTiers(),
		}
	} else {
		return "", "", perr
	}

	if oldKeyID != "" && oldPub != nil {
		status := KeyStatusRetained
		note := "rotated out (retained for prior attestations)"
		if revokeOld {
			status = KeyStatusRevoked
			note = "rotated out (revoked)"
		}
		found := false
		for i := range pol.Keys {
			if pol.Keys[i].KeyID == oldKeyID {
				pol.Keys[i].Status = status
				pol.Keys[i].Note = note
				found = true
				break
			}
		}
		if !found {
			pol.Keys = append(pol.Keys, KeyEntry{
				KeyID:     oldKeyID,
				PublicKey: base64.StdEncoding.EncodeToString(oldPub),
				MaxTier:   attestation.TierLocalContainer,
				Status:    status,
				Scope:     KeyScopeLocal,
				Note:      note,
			})
		}
	}

	pol.Keys = append(pol.Keys, KeyEntry{
		KeyID:     newKeyID,
		PublicKey: base64.StdEncoding.EncodeToString(newPub),
		MaxTier:   attestation.TierLocalContainer,
		Status:    KeyStatusActive,
		Scope:     KeyScopeLocal,
		Note:      "active local verifier daemon key",
	})

	if err := WritePolicy(policyPath, pol); err != nil {
		return "", "", err
	}
	return oldKeyID, newKeyID, nil
}
