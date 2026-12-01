package attestation

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func sampleKeyAndPayload(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey, Payload) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return pub, priv, Payload{
		RequirementID: "REQ-X-001",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test ./... -count=1",
		OutputHash:    HashOutput([]byte("ok")),
	}
}

// REQ-MONO-072i: an attestation binds the repository identity so a signature
// made for one project cannot be replayed for another.
func TestRepoIDIsCoveredBySignature(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	pub, priv, p := sampleKeyAndPayload(t)
	p.RepoID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rec, err := Sign(priv, p)
	if err != nil {
		t.Fatal(err)
	}
	if rec.RepoID != p.RepoID {
		t.Fatalf("record repo_id = %q, want %q", rec.RepoID, p.RepoID)
	}
	if err := Verify(pub, *rec); err != nil {
		t.Fatalf("valid record rejected: %v", err)
	}

	forged := *rec
	forged.RepoID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := Verify(pub, forged); err == nil {
		t.Fatal("record with a different repo_id verified")
	}

	stripped := *rec
	stripped.RepoID = ""
	if err := Verify(pub, stripped); err == nil {
		t.Fatal("record with repo_id removed verified")
	}
}

// Existing v1 records (no repo_id) must keep verifying; they are reported as
// legacy by readers, not rejected by the signature check.
func TestV1RecordWithoutRepoIDStillVerifies(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	pub, priv, p := sampleKeyAndPayload(t)
	rec, err := Sign(priv, p)
	if err != nil {
		t.Fatal(err)
	}
	if rec.RepoID != "" {
		t.Fatalf("v1 record unexpectedly carries repo_id %q", rec.RepoID)
	}
	if err := Verify(pub, *rec); err != nil {
		t.Fatalf("v1 record rejected: %v", err)
	}
}

func TestStoreSaveLoadRoundTrip(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	_, priv, p := sampleKeyAndPayload(t)
	p.RepoID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	rec, err := Sign(priv, p)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "attestations")
	st := Store{Dir: dir}
	if err := st.Save(*rec); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load("REQ-X-001")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || !reflect.DeepEqual(*got, *rec) {
		t.Fatalf("loaded = %+v, want %+v", got, rec)
	}
}

func TestStoreLoadMissingIsNilNotError(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	st := Store{Dir: filepath.Join(t.TempDir(), "none")}
	got, err := st.Load("REQ-X-001")
	if err != nil {
		t.Fatalf("missing attestation returned error: %v", err)
	}
	if got != nil {
		t.Fatalf("missing attestation returned %+v", got)
	}
}

func TestStoreRejectsPathTraversalInRequirementID(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	st := Store{Dir: t.TempDir()}
	rec := Record{RequirementID: "../../escape", CommitSHA: "x", Command: "x", OutputHash: "x", Signature: "x"}
	if err := st.Save(rec); err == nil {
		t.Fatal("Save accepted a path-traversal requirement id")
	}
	if _, err := st.Load("../../escape"); err == nil {
		t.Fatal("Load accepted a path-traversal requirement id")
	}
	if _, err := os.Stat(filepath.Join(st.Dir, "..", "..", "escape.json")); err == nil {
		t.Fatal("file escaped the store directory")
	}
}

func TestStoreCorruptFileIsAnErrorNotAttested(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "REQ-X-001.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Store{Dir: dir}).Load("REQ-X-001"); err == nil {
		t.Fatal("corrupt attestation file did not error")
	}
}
