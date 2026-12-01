package broker

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// signRaw stores a record signed over exactly the given payload, bypassing
// Sign's schema stamping: it stands in for an older or newer signer.
func (e *evalEnv) signRaw(t *testing.T, reqID, schema string) {
	t.Helper()
	p := attestation.Payload{
		RequirementID: reqID, CommitSHA: e.sha, Command: "make test",
		OutputHash: attestation.HashOutput([]byte("ok")), RepoID: e.repoID, Schema: schema,
	}
	body, err := attestation.CanonicalJSON(p)
	if err != nil {
		t.Fatal(err)
	}
	rec := attestation.Record{
		RequirementID: p.RequirementID, CommitSHA: p.CommitSHA, Command: p.Command,
		OutputHash: p.OutputHash, RepoID: p.RepoID, Schema: schema,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(e.priv, body)),
	}
	if err := e.store.Save(rec); err != nil {
		t.Fatal(err)
	}
}

func TestEvaluateReportsEachRecordsSchemaVersion(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	e := newEvalEnv(t)
	e.sign(t, "REQ-V2-001", nil)                      // stamped by SignV2: v2
	e.signRaw(t, "REQ-NEW-001", attestation.SchemaV1) // v1 signer
	e.signRaw(t, "REQ-OLD-001", "")                   // a pre-marker signer: legacy v0
	db := dbWith(t, map[string]database.Status{
		"REQ-V2-001":  database.StatusComplete,
		"REQ-NEW-001": database.StatusComplete,
		"REQ-OLD-001": database.StatusComplete,
	})
	pol := SingleKeyPolicy(e.priv.Public().(ed25519.PublicKey))
	pol.AcceptedTiers = append(DefaultAcceptedTiers(), attestation.TierLegacy)
	ev := e.evaluator(ModeRequired)
	ev.Policy = pol
	got, sum := ev.Evaluate(db)
	if sum.Attested != 3 {
		t.Fatalf("all three schemas must count when legacy is explicitly permitted: %+v", sum)
	}
	if v := got["REQ-V2-001"].SchemaVersion; v != 2 {
		t.Errorf("v2 record schema version = %d, want 2", v)
	}
	if v := got["REQ-NEW-001"].SchemaVersion; v != 1 {
		t.Errorf("v1 record schema version = %d, want 1", v)
	}
	if v := got["REQ-OLD-001"].SchemaVersion; v != 0 {
		t.Errorf("legacy record schema version = %d, want 0", v)
	}
}

func TestEvaluateRefusesUnknownSchemaWithItsOwnReason(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	e := newEvalEnv(t)
	e.signRaw(t, "REQ-FUT-001", "rtmx.attestation/v3")
	db := dbWith(t, map[string]database.Status{"REQ-FUT-001": database.StatusComplete})
	got, _ := e.evaluator(ModeRequired).Evaluate(db)
	r := got["REQ-FUT-001"]
	if r.Reason != ReasonUnsupportedSchema {
		t.Fatalf("reason = %q, want %q", r.Reason, ReasonUnsupportedSchema)
	}
	if r.Effective != database.StatusPartial {
		t.Fatalf("an unreadable record must not count in required mode: %+v", r)
	}
	if !strings.Contains(strings.ToLower(r.Reason.Remedy()), "upgrade") {
		t.Fatalf("remedy should say to upgrade: %q", r.Reason.Remedy())
	}
}
