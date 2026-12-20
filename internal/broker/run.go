package broker

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rtmx-ai/rtmx/internal/attestation"
)

// runMu serializes runs in this process (REQ-MONO-076c).
var runMu sync.Mutex

// Config is broker-owned. The client cannot supply the test command.
type Config struct {
	WorkDir string
	Command []string // argv the broker executes after checkout
	Key     ed25519.PrivateKey
	// MaxPackBytes caps a submitted snapshot; zero means DefaultMaxPackBytes.
	MaxPackBytes int
	// Registry, when set, supplies the command per repository and Command is
	// ignored: unregistered repositories fail closed (REQ-MONO-071j).
	Registry *Registry
	// Catalog, when set with Registry, supplies a runner for repositories with
	// no registry entry, chosen by detecting files in the snapshot. A registry
	// entry always wins (REQ-MONO-073b).
	Catalog *Catalog
	// RegistryOnly disables the catalog: only registered projects verify.
	RegistryOnly bool
	// Trust, when set, requires every absolute or PATH-resolved tool to be
	// owned by a trusted account and unwritable by developers, with the same
	// rule applied to the registry and catalog (REQ-MONO-076d). Nil disables
	// the check; the daemon always sets it unless started with the explicit
	// unsafe flag.
	Trust *TrustPolicy
	// RunAs, when set, is the account every repository-controlled process runs
	// as. It requires a submitted snapshot (REQ-MONO-076b).
	RunAs *RunAs
	// RunTimeout bounds execution time per run; zero means DefaultRunTimeout
	// (REQ-MONO-077b).
	RunTimeout time.Duration
	// MaxOutputBytes caps combined stdout/stderr per run; zero means
	// DefaultMaxOutputBytes (REQ-MONO-077b).
	MaxOutputBytes int
	// MaxRunSpaceBytes caps total regular-file bytes inside runSpace during a
	// run; zero means DefaultMaxRunSpaceBytes (REQ-MONO-077b).
	MaxRunSpaceBytes int64
	// MaxRunSpaceFiles caps total filesystem entries inside runSpace during a
	// run; zero means DefaultMaxRunSpaceFiles (REQ-MONO-077b).
	MaxRunSpaceFiles int
	// MaxMemoryBytes sets cgroup memory.max when Linux cgroup v2 is available;
	// zero means DefaultMaxMemoryBytes (REQ-MONO-077b).
	MaxMemoryBytes int64
	// MaxPIDs sets cgroup pids.max when Linux cgroup v2 is available; zero
	// means DefaultMaxPIDs (REQ-MONO-077b).
	MaxPIDs int
	// LocalDev opts the daemon into the local-dev execution tier (permits
	// 0755/0775 host tools while keeping rtmx-runner key isolation, and stamps
	// tier: "local-dev"). Administrator-configured only (REQ-MONO-077f).
	LocalDev bool
	// quotaPollPeriod overrides the runSpace quota polling interval (tests only).
	quotaPollPeriod time.Duration
}

// GateResult is the structural quality outcome for a run (REQ-MONO-064e).
type GateResult struct {
	TestsPassed    int
	TestsFailed    int
	TestsSkipped   int
	EmptyBody      bool
	ZeroAssertions bool
}

// Request is what a client may submit. Command from the client is ignored.
type Request struct {
	RequirementID string
	// RequirementIDs signs several requirements from one run (the run executes
	// the whole suite once). When set, RequirementID is ignored.
	RequirementIDs []string
	CommitSHA      string
	// ClientCommand is rejected: the broker never executes it (REQ-MONO-069c).
	ClientCommand []string
	// RepoID is the client's claim of repository identity (root commit). It is
	// signed into the attestation; readers compare it with their own
	// repository (REQ-MONO-072i).
	RepoID string
	// ProjectDir is the client's project directory relative to the repository
	// root ("" for the root). It selects the registry entry and the working
	// directory and is signed into the attestation (REQ-MONO-073c).
	ProjectDir string
	// Pack is a git pack of the commit snapshot (see PackCommit). When empty,
	// WorkDir must already be a git repository containing the commit.
	Pack []byte
	// Gate is the structural quality outcome. When Rejected is non-empty, the
	// broker does not sign (REQ-MONO-069c / REQ-MONO-064e).
	Gate GateResult
}

// Result is a signed attestation, or an error explaining refusal.
type Result struct {
	// Attestation is the first record (the only one for a single requirement).
	Attestation *attestation.Record
	// Attestations has one record per requested requirement.
	Attestations []*attestation.Record
	Output       []byte
	// ProtocolVersion is the wire version the broker answered at: 0 for an
	// in-process run or a daemon that predates negotiation (REQ-MONO-075b).
	ProtocolVersion int
}

func requestedIDs(req Request) ([]string, error) {
	ids := req.RequirementIDs
	if len(ids) == 0 {
		ids = []string{req.RequirementID}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, fmt.Errorf("broker: requirement id is required")
		}
		if seen[id] {
			return nil, fmt.Errorf("broker: duplicate requirement id %s", id)
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

func gateRejection(g GateResult) string {
	if g.EmptyBody {
		return "empty-body"
	}
	if g.ZeroAssertions {
		return "zero-assertions"
	}
	if g.TestsSkipped > 0 && g.TestsPassed == 0 && g.TestsFailed == 0 {
		return "skipped"
	}
	return ""
}

// Run checks out the submitted commit, runs the configured test command, and
// signs when the structural gate accepts the run.
func (c Config) Run(req Request) (*Result, error) {
	projectDir := strings.TrimSpace(req.ProjectDir)
	if err := ValidateProjectDir(projectDir); err != nil {
		return nil, err
	}
	runner := Runner{Command: c.Command, Dir: projectDir}
	repoID := strings.ToLower(strings.TrimSpace(req.RepoID))
	needCatalog := false
	if c.Registry != nil {
		if repoID == "" {
			return nil, fmt.Errorf("broker: repo_id is required")
		}
		registered, err := c.registry().Resolve(repoID, projectDir)
		switch {
		case err == nil:
			runner = registered
		case errors.Is(err, ErrUnregistered) && c.Catalog != nil && !c.RegistryOnly:
			needCatalog = true
		case errors.Is(err, ErrUnregistered) && c.RegistryOnly:
			return nil, fmt.Errorf("%w (the broker is in registry-only mode, so the default-runner catalog is disabled)", err)
		default:
			return nil, err
		}
	}
	if len(runner.Command) == 0 && !needCatalog {
		return nil, fmt.Errorf("broker: configured test command is required")
	}
	if strings.TrimSpace(req.CommitSHA) == "" {
		return nil, fmt.Errorf("broker: commit SHA is required")
	}
	if len(req.ClientCommand) > 0 {
		return nil, fmt.Errorf("broker: client-supplied test command is not allowed")
	}
	ids, err := requestedIDs(req)
	if err != nil {
		return nil, err
	}
	if reason := gateRejection(req.Gate); reason != "" {
		return nil, fmt.Errorf("broker: structural gate rejected run: %s", reason)
	}

	work := c.WorkDir
	if work == "" {
		return nil, fmt.Errorf("broker: work dir is required")
	}
	if c.RunAs != nil && len(req.Pack) == 0 {
		return nil, fmt.Errorf("broker: an isolated run needs a submitted snapshot; the broker does not run code inside a repository it was only given a path to")
	}
	// One run at a time: two runs under one account could read each other.
	runMu.Lock()
	defer runMu.Unlock()
	space, err := newRunSpace(c.WorkDir, c.RunAs)
	if err != nil {
		return nil, err
	}
	defer func() { _ = space.Close() }()
	stateDir := space.State
	sha := strings.ToLower(strings.TrimSpace(req.CommitSHA))
	if len(req.Pack) > 0 {
		limit := c.MaxPackBytes
		if limit <= 0 {
			limit = DefaultMaxPackBytes
		}
		if len(req.Pack) > limit {
			return nil, fmt.Errorf("broker: submitted snapshot too large (%d bytes, limit %d)", len(req.Pack), limit)
		}
		runDir, err := materializePackAs(space.Root, sha, req.Pack, c.RunAs)
		if err != nil {
			return nil, err
		}
		work = runDir
	} else if err := checkoutCommit(work, req.CommitSHA); err != nil {
		return nil, err
	}

	if needCatalog {
		matched, ok, err := c.catalog().Match(work, projectDir)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w (no default-runner catalog entry matches this project)", unregistered(repoID, projectDir))
		}
		runner = matched
	}

	runDir, err := resolveInside(work, runner.Dir)
	if err != nil {
		return nil, err
	}
	if fi, err := os.Stat(runDir); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("broker: project directory %q does not exist in the snapshot", runner.Dir)
	}
	localDev := c.LocalDev || runner.LocalDev
	tier := attestation.TierLocalIsolated
	if localDev {
		tier = attestation.TierLocalDev
	}

	env, err := runnerEnvForMode(stateDir, runner.Env, c.RunAs, c.Trust, localDev)
	if err != nil {
		return nil, err
	}
	argv := append([]string{}, runner.Command...)
	var exe string
	if localDev {
		exe, err = lookPathIn(argv[0], filterLocalDevPath(runnerPath()))
		if err != nil {
			return nil, fmt.Errorf("broker: tool %q not found on PATH: %w", argv[0], err)
		}
		if err := checkLocalDevExecutable(exe, c.RunAs); err != nil {
			return nil, err
		}
	} else {
		// Search the full broker PATH via lookPathTrusted so a tool that exists
		// only in an untrusted directory reports "not trustworthy" rather than
		// "not found", while the child's env carries only trusted PATH entries.
		exe, err = lookPathTrusted(argv[0], runnerPath(), c.Trust)
		if err != nil {
			return nil, err
		}
		if err := validateExecutable(exe, runDir, envValue(env, "PATH"), c.Trust); err != nil {
			return nil, err
		}
		if err := diagnoseRunnerAccess(exe, c.RunAs); err != nil {
			return nil, err
		}
	}
	out, err := runCommandBounded(exe, argv[1:], runDir, env, c.RunAs, runLimits{
		Timeout:          c.RunTimeout,
		MaxOutputBytes:   c.MaxOutputBytes,
		MaxRunSpaceBytes: c.MaxRunSpaceBytes,
		MaxRunSpaceFiles: c.MaxRunSpaceFiles,
		MaxMemoryBytes:   c.MaxMemoryBytes,
		MaxPIDs:          c.MaxPIDs,
		quotaPollPeriod:  c.quotaPollPeriod,
	})
	if err != nil {
		return nil, err
	}

	outHash := attestation.HashOutput(out)
	envDigests := buildEnvironmentDigests(argv, runner.Env, exe, tier)
	recs := make([]*attestation.Record, 0, len(ids))
	for _, id := range ids {
		rec, err := attestation.SignV2(c.Key, attestation.Payload{
			RequirementID:     id,
			CommitSHA:         sha,
			Command:           strings.Join(runner.Command, " "),
			OutputHash:        outHash,
			RepoID:            req.RepoID,
			ProjectDir:        projectDir,
			Tier:              tier,
			EnvironmentDigest: envDigests,
		})
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	return &Result{Attestation: recs[0], Attestations: recs, Output: out}, nil
}

func buildEnvironmentDigests(argv []string, extraEnv map[string]string, exe string, tier attestation.Tier) []attestation.EnvDigest {
	toolDigest := attestation.HashDigest([]byte(exe))
	if fi, err := os.Stat(exe); err == nil && fi.Mode().IsRegular() && fi.Size() <= 64<<20 {
		if raw, rerr := os.ReadFile(exe); rerr == nil {
			toolDigest = attestation.HashDigest(raw)
		}
	}
	return []attestation.EnvDigest{
		{Kind: "argv", Digest: attestation.HashArgv(argv)},
		{Kind: "env", Name: "runner.env", Digest: attestation.HashEnvMap(extraEnv)},
		{Kind: "policy", Name: "execution_tier", Digest: attestation.HashDigest([]byte("tier=" + string(tier)))},
		{Kind: "tool", Name: filepath.Base(exe), Digest: toolDigest},
	}
}

func envValue(env []string, key string) string {
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			return strings.TrimPrefix(kv, key+"=")
		}
	}
	return ""
}

func checkoutCommit(dir, sha string) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return fmt.Errorf("broker: work dir is not a git repo: %w", err)
	}
	cmd := exec.Command("git", "-C", dir, "checkout", "--detach", sha)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("broker: checkout %s: %w\n%s", sha, err, out)
	}
	return nil
}

// registry and catalog return the admin sources with the run's trust policy
// applied, without mutating the caller's values.
func (c Config) registry() Registry {
	r := *c.Registry
	if r.Trust == nil {
		r.Trust = c.Trust
	}
	return r
}

func (c Config) catalog() Catalog {
	k := *c.Catalog
	if k.Trust == nil {
		k.Trust = c.Trust
	}
	return k
}
