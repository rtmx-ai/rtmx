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

func TestVerifyHealthyBrokerPromptsZeroTimes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071i") // AC3: healthy broker never prompts

	elevated := false
	err := broker.EnsureBrokerInstalled(broker.EnsureOptions{
		SocketPath: "healthy.sock",
		MarkerDir:  t.TempDir(),
		Reachable:  func(string) bool { return true },
		Health:     func() string { return broker.HealthHealthy },
		Elevate: func([]string) error {
			elevated = true
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if elevated {
		t.Fatal("verify against a healthy broker must prompt zero times")
	}
}
