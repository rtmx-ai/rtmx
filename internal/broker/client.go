package broker

import (
	"fmt"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/attestation"
)

// Client is the rtmx verify side of the local broker (REQ-MONO-069d).
type Client struct {
	Broker     Config
	SocketPath string // when set (or when the default socket is up), dial the daemon
	// RepoDir is the repository to verify. When set, the client sends a
	// snapshot of the commit and the repository identity, so the broker needs
	// no access to the developer's working tree (REQ-MONO-072i).
	RepoDir string
}

// SubmitCommit asks the broker to verify at commitSHA. A results file is not
// authority for the run and is not accepted as a substitute for the commit.
func (c Client) SubmitCommit(requirementID, commitSHA string) (*Result, error) {
	return c.submit([]string{requirementID}, commitSHA)
}

// SubmitBatch asks the broker to verify commitSHA once and sign every listed
// requirement from that single run.
func (c Client) SubmitBatch(requirementIDs []string, commitSHA string) ([]*attestation.Record, error) {
	res, err := c.submit(requirementIDs, commitSHA)
	if err != nil {
		return nil, err
	}
	return res.Attestations, nil
}

func (c Client) submit(ids []string, commitSHA string) (*Result, error) {
	sha := strings.TrimSpace(commitSHA)
	if sha == "" {
		return nil, fmt.Errorf("verify: commit SHA is required")
	}
	req := Request{
		CommitSHA: sha,
		// No ClientCommand, no results file: the broker checks out and runs.
		Gate: GateResult{TestsPassed: 1},
	}
	if len(ids) == 1 {
		req.RequirementID = ids[0]
	} else {
		req.RequirementIDs = ids
	}
	if c.RepoDir != "" {
		id, err := RepoIdentity(c.RepoDir)
		if err != nil {
			return nil, err
		}
		pack, err := PackCommit(c.RepoDir, strings.ToLower(sha))
		if err != nil {
			return nil, err
		}
		prefix, err := ProjectPrefix(c.RepoDir)
		if err != nil {
			return nil, err
		}
		req.RepoID = id
		req.ProjectDir = prefix
		req.Pack = pack
	}
	// An explicit in-process broker (unit tests, CI signer harnesses) is the
	// caller's intent and wins over whatever daemon this machine runs.
	if c.Broker.Key != nil && (len(c.Broker.Command) > 0 || c.Broker.Registry != nil) {
		return c.Broker.Run(req)
	}
	sock := c.SocketPath
	if sock == "" {
		sock = DefaultBrokerSocket()
	}
	// A pinned socket (advisory steady state or RTMX_VERIFIER_SOCKET) never
	// elevates. Required / --attest leaves SocketPath empty so an unreachable
	// or unhealthy broker may repair once (REQ-MONO-069j / REQ-MONO-071i).
	if c.SocketPath != "" {
		return DialSubmit(sock, req)
	}
	if liveBrokerHealth(sock) != HealthHealthy {
		if err := EnsureBrokerInstalled(EnsureOptions{SocketPath: sock}); err != nil {
			return nil, err
		}
	}
	return DialSubmit(sock, req)
}

// liveBrokerHealth classifies the packaged broker. Tests replace it.
var liveBrokerHealth = func(sock string) string {
	return DiagnoseBroker(DiagnoseOptions{
		SocketReachable: SocketReachable(sock),
	}).Health
}

// SubmitResultsFile is refused. A results file alone is not authority
// (REQ-MONO-069d / REQ-MONO-069e).
func (c Client) SubmitResultsFile(_ string) (*Result, error) {
	return nil, fmt.Errorf("verify: results file is not authority; submit a commit SHA to the broker (`%s`)", BrokerInstallHint)
}
