package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

type evalEnv struct {
	repo, sha, repoID string
	priv              ed25519.PrivateKey
	pubPath           string
	store             attestation.Store
	reg               Registry
}

func newEvalEnv(t *testing.T) *evalEnv {
	t.Helper()
	repo, sha := gitRepo(t)
	id, err := RepoIdentity(repo)
	if err != nil {
		t.Fatal(err)
	}
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	pubPath := filepath.Join(t.TempDir(), "verify.pub")
	if err := WritePublicKey(pubPath, priv); err != nil {
		t.Fatal(err)
	}
	return &evalEnv{
		repo: repo, sha: sha, repoID: id, priv: priv, pubPath: pubPath,
		store: attestation.Store{Dir: filepath.Join(t.TempDir(), "attestations")},
		reg:   Registry{Dir: t.TempDir()},
	}
}

func (e *evalEnv) sign(t *testing.T, reqID string, mutate func(*attestation.Payload)) {
	t.Helper()
	p := attestation.Payload{
		RequirementID: reqID, CommitSHA: e.sha, Command: "make test",
		OutputHash: attestation.HashOutput([]byte("ok")), RepoID: e.repoID,
		Tier: attestation.TierLocalIsolated,
		EnvironmentDigest: []attestation.EnvDigest{
			{Kind: "argv", Digest: attestation.HashArgv([]string{"make", "test"})},
		},
	}
	if mutate != nil {
		mutate(&p)
	}
	rec, err := attestation.SignV2(e.priv, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.Save(*rec); err != nil {
		t.Fatal(err)
	}
}

func (e *evalEnv) evaluator(mode Mode) Evaluator {
	return Evaluator{ProjectDir: e.repo, Store: e.store, PublicKeyPath: e.pubPath, RegistryDir: e.reg.Dir, Mode: mode}
}

func dbWith(t *testing.T, rows map[string]database.Status) *database.Database {
	t.Helper()
	db := database.NewDatabase()
	for id, st := range rows {
		if err := db.Add(&database.Requirement{ReqID: id, Status: st}); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestEvaluateAttestedCompleteStaysComplete(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	e := newEvalEnv(t)
	e.sign(t, "REQ-A-001", nil)
	for _, mode := range []Mode{ModeAdvisory, ModeRequired} {
		got, sum := e.evaluator(mode).Evaluate(dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete}))
		r := got["REQ-A-001"]
		if r.Effective != database.StatusComplete || r.Reason != "" {
			t.Fatalf("mode %s: %+v", mode, r)
		}
		if sum.Attested != 1 || sum.Unattested != 0 {
			t.Fatalf("mode %s: summary %+v", mode, sum)
		}
	}
}

func TestEvaluateRequiredDemotesUnattestedAdvisoryReports(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	e := newEvalEnv(t)
	db := dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete})

	req, sum := e.evaluator(ModeRequired).Evaluate(db)
	if req["REQ-A-001"].Effective != database.StatusPartial || req["REQ-A-001"].Reason != ReasonNoAttestation {
		t.Fatalf("required: %+v", req["REQ-A-001"])
	}
	if sum.Unattested != 1 || sum.ByReason[ReasonNoAttestation] != 1 {
		t.Fatalf("required summary: %+v", sum)
	}

	adv, _ := e.evaluator(ModeAdvisory).Evaluate(db)
	if adv["REQ-A-001"].Effective != database.StatusComplete || adv["REQ-A-001"].Reason != ReasonNoAttestation {
		t.Fatalf("advisory must keep COMPLETE and still report the reason: %+v", adv["REQ-A-001"])
	}
}

func TestEvaluateRejectionReasons(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	cases := []struct {
		name   string
		setup  func(t *testing.T, e *evalEnv)
		reason Reason
	}{
		{"forged signature", func(t *testing.T, e *evalEnv) {
			realKeyID := attestation.KeyID(e.priv.Public().(ed25519.PublicKey))
			_, other, _ := ed25519.GenerateKey(rand.Reader)
			e.priv = other // claims the published key_id but signs with a different key
			e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.KeyID = realKeyID })
		}, ReasonBadSignature},
		{"legacy v1 record without repo id", func(t *testing.T, e *evalEnv) {
			e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.RepoID = "" })
		}, ReasonLegacyAttestation},
		{"attestation for another repository", func(t *testing.T, e *evalEnv) {
			e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.RepoID = strings.Repeat("c", 40) })
		}, ReasonWrongRepo},
		{"commit not in this history", func(t *testing.T, e *evalEnv) {
			e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.CommitSHA = strings.Repeat("d", 40) })
		}, ReasonCommitNotInHistory},
		{"command differs from the registered one", func(t *testing.T, e *evalEnv) {
			if err := e.reg.Register(e.repoID, []string{"make", "real-tests"}); err != nil {
				t.Fatal(err)
			}
			e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.Command = "true" })
		}, ReasonCommandMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEvalEnv(t)
			tc.setup(t, e)
			got, _ := e.evaluator(ModeRequired).Evaluate(dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete}))
			r := got["REQ-A-001"]
			if r.Reason != tc.reason || r.Effective != database.StatusPartial {
				t.Fatalf("got %+v, want reason %s and PARTIAL", r, tc.reason)
			}
		})
	}
}

func TestEvaluateMissingPublicKeyIsItsOwnReason(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	e := newEvalEnv(t)
	e.sign(t, "REQ-A-001", nil)
	ev := e.evaluator(ModeRequired)
	ev.PublicKeyPath = filepath.Join(t.TempDir(), "absent.pub")
	got, _ := ev.Evaluate(dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete}))
	if got["REQ-A-001"].Reason != ReasonNoPublicKey || got["REQ-A-001"].Effective != database.StatusPartial {
		t.Fatalf("got %+v", got["REQ-A-001"])
	}
}

func TestEvaluateLeavesNonCompleteRowsAlone(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	e := newEvalEnv(t)
	rows := map[string]database.Status{
		"REQ-A-001": database.StatusPartial,
		"REQ-A-002": database.StatusMissing,
		"REQ-A-003": database.StatusNotStarted,
	}
	got, sum := e.evaluator(ModeRequired).Evaluate(dbWith(t, rows))
	for id, st := range rows {
		if got[id].Effective != st || got[id].Reason != "" {
			t.Fatalf("%s: %+v", id, got[id])
		}
	}
	if sum.Unattested != 0 || sum.Attested != 0 {
		t.Fatalf("summary %+v", sum)
	}
}

func TestEvaluateMissingRegistryDoesNotFailAttestation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	// A CI machine verifies with only the public key; it has no registry.
	e := newEvalEnv(t)
	e.sign(t, "REQ-A-001", nil)
	ev := e.evaluator(ModeRequired)
	ev.RegistryDir = filepath.Join(t.TempDir(), "no-such-registry")
	got, _ := ev.Evaluate(dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete}))
	if got["REQ-A-001"].Effective != database.StatusComplete {
		t.Fatalf("got %+v", got["REQ-A-001"])
	}
}

func TestParseModeDefaultsToAdvisory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	for in, want := range map[string]Mode{"": ModeAdvisory, "advisory": ModeAdvisory, "required": ModeRequired, "REQUIRED": ModeRequired} {
		got, err := ParseMode(in)
		if err != nil || got != want {
			t.Fatalf("ParseMode(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := ParseMode("strict"); err == nil {
		t.Fatal("unknown mode accepted")
	}
}

// A derived parent has no test of its own, so no broker run can attest it; its
// assurance is its children's. The evaluator must not count it as unattested
// nor demote it (REQ-MONO-072n).
func TestEvaluateExemptRowsAreNeitherCountedNorDemoted(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072n")

	e := newEvalEnv(t)
	e.sign(t, "REQ-A-001", nil)
	db := dbWith(t, map[string]database.Status{
		"REQ-A-001": database.StatusComplete,
		"REQ-P-001": database.StatusComplete,
	})
	for _, mode := range []Mode{ModeAdvisory, ModeRequired} {
		ev := e.evaluator(mode)
		ev.Exempt = func(r *database.Requirement) bool { return r.ReqID == "REQ-P-001" }
		got, sum := ev.Evaluate(db)
		if p := got["REQ-P-001"]; p.Effective != database.StatusComplete || p.Reason != "" {
			t.Fatalf("mode %s: exempt row changed: %+v", mode, p)
		}
		if sum.Attested != 1 || sum.Unattested != 0 {
			t.Fatalf("mode %s: exempt row counted: %+v", mode, sum)
		}
	}
}

func (e *evalEnv) evaluatorWithCatalog(mode Mode, cat Catalog) Evaluator {
	ev := e.evaluator(mode)
	ev.CatalogDir = cat.Dir
	return ev
}

// REQ-MONO-073g: with no registry entry the evaluator cross-checks the
// attested command against the catalog entry that matches the project.
func TestEvaluateCrossChecksCatalogCommand(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073g")
	skipWindowsPack(t) // the fixture repository has no ok.sh on Windows, so no catalog entry matches

	e := newEvalEnv(t)
	cat := catalogWith(t, CatalogEntry{Name: "shell", Detect: []string{"ok.sh"}, Command: []string{"make", "check"}})
	e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.Command = "make check" })
	e.sign(t, "REQ-A-002", func(p *attestation.Payload) { p.Command = "rm -rf /" })
	db := dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete, "REQ-A-002": database.StatusComplete})
	got, _ := e.evaluatorWithCatalog(ModeAdvisory, cat).Evaluate(db)
	if got["REQ-A-001"].Reason != "" {
		t.Fatalf("catalog-conforming record rejected: %+v", got["REQ-A-001"])
	}
	if got["REQ-A-002"].Reason != ReasonCommandMismatch {
		t.Fatalf("non-catalog command accepted: %+v", got["REQ-A-002"])
	}
}

func TestEvaluateRegistryEntryBeatsCatalogForCommandCheck(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073g")

	e := newEvalEnv(t)
	cat := catalogWith(t, CatalogEntry{Name: "shell", Detect: []string{"ok.sh"}, Command: []string{"make", "check"}})
	if err := e.reg.Register(e.repoID, []string{"make", "test"}); err != nil {
		t.Fatal(err)
	}
	e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.Command = "make test" })
	e.sign(t, "REQ-A-002", func(p *attestation.Payload) { p.Command = "make check" })
	db := dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete, "REQ-A-002": database.StatusComplete})
	got, _ := e.evaluatorWithCatalog(ModeAdvisory, cat).Evaluate(db)
	if got["REQ-A-001"].Reason != "" || got["REQ-A-002"].Reason != ReasonCommandMismatch {
		t.Fatalf("registry must win over catalog: %+v %+v", got["REQ-A-001"], got["REQ-A-002"])
	}
}

func TestEvaluateRejectsAttestationForAnotherProject(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-073c")
	rtmx.Req(t, "REQ-MONO-073g")

	e := newEvalEnv(t)
	sub := filepath.Join(e.repo, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	e.sign(t, "REQ-A-001", func(p *attestation.Payload) { p.ProjectDir = "sub" })
	e.sign(t, "REQ-A-002", func(p *attestation.Payload) { p.ProjectDir = "other" })
	e.sign(t, "REQ-A-003", nil) // legacy / root-unbound record
	db := dbWith(t, map[string]database.Status{"REQ-A-001": database.StatusComplete, "REQ-A-002": database.StatusComplete, "REQ-A-003": database.StatusComplete})

	inSub := e.evaluator(ModeAdvisory)
	inSub.ProjectDir = sub
	got, _ := inSub.Evaluate(db)
	if got["REQ-A-001"].Reason != "" {
		t.Fatalf("record for this project rejected: %+v", got["REQ-A-001"])
	}
	if got["REQ-A-002"].Reason != ReasonWrongProject {
		t.Fatalf("record for another project accepted: %+v", got["REQ-A-002"])
	}
	if got["REQ-A-003"].Reason != "" {
		t.Fatalf("record that predates project binding must still verify: %+v", got["REQ-A-003"])
	}

	// From the repository root, a record bound to "sub" is not this project's.
	atRoot, _ := e.evaluator(ModeAdvisory).Evaluate(db)
	if atRoot["REQ-A-001"].Reason != ReasonWrongProject {
		t.Fatalf("root accepted a sub-project record: %+v", atRoot["REQ-A-001"])
	}
}
