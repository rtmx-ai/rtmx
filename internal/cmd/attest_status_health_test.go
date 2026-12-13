package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

const attestCSVHeader = "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id\n"

func (f *attestFixture) writeDB(t *testing.T, statuses map[string]string) {
	t.Helper()
	var b strings.Builder
	b.WriteString(attestCSVHeader)
	ids := make([]string, 0, len(statuses))
	for id := range statuses {
		ids = append(ids, id)
	}
	// Stable order.
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	for _, id := range ids {
		fmt.Fprintf(&b, "%s,CAT,Sub,text %s,,tests/x_test.go,TestX,Unit Test,%s,HIGH,1,,1,,,,,,,,\n", id, id, statuses[id])
	}
	must(t, os.WriteFile(f.dbPath, []byte(b.String()), 0o644))
	// The rows cite tests/x_test.go::TestX; make that reference resolve so these
	// tests exercise attestation only (references: REQ-MONO-072c).
	must(t, os.MkdirAll(filepath.Join(f.dir, "tests"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.dir, "tests", "x_test.go"), []byte("package tests\n\nfunc TestX(t *testing.T) {}\n"), 0o644))
}

func runStatusJSONIn(t *testing.T, dir string) (statusJSONOutput, map[string]any, string) {
	t.Helper()
	old, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer func() { _ = os.Chdir(old) }()
	root := createStatusTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"status", "--json"})
	must(t, root.Execute())
	var typed statusJSONOutput
	if err := json.Unmarshal(buf.Bytes(), &typed); err != nil {
		t.Fatalf("status json: %v\n%s", err, buf.String())
	}
	var raw map[string]any
	_ = json.Unmarshal(buf.Bytes(), &raw)
	return typed, raw, buf.String()
}

func TestStatusRequiredModeDoesNotCountUnattestedComplete(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i") // AC2: unattested COMPLETE reads as PARTIAL in status/health
	rtmx.Req(t, "REQ-MONO-069f") // AC1: missing attestation → not COMPLETE

	f := newAttestFixture(t, "required")
	f.writeDB(t, map[string]string{"REQ-A-001": "COMPLETE", "REQ-A-002": "COMPLETE"})
	f.attest(t, "REQ-A-002")
	st, raw, _ := runStatusJSONIn(t, f.dir)
	if st.Complete != 1 || st.Partial != 1 {
		t.Fatalf("complete=%d partial=%d, want 1 and 1 (unattested row must not count)", st.Complete, st.Partial)
	}
	att, ok := raw["attestation"].(map[string]any)
	if !ok {
		t.Fatalf("status --json lacks attestation object: %v", raw)
	}
	if att["mode"] != "required" || att["attested"] != float64(1) || att["unattested"] != float64(1) {
		t.Fatalf("attestation = %v", att)
	}
	reasons, _ := att["reasons"].(map[string]any)
	if reasons["no_attestation"] != float64(1) {
		t.Fatalf("reasons = %v", reasons)
	}
}

func TestStatusRequiredModeCountsVerifiedAttestation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069f") // AC2: verifying signature → COMPLETE

	f := newAttestFixture(t, "required")
	f.writeDB(t, map[string]string{"REQ-OK-001": "COMPLETE", "REQ-BAD-001": "COMPLETE"})
	f.attest(t, "REQ-OK-001")
	// Corrupt the second row's attestation so the signature fails verification.
	badPath := filepath.Join(filepath.Dir(f.dbPath), "attestations", "REQ-BAD-001.json")
	must(t, os.MkdirAll(filepath.Dir(badPath), 0o755))
	must(t, os.WriteFile(badPath, []byte(`{"requirement_id":"REQ-BAD-001","commit_sha":"deadbeef","command":"make test","output_hash":"00","signature":"AAAA","schema":"rtmx.attestation/v2","tier":"local-isolated","key_id":"x","environment_digest":[]}`+"\n"), 0o644))

	st, raw, _ := runStatusJSONIn(t, f.dir)
	if st.Complete != 1 || st.Partial != 1 {
		t.Fatalf("complete=%d partial=%d, want 1 verified COMPLETE and 1 failed-signature PARTIAL", st.Complete, st.Partial)
	}
	att, ok := raw["attestation"].(map[string]any)
	if !ok {
		t.Fatalf("status --json lacks attestation object: %v", raw)
	}
	if att["attested"] != float64(1) || att["unattested"] != float64(1) {
		t.Fatalf("attestation = %v", att)
	}
}

func TestStatusAdvisoryCountsButReports(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "")
	f.writeDB(t, map[string]string{"REQ-A-001": "COMPLETE", "REQ-A-002": "COMPLETE"})
	st, raw, _ := runStatusJSONIn(t, f.dir)
	if st.Complete != 2 {
		t.Fatalf("advisory complete = %d, want 2", st.Complete)
	}
	att, _ := raw["attestation"].(map[string]any)
	if att["mode"] != "advisory" || att["unattested"] != float64(2) {
		t.Fatalf("attestation = %v", att)
	}

	// Text mode prints the actionable summary.
	old, _ := os.Getwd()
	must(t, os.Chdir(f.dir))
	defer func() { _ = os.Chdir(old) }()
	root := createStatusTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"status"})
	must(t, root.Execute())
	out := buf.String()
	for _, want := range []string{"Attestation:", "2 of 2", "no_attestation", "rtmx verify --update --attest", "verify.attestation: required"} {
		if !strings.Contains(out, want) {
			t.Fatalf("status output lacks %q:\n%s", want, out)
		}
	}
}

func TestStatusAllAttestedIsQuiet(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "required")
	f.writeDB(t, map[string]string{"REQ-A-001": "COMPLETE"})
	f.attest(t, "REQ-A-001")
	st, _, _ := runStatusJSONIn(t, f.dir)
	if st.Complete != 1 {
		t.Fatalf("complete = %d", st.Complete)
	}
	old, _ := os.Getwd()
	must(t, os.Chdir(f.dir))
	defer func() { _ = os.Chdir(old) }()
	root := createStatusTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"status"})
	must(t, root.Execute())
	if strings.Contains(buf.String(), "Attestation:") {
		t.Fatalf("fully attested project printed an attestation warning:\n%s", buf.String())
	}
}

func healthJSONIn(t *testing.T, dir string) (map[string]any, error) {
	t.Helper()
	old, _ := os.Getwd()
	must(t, os.Chdir(dir))
	defer func() { _ = os.Chdir(old) }()
	root := createHealthTestCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetArgs([]string{"health", "--json"})
	err := root.Execute()
	var raw map[string]any
	if jerr := json.Unmarshal(buf.Bytes(), &raw); jerr != nil {
		t.Fatalf("health json: %v\n%s", jerr, buf.String())
	}
	return raw, err
}

func findCheck(t *testing.T, raw map[string]any, name string) map[string]any {
	t.Helper()
	checks, _ := raw["checks"].([]any)
	for _, c := range checks {
		m, _ := c.(map[string]any)
		if m["name"] == name {
			return m
		}
	}
	t.Fatalf("health has no %q check: %v", name, raw)
	return nil
}

func TestHealthRequiredModeFailsOnUnattestedComplete(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "required")
	f.writeDB(t, map[string]string{"REQ-A-001": "COMPLETE"})
	raw, err := healthJSONIn(t, f.dir)
	c := findCheck(t, raw, "attestation")
	if c["status"] != "FAIL" && c["status"] != "fail" {
		t.Fatalf("attestation check = %v, want a failure in required mode", c)
	}
	if err == nil {
		t.Fatal("health exited 0 with unattested COMPLETE rows in required mode")
	}
}

func TestHealthAdvisoryWarnsOnUnattestedComplete(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "")
	f.writeDB(t, map[string]string{"REQ-A-001": "COMPLETE"})
	raw, _ := healthJSONIn(t, f.dir)
	c := findCheck(t, raw, "attestation")
	if c["status"] != "WARN" && c["status"] != "warn" {
		t.Fatalf("attestation check = %v, want a warning in advisory mode", c)
	}
	if blocking, _ := c["is_blocking"].(bool); blocking {
		t.Fatal("advisory attestation warning must not block")
	}
}

func TestHealthAttestedPasses(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "required")
	f.writeDB(t, map[string]string{"REQ-A-001": "COMPLETE"})
	f.attest(t, "REQ-A-001")
	raw, _ := healthJSONIn(t, f.dir)
	c := findCheck(t, raw, "attestation")
	if c["status"] != "PASS" && c["status"] != "pass" {
		t.Fatalf("attestation check = %v, want pass", c)
	}
}
