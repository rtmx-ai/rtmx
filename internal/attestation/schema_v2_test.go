package attestation

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

const (
	contractV2Name = "verification-attestation-v2.json"
	fixtureV2Name  = "verification-attestation-v2.fixtures.json"
)

func contractV2Paths() (canonical, vendored string) {
	return filepath.Join("..", "..", "..", "system", "contracts", contractV2Name),
		filepath.Join("..", "..", "docs", "contracts", contractV2Name)
}

func fixtureV2Paths() (canonical, vendored, syncCopy string) {
	return filepath.Join("..", "..", "..", "system", "contracts", "fixtures", fixtureV2Name),
		filepath.Join("..", "..", "docs", "contracts", "fixtures", fixtureV2Name),
		filepath.Join("..", "..", "..", "rtmx-sync", "tests", "fixtures", fixtureV2Name)
}

func readContractV2(t *testing.T) []byte {
	t.Helper()
	canonical, vendored := contractV2Paths()
	raw, err := os.ReadFile(vendored)
	if err != nil {
		t.Fatalf("read vendored v2 contract: %v", err)
	}
	if canon, err := os.ReadFile(canonical); err == nil && !bytes.Equal(canon, raw) {
		t.Fatalf("vendored v2 contract %s differs from canonical %s", vendored, canonical)
	}
	return raw
}

func sampleV2Payload(pub ed25519.PublicKey) Payload {
	return Payload{
		RequirementID: "REQ-MONO-077d",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test -count=1 ./...",
		OutputHash:    HashOutput([]byte("ok\n")),
		RepoID:        "3e4e769338c395da497f2f09fb7b2ecb467d9b80",
		ProjectDir:    "rtmx",
		Tier:          TierLocalIsolated,
		KeyID:         KeyID(pub),
		EnvironmentDigest: []EnvDigest{
			{Kind: "env", Name: "runner.env", Digest: HashEnvMap(map[string]string{"GOFLAGS": "-buildvcs=false"})},
			{Kind: "argv", Digest: HashArgv([]string{"go", "test", "-count=1", "./..."})},
		},
	}
}

func TestAttestationV2SignsTierKeyIDAndTypedDigests(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077d")
	rtmx.Req(t, "REQ-GO-101")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	p := sampleV2Payload(pub)
	rec, err := SignV2(priv, p)
	if err != nil {
		t.Fatalf("SignV2 failed: %v", err)
	}
	if rec.Schema != SchemaV2 || SchemaVersion(*rec) != 2 {
		t.Fatalf("schema = %q (v=%d), want %q (v=2)", rec.Schema, SchemaVersion(*rec), SchemaV2)
	}
	if RecordTier(*rec) != TierLocalIsolated {
		t.Fatalf("RecordTier = %q, want %q", RecordTier(*rec), TierLocalIsolated)
	}
	// EnvironmentDigest must be sorted canonically (argv before env).
	if len(rec.EnvironmentDigest) != 2 || rec.EnvironmentDigest[0].Kind != "argv" || rec.EnvironmentDigest[1].Kind != "env" {
		t.Fatalf("environment_digest not canonically sorted: %+v", rec.EnvironmentDigest)
	}

	// Contract validation against verification-attestation-v2.json.
	schema := compileSchema(t, readContractV2(t))
	body, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateJSON(t, schema, body); err != nil {
		t.Fatalf("v2 record does not conform to %s: %v\n%s", contractV2Name, err, body)
	}
	if err := Verify(pub, *rec); err != nil {
		t.Fatalf("valid v2 record failed Verify: %v", err)
	}

	// AC2: Modifying or stripping tier, key_id, or environment_digest invalidates signature.
	tamperTier := *rec
	tamperTier.Tier = TierCI
	if err := Verify(pub, tamperTier); err == nil {
		t.Fatal("tampered tier verified")
	}
	stripTier := *rec
	stripTier.Tier = ""
	if err := Verify(pub, stripTier); err == nil {
		t.Fatal("stripped tier verified")
	}
	tamperKeyID := *rec
	tamperKeyID.KeyID = "ed25519:deadbeefdeadbeef"
	if err := Verify(pub, tamperKeyID); err == nil {
		t.Fatal("tampered key_id verified")
	}
	stripDigest := *rec
	stripDigest.EnvironmentDigest = nil
	if err := Verify(pub, stripDigest); err == nil {
		t.Fatal("stripped environment_digest verified")
	}

	// AC3: Tampering with admin env (e.g. vacuous GOFLAGS=-run=^$) changes env digest and fails Verify.
	tamperEnv := *rec
	tamperEnv.EnvironmentDigest = append([]EnvDigest(nil), rec.EnvironmentDigest...)
	tamperEnv.EnvironmentDigest[1].Digest = HashEnvMap(map[string]string{"GOFLAGS": "-run=^$"})
	if err := Verify(pub, tamperEnv); err == nil {
		t.Fatal("tampered env digest (vacuous GOFLAGS) verified")
	}

	// Legacy tier cannot be signed in v2.
	pLegacy := sampleV2Payload(pub)
	pLegacy.Tier = TierLegacy
	if _, err := SignV2(priv, pLegacy); err == nil {
		t.Fatal("SignV2 must refuse TierLegacy")
	}

	// AC4: 2.1.x reader rejects v2 cleanly as ErrUnsupportedSchema.
	if err := VerifyV1Only(pub, *rec); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("2.1.x reader error = %v, want ErrUnsupportedSchema", err)
	}

	// Future v3 schema is refused by v2 reader as ErrUnsupportedSchema.
	v3Rec := *rec
	v3Rec.Schema = "rtmx.attestation/v3"
	if err := Verify(pub, v3Rec); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("v3 record error = %v, want ErrUnsupportedSchema", err)
	}
}

func buildFixtureV2(t *testing.T) fixtureFile {
	t.Helper()
	seed := sha256.Sum256([]byte("rtmx attestation v2 fixture key (test only)"))
	priv := ed25519.NewKeyFromSeed(seed[:])
	pub := priv.Public().(ed25519.PublicKey)

	iso, err := SignV2(priv, sampleV2Payload(pub))
	if err != nil {
		t.Fatal(err)
	}
	metaPayload := sampleV2Payload(pub)
	metaPayload.Command = "cd rtmx && go test ./... > /dev/null"
	metaPayload.Tier = TierLocalDev
	metaPayload.EnvironmentDigest = []EnvDigest{
		{Kind: "argv", Digest: HashArgv([]string{"sh", "-c", metaPayload.Command})},
		{Kind: "env", Name: "runner.env", Digest: HashEnvMap(map[string]string{"GOFLAGS": "-buildvcs=false"})},
		{Kind: "tool", Name: "go", Digest: HashDigest([]byte("/opt/homebrew/bin/go"))},
	}
	devMeta, err := SignV2(priv, metaPayload)
	if err != nil {
		t.Fatal(err)
	}
	tamperedTier := *iso
	tamperedTier.Tier = TierCI
	tamperedEnv := *iso
	tamperedEnv.EnvironmentDigest = append([]EnvDigest(nil), iso.EnvironmentDigest...)
	tamperedEnv.EnvironmentDigest[1].Digest = HashEnvMap(map[string]string{"GOFLAGS": "-run=^$"})
	v3Rec := *iso
	v3Rec.Schema = "rtmx.attestation/v3"

	return fixtureFile{
		Description: "Signed rtmx.attestation/v2 fixture records shared between Go and rtmx-sync. Regenerate with RTMX_UPDATE_FIXTURES=1 go test ./internal/attestation -run TestFixtureV2.",
		PublicKey:   base64.StdEncoding.EncodeToString(pub),
		Records: []fixtureRecord{
			{"v2 local-isolated with argv and env digests", "valid", *iso},
			{"v2 local-dev with shell metacharacters and tool digest", "valid", *devMeta},
			{"v2 with tampered tier", "invalid", tamperedTier},
			{"v2 with tampered env digest", "invalid", tamperedEnv},
			{"v3 schema this reader does not know", "unsupported_schema", v3Rec},
		},
	}
}

func TestFixtureV2IsReproducibleAndShared(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077d")

	want := marshalFixture(t, buildFixtureV2(t))
	canonical, vendored, syncCopy := fixtureV2Paths()
	if os.Getenv("RTMX_UPDATE_FIXTURES") == "1" {
		for _, p := range []string{canonical, vendored, syncCopy} {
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
		t.Fatalf("read vendored v2 fixture: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date; regenerate with RTMX_UPDATE_FIXTURES=1", vendored)
	}
	if canon, err := os.ReadFile(canonical); err == nil && !bytes.Equal(canon, got) {
		t.Fatalf("vendored v2 fixture differs from canonical %s", canonical)
	}
}

func TestEveryFixtureV2RecordVerifiesAsExpected(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077d")

	_, vendored, _ := fixtureV2Paths()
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
		err := Verify(ed25519.PublicKey(pub), r.Record)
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
			if !errors.Is(err, ErrUnsupportedSchema) {
				t.Errorf("%s: err = %v, want ErrUnsupportedSchema", r.Name, err)
			}
		default:
			t.Fatalf("%s: unknown expectation %q", r.Name, r.Expect)
		}
	}
}
