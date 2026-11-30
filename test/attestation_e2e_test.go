package test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func buildGoBinary(t *testing.T, pkg, name string) string {
	t.Helper()
	wd, _ := os.Getwd()
	root := filepath.Dir(wd)
	if runtime.GOOS == "windows" && !strings.HasSuffix(name, ".exe") {
		name += ".exe" // go build -o writes the name verbatim; Windows needs the extension to exec it
	}
	out := filepath.Join(t.TempDir(), name)
	c := exec.Command("go", "build", "-o", out, pkg)
	c.Dir = root
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, b)
	}
	return out
}

func loadDB(t *testing.T, path string) *database.Database {
	t.Helper()
	db, err := database.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func e2eGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// TestAttestationEndToEnd drives the built rtmx and built verify daemon
// binaries on a real git repository: no in-process shortcuts.
// REQ-MONO-072i: the verification moat is wired into the shipped binaries.
func TestAttestationEndToEnd(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")
	if runtime.GOOS == "windows" {
		t.Skip("unix socket broker transport")
	}

	rtmxBin := buildGoBinary(t, "./cmd/rtmx", "rtmx")
	verifyBin := buildGoBinary(t, "./cmd/verify", "verify")

	// Project: one requirement whose test passes, attestation required.
	proj := t.TempDir()
	e2eGit(t, proj, "init", "-q")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(proj, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n  verify:\n    attestation: required\n"), 0o644))
	must(os.WriteFile(filepath.Join(proj, "emit.sh"), []byte("#!/bin/sh\necho \"test tests::test_ok ... ok\"\n"), 0o755))
	// The cited test must exist: references are resolved (REQ-MONO-072c).
	must(os.MkdirAll(filepath.Join(proj, "src"), 0o755))
	must(os.WriteFile(filepath.Join(proj, "src", "lib.rs"), []byte("#[cfg(test)]\nmod tests {\n    #[test]\n    fn test_ok() {}\n}\n"), 0o644))
	must(os.MkdirAll(filepath.Join(proj, ".rtmx"), 0o755))
	dbPath := filepath.Join(proj, ".rtmx", "database.csv")
	db := database.NewDatabase()
	must(db.Add(&database.Requirement{
		ReqID: "REQ-E2E-001", Category: "CORE", RequirementText: "ok works",
		Status: database.StatusMissing, Priority: database.PriorityHigh, Phase: 1,
		TestModule: "src/lib.rs", TestFunction: "tests::test_ok",
	}))
	must(db.Save(dbPath))
	e2eGit(t, proj, "add", "-A")
	e2eGit(t, proj, "commit", "-q", "-m", "project")

	// Broker: the real daemon in registry mode, own key, own socket.
	base, err := os.MkdirTemp("", "rtmx-e2e")
	must(err)
	t.Cleanup(func() { _ = os.RemoveAll(base) })
	sock := filepath.Join(base, "v.sock")
	key := filepath.Join(base, "verify.key")
	pub := filepath.Join(base, "verify.pub")
	registry := filepath.Join(base, "projects.d")
	must(os.MkdirAll(registry, 0o755))
	// Provisioned the way the installer does: raw ed25519 private key, 0600.
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	must(err)
	must(os.WriteFile(key, priv, 0o600))
	daemon := exec.Command(verifyBin, "--socket", sock, "--key", key, "--workdir", filepath.Join(base, "work"), "--registry", registry,
		// The test is not root, so it cannot drop to a runner account; isolation has
		// its own root-only tests (REQ-MONO-076b).
		"--unsafe-same-user-runner")
	must(daemon.Start())
	t.Cleanup(func() { _ = daemon.Process.Kill(); _, _ = daemon.Process.Wait() })
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(sock); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon never created its socket")
		}
		time.Sleep(50 * time.Millisecond)
	}

	env := append(os.Environ(),
		"RTMX_VERIFIER_SOCKET="+sock, "RTMX_VERIFIER_PUBKEY="+pub, "RTMX_VERIFIER_REGISTRY="+registry)
	run := func(args ...string) (string, error) {
		c := exec.Command(rtmxBin, args...)
		c.Dir = proj
		c.Env = env
		out, err := c.CombinedOutput()
		return string(out), err
	}
	status := func() (raw string, attested, unattested int, reasons map[string]int, complete int) {
		t.Helper()
		out, _ := run("status", "--json")
		var s struct {
			Complete    int `json:"complete"`
			Attestation struct {
				Attested   int            `json:"attested"`
				Unattested int            `json:"unattested"`
				Reasons    map[string]int `json:"reasons"`
			} `json:"attestation"`
		}
		i := strings.Index(out, "{")
		if i < 0 || json.Unmarshal([]byte(out[i:]), &s) != nil {
			t.Fatalf("status --json output not JSON:\n%s", out)
		}
		return out, s.Attestation.Attested, s.Attestation.Unattested, s.Attestation.Reasons, s.Complete
	}

	// 1. Unregistered repository: tests pass, but COMPLETE is not written.
	out, _ := run("verify", "--update", "--command", "sh ./emit.sh")
	if got := loadDB(t, dbPath).Get("REQ-E2E-001").Status; got == database.StatusComplete {
		t.Fatalf("COMPLETE written for an unregistered repository:\n%s", out)
	}
	if !strings.Contains(out, "rtmx broker register") {
		t.Fatalf("no registration instructions:\n%s", out)
	}
	e2eGit(t, proj, "checkout", "--", ".")

	// 2. Register, then verify: COMPLETE with a verifying attestation.
	if out, err := run("broker", "register", "--registry-dir", registry, "--", "true"); err != nil {
		t.Fatalf("register: %v\n%s", err, out)
	}
	if out, err := run("verify", "--update", "--command", "sh ./emit.sh"); err != nil {
		t.Fatalf("verify: %v\n%s", err, out)
	}
	if got := loadDB(t, dbPath).Get("REQ-E2E-001").Status; got != database.StatusComplete {
		t.Fatalf("status = %s, want COMPLETE", got)
	}
	if _, att, un, _, complete := status(); att != 1 || un != 0 || complete != 1 {
		t.Fatalf("status attested=%d unattested=%d complete=%d, want 1/0/1", att, un, complete)
	}

	// 3. Forging COMPLETE by hand-editing the CSV gives no attestation.
	forged := loadDB(t, dbPath)
	must(forged.Add(&database.Requirement{
		ReqID: "REQ-E2E-002", Category: "CORE", RequirementText: "forged",
		Status: database.StatusComplete, Priority: database.PriorityHigh, Phase: 1,
	}))
	must(forged.Save(dbPath))
	// A hand-edited COMPLETE with no test reference is not counted at all: the
	// reference rule (REQ-MONO-072k) excludes it before attestation is considered.
	// Only the genuinely attested row remains COMPLETE.
	if _, att, un, reasons, complete := status(); att != 1 || un != 0 || complete != 1 || len(reasons) != 0 {
		t.Fatalf("forged row: attested=%d unattested=%d complete=%d reasons=%v", att, un, complete, reasons)
	}

	// 4. Tampering with the stored attestation is detected.
	attPath := filepath.Join(proj, ".rtmx", "attestations", "REQ-E2E-001.json")
	raw, err := os.ReadFile(attPath)
	must(err)
	tampered := strings.Replace(string(raw), `"output_hash": "e3b0`, `"output_hash": "f3b0`, 1)
	if tampered == string(raw) {
		t.Fatalf("attestation JSON shape unexpected:\n%s", raw)
	}
	must(os.WriteFile(attPath, []byte(tampered), 0o644))
	if _, att, _, reasons, _ := status(); att != 0 || reasons["bad_signature"] != 1 {
		t.Fatalf("tampered attestation accepted: attested=%d reasons=%v", att, reasons)
	}
}
