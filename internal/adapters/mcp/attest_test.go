package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// attestServer builds a server over writeTestDB (one COMPLETE row, no
// attestation) with the given verify.attestation mode.
func attestServer(t *testing.T, mode string) (*Server, string, string) {
	t.Helper()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, ".rtmx", "database.csv")
	must(t, os.MkdirAll(filepath.Dir(dbPath), 0o755))
	writeTestDB(t, dbPath)
	yaml := "rtmx:\n  database: .rtmx/database.csv\n"
	if mode != "" {
		yaml += "  verify:\n    attestation: " + mode + "\n"
	}
	must(t, os.WriteFile(filepath.Join(tmp, "rtmx.yaml"), []byte(yaml), 0o644))
	cfg, err := config.LoadFromDir(tmp)
	must(t, err)
	t.Setenv("RTMX_VERIFIER_PUBKEY", filepath.Join(tmp, "absent.pub"))
	return NewServer(dbPath, cfg), tmp, dbPath
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func callToolJSON(t *testing.T, s *Server, name string, args map[string]interface{}) map[string]interface{} {
	t.Helper()
	params, _ := json.Marshal(map[string]interface{}{"name": name, "arguments": args})
	res, rpcErr := s.handleToolsCall(params)
	if rpcErr != nil {
		t.Fatalf("%s: %v", name, rpcErr)
	}
	tr, ok := res.(toolResult)
	if !ok || len(tr.Content) == 0 {
		t.Fatalf("%s: unexpected result %+v", name, res)
	}
	var out map[string]interface{}
	if err := json.Unmarshal([]byte(tr.Content[0].Text), &out); err != nil {
		t.Fatalf("%s: decode %q: %v", name, tr.Content[0].Text, err)
	}
	return out
}

// callToolText returns the raw text of a tool result (errors included).
func callToolText(t *testing.T, s *Server, name string, args map[string]interface{}) string {
	t.Helper()
	params, _ := json.Marshal(map[string]interface{}{"name": name, "arguments": args})
	res, rpcErr := s.handleToolsCall(params)
	if rpcErr != nil {
		t.Fatalf("%s: %v", name, rpcErr)
	}
	tr, ok := res.(toolResult)
	if !ok || len(tr.Content) == 0 {
		t.Fatalf("%s: unexpected result %+v", name, res)
	}
	return tr.Content[0].Text
}

func TestMCPStatusUsesEffectiveStatusInRequiredMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s, _, _ := attestServer(t, "required")
	got := callToolJSON(t, s, "status", nil)
	if c := got["complete"].(float64); c != 0 {
		t.Fatalf("required mode counted an unattested COMPLETE row: complete=%v", c)
	}
}

func TestMCPStatusAdvisoryKeepsCSVStatus(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s, _, _ := attestServer(t, "")
	got := callToolJSON(t, s, "status", nil)
	if c := got["complete"].(float64); c != 1 {
		t.Fatalf("advisory mode must keep 2.0 counting: complete=%v", c)
	}
}

func TestMCPReadToolDoesNotPersistEffectiveStatus(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s, _, dbPath := attestServer(t, "required")
	callToolJSON(t, s, "status", nil)
	callToolJSON(t, s, "backlog", nil)
	db, err := database.Load(dbPath)
	must(t, err)
	if db.Get("REQ-TEST-001").Status != database.StatusComplete {
		t.Fatal("a read-only tool rewrote the stored status")
	}
}

func TestMCPVerifyNeverPromotesToCompleteInRequiredMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s, tmp, dbPath := attestServer(t, "required")
	script := filepath.Join(tmp, "emit.sh")
	must(t, os.WriteFile(script, []byte("#!/bin/sh\necho '{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestPromote\"}'\n"), 0o755))
	db, err := database.Load(dbPath)
	must(t, err)
	must(t, db.Add(&database.Requirement{
		ReqID: "REQ-TEST-009", Category: "CORE", RequirementText: "promote me",
		Status: database.StatusMissing, Priority: database.PriorityHigh, Phase: 1, TestFunction: "TestPromote",
	}))
	must(t, db.Save(dbPath))

	callToolJSON(t, s, "verify", map[string]interface{}{"command": "sh " + script})
	after, err := database.Load(dbPath)
	must(t, err)
	if got := after.Get("REQ-TEST-009").Status; got == database.StatusComplete {
		t.Fatal("MCP verify wrote COMPLETE without a broker attestation")
	}
}

func TestMCPVerifyAdvisoryStillPromotes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s, tmp, dbPath := attestServer(t, "")
	script := filepath.Join(tmp, "emit.sh")
	must(t, os.WriteFile(script, []byte("#!/bin/sh\necho '{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestPromote\"}'\n"), 0o755))
	db, err := database.Load(dbPath)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(tmp, "p_test.go"), []byte("package p\n\nfunc TestPromote(t *testing.T) {}\n"), 0o644))
	must(t, db.Add(&database.Requirement{
		ReqID: "REQ-TEST-009", Category: "CORE", RequirementText: "promote me",
		Status: database.StatusMissing, Priority: database.PriorityHigh, Phase: 1,
		TestModule: "p_test.go", TestFunction: "TestPromote",
	}))
	must(t, db.Save(dbPath))
	callToolJSON(t, s, "verify", map[string]interface{}{"command": "sh " + script})
	after, _ := database.Load(dbPath)
	if after.Get("REQ-TEST-009").Status != database.StatusComplete {
		t.Fatal("advisory mode must keep 2.0 promotion behavior")
	}
}

// REQ-MONO-072c: read tools do not count a COMPLETE row whose test reference
// does not resolve, regardless of attestation mode, and never persist the view.
func TestMCPReadToolsExcludeStaleReferenceRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072c")

	s, tmp, dbPath := attestServer(t, "")
	db, err := database.Load(dbPath)
	must(t, err)
	r := db.Get("REQ-TEST-001")
	r.TestModule = "tests/gone_test.go"
	r.TestFunction = "TestGone"
	must(t, db.Save(dbPath))
	before, _ := os.ReadFile(dbPath)
	_ = tmp

	got := callToolJSON(t, s, "status", nil)
	if c, _ := got["complete"].(float64); c != 0 {
		t.Fatalf("status complete = %v, want 0 (stale reference): %v", got["complete"], got)
	}
	after, _ := os.ReadFile(dbPath)
	if string(before) != string(after) {
		t.Fatal("read tool rewrote the database")
	}
}

// REQ-MONO-072d: MCP verify refuses to record COMPLETE for an unresolved
// reference with the same error the CLI gives, and never reaches COMPLETE.
func TestMCPVerifyRefusesCompleteForUnresolvedReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	s, tmp, dbPath := attestServer(t, "") // advisory: MCP verify may mint COMPLETE
	script := filepath.Join(tmp, "emit.sh")
	must(t, os.WriteFile(script, []byte("#!/bin/sh\necho '{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestPromote\"}'\n"), 0o755))
	db, err := database.Load(dbPath)
	must(t, err)
	must(t, db.Add(&database.Requirement{
		ReqID: "REQ-TEST-009", Category: "CORE", RequirementText: "promote me",
		Status: database.StatusMissing, Priority: database.PriorityHigh, Phase: 1,
		TestModule: "tests/gone_test.go", TestFunction: "TestPromote",
	}))
	must(t, db.Save(dbPath))

	got := callToolJSON(t, s, "verify", map[string]interface{}{"command": "sh " + script})

	after, err := database.Load(dbPath)
	must(t, err)
	if st := after.Get("REQ-TEST-009").Status; st == database.StatusComplete {
		t.Fatal("MCP verify recorded COMPLETE for a requirement whose test file does not exist")
	}
	var refusal string
	for _, it := range got["items"].([]interface{}) {
		m := it.(map[string]interface{})
		if m["req_id"] == "REQ-TEST-009" {
			refusal, _ = m["reference_refused"].(string)
		}
	}
	for _, want := range []string{"gone_test.go", "rtmx audit refs --fix"} {
		if !strings.Contains(refusal, want) {
			t.Errorf("reference_refused = %q, missing %q", refusal, want)
		}
	}
}

// REQ-MONO-072d: a resolved reference still promotes in advisory mode.
func TestMCPVerifyStillPromotesResolvedReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	s, tmp, dbPath := attestServer(t, "")
	script := filepath.Join(tmp, "emit.sh")
	must(t, os.WriteFile(script, []byte("#!/bin/sh\necho '{\"Action\":\"pass\",\"Package\":\"p\",\"Test\":\"TestPromote\"}'\n"), 0o755))
	must(t, os.WriteFile(filepath.Join(tmp, "p_test.go"), []byte("package p\nfunc TestPromote(t *testing.T) {}\n"), 0o644))
	db, err := database.Load(dbPath)
	must(t, err)
	must(t, db.Add(&database.Requirement{
		ReqID: "REQ-TEST-010", Category: "CORE", RequirementText: "promote me",
		Status: database.StatusMissing, Priority: database.PriorityHigh, Phase: 1,
		TestModule: "p_test.go", TestFunction: "TestPromote",
	}))
	must(t, db.Save(dbPath))
	callToolJSON(t, s, "verify", map[string]interface{}{"command": "sh " + script})
	after, err := database.Load(dbPath)
	must(t, err)
	if st := after.Get("REQ-TEST-010").Status; st != database.StatusComplete {
		t.Fatalf("status = %s, want COMPLETE for a resolved reference", st)
	}
}

// REQ-MONO-072d: test_function lists (A|B) mean the same in MCP verify as in
// rtmx verify: all named tests must run and pass.
func TestFindMatchingTestListSemantics(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	pass := func(n string) testResult { return testResult{name: n, passed: true} }
	fail := func(n string) testResult { return testResult{name: n, failed: true} }

	if tr := findMatchingTest([]testResult{pass("TestA"), pass("TestB")}, "TestA|TestB"); tr == nil || !tr.passed || tr.failed {
		t.Errorf("all pass: %+v", tr)
	}
	if tr := findMatchingTest([]testResult{pass("TestA")}, "TestA|TestB"); tr != nil {
		t.Errorf("a named test that did not run must not promote: %+v", tr)
	}
	if tr := findMatchingTest([]testResult{pass("TestA"), fail("TestB")}, "TestA|TestB"); tr == nil || tr.passed || !tr.failed {
		t.Errorf("one failure fails the row: %+v", tr)
	}
	if tr := findMatchingTest([]testResult{fail("TestA")}, "TestA|TestB"); tr == nil || !tr.failed {
		t.Errorf("a failure outranks a missing test: %+v", tr)
	}
	if tr := findMatchingTest([]testResult{pass("TestA"), {name: "TestB"}}, "TestA|TestB"); tr != nil {
		t.Errorf("a skipped test counts as not run: %+v", tr)
	}
	if tr := findMatchingTest([]testResult{pass("pkg::TestA")}, "TestA"); tr == nil || !tr.passed {
		t.Errorf("single name unchanged: %+v", tr)
	}
}

// REQ-MONO-072d: set_status refuses COMPLETE; when the cause is an unresolved
// reference it gives the same error verify does.
func TestMCPSetStatusCompleteNamesUnresolvedReference(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072d")

	s, _, dbPath := attestServer(t, "")
	db, err := database.Load(dbPath)
	must(t, err)
	r := db.Get("REQ-TEST-001")
	r.Status = database.StatusPartial
	r.TestModule = "tests/gone_test.go"
	r.TestFunction = "TestGone"
	must(t, db.Save(dbPath))

	text := callToolText(t, s, "set_status", map[string]interface{}{"req_id": "REQ-TEST-001", "status": "COMPLETE", "agent_id": "a"})
	for _, want := range []string{"gone_test.go", "rtmx audit refs --fix"} {
		if !strings.Contains(text, want) {
			t.Errorf("set_status error %q missing %q", text, want)
		}
	}
	after, _ := database.Load(dbPath)
	if after.Get("REQ-TEST-001").Status == database.StatusComplete {
		t.Fatal("set_status wrote COMPLETE")
	}
}
