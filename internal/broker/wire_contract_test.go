package broker

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// REQ-MONO-075a: the daemon (producer of responses) and the client (producer
// of requests) are both tested against the one published wire contract, with
// the field sets compared in both directions so drift fails the build.

const (
	wireContract          = "broker-wire-v1.json"
	attestationContract   = "verification-attestation-v1.json"
	attestationID         = "https://rtmx.ai/contracts/verification-attestation-v1.json"
	attestationV2Contract = "verification-attestation-v2.json"
	attestationV2ID       = "https://rtmx.ai/contracts/verification-attestation-v2.json"
)

func contractFile(t *testing.T, name string) []byte {
	t.Helper()
	vendored := filepath.Join("..", "..", "docs", "contracts", name)
	canonical := filepath.Join("..", "..", "..", "system", "contracts", name)
	raw, err := os.ReadFile(vendored)
	if err != nil {
		t.Fatalf("read vendored contract: %v", err)
	}
	if canon, err := os.ReadFile(canonical); err == nil && !bytes.Equal(canon, raw) {
		t.Fatalf("vendored %s differs from canonical %s; copy the canonical one", vendored, canonical)
	}
	return raw
}

func wireSchemas(t *testing.T, wire []byte) (request, response *jsonschema.Schema) {
	t.Helper()
	c := jsonschema.NewCompiler()
	for name, raw := range map[string][]byte{
		attestationID:   contractFile(t, attestationContract),
		attestationV2ID: contractFile(t, attestationV2Contract),
		"wire.json":     wire,
	} {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.AddResource(name, doc); err != nil {
			t.Fatal(err)
		}
	}
	request, err := c.Compile("wire.json#/$defs/request")
	if err != nil {
		t.Fatal(err)
	}
	response, err = c.Compile("wire.json#/$defs/response")
	if err != nil {
		t.Fatal(err)
	}
	return request, response
}

func validates(t *testing.T, s *jsonschema.Schema, body []byte) error {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return s.Validate(inst)
}

func sortedKeys(t *testing.T, body []byte) []string {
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

func defProps(t *testing.T, wire []byte, def string) []string {
	t.Helper()
	var doc struct {
		Defs map[string]struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Additional *bool                      `json:"additionalProperties"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(wire, &doc); err != nil {
		t.Fatal(err)
	}
	d := doc.Defs[def]
	if d.Additional == nil || *d.Additional {
		t.Fatalf(`$defs.%s must set "additionalProperties": false, or drift is invisible`, def)
	}
	var out []string
	for k := range d.Properties {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sampleRecord() *attestation.Record {
	return &attestation.Record{
		RequirementID: "REQ-MONO-075a",
		CommitSHA:     "0123456789abcdef0123456789abcdef01234567",
		Command:       "go test ./...",
		OutputHash:    strings.Repeat("a", 64),
		Signature:     "AAAA",
		RepoID:        strings.Repeat("b", 40),
		ProjectDir:    "rtmx",
		Schema:        attestation.SchemaV1,
	}
}

// capturedRequest runs the real client path (DialSubmit) against a listener
// and returns the exact bytes it sent.
func capturedRequest(t *testing.T, req Request) []byte {
	t.Helper()
	sock := shortSock(t, "cap")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	got := make(chan []byte, 2)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			var raw json.RawMessage
			_ = json.NewDecoder(conn).Decode(&raw)
			got <- raw
			_ = json.NewEncoder(conn).Encode(WireResponse{OK: true})
			_ = conn.Close()
		}
	}()
	if _, err := DialSubmit(sock, req); err != nil {
		t.Fatal(err)
	}
	return <-got
}

func fullRequest() Request {
	return Request{
		RequirementID:  "REQ-MONO-075a",
		RequirementIDs: []string{"REQ-MONO-075a", "REQ-MONO-075b"},
		CommitSHA:      "0123456789abcdef0123456789abcdef01234567",
		ClientCommand:  []string{"true"},
		RepoID:         strings.Repeat("b", 40),
		ProjectDir:     "services/api",
		Pack:           []byte("PACK"),
		Gate:           GateResult{TestsPassed: 1},
	}
}

func fullResponse() WireResponse {
	return WireResponse{
		V: 1, OK: false, Error: "e", Code: CodeUnsupportedVersion, SupportedVersions: []int{0, 1},
		Attestation: sampleRecord(), Attestations: []*attestation.Record{sampleRecord()}, Output: []byte("out"),
		Daemon: &DaemonInfo{Version: "2.1.0", Mode: ModeRegistryCatalog},
	}
}

func TestClientRequestsConformToTheWireContract(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075a")

	reqSchema, _ := wireSchemas(t, contractFile(t, wireContract))
	for name, req := range map[string]Request{
		"minimal": {RequirementID: "REQ-MONO-075a", CommitSHA: "0123456789abcdef0123456789abcdef01234567"},
		"full":    fullRequest(),
	} {
		body := capturedRequest(t, req)
		if err := validates(t, reqSchema, body); err != nil {
			t.Errorf("%s request does not conform: %v\n%s", name, err, body)
		}
	}
}

func TestDaemonResponsesConformToTheWireContract(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075a")

	_, respSchema := wireSchemas(t, contractFile(t, wireContract))
	sock, sha := startFixedBroker(t)
	for name, raw := range map[string]string{
		"v1 success":          validReq(sha, `"v":1,`),
		"v0 success":          validReq(sha, ""),
		"unsupported version": validReq(sha, `"v":9,`),
		"bad request":         `{"requirement_id":"R","commit_sha":5}`,
		"v1 missing fields":   `{"v":1}`,
		"hello":               `{"v":1,"op":"hello"}`,
		"hello at v0":         `{"op":"hello"}`,
		"unknown op":          `{"v":1,"op":"reboot"}`,
	} {
		body := exchangeRaw(t, sock, raw)
		if err := validates(t, respSchema, body); err != nil {
			t.Errorf("%s response does not conform: %v\n%s", name, err, body)
		}
	}
}

func exchangeRaw(t *testing.T, sock, raw string) []byte {
	t.Helper()
	resp := exchange(t, sock, raw)
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWireContractFieldsMatchTheCodeExactly(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075a")

	wire := contractFile(t, wireContract)
	fullWire := wireFromRequest(fullRequest(), ProtocolVersion)
	fullWire.Op = OpVerify
	reqBody, _ := json.Marshal(fullWire)
	if got, want := strings.Join(sortedKeys(t, reqBody), ","), strings.Join(defProps(t, wire, "request"), ","); got != want {
		t.Fatalf("request fields differ:\n  code:     %s\n  contract: %s", got, want)
	}
	respBody, _ := json.Marshal(fullResponse())
	if got, want := strings.Join(sortedKeys(t, respBody), ","), strings.Join(defProps(t, wire, "response"), ","); got != want {
		t.Fatalf("response fields differ:\n  code:     %s\n  contract: %s", got, want)
	}
	gateBody, _ := json.Marshal(GateResult{})
	if got, want := strings.Join(sortedKeys(t, gateBody), ","), strings.Join(defProps(t, wire, "gate"), ","); got != want {
		t.Fatalf("gate fields differ:\n  code:     %s\n  contract: %s", got, want)
	}
}

func TestWireConformanceDetectsDrift(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075a")

	wire := contractFile(t, wireContract)
	reqSchema, respSchema := wireSchemas(t, wire)

	// A field the code sends that the contract does not list.
	var m map[string]any
	_ = json.Unmarshal(capturedRequest(t, fullRequest()), &m)
	m["surprise"] = true
	extra, _ := json.Marshal(m)
	if validates(t, reqSchema, extra) == nil {
		t.Fatal("a request with an unlisted field validated")
	}

	// Wrong types and missing required fields.
	for name, body := range map[string]string{
		"commit_sha wrong type": `{"requirement_id":"R","commit_sha":5}`,
		"no requirement":        `{"commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
		"hello at v0":           `{"op":"hello"}`,
		"unknown op":            `{"v":1,"op":"reboot"}`,
		"negative version":      `{"v":-1,"requirement_id":"R","commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
	} {
		if validates(t, reqSchema, []byte(body)) == nil {
			t.Errorf("%s: validated, want rejected", name)
		}
	}
	if validates(t, respSchema, []byte(`{"ok":true,"attestation":{"requirement_id":"R"}}`)) == nil {
		t.Error("a response carrying a non-conforming attestation validated")
	}

	// A contract that drops a field the code sends.
	var doc map[string]any
	_ = json.Unmarshal(wire, &doc)
	delete(doc["$defs"].(map[string]any)["request"].(map[string]any)["properties"].(map[string]any), "project_dir")
	stale, _ := json.Marshal(doc)
	staleReq, _ := wireSchemas(t, stale)
	if validates(t, staleReq, capturedRequest(t, fullRequest())) == nil {
		t.Fatal("a contract missing project_dir still accepted a request carrying it")
	}
}

func TestHelloRequestConformsToTheWireContract(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075f")

	reqSchema, _ := wireSchemas(t, contractFile(t, wireContract))
	body, _ := json.Marshal(helloRequest{V: ProtocolVersion, Op: OpHello})
	if err := validates(t, reqSchema, body); err != nil {
		t.Fatalf("hello request does not conform: %v\n%s", err, body)
	}
}
