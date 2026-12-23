package cmd

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestBrokerCIAttestProducesSameShapeAsLocalBroker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069h") // AC1: CI and local verify under the same rules
	rtmx.Req(t, "REQ-MONO-069h") // AC2: covers commit SHA, command, and output hash

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir, sha := gitRepoForCI(t)
	cmdArgv := []string{"true"}
	output := []byte("ci-ok\n")

	// Local broker path.
	local, err := (broker.Config{WorkDir: dir, Command: cmdArgv, Key: priv}).Run(broker.Request{
		RequirementID: "REQ-MONO-069h",
		CommitSHA:     sha,
		Gate:          broker.GateResult{TestsPassed: 1},
	})
	if err != nil {
		t.Fatal(err)
	}

	// CI path via the shipped command surface.
	keyPath := filepath.Join(t.TempDir(), "ci.key")
	if err := os.WriteFile(keyPath, priv, 0o600); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(t.TempDir(), "out.txt")
	if err := os.WriteFile(outFile, output, 0o644); err != nil {
		t.Fatal(err)
	}
	// Put RTM under dir so attestationDir resolves.
	rtmDir := filepath.Join(dir, ".rtmx")
	if err := os.MkdirAll(rtmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(rtmDir, "database.csv")
	if err := os.WriteFile(dbPath, []byte("req_id,status\nREQ-MONO-069h,PARTIAL\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ciAttestKeyPath, ciAttestCommand, ciAttestOutputFile, ciAttestCommit = keyPath, "true", outFile, sha
	t.Cleanup(func() { ciAttestKeyPath, ciAttestCommand, ciAttestOutputFile, ciAttestCommit = "", "", "", "" })

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	// Minimal config file so LoadConfig finds the database.
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	root := newBrokerCmd()
	root.SetArgs([]string{"ci-attest", "REQ-MONO-069h", "--key", keyPath, "--command", "true", "--output-file", outFile, "--commit", sha})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}

	store := attestation.Store{Dir: filepath.Join(rtmDir, "attestations")}
	ciRec, err := store.Load("REQ-MONO-069h")
	if err != nil || ciRec == nil {
		t.Fatalf("load ci attestation: %v %#v", err, ciRec)
	}
	if err := attestation.Verify(pub, *local.Attestation); err != nil {
		t.Fatalf("local verify: %v", err)
	}
	if err := attestation.Verify(pub, *ciRec); err != nil {
		t.Fatalf("ci verify: %v", err)
	}
	wantCmd := strings.Join(cmdArgv, " ")
	wantHash := attestation.HashOutput(output)
	if ciRec.CommitSHA != sha || ciRec.Command != wantCmd || ciRec.OutputHash != wantHash {
		t.Fatalf("ci record = %+v, want sha=%s cmd=%q hash=%s", ciRec, sha, wantCmd, wantHash)
	}
	if local.Attestation.Command != ciRec.Command {
		t.Fatalf("command mismatch local=%q ci=%q", local.Attestation.Command, ciRec.Command)
	}
}

func TestLoadCIPrivateKeyKeepsBinaryWhitespaceBytes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069h") // CI signing key load must not trim raw key bytes

	priv := make([]byte, ed25519.PrivateKeySize)
	for i := range priv {
		priv[i] = byte(i + 1)
	}
	priv[0] = ' '
	priv[len(priv)-1] = '\n'

	path := filepath.Join(t.TempDir(), "ci.key")
	if err := os.WriteFile(path, priv, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadCIPrivateKey(path)
	if err != nil {
		t.Fatalf("load 64-byte key with whitespace bytes: %v", err)
	}
	if !bytes.Equal(got, priv) {
		t.Fatalf("loaded key mutated: got %d bytes", len(got))
	}

	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 3)
	}
	seed[len(seed)-1] = '\t'
	seedPath := filepath.Join(t.TempDir(), "seed.key")
	if err := os.WriteFile(seedPath, seed, 0o600); err != nil {
		t.Fatal(err)
	}
	gotSeed, err := loadCIPrivateKey(seedPath)
	if err != nil {
		t.Fatalf("load 32-byte seed with trailing tab: %v", err)
	}
	if len(gotSeed) != ed25519.PrivateKeySize {
		t.Fatalf("seed expand length %d", len(gotSeed))
	}

	plain := make([]byte, ed25519.PrivateKeySize)
	for i := range plain {
		plain[i] = byte(i + 7)
	}
	plain[len(plain)-1] = 0x7f
	withNewline := append(append([]byte{}, plain...), '\n')
	nlPath := filepath.Join(t.TempDir(), "ci-nl.key")
	if err := os.WriteFile(nlPath, withNewline, 0o600); err != nil {
		t.Fatal(err)
	}
	gotNL, err := loadCIPrivateKey(nlPath)
	if err != nil {
		t.Fatalf("load 64-byte key plus trailing newline file: %v", err)
	}
	if !bytes.Equal(gotNL, plain) {
		t.Fatalf("newline-terminated key file mutated: got %d bytes", len(gotNL))
	}
}

func TestBrokerCIAttestRejectsInRepoKey(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069h") // AC3: key must not live inside the repository

	dir := t.TempDir()
	keyPath := filepath.Join(dir, "evil.key")
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, priv, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: .rtmx/database.csv\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, ".rtmx", "database.csv"), []byte("req_id,status\n"), 0o644)

	cwd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(cwd) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	root := newBrokerCmd()
	root.SetArgs([]string{"ci-attest", "REQ-X", "--key", keyPath, "--command", "true", "--commit", strings.Repeat("a", 40)})
	err = root.Execute()
	if err == nil || !strings.Contains(err.Error(), "must not live inside the repository") {
		t.Fatalf("err = %v", err)
	}
}

// gitRepoForCI creates a tiny git repo and returns (dir, headSHA). Shared shape
// with broker tests without importing their helpers.
func gitRepoForCI(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("checkout", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "f"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "f")
	run("commit", "-q", "-m", "init")
	c := exec.Command("git", "rev-parse", "HEAD")
	c.Dir = dir
	out, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	return dir, strings.TrimSpace(string(out))
}
