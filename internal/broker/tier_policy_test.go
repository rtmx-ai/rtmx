package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestPolicyCannotBeLoosenedAndExpectedCommandIsKeyScoped(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077e")
	rtmx.Req(t, "REQ-GO-104")

	e := newEvalEnv(t)
	localPub := e.priv.Public().(ed25519.PublicKey)
	ciPub, ciPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	// Local machine registry pins "make local-test".
	if err := e.reg.Register(e.repoID, []string{"make", "local-test"}); err != nil {
		t.Fatal(err)
	}

	saveV2 := func(reqID string, priv ed25519.PrivateKey, tier attestation.Tier, cmd string) {
		t.Helper()
		rec, err := attestation.SignV2(priv, attestation.Payload{
			RequirementID: reqID,
			CommitSHA:     e.sha,
			Command:       cmd,
			OutputHash:    attestation.HashOutput([]byte("ok")),
			RepoID:        e.repoID,
			Tier:          tier,
			EnvironmentDigest: []attestation.EnvDigest{
				{Kind: "argv", Digest: attestation.HashArgv([]string{cmd})},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := e.store.Save(*rec); err != nil {
			t.Fatal(err)
		}
	}

	saveV2("REQ-DEV-001", e.priv, attestation.TierLocalDev, "make local-test")
	saveV2("REQ-ISO-001", e.priv, attestation.TierLocalIsolated, "make local-test")
	saveV2("REQ-LOCAL-MISMATCH", e.priv, attestation.TierLocalIsolated, "make other-local")
	// AC4: CI runs a different wrapper command than the developer laptop's registry.
	saveV2("REQ-CI-001", ciPriv, attestation.TierCI, "ci-runner --pytest -q")

	policy := &Policy{
		Schema:        PolicySchemaV1,
		AcceptedTiers: DefaultAcceptedTiers(), // ci, local-container, local-isolated (no local-dev, no legacy)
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
		},
	}

	db := dbWith(t, map[string]database.Status{
		"REQ-DEV-001":        database.StatusComplete,
		"REQ-ISO-001":        database.StatusComplete,
		"REQ-LOCAL-MISMATCH": database.StatusComplete,
		"REQ-CI-001":         database.StatusComplete,
	})

	// AC1 + AC2 + AC4 + AC5: Attempting to loosen accepted_tiers via rtmx.yaml/CLI
	// (adding local-dev and legacy) emits warnings and does NOT grant COMPLETE.
	ev := Evaluator{
		ProjectDir:     e.repo,
		Store:          e.store,
		RegistryDir:    e.reg.Dir,
		CatalogDir:     t.TempDir(),
		Policy:         policy,
		Mode:           ModeRequired,
		RequestedTiers: []attestation.Tier{attestation.TierLocalDev, attestation.TierLegacy, attestation.TierLocalIsolated, attestation.TierCI},
	}
	got, sum := ev.Evaluate(db)
	if len(sum.PolicyWarnings) < 2 {
		t.Fatalf("expected warnings for attempted loosening of local-dev and legacy, got: %v", sum.PolicyWarnings)
	}
	if got["REQ-DEV-001"].Reason != ReasonTierNotAccepted || got["REQ-DEV-001"].Effective != database.StatusPartial {
		t.Fatalf("local-dev record must be rejected when admin policy excludes it: %+v", got["REQ-DEV-001"])
	}
	if got["REQ-ISO-001"].Reason != "" || got["REQ-ISO-001"].Effective != database.StatusComplete {
		t.Fatalf("local-isolated record should verify: %+v", got["REQ-ISO-001"])
	}
	if got["REQ-LOCAL-MISMATCH"].Reason != ReasonCommandMismatch {
		t.Fatalf("local-key command mismatch = %+v, want ReasonCommandMismatch", got["REQ-LOCAL-MISMATCH"])
	}
	if got["REQ-CI-001"].Reason != "" || got["REQ-CI-001"].Effective != database.StatusComplete {
		t.Fatalf("CI record with different wrapper command should verify (expectedCommand is key-scoped): %+v", got["REQ-CI-001"])
	}
	if sum.ByTier[attestation.TierCI] != 1 || sum.ByTier[attestation.TierLocalIsolated] != 1 {
		t.Fatalf("ByTier = %+v, want ci=1 local-isolated=1", sum.ByTier)
	}

	// Tightening via RequestedTiers IS allowed: requiring ci only rejects local-isolated.
	evTight := ev
	evTight.RequestedTiers = []attestation.Tier{attestation.TierCI}
	gotTight, sumTight := evTight.Evaluate(db)
	if len(sumTight.PolicyWarnings) != 0 {
		t.Fatalf("tightening should not warn: %v", sumTight.PolicyWarnings)
	}
	if gotTight["REQ-ISO-001"].Reason != ReasonTierNotAccepted || gotTight["REQ-CI-001"].Reason != "" {
		t.Fatalf("tightening failed: iso=%+v ci=%+v", gotTight["REQ-ISO-001"], gotTight["REQ-CI-001"])
	}

	// AC3: A developer-writable machine policy file fails TrustPolicy and is refused.
	if runtime.GOOS != "windows" {
		badDir := t.TempDir()
		badPolicy := filepath.Join(badDir, "policy.json")
		if err := WritePolicy(badPolicy, policy); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(badPolicy, 0o666); err != nil {
			t.Fatal(err)
		}
		evBad := Evaluator{
			ProjectDir:  e.repo,
			Store:       e.store,
			RegistryDir: e.reg.Dir,
			CatalogDir:  t.TempDir(),
			PolicyPath:  badPolicy,
			Mode:        ModeRequired,
		}
		gotBad, _ := evBad.Evaluate(db)
		if gotBad["REQ-CI-001"].Reason != ReasonUntrustedPolicy || gotBad["REQ-CI-001"].Effective != database.StatusPartial {
			t.Fatalf("writable machine policy file = %+v, want ReasonUntrustedPolicy + PARTIAL", gotBad["REQ-CI-001"])
		}
	}
}
