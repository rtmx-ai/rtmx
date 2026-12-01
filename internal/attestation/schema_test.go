package attestation

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-075c: records carry a schema marker inside the signed payload.

// signLegacy produces what a pre-marker signer wrote: the canonical bytes
// without a schema field. It is the only way a v0 record can exist now.
func signLegacy(t *testing.T, priv ed25519.PrivateKey, p Payload) Record {
	t.Helper()
	p.Schema = ""
	body, err := CanonicalJSON(p)
	if err != nil {
		t.Fatal(err)
	}
	return Record{
		RequirementID: p.RequirementID,
		CommitSHA:     p.CommitSHA,
		Command:       p.Command,
		OutputHash:    p.OutputHash,
		RepoID:        p.RepoID,
		ProjectDir:    p.ProjectDir,
		Signature:     base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body)),
	}
}

func TestNewRecordsCarryASignedSchemaMarker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	pub, priv, p := sampleKeyAndPayload(t)
	rec, err := Sign(priv, p)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Schema != SchemaV1 {
		t.Fatalf("schema = %q, want %q", rec.Schema, SchemaV1)
	}
	if got := SchemaVersion(*rec); got != 1 {
		t.Fatalf("SchemaVersion = %d, want 1", got)
	}
	if err := Verify(pub, *rec); err != nil {
		t.Fatalf("new record rejected: %v", err)
	}
}

func TestLegacyRecordsWithoutMarkerStillVerifyAsV0(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	pub, priv, p := sampleKeyAndPayload(t)
	p.RepoID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	p.ProjectDir = "rtmx"
	rec := signLegacy(t, priv, p)
	if rec.Schema != "" {
		t.Fatal("legacy helper produced a marker")
	}
	if err := Verify(pub, rec); err != nil {
		t.Fatalf("legacy record rejected: %v", err)
	}
	if got := SchemaVersion(rec); got != 0 {
		t.Fatalf("SchemaVersion = %d, want 0 for a legacy record", got)
	}
}

func TestStrippedOrAlteredMarkerFailsVerification(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	pub, priv, p := sampleKeyAndPayload(t)
	rec, err := Sign(priv, p)
	if err != nil {
		t.Fatal(err)
	}

	stripped := *rec
	stripped.Schema = ""
	if err := Verify(pub, stripped); err == nil {
		t.Fatal("a v1 record with its marker stripped verified: it could be relabeled as legacy")
	}

	altered := *rec
	altered.Schema = "rtmx.attestation/v2"
	if err := Verify(pub, altered); err == nil {
		t.Fatal("a record with an altered marker verified")
	}

	// A legacy record cannot be upgraded by adding a marker either.
	legacy := signLegacy(t, priv, p)
	legacy.Schema = SchemaV1
	if err := Verify(pub, legacy); err == nil {
		t.Fatal("adding a marker to a legacy record verified")
	}
}

func TestUnknownNewerSchemaIsRefusedWithARemedy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	pub, priv, p := sampleKeyAndPayload(t)
	// A future signer: it signs bytes that include a marker this reader does
	// not know. The signature is genuine; the reader must still refuse to
	// interpret a record it cannot parse completely.
	p.Schema = "rtmx.attestation/v3"
	body, err := CanonicalJSON(p)
	if err != nil {
		t.Fatal(err)
	}
	rec := Record{
		RequirementID: p.RequirementID, CommitSHA: p.CommitSHA, Command: p.Command,
		OutputHash: p.OutputHash, Schema: p.Schema,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, body)),
	}
	err = Verify(pub, rec)
	if !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("err = %v, want ErrUnsupportedSchema", err)
	}
}

func TestSchemaMarkerIsLastInCanonicalBytesAndOmittedWhenEmpty(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	_, _, p := sampleKeyAndPayload(t)
	p.RepoID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	p.ProjectDir = "rtmx"
	without, _ := CanonicalJSON(p)
	p.Schema = SchemaV1
	with, _ := CanonicalJSON(p)

	want := string(without[:len(without)-1]) + `,"schema":"rtmx.attestation/v1"}`
	if string(with) != want {
		t.Fatalf("canonical bytes with marker:\n got %s\nwant %s", with, want)
	}
}
