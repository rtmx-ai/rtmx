package broker

import (
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestLegacyRecordsRankBelowAllTiersAndPre076KeyRotates(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077l")
	rtmx.Req(t, "REQ-GO-103")

	// Verify strict total order: legacy < local-dev < local-isolated < local-container < ci.
	order := []attestation.Tier{
		attestation.TierLegacy,
		attestation.TierLocalDev,
		attestation.TierLocalIsolated,
		attestation.TierLocalContainer,
		attestation.TierCI,
	}
	for i := 1; i < len(order); i++ {
		lo, ok1 := attestation.TierRank(order[i-1])
		hi, ok2 := attestation.TierRank(order[i])
		if !ok1 || !ok2 || lo >= hi {
			t.Fatalf("tier order broken: %s(%d) vs %s(%d)", order[i-1], lo, order[i], hi)
		}
	}

	e := newEvalEnv(t)
	// Write a v0 record (no schema marker) and a v1 record (rtmx.attestation/v1).
	e.signRaw(t, "REQ-V0-001", "")
	v1Rec, err := attestation.Sign(e.priv, attestation.Payload{
		RequirementID: "REQ-V1-001",
		CommitSHA:     e.sha,
		Command:       "make test",
		OutputHash:    attestation.HashOutput([]byte("ok")),
		RepoID:        e.repoID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Save(*v1Rec); err != nil {
		t.Fatal(err)
	}

	db := dbWith(t, map[string]database.Status{
		"REQ-V0-001": database.StatusComplete,
		"REQ-V1-001": database.StatusComplete,
	})

	// AC1: In advisory mode, v0 and v1 report as tier legacy without demoting CSV COMPLETE.
	gotAdv, _ := e.evaluator(ModeAdvisory).Evaluate(db)
	for _, id := range []string{"REQ-V0-001", "REQ-V1-001"} {
		if gotAdv[id].Tier != attestation.TierLegacy {
			t.Errorf("%s advisory tier = %q, want %q", id, gotAdv[id].Tier, attestation.TierLegacy)
		}
		if gotAdv[id].Effective != database.StatusComplete {
			t.Errorf("%s advisory effective = %q, want COMPLETE", id, gotAdv[id].Effective)
		}
	}

	// AC2: Under default required mode, v0 and v1 records do NOT satisfy COMPLETE.
	gotReq, sumReq := e.evaluator(ModeRequired).Evaluate(db)
	if sumReq.Attested != 0 {
		t.Fatalf("legacy records counted in default required mode: %+v", sumReq)
	}
	for _, id := range []string{"REQ-V0-001", "REQ-V1-001"} {
		if gotReq[id].Reason != ReasonLegacyTier || gotReq[id].Effective != database.StatusPartial {
			t.Fatalf("%s required = %+v, want ReasonLegacyTier + PARTIAL", id, gotReq[id])
		}
	}

	// AC3: Rotating and revoking a pre-076 key marks old records as ReasonKeyRevoked.
	keyDir := t.TempDir()
	keyPath := filepath.Join(keyDir, "verify.key")
	pubPath := PublicKeyPath(keyPath)
	policyPath := filepath.Join(keyDir, "policy.json")
	// Seed pre-076 keypair (e.priv).
	if err := WritePublicKey(pubPath, e.priv); err != nil {
		t.Fatal(err)
	}
	oldID, newID, err := RotateKeyRevoke(keyPath, pubPath, policyPath)
	if err != nil {
		t.Fatalf("RotateKey failed: %v", err)
	}
	if oldID == "" || newID == "" || oldID == newID {
		t.Fatalf("unexpected rotation IDs: old=%q new=%q", oldID, newID)
	}

	// Even if admin policy explicitly allows legacy, records signed by the
	// rotated-out pre-076 key MUST report ReasonKeyRevoked.
	pol, err := LoadPolicy(policyPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	pol.AcceptedTiers = append(DefaultAcceptedTiers(), attestation.TierLegacy)
	evAfterRotate := Evaluator{
		ProjectDir:  e.repo,
		Store:       e.store,
		RegistryDir: e.reg.Dir,
		CatalogDir:  t.TempDir(),
		Policy:      pol,
		Mode:        ModeRequired,
	}
	gotRot, _ := evAfterRotate.Evaluate(db)
	if gotRot["REQ-V1-001"].Reason != ReasonKeyRevoked || gotRot["REQ-V1-001"].Effective != database.StatusPartial {
		t.Fatalf("pre-076 v1 record after rotation = %+v, want ReasonKeyRevoked + PARTIAL", gotRot["REQ-V1-001"])
	}
}
