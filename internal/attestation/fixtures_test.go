package attestation

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-075c / 075g: a shared fixture of signed records, verified by every
// reader (this package and the Sync mirror) so a canonical-bytes change in one
// implementation fails the other. The key is derived from a public label; it
// signs nothing real.

const fixtureName = "verification-attestation-v1.fixtures.json"

type fixtureRecord struct {
	Name   string `json:"name"`
	Expect string `json:"expect"` // valid | invalid | unsupported_schema
	Record Record `json:"record"`
}

type fixtureFile struct {
	Description string          `json:"description"`
	PublicKey   string          `json:"public_key"`
	Records     []fixtureRecord `json:"records"`
}

func fixturePaths() (canonical, vendored string) {
	return filepath.Join("..", "..", "..", "system", "contracts", "fixtures", fixtureName),
		filepath.Join("..", "..", "docs", "contracts", "fixtures", fixtureName)
}

func fixtureKey() ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("rtmx attestation fixture key (test only)"))
	return ed25519.NewKeyFromSeed(seed[:])
}

func buildFixture(t *testing.T) fixtureFile {
	t.Helper()
	priv := fixtureKey()
	base := Payload{
		RequirementID: "REQ-FIX-001",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test -count=1 ./...",
		OutputHash:    HashOutput([]byte("ok")),
	}
	withRepo := base
	withRepo.RepoID = "3e4e769338c395da497f2f09fb7b2ecb467d9b80"
	withProject := withRepo
	withProject.ProjectDir = "rtmx"

	v1, err := Sign(priv, withProject)
	if err != nil {
		t.Fatal(err)
	}
	v1NoProject, err := Sign(priv, withRepo)
	if err != nil {
		t.Fatal(err)
	}
	// Go escapes &, < and > in JSON strings; every reader must reproduce that
	// to verify a command like this one.
	meta := withProject
	meta.Command = "cd rtmx && go test ./... > /dev/null"
	v1Meta, err := Sign(priv, meta)
	if err != nil {
		t.Fatal(err)
	}
	tampered := *v1
	tampered.Command = "true"
	stripped := *v1
	stripped.Schema = ""

	future := withProject
	future.Schema = "rtmx.attestation/v2"
	fbody, _ := json.Marshal(future)
	futureRec := Record{
		RequirementID: future.RequirementID, CommitSHA: future.CommitSHA, Command: future.Command,
		OutputHash: future.OutputHash, RepoID: future.RepoID, ProjectDir: future.ProjectDir,
		Schema:    future.Schema,
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, fbody)),
	}

	return fixtureFile{
		Description: "Signed attestation records. Every reader must agree on the expect value. Regenerate with RTMX_UPDATE_FIXTURES=1 go test ./internal/attestation -run TestFixture.",
		PublicKey:   base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)),
		Records: []fixtureRecord{
			{"v0 legacy: no repo_id, no project_dir, no schema", "valid", signLegacy(t, priv, base)},
			{"v0 with repo_id", "valid", signLegacy(t, priv, withRepo)},
			{"v0 with repo_id and project_dir", "valid", signLegacy(t, priv, withProject)},
			{"v1 with repo_id", "valid", *v1NoProject},
			{"v1 with repo_id, project_dir and schema", "valid", *v1},
			{"v1 with shell metacharacters in the command", "valid", *v1Meta},
			{"v1 with a tampered command", "invalid", tampered},
			{"v1 with its schema marker stripped", "invalid", stripped},
			{"v2 schema this reader does not know", "unsupported_schema", futureRec},
		},
	}
}

func marshalFixture(t *testing.T, f fixtureFile) []byte {
	t.Helper()
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func TestFixtureIsReproducibleAndShared(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	want := marshalFixture(t, buildFixture(t))
	canonical, vendored := fixturePaths()
	if os.Getenv("RTMX_UPDATE_FIXTURES") == "1" {
		for _, p := range []string{canonical, vendored} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, want, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := os.ReadFile(vendored)
	if err != nil {
		t.Fatalf("read vendored fixture: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date with the signer; regenerate with RTMX_UPDATE_FIXTURES=1", vendored)
	}
	if canon, err := os.ReadFile(canonical); err == nil && !bytes.Equal(canon, got) {
		t.Fatalf("vendored fixture differs from canonical %s", canonical)
	}
}

func TestEveryFixtureRecordVerifiesAsExpected(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075c")

	_, vendored := fixturePaths()
	raw, err := os.ReadFile(vendored)
	if err != nil {
		t.Fatal(err)
	}
	var f fixtureFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	pub, err := base64.StdEncoding.DecodeString(f.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range f.Records {
		// The v1 fixture models a 2.1.x (v0/v1-only) reader so the v2 record
		// in verification-attestation-v1.fixtures.json stays unsupported_schema.
		err := VerifyV1Only(ed25519.PublicKey(pub), r.Record)
		switch r.Expect {
		case "valid":
			if err != nil {
				t.Errorf("%s: %v", r.Name, err)
			}
		case "invalid":
			if err == nil {
				t.Errorf("%s: verified, want rejected", r.Name)
			}
		case "unsupported_schema":
			if err == nil || !bytes.Contains([]byte(err.Error()), []byte("unsupported record schema")) {
				t.Errorf("%s: err = %v, want unsupported schema", r.Name, err)
			}
		default:
			t.Fatalf("%s: unknown expectation %q", r.Name, r.Expect)
		}
	}
}
