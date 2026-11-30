package broker

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// startRegistryBroker runs the daemon the way production does: empty WorkDir,
// admin registry, no baked command. It returns the socket and public key.
func startRegistryBroker(t *testing.T, reg Registry) (string, ed25519.PublicKey) {
	t.Helper()
	return startServeBroker(t, ServeConfig{RegistryDir: reg.Dir})
}

// startServeBroker runs the daemon with cfg (socket, key, and work dir filled in).
func startServeBroker(t *testing.T, cfg ServeConfig) (string, ed25519.PublicKey) {
	t.Helper()
	skipWindowsPack(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sock := shortSock(t, "reg")
	t.Cleanup(func() { _ = os.Remove(sock) })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	serveErr := make(chan error, 1)
	go func() {
		cfg.SocketPath = sock
		cfg.WorkDir = t.TempDir()
		cfg.Key = priv
		cfg.AllowSameUserRunner = true
		serveErr <- Serve(ctx, cfg)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !SocketReachable(sock) {
		select {
		case err := <-serveErr:
			t.Fatalf("serve exited early: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("broker socket never became reachable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return sock, pub
}

func TestClientVerifiesRealProjectThroughSocketWithRegistry(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	repo, sha := gitRepo(t)
	id, err := RepoIdentity(repo)
	if err != nil {
		t.Fatal(err)
	}
	reg := Registry{Dir: t.TempDir()}
	if err := reg.Register(id, okCommand()); err != nil {
		t.Fatal(err)
	}
	sock, _ := startRegistryBroker(t, reg)

	client := Client{SocketPath: sock, RepoDir: repo}
	res, err := client.SubmitCommit("REQ-X-001", sha)
	if err != nil {
		t.Fatalf("submit through socket: %v", err)
	}
	if res.Attestation == nil {
		t.Fatal("no attestation")
	}
	if res.Attestation.CommitSHA != sha || res.Attestation.RepoID != id {
		t.Fatalf("attestation = %+v, want commit %s repo %s", res.Attestation, sha, id)
	}
}

func TestClientUnregisteredRepoGetsRegistrationInstructions(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071j")

	repo, sha := gitRepo(t)
	sock, _ := startRegistryBroker(t, Registry{Dir: t.TempDir()})
	_, err := Client{SocketPath: sock, RepoDir: repo}.SubmitCommit("REQ-X-001", sha)
	if err == nil || !strings.Contains(err.Error(), "rtmx broker register") {
		t.Fatalf("err = %v, want registration instructions", err)
	}
}

func TestClientRejectsEmptyCommitSHA(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	if _, err := (Client{}).SubmitCommit("REQ-X-001", " "); err == nil {
		t.Fatal("empty commit sha accepted")
	}
}
