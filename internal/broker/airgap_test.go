package broker

import (
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
)

func TestAirGapVerificationCompletesThroughLocalBroker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069i")

	dir, sha := gitRepo(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ag := &AirGapClient{
		Local: Client{Broker: Config{
			WorkDir: dir,
			Command: okCommand(),
			Key:     priv,
		}},
		Dial: func(network, address string) error {
			t.Fatalf("unexpected dial %s %s", network, address)
			return nil
		},
	}
	res, err := ag.SubmitCommit("REQ-MONO-069i", sha)
	if err != nil {
		t.Fatal(err)
	}
	if res.Attestation == nil || res.Attestation.CommitSHA != sha {
		t.Fatalf("attestation = %+v", res.Attestation)
	}
}

func TestAirGapRunDoesNotAttemptOutboundNetworkCall(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069i") // AC2: run does not attempt outbound network call

	dir, sha := gitRepo(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dialed := false
	ag := &AirGapClient{
		Local: Client{Broker: Config{
			WorkDir: dir,
			Command: okCommand(),
			Key:     priv,
		}},
		Dial: func(network, address string) error {
			dialed = true
			return nil
		},
	}
	if _, err := ag.SubmitCommit("REQ-MONO-069i", sha); err != nil {
		t.Fatal(err)
	}
	if dialed || ag.OutboundCalls() != 0 {
		t.Fatalf("outbound dial attempted: dialed=%v calls=%d", dialed, ag.OutboundCalls())
	}
}

func TestAirGapSubmitBatchCompletesWithoutOutboundDial(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069i") // AC1: air-gapped verify completes through local broker

	dir, sha := gitRepo(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ag := &AirGapClient{
		Local: Client{Broker: Config{
			WorkDir: dir,
			Command: okCommand(),
			Key:     priv,
		}},
		Dial: func(network, address string) error {
			t.Fatalf("unexpected dial %s %s", network, address)
			return nil
		},
	}
	recs, err := ag.SubmitBatch([]string{"REQ-MONO-069i"}, sha)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) == 0 || recs[0].CommitSHA != sha {
		t.Fatalf("recs = %+v", recs)
	}
	if ag.OutboundCalls() != 0 {
		t.Fatalf("outbound calls = %d", ag.OutboundCalls())
	}
}
