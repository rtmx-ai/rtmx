package attestation

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// REQ-MONO-075d: the published contract must describe exactly what the emitter
// writes. This file validates real emitted records against the real contract
// with a real schema engine, and checks the field sets in both directions, so a
// field added to the code (as repo_id once was) without a contract change fails
// the build, and so does a contract field the code never writes.

const contractName = "verification-attestation-v1.json"

// contractPaths are the canonical contract (monorepo system/contracts) and the
// copy vendored into the rtmx repository. Both must exist in a monorepo
// checkout; a standalone rtmx checkout has only the vendored copy.
func contractPaths() (canonical, vendored string) {
	return filepath.Join("..", "..", "..", "system", "contracts", contractName),
		filepath.Join("..", "..", "docs", "contracts", contractName)
}

func readContract(t *testing.T) []byte {
	t.Helper()
	canonical, vendored := contractPaths()
	raw, err := os.ReadFile(vendored)
	if err != nil {
		t.Fatalf("read vendored contract: %v", err)
	}
	if canon, err := os.ReadFile(canonical); err == nil && !bytes.Equal(canon, raw) {
		t.Fatalf("vendored contract %s differs from canonical %s; copy the canonical one", vendored, canonical)
	}
	return raw
}

func compileSchema(t *testing.T, raw []byte) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("attestation.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("attestation.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validateJSON(t *testing.T, s *jsonschema.Schema, body []byte) error {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(inst)
}

func emit(t *testing.T, p Payload) []byte {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	rec, err := Sign(priv, p)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func fullPayload() Payload {
	return Payload{
		RequirementID: "REQ-MONO-075d",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test ./...",
		OutputHash:    HashOutput([]byte("ok")),
		RepoID:        "89abcdef0123456789abcdef0123456789abcdef",
		ProjectDir:    "services/api",
	}
}

func legacyPayload() Payload {
	p := fullPayload()
	p.RepoID, p.ProjectDir = "", ""
	return p
}

func keysOf(t *testing.T, body []byte) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func schemaProps(t *testing.T, raw []byte) (props, required []string) {
	t.Helper()
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
		Additional *bool                      `json:"additionalProperties"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Additional == nil || *doc.Additional {
		t.Fatal(`contract must set "additionalProperties": false, or drift is invisible`)
	}
	for k := range doc.Properties {
		props = append(props, k)
	}
	sort.Strings(props)
	sort.Strings(doc.Required)
	return props, doc.Required
}

func TestEmittedRecordsConformToPublishedContract(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075d")

	raw := readContract(t)
	schema := compileSchema(t, raw)

	for name, p := range map[string]Payload{"full (repo_id + project_dir)": fullPayload(), "legacy (neither)": legacyPayload()} {
		body := emit(t, p)
		if err := validateJSON(t, schema, body); err != nil {
			t.Errorf("%s record does not validate against the published contract: %v\n%s", name, err, body)
		}
	}
	repoOnly := fullPayload()
	repoOnly.ProjectDir = ""
	if err := validateJSON(t, schema, emit(t, repoOnly)); err != nil {
		t.Errorf("record with repo_id and no project_dir does not validate: %v", err)
	}
}

func TestContractFieldsMatchEmitterFieldsExactly(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075d")

	raw := readContract(t)
	props, required := schemaProps(t, raw)
	emitted := keysOf(t, emit(t, fullPayload()))
	if strings.Join(props, ",") != strings.Join(emitted, ",") {
		t.Fatalf("contract properties and emitter fields differ:\n  contract: %v\n  emitter:  %v\n(a field added to the record must be added to %s, and the reverse)", props, emitted, contractName)
	}
	// Every required field must be present in the smallest record the emitter writes.
	minimal := map[string]bool{}
	for _, k := range keysOf(t, emit(t, legacyPayload())) {
		minimal[k] = true
	}
	for _, r := range required {
		if !minimal[r] {
			t.Errorf("contract requires %q but the emitter omits it from a legacy-shaped record", r)
		}
	}
}

// The committed records are the real artifacts users carry in their repos.
func TestCommittedAttestationsValidateAgainstPublishedContract(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075d")

	dir := filepath.Join("..", "..", ".rtmx", "attestations")
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) == 0 {
		t.Skip("no committed attestations in this checkout")
	}
	schema := compileSchema(t, readContract(t))
	for _, f := range files {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := validateJSON(t, schema, body); err != nil {
			t.Errorf("%s does not validate against the published contract: %v", filepath.Base(f), err)
		}
	}
}

// Proof that the checks above can fail: the failure modes they exist to catch.
func TestConformanceDetectsDriftInBothDirections(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075d")

	raw := readContract(t)
	schema := compileSchema(t, raw)

	// Emitter writes a field the contract does not list.
	var m map[string]any
	if err := json.Unmarshal(emit(t, fullPayload()), &m); err != nil {
		t.Fatal(err)
	}
	m["surprise"] = "x"
	withExtra, _ := json.Marshal(m)
	if err := validateJSON(t, schema, withExtra); err == nil {
		t.Fatal("a record with an unlisted field validated: drift would go unnoticed")
	}

	// Contract that does not list a field the emitter writes (the repo_id bug).
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	delete(doc["properties"].(map[string]any), "repo_id")
	stale, _ := json.Marshal(doc)
	if err := validateJSON(t, compileSchema(t, stale), emit(t, fullPayload())); err == nil {
		t.Fatal("a contract missing repo_id still accepted a record carrying it")
	}

	// Contract that requires a field the emitter never writes.
	doc2 := map[string]any{}
	_ = json.Unmarshal(raw, &doc2)
	doc2["required"] = append(doc2["required"].([]any), "never_emitted")
	doc2["properties"].(map[string]any)["never_emitted"] = map[string]any{"type": "string"}
	over, _ := json.Marshal(doc2)
	if err := validateJSON(t, compileSchema(t, over), emit(t, legacyPayload())); err == nil {
		t.Fatal("a contract requiring a field the emitter omits accepted a record")
	}
}
