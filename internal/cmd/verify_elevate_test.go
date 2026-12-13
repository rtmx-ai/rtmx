package cmd

import (
	"testing"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestAdvisorySubmitterPinsSocketSoSteadyStateNeverElevates(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069j") // AC1: steady-state verify never prompts (socket pinned)

	t.Setenv("RTMX_VERIFIER_SOCKET", "")
	t.Setenv("RTMX_AIRGAP", "")
	ou := verifyAirgap
	verifyAirgap = false
	t.Cleanup(func() { verifyAirgap = ou })

	s := newBrokerSubmitter(t.TempDir(), false) // elevate=false: advisory steady state
	c, ok := s.(broker.Client)
	if !ok {
		// air-gap wrap would be *AirGapClient; unwrap
		if ag, ok := s.(*broker.AirGapClient); ok {
			c = ag.Local
		} else {
			t.Fatalf("submitter %T", s)
		}
	}
	if c.SocketPath == "" {
		t.Fatal("advisory submitter must pin SocketPath so Client.submit never calls EnsureBrokerInstalled")
	}
	if c.SocketPath != broker.DefaultBrokerSocket() {
		t.Fatalf("SocketPath = %q, want default", c.SocketPath)
	}
}

func TestRequiredSubmitterLeavesSocketUnsetForOneTimeElevate(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069j") // AC2: unreachable broker may elevate at most once

	t.Setenv("RTMX_VERIFIER_SOCKET", "")
	t.Setenv("RTMX_AIRGAP", "")
	s := newBrokerSubmitter(t.TempDir(), true) // elevate=true: required / --attest
	c, ok := s.(broker.Client)
	if !ok {
		t.Fatalf("submitter %T", s)
	}
	if c.SocketPath != "" {
		t.Fatalf("required elevate path must leave SocketPath empty for EnsureBrokerInstalled, got %q", c.SocketPath)
	}
}
