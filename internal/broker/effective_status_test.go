package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
)

func TestStatusIgnoresCompleteWithoutValidAttestation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069f")

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if got := EffectiveStatus(database.StatusComplete, nil, pub); got != database.StatusPartial {
		t.Fatalf("missing attestation: got %s, want PARTIAL", got)
	}
	bad := &attestation.Record{
		RequirementID: "REQ-MONO-069f",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test",
		OutputHash:    attestation.HashOutput([]byte("x")),
		Signature:     "not-a-signature",
	}
	if got := EffectiveStatus(database.StatusComplete, bad, pub); got != database.StatusPartial {
		t.Fatalf("bad signature: got %s, want PARTIAL", got)
	}
}

func TestStatusTreatsCompleteWhenAttestationVerifies(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := attestation.Sign(priv, attestation.Payload{
		RequirementID: "REQ-MONO-069f",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test ./internal/broker/ -count=1",
		OutputHash:    attestation.HashOutput([]byte("ok")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := EffectiveStatus(database.StatusComplete, rec, pub); got != database.StatusComplete {
		t.Fatalf("got %s, want COMPLETE", got)
	}
}

func TestEffectiveStatusWithReferenceIgnoresUnresolvedReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := attestation.Sign(priv, attestation.Payload{
		RequirementID: "REQ-MONO-072c",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test",
		OutputHash:    attestation.HashOutput([]byte("ok")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := EffectiveStatusWithReference(database.StatusComplete, rec, pub, false); got != database.StatusPartial {
		t.Fatalf("unresolved reference: got %s, want PARTIAL", got)
	}
	if got := EffectiveStatusWithReference(database.StatusComplete, rec, pub, true); got != database.StatusComplete {
		t.Fatalf("resolved reference: got %s, want COMPLETE", got)
	}
	if got := EffectiveStatusWithReference(database.StatusMissing, nil, pub, false); got != database.StatusMissing {
		t.Fatalf("non-COMPLETE passes through: got %s", got)
	}
}
