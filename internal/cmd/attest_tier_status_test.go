package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestStatusReportsByTierAndWarnsOnPolicyLoosening(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077e")

	f := newAttestFixture(t, "required")
	// Attempt to loosen accepted_tiers in repo rtmx.yaml by requesting local-dev.
	cfgBody := "rtmx:\n  database: .rtmx/database.csv\n  verify:\n    attestation: required\n    accepted_tiers:\n      - local-dev\n      - local-isolated\n"
	must(t, os.WriteFile(filepath.Join(f.dir, ".rtmx", "config.yaml"), []byte(cfgBody), 0o644))

	f.writeDB(t, map[string]string{
		"REQ-ISO-001": "COMPLETE",
		"REQ-DEV-001": "COMPLETE",
	})
	f.attest(t, "REQ-ISO-001")
	devRec, err := attestation.SignV2(f.priv, attestation.Payload{
		RequirementID: "REQ-DEV-001", CommitSHA: f.sha, Command: "make test",
		OutputHash: attestation.HashOutput([]byte("ok")), RepoID: f.repoID,
		Tier: attestation.TierLocalDev,
		EnvironmentDigest: []attestation.EnvDigest{
			{Kind: "argv", Digest: attestation.HashArgv([]string{"make", "test"})},
		},
	})
	must(t, err)
	must(t, attestation.Store{Dir: filepath.Join(filepath.Dir(f.dbPath), "attestations")}.Save(*devRec))

	old, _ := os.Getwd()
	must(t, os.Chdir(f.dir))
	defer func() { _ = os.Chdir(old) }()

	// JSON output reports by_tier, policy_warnings, and only 1 COMPLETE (local-dev rejected).
	rootJSON := createStatusTestCmd()
	bufJSON := new(bytes.Buffer)
	rootJSON.SetOut(bufJSON)
	rootJSON.SetArgs([]string{"status", "--json"})
	must(t, rootJSON.Execute())

	var out struct {
		Complete    int `json:"complete"`
		Attestation struct {
			Attested       int            `json:"attested"`
			Unattested     int            `json:"unattested"`
			ByTier         map[string]int `json:"by_tier"`
			PolicyWarnings []string       `json:"policy_warnings"`
		} `json:"attestation"`
	}
	must(t, json.Unmarshal(bufJSON.Bytes(), &out))
	if out.Complete != 1 || out.Attestation.Attested != 1 || out.Attestation.Unattested != 1 {
		t.Fatalf("unexpected status JSON: %+v", out)
	}
	if out.Attestation.ByTier["local-isolated"] != 1 {
		t.Fatalf("by_tier = %+v, want local-isolated=1", out.Attestation.ByTier)
	}
	if len(out.Attestation.PolicyWarnings) == 0 {
		t.Fatal("expected policy_warnings when repo rtmx.yaml tries to add local-dev")
	}

	// Human output reports Attested tiers breakdown and Policy warning.
	rootText := createStatusTestCmd()
	bufText := new(bytes.Buffer)
	rootText.SetOut(bufText)
	rootText.SetArgs([]string{"status"})
	must(t, rootText.Execute())
	txt := bufText.String()
	if !strings.Contains(txt, "Attested tiers: local-isolated=1") {
		t.Fatalf("human status missing tier breakdown:\n%s", txt)
	}
	if !strings.Contains(txt, "Policy warning:") {
		t.Fatalf("human status missing policy warning:\n%s", txt)
	}
}

func TestBrokerRotateKeyCommandRevokesOldKey(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077l")

	dir := t.TempDir()
	keyPath := filepath.Join(dir, "verify.key")
	policyPath := filepath.Join(dir, "policy.json")

	// First rotation initializes key + policy; second rotation revokes first key.
	out1, err := runBrokerCmd(t, dir, "rotate-key", "--key", keyPath, "--policy", policyPath)
	if err != nil {
		t.Fatalf("initial rotate-key failed: %v", err)
	}
	if !strings.Contains(out1, "activated ed25519:") {
		t.Fatalf("unexpected initial output: %s", out1)
	}
	out2, err := runBrokerCmd(t, dir, "rotate-key", "--revoke", "--key", keyPath, "--policy", policyPath)
	if err != nil {
		t.Fatalf("second rotate-key failed: %v", err)
	}
	if !strings.Contains(out2, "revoked ed25519:") || !strings.Contains(out2, "activated ed25519:") {
		t.Fatalf("unexpected rotation output: %s", out2)
	}
	pol, err := broker.LoadPolicy(policyPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	var active, revoked int
	for _, k := range pol.Keys {
		switch k.Status {
		case broker.KeyStatusActive:
			active++
		case broker.KeyStatusRevoked:
			revoked++
		}
	}
	if active != 1 || revoked != 1 {
		t.Fatalf("policy keys: active=%d revoked=%d, want 1 and 1", active, revoked)
	}
}
