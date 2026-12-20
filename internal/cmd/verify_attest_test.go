package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// verifyScenario is a committed project whose single requirement has a passing
// test, plus knobs for the broker the CLI talks to.
type verifyScenario struct {
	*attestFixture
	sock string
}

func newVerifyScenario(t *testing.T, mode string) *verifyScenario {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix socket broker transport")
	}
	f := newAttestFixture(t, mode)
	emit := "#!/bin/sh\necho \"test tests::test_ok ... ok\"\n"
	must(t, os.WriteFile(filepath.Join(f.dir, "emit.sh"), []byte(emit), 0o755))
	f.writeDB(t, map[string]string{"REQ-A-001": "MISSING"})
	// The cited test must exist: unresolved references are refused (REQ-MONO-072d).
	must(t, os.MkdirAll(filepath.Join(f.dir, "src"), 0o755))
	must(t, os.WriteFile(filepath.Join(f.dir, "src", "lib.rs"), []byte("#[cfg(test)]\nmod tests {\n    #[test]\n    fn test_ok() {}\n}\n"), 0o644))
	// Point the row at the emitted test.
	body, _ := os.ReadFile(f.dbPath)
	must(t, os.WriteFile(f.dbPath, []byte(strings.Replace(string(body), "tests/x_test.go,TestX", "src/lib.rs,tests::test_ok", 1)), 0o644))
	gitRun(t, f.dir, "add", "-A")
	gitRun(t, f.dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "project")
	f.sha = gitRun(t, f.dir, "rev-parse", "HEAD")
	f.repoID, _ = broker.RepoIdentity(f.dir)
	// By default the CLI cannot reach any broker (explicit socket => no elevation).
	missing := filepath.Join(os.TempDir(), fmt.Sprintf("rtmx-none-%d.sock", time.Now().UnixNano()))
	t.Setenv("RTMX_VERIFIER_SOCKET", missing)
	return &verifyScenario{attestFixture: f, sock: missing}
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// startBroker runs a real daemon in registry mode with the fixture's key.
func (s *verifyScenario) startBroker(t *testing.T, register bool) {
	t.Helper()
	reg := broker.Registry{Dir: t.TempDir()}
	if register {
		must(t, reg.Register(s.repoID, []string{"true"}))
	}
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("rtmx-vb-%d.sock", time.Now().UnixNano()))
	t.Cleanup(func() { _ = os.Remove(sock) })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = broker.Serve(ctx, broker.ServeConfig{
			SocketPath: sock, WorkDir: t.TempDir(), Key: s.priv,
			RegistryDir: reg.Dir, PublicKeyPath: os.Getenv("RTMX_VERIFIER_PUBKEY"),
			AllowSameUserRunner: true,
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !broker.SocketReachable(sock) {
		if time.Now().After(deadline) {
			t.Fatal("broker never became reachable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Setenv("RTMX_VERIFIER_SOCKET", sock)
	s.sock = sock
}

type verifyFlags struct {
	update, attest bool
	results        string
}

func (s *verifyScenario) runVerify(t *testing.T, fl verifyFlags) (string, error) {
	t.Helper()
	old, _ := os.Getwd()
	must(t, os.Chdir(s.dir))
	defer func() { _ = os.Chdir(old) }()
	saved := [5]any{verifyCommand, verifyUpdate, verifyAttest, verifyResults, verifyDryRun}
	defer func() {
		verifyCommand, verifyUpdate, verifyAttest, verifyResults, verifyDryRun =
			saved[0].(string), saved[1].(bool), saved[2].(bool), saved[3].(string), saved[4].(bool)
	}()
	verifyCommand = "sh ./emit.sh"
	verifyUpdate, verifyAttest, verifyResults, verifyDryRun = fl.update, fl.attest, fl.results, false
	verifyForce = true
	cmd := newTestRootCmd()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	err := runVerify(cmd, nil)
	return buf.String(), err
}

func (s *verifyScenario) status(t *testing.T) database.Status {
	t.Helper()
	db, err := database.Load(s.dbPath)
	must(t, err)
	return db.Get("REQ-A-001").Status
}

func (s *verifyScenario) hasAttestation() bool {
	rec, err := attestation.Store{Dir: attestationDir(s.dbPath)}.Load("REQ-A-001")
	return err == nil && rec != nil
}

func TestVerifyUpdateWritesCompleteOnlyWithBrokerAttestation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i") // AC1: verify --update does not write COMPLETE without attestation
	rtmx.Req(t, "REQ-MONO-069d") // AC1: verify --update submits commit SHA via broker

	s := newVerifyScenario(t, "required")
	s.startBroker(t, true)
	out, err := s.runVerify(t, verifyFlags{update: true})
	if err != nil {
		t.Fatalf("verify: %v\n%s", err, out)
	}
	if got := s.status(t); got != database.StatusComplete {
		t.Fatalf("status = %s, want COMPLETE\n%s", got, out)
	}
	if !s.hasAttestation() {
		t.Fatalf("no attestation stored\n%s", out)
	}
	// The stored record verifies and is judged attested by the same rule status uses.
	db, _ := database.Load(s.dbPath)
	ev, err := newEvaluator(s.cfg(t), s.dir, s.dbPath)
	must(t, err)
	eff, sum := ev.Evaluate(db)
	if eff["REQ-A-001"].Reason != "" || sum.Attested != 1 {
		t.Fatalf("evaluation = %+v %+v", eff["REQ-A-001"], sum)
	}
}

func TestVerifyUpdateRequiredWithoutBrokerDoesNotWriteComplete(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i") // AC3: unreachable broker yields PARTIAL plus remediation

	s := newVerifyScenario(t, "required") // broker unreachable
	out, err := s.runVerify(t, verifyFlags{update: true})
	if got := s.status(t); got == database.StatusComplete {
		t.Fatalf("COMPLETE was written without a broker attestation (err=%v)\n%s", err, out)
	}
	if got := s.status(t); got != database.StatusPartial {
		t.Fatalf("status = %s, want PARTIAL (tests passed, unattested)\n%s", got, out)
	}
	if s.hasAttestation() {
		t.Fatal("attestation exists without a broker")
	}
	if !strings.Contains(out, "rtmx broker") {
		t.Fatalf("output lacks broker remediation:\n%s", out)
	}
}

func TestVerifyUpdateAdvisoryWithoutBrokerWritesCompleteAndWarns(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s := newVerifyScenario(t, "") // advisory by default
	out, err := s.runVerify(t, verifyFlags{update: true})
	if err != nil {
		t.Fatalf("verify: %v\n%s", err, out)
	}
	if got := s.status(t); got != database.StatusComplete {
		t.Fatalf("advisory status = %s, want COMPLETE", got)
	}
	if !strings.Contains(out, "unattested") {
		t.Fatalf("advisory output must warn the row is unattested:\n%s", out)
	}
}

func TestVerifyUnregisteredProjectGetsRegistrationInstructions(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	s := newVerifyScenario(t, "required")
	s.startBroker(t, false)
	out, _ := s.runVerify(t, verifyFlags{update: true})
	if got := s.status(t); got == database.StatusComplete {
		t.Fatalf("COMPLETE written for an unregistered project\n%s", out)
	}
	if !strings.Contains(out, "rtmx broker register") {
		t.Fatalf("output lacks registration instructions:\n%s", out)
	}
}

func TestVerifyRefusesToAttestUncommittedChanges(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s := newVerifyScenario(t, "required")
	s.startBroker(t, true)
	must(t, os.WriteFile(filepath.Join(s.dir, "README"), []byte("changed\n"), 0o644))
	out, _ := s.runVerify(t, verifyFlags{update: true})
	if got := s.status(t); got == database.StatusComplete {
		t.Fatalf("COMPLETE written from a dirty tree\n%s", out)
	}
	if s.hasAttestation() {
		t.Fatal("attested a commit that is not what was tested")
	}
	if !strings.Contains(out, "uncommitted") {
		t.Fatalf("output must explain the dirty tree:\n%s", out)
	}
}

func TestVerifyResultsFileCompleteStillRequiresAttestation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s := newVerifyScenario(t, "required")
	resultsPath := filepath.Join(s.dir, "results.json")
	must(t, os.WriteFile(resultsPath, []byte(`[{"marker":{"req_id":"REQ-A-001","test_name":"test_ok","test_file":"tests/test_ok.py","line":1},"passed":true,"duration_ms":1,"error":"","timestamp":"2026-02-17T10:00:00Z"}]`), 0o644))
	_, err := s.runVerify(t, verifyFlags{update: true, results: resultsPath})
	if got := s.status(t); got == database.StatusComplete {
		t.Fatalf("results file alone set COMPLETE (err=%v)", err)
	}

	// With a broker, the same results file yields COMPLETE through attestation.
	s.startBroker(t, true)
	if out, err := s.runVerify(t, verifyFlags{update: true, results: resultsPath}); err != nil {
		t.Fatalf("verify with broker: %v\n%s", err, out)
	}
	if got := s.status(t); got != database.StatusComplete || !s.hasAttestation() {
		t.Fatalf("status = %s attested=%v, want COMPLETE and attested", got, s.hasAttestation())
	}
}

func TestVerifyAttestFlagBackfillsExistingCompleteRows(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s := newVerifyScenario(t, "required")
	// A project upgraded from 2.0.x: COMPLETE in the CSV, no attestation.
	body, _ := os.ReadFile(s.dbPath)
	must(t, os.WriteFile(s.dbPath, []byte(strings.Replace(string(body), ",MISSING,", ",COMPLETE,", 1)), 0o644))
	gitRun(t, s.dir, "add", "-A")
	gitRun(t, s.dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "legacy complete")
	if s.hasAttestation() {
		t.Fatal("precondition: no attestation")
	}
	s.startBroker(t, true)
	out, err := s.runVerify(t, verifyFlags{attest: true})
	if err != nil {
		t.Fatalf("verify --attest: %v\n%s", err, out)
	}
	if !s.hasAttestation() {
		t.Fatalf("--attest did not back-fill an attestation\n%s", out)
	}
}

func TestVerifyAttestFailureIsAnError(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	s := newVerifyScenario(t, "required") // no broker
	body, _ := os.ReadFile(s.dbPath)
	must(t, os.WriteFile(s.dbPath, []byte(strings.Replace(string(body), ",MISSING,", ",COMPLETE,", 1)), 0o644))
	gitRun(t, s.dir, "add", "-A")
	gitRun(t, s.dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "legacy complete")
	if _, err := s.runVerify(t, verifyFlags{attest: true}); err == nil {
		t.Fatal("verify --attest succeeded without a broker")
	}
}
