package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestKeyringEnforcesPerKeyTierCeilingAndRevocation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077k")
	rtmx.Req(t, "REQ-GO-102")

	e := newEvalEnv(t)
	localPub := e.priv.Public().(ed25519.PublicKey)
	ciPub, ciPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	revokedPub, revokedPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, unknownPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	policy := &Policy{
		Schema:        PolicySchemaV1,
		AcceptedTiers: DefaultAcceptedTiers(),
		Keys: []KeyEntry{
			{
				KeyID:     attestation.KeyID(localPub),
				PublicKey: base64.StdEncoding.EncodeToString(localPub),
				MaxTier:   attestation.TierLocalContainer,
				Status:    KeyStatusActive,
				Scope:     KeyScopeLocal,
			},
			{
				KeyID:     attestation.KeyID(ciPub),
				PublicKey: base64.StdEncoding.EncodeToString(ciPub),
				MaxTier:   attestation.TierCI,
				Status:    KeyStatusActive,
				Scope:     KeyScopeCI,
			},
			{
				KeyID:     attestation.KeyID(revokedPub),
				PublicKey: base64.StdEncoding.EncodeToString(revokedPub),
				MaxTier:   attestation.TierLocalIsolated,
				Status:    KeyStatusRevoked,
				Scope:     KeyScopeLocal,
			},
		},
	}

	saveV2 := func(reqID string, priv ed25519.PrivateKey, tier attestation.Tier) {
		t.Helper()
		rec, err := attestation.SignV2(priv, attestation.Payload{
			RequirementID: reqID,
			CommitSHA:     e.sha,
			Command:       "make test",
			OutputHash:    attestation.HashOutput([]byte("ok")),
			RepoID:        e.repoID,
			Tier:          tier,
			EnvironmentDigest: []attestation.EnvDigest{
				{Kind: "argv", Digest: attestation.HashArgv([]string{"make", "test"})},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.store.Save(*rec); err != nil {
			t.Fatal(err)
		}
	}

	// AC1: Local key claiming tier: ci MUST be rejected; CI key claiming ci passes.
	saveV2("REQ-FORGE-CI", e.priv, attestation.TierCI)
	saveV2("REQ-REAL-CI", ciPriv, attestation.TierCI)
	saveV2("REQ-LOCAL-ISO", e.priv, attestation.TierLocalIsolated)
	// AC2: Revoked key rejected; unknown key rejected.
	saveV2("REQ-REVOKED", revokedPriv, attestation.TierLocalIsolated)
	saveV2("REQ-UNKNOWN", unknownPriv, attestation.TierLocalIsolated)

	// AC4: Verify policy round-trips through disk (machine policy file) as well as in-memory org policy.
	polPath := filepath.Join(t.TempDir(), "policy.json")
	if err := WritePolicy(polPath, policy); err != nil {
		t.Fatal(err)
	}

	db := dbWith(t, map[string]database.Status{
		"REQ-FORGE-CI":  database.StatusComplete,
		"REQ-REAL-CI":   database.StatusComplete,
		"REQ-LOCAL-ISO": database.StatusComplete,
		"REQ-REVOKED":   database.StatusComplete,
		"REQ-UNKNOWN":   database.StatusComplete,
	})

	for name, ev := range map[string]Evaluator{
		"in-memory org policy": {
			ProjectDir:  e.repo,
			Store:       e.store,
			RegistryDir: e.reg.Dir,
			CatalogDir:  t.TempDir(),
			Policy:      policy,
			Mode:        ModeRequired,
		},
		"machine policy file": {
			ProjectDir:  e.repo,
			Store:       e.store,
			RegistryDir: e.reg.Dir,
			CatalogDir:  t.TempDir(),
			PolicyPath:  polPath,
			Mode:        ModeRequired,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, sum := ev.Evaluate(db)
			if got["REQ-FORGE-CI"].Reason != ReasonTierExceedsKeyCeiling || got["REQ-FORGE-CI"].Effective != database.StatusPartial {
				t.Fatalf("forged ci record = %+v, want ReasonTierExceedsKeyCeiling + PARTIAL", got["REQ-FORGE-CI"])
			}
			if got["REQ-REAL-CI"].Reason != "" || got["REQ-REAL-CI"].Effective != database.StatusComplete {
				t.Fatalf("authorized ci record = %+v, want attested COMPLETE", got["REQ-REAL-CI"])
			}
			if got["REQ-LOCAL-ISO"].Reason != "" || got["REQ-LOCAL-ISO"].Effective != database.StatusComplete {
				t.Fatalf("local-isolated record = %+v, want attested COMPLETE", got["REQ-LOCAL-ISO"])
			}
			if got["REQ-REVOKED"].Reason != ReasonKeyRevoked || got["REQ-REVOKED"].Effective != database.StatusPartial {
				t.Fatalf("revoked key record = %+v, want ReasonKeyRevoked + PARTIAL", got["REQ-REVOKED"])
			}
			if got["REQ-UNKNOWN"].Reason != ReasonUnknownKey || got["REQ-UNKNOWN"].Effective != database.StatusPartial {
				t.Fatalf("unknown key record = %+v, want ReasonUnknownKey + PARTIAL", got["REQ-UNKNOWN"])
			}
			if sum.Attested != 2 || sum.ByTier[attestation.TierCI] != 1 || sum.ByTier[attestation.TierLocalIsolated] != 1 {
				t.Fatalf("summary = %+v, want Attested=2 (ci=1, local-isolated=1)", sum)
			}
		})
	}
}
