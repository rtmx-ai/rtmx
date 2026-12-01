package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

type attestFixture struct {
	dir, sha, repoID, dbPath string
	priv                     ed25519.PrivateKey
}

// newAttestFixture builds a committed git project with an RTM and a published
// verifier public key, and points the CLI at them via environment overrides.
func newAttestFixture(t *testing.T, mode string) *attestFixture {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "user.email", "t@example.com")
	git("config", "user.name", "t")
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgBody := "rtmx:\n  database: .rtmx/database.csv\n"
	if mode != "" {
		cfgBody += "  verify:\n    attestation: " + mode + "\n"
	}
	must(t, os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfgBody), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "README"), []byte("x\n"), 0o644))
	git("add", "-A")
	git("-c", "commit.gpgsign=false", "commit", "-q", "-m", "init")
	sha := git("rev-parse", "HEAD")
	id, err := broker.RepoIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	pub := filepath.Join(t.TempDir(), "verify.pub")
	must(t, broker.WritePublicKey(pub, priv))
	t.Setenv("RTMX_VERIFIER_PUBKEY", pub)
	t.Setenv("RTMX_VERIFIER_REGISTRY", filepath.Join(t.TempDir(), "none"))
	return &attestFixture{dir: dir, sha: sha, repoID: id, dbPath: filepath.Join(dir, ".rtmx", "database.csv"), priv: priv}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *attestFixture) attest(t *testing.T, reqID string) {
	t.Helper()
	rec, err := attestation.SignV2(f.priv, attestation.Payload{
		RequirementID: reqID, CommitSHA: f.sha, Command: "make test",
		OutputHash: attestation.HashOutput([]byte("ok")), RepoID: f.repoID,
		Tier: attestation.TierLocalIsolated,
		EnvironmentDigest: []attestation.EnvDigest{
			{Kind: "argv", Digest: attestation.HashArgv([]string{"make", "test"})},
		},
	})
	must(t, err)
	must(t, attestation.Store{Dir: filepath.Join(filepath.Dir(f.dbPath), "attestations")}.Save(*rec))
}

func completeDB(t *testing.T, ids ...string) *database.Database {
	t.Helper()
	db := database.NewDatabase()
	for _, id := range ids {
		must(t, db.Add(&database.Requirement{ReqID: id, Status: database.StatusComplete}))
	}
	return db
}

func (f *attestFixture) cfg(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.LoadFromDir(f.dir)
	must(t, err)
	return cfg
}

func TestAttestationViewAdvisoryReportsButKeepsStatus(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "")
	db := completeDB(t, "REQ-A-001")
	rep, err := applyAttestationView(f.cfg(t), f.dir, f.dbPath, db)
	must(t, err)
	if rep.Mode != broker.ModeAdvisory || rep.Summary.Unattested != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if db.Get("REQ-A-001").Status != database.StatusComplete {
		t.Fatal("advisory mode demoted a row")
	}
}

func TestAttestationViewRequiredDemotesUnattested(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "required")
	db := completeDB(t, "REQ-A-001", "REQ-A-002")
	f.attest(t, "REQ-A-002")
	rep, err := applyAttestationView(f.cfg(t), f.dir, f.dbPath, db)
	must(t, err)
	if rep.Mode != broker.ModeRequired || rep.Summary.Attested != 1 || rep.Summary.Unattested != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if db.Get("REQ-A-001").Status != database.StatusPartial {
		t.Fatalf("unattested row status = %s, want PARTIAL", db.Get("REQ-A-001").Status)
	}
	if db.Get("REQ-A-002").Status != database.StatusComplete {
		t.Fatalf("attested row status = %s, want COMPLETE", db.Get("REQ-A-002").Status)
	}
}

func TestAttestationViewRejectsUnknownMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "strict")
	if _, err := applyAttestationView(f.cfg(t), f.dir, f.dbPath, completeDB(t, "REQ-A-001")); err == nil {
		t.Fatal("unknown verify.attestation accepted")
	}
}

// The view never writes: the CSV is evidence, readers compute from it.
func TestAttestationViewDoesNotWriteDatabase(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	f := newAttestFixture(t, "required")
	must(t, os.WriteFile(f.dbPath, []byte("req_id,status\n"), 0o644))
	before, _ := os.ReadFile(f.dbPath)
	_, err := applyAttestationView(f.cfg(t), f.dir, f.dbPath, completeDB(t, "REQ-A-001"))
	must(t, err)
	after, _ := os.ReadFile(f.dbPath)
	if string(before) != string(after) {
		t.Fatal("applyAttestationView modified the database file")
	}
}
