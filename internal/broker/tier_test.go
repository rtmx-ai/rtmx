package broker

import (
	"crypto/ed25519"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestTierIsPartOfSignedBytes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-074d") // AC1: tier is part of the signed bytes

	e := newEvalEnv(t)
	e.sign(t, "REQ-TIER-001", nil)
	rec, err := e.store.Load("REQ-TIER-001")
	if err != nil || rec == nil {
		t.Fatalf("load signed record: rec=%v err=%v", rec, err)
	}
	if rec.Tier != attestation.TierLocalIsolated {
		t.Fatalf("signed tier = %q, want %q", rec.Tier, attestation.TierLocalIsolated)
	}
	pub := e.priv.Public().(ed25519.PublicKey)
	if err := attestation.Verify(pub, *rec); err != nil {
		t.Fatalf("valid v2 record failed Verify: %v", err)
	}

	tampered := *rec
	tampered.Tier = attestation.TierCI
	if err := attestation.Verify(pub, tampered); err == nil {
		t.Fatal("tampered tier verified; tier must be inside the signed payload")
	}
	stripped := *rec
	stripped.Tier = ""
	if err := attestation.Verify(pub, stripped); err == nil {
		t.Fatal("stripped tier verified; tier must be inside the signed payload")
	}
}

func TestRequiredModeAcceptsOnlyNamedTiers(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-074d") // AC2: required mode with accepted tiers demotes other tiers

	e := newEvalEnv(t)
	e.sign(t, "REQ-LOCAL-001", nil)
	db := dbWith(t, map[string]database.Status{
		"REQ-LOCAL-001": database.StatusComplete,
	})

	// Default required mode accepts local-isolated.
	evDefault := e.evaluator(ModeRequired)
	gotDefault, _ := evDefault.Evaluate(db)
	if gotDefault["REQ-LOCAL-001"].Reason != "" || gotDefault["REQ-LOCAL-001"].Effective != database.StatusComplete {
		t.Fatalf("default required mode rejected local-isolated: %+v", gotDefault["REQ-LOCAL-001"])
	}

	// Naming only the ci tier demotes a broker-local (local-isolated) row.
	evNamed := e.evaluator(ModeRequired)
	evNamed.RequestedTiers = []attestation.Tier{attestation.TierCI}
	gotNamed, sum := evNamed.Evaluate(db)
	if gotNamed["REQ-LOCAL-001"].Reason != ReasonTierNotAccepted {
		t.Fatalf("named ci-only policy reason = %q, want %q", gotNamed["REQ-LOCAL-001"].Reason, ReasonTierNotAccepted)
	}
	if gotNamed["REQ-LOCAL-001"].Effective != database.StatusPartial {
		t.Fatalf("named ci-only policy effective = %q, want PARTIAL", gotNamed["REQ-LOCAL-001"].Effective)
	}
	if sum.Attested != 0 || sum.Unattested != 1 {
		t.Fatalf("named ci-only summary attested=%d unattested=%d, want 0 and 1", sum.Attested, sum.Unattested)
	}
}
