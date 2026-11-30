package broker

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-075g: the release gate. Two directions:
//
//  1. Upgrade: what previous releases wrote (testdata/upgrade/<release>) must
//     keep working against the current code. 2.0.4 artifacts are captured from
//     that release's own daemon by scripts/capture-upgrade-fixtures.py.
//  2. Pin: what the current code writes (testdata/current) is compared byte for
//     byte with a golden copy. Changing a wire message, record, or entry writer
//     fails here until the change is acknowledged, which is the moment to
//     capture the outgoing release as a new upgrade fixture.

func upgradeFile(t *testing.T, release, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "upgrade", release, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func manifestKey(t *testing.T, release string) ed25519.PublicKey {
	t.Helper()
	var m struct {
		PublicKey string `json:"public_key"`
	}
	if err := json.Unmarshal(upgradeFile(t, release, "manifest.json"), &m); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(m.PublicKey)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		t.Fatalf("bad manifest public key: %v", err)
	}
	return ed25519.PublicKey(raw)
}

func TestCurrentDaemonAccepts204Request(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075g")

	var req map[string]any
	if err := json.Unmarshal(upgradeFile(t, "2.0.4", "request.json"), &req); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"v", "op", "repo_id", "project_dir", "pack"} {
		if _, has := req[k]; has {
			t.Fatalf("2.0.4 request fixture should not carry %q; it is not a v0 request", k)
		}
	}
	sock, sha, pub := startFixedBrokerKey(t)
	req["commit_sha"] = sha // the fixture's commit lives in the capture repository
	raw, _ := json.Marshal(req)
	resp := exchange(t, sock, string(raw))
	if resp["ok"] != true {
		t.Fatalf("current daemon refused a 2.0.4 request: %v", resp)
	}
	if _, has := resp["v"]; has {
		t.Fatalf("a v0 request must get a v0 response: %v", resp)
	}
	// The answer decodes and verifies with the code that reads records today.
	var wr WireResponse
	b, _ := json.Marshal(resp)
	if err := json.Unmarshal(b, &wr); err != nil || wr.Attestation == nil {
		t.Fatalf("response did not decode: %v", err)
	}
	if err := attestation.Verify(pub, *wr.Attestation); err != nil {
		t.Fatalf("record signed for a 2.0.4 client does not verify: %v", err)
	}
}

func TestCurrentClientDecodes204Response(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075g")

	// A daemon that replays the real 2.0.4 answer byte for byte.
	raw := upgradeFile(t, "2.0.4", "response.json")
	d := startRawDaemon(t, raw)
	res, err := DialSubmit(d, Request{RequirementID: "REQ-FIXTURE-001", CommitSHA: strings.Repeat("a", 40)})
	if err != nil {
		t.Fatalf("current client could not use a 2.0.4 daemon's answer: %v", err)
	}
	if res.ProtocolVersion != 0 || res.Attestation == nil || string(res.Output) != "ok\n" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCurrentVerifierAccepts204RecordAsLegacyV0(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075g")

	var rec attestation.Record
	if err := json.Unmarshal(upgradeFile(t, "2.0.4", "record.json"), &rec); err != nil {
		t.Fatal(err)
	}
	pub := manifestKey(t, "2.0.4")
	if err := attestation.Verify(pub, rec); err != nil {
		t.Fatalf("2.0.4 record no longer verifies: %v", err)
	}
	if v := attestation.SchemaVersion(rec); v != 0 {
		t.Fatalf("SchemaVersion = %d, want 0", v)
	}

	// The evaluator reads it as a legacy record (no repository binding), not as
	// a forgery.
	e := newEvalEnv(t)
	pubPath := filepath.Join(t.TempDir(), "verify.pub")
	if err := os.WriteFile(pubPath, pub, 0o644); err != nil {
		t.Fatal(err)
	}
	rec.RequirementID = "REQ-FIXTURE-001"
	if err := e.store.Save(rec); err != nil {
		t.Fatal(err)
	}
	ev := e.evaluator(ModeAdvisory)
	ev.PublicKeyPath = pubPath
	got, _ := ev.Evaluate(dbWith(t, map[string]database.Status{"REQ-FIXTURE-001": database.StatusComplete}))
	if r := got["REQ-FIXTURE-001"].Reason; r != ReasonLegacyAttestation {
		t.Fatalf("reason = %q, want %q", r, ReasonLegacyAttestation)
	}
}

func TestCurrentDaemonLoadsPreMarkerRegistryAndCatalogEntries(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075g")

	const release = "2.1.0-dev-premarker"
	regDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(regDir, "3e4e769338c395da497f2f09fb7b2ecb467d9b80.json"), upgradeFile(t, release, "registry-entry.json"), 0o644); err != nil {
		t.Fatal(err)
	}
	rn, err := Registry{Dir: regDir}.Resolve("3e4e769338c395da497f2f09fb7b2ecb467d9b80", "")
	if err != nil {
		t.Fatalf("pre-marker registry entry no longer loads: %v", err)
	}
	if rn.Source != SourceRegistry || len(rn.Command) != 3 || rn.Command[0] != "sh" || !strings.Contains(rn.Command[2], "&&") {
		t.Fatalf("runner = %+v", rn)
	}

	catDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(catDir, "go.json"), upgradeFile(t, release, "catalog-entry-go.json"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, ok, err := Catalog{Dir: catDir}.Match(root, "")
	if err != nil || !ok {
		t.Fatalf("pre-marker catalog entry no longer matches: ok=%v err=%v", ok, err)
	}
	if m.Name != "go" || m.Env["GOFLAGS"] != "-buildvcs=false" {
		t.Fatalf("runner = %+v", m)
	}
}

// ---- pin: the current writers ------------------------------------------------

func currentWriterOutputs(t *testing.T) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	mj := func(v any) []byte {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return append(b, '\n')
	}

	req := fullRequest()
	req.Pack = []byte("PACK")
	out["request-v1.json"] = mj(wireFromRequest(req, ProtocolVersion))
	out["request-hello.json"] = mj(helloRequest{V: ProtocolVersion, Op: OpHello})

	rec := sampleRecord()
	out["response-v1-ok.json"] = mj(WireResponse{V: 1, OK: true, Attestation: rec, Attestations: []*attestation.Record{rec}, Output: []byte("ok\n")})
	out["response-v1-unsupported.json"] = mj(unsupportedVersionResponse(99))
	out["response-v1-hello.json"] = mj(WireResponse{V: 1, OK: true, Daemon: &DaemonInfo{Version: "2.1.0", Mode: ModeRegistryCatalog}, SupportedVersions: SupportedProtocolVersions()})

	priv := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))
	signed, err := attestation.Sign(priv, attestation.Payload{
		RequirementID: "REQ-FIXTURE-001", CommitSHA: strings.Repeat("a", 40), Command: "go test -count=1 ./...",
		OutputHash: attestation.HashOutput([]byte("ok\n")), RepoID: strings.Repeat("b", 40), ProjectDir: "rtmx",
	})
	if err != nil {
		t.Fatal(err)
	}
	out["record-v1.json"] = mj(signed)

	regDir := t.TempDir()
	reg := Registry{Dir: regDir}
	if err := reg.RegisterProject(strings.Repeat("b", 40), "rtmx", []string{"go", "test", "./..."}); err != nil {
		t.Fatal(err)
	}
	out["registry-entry.json"] = readBytes(t, reg.entryPath(strings.Repeat("b", 40), "rtmx"))

	cat := Catalog{Dir: filepath.Join(t.TempDir(), "catalog.d")}
	if err := cat.WriteDefaults(); err != nil {
		t.Fatal(err)
	}
	out["catalog-entry-go.json"] = readBytes(t, cat.entryPath("go"))
	return out
}

func readBytes(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCurrentWritersMatchTheirPinnedOutput(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075g")

	dir := filepath.Join("testdata", "current")
	got := currentWriterOutputs(t)
	if os.Getenv("RTMX_UPDATE_FIXTURES") == "1" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, b := range got {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, want := range got {
		pinned, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: no pinned copy (%v); run with RTMX_UPDATE_FIXTURES=1", name, err)
			continue
		}
		if !bytes.Equal(pinned, want) {
			t.Errorf("%s changed.\n--- pinned\n%s\n--- now\n%s\n"+
				"A writer's output is part of what the next release must stay compatible with. If this change is intended:\n"+
				"  1. keep the previous release's output accepted: capture it with scripts/capture-upgrade-fixtures.py (or add its file under testdata/upgrade/<release>) and extend the upgrade tests above;\n"+
				"  2. bump the schema or protocol version if existing readers cannot parse it (system/contracts/README.md);\n"+
				"  3. then regenerate this pin with RTMX_UPDATE_FIXTURES=1 go test ./internal/broker -run TestCurrentWriters", name, pinned, want)
		}
	}
	// A pinned file nothing writes any more is drift in the other direction.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if _, ok := got[e.Name()]; !ok {
			t.Errorf("testdata/current/%s is pinned but no writer produces it any more", e.Name())
		}
	}
}

func TestPinGateFailsWhenAWriterChanges(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075g")

	// Prove the gate can fail: tamper with a copy of the output and see that a
	// byte comparison against the pin would reject it.
	got := currentWriterOutputs(t)
	pinned := readBytes(t, filepath.Join("testdata", "current", "request-v1.json"))
	changed := bytes.Replace(got["request-v1.json"], []byte(`"commit_sha"`), []byte(`"commit"`), 1)
	if bytes.Equal(pinned, changed) {
		t.Fatal("a renamed wire field would pass the pin")
	}
	pinnedRec := readBytes(t, filepath.Join("testdata", "current", "record-v1.json"))
	if bytes.Equal(pinnedRec, bytes.Replace(got["record-v1.json"], []byte(`"schema"`), []byte(`"schemas"`), 1)) {
		t.Fatal("a renamed record field would pass the pin")
	}
}
