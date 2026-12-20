package cmd

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestAirGapSelectedFromFlagEnvAndConfig(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069i")

	ou := verifyAirgap
	t.Cleanup(func() { verifyAirgap = ou })

	verifyAirgap = false
	t.Setenv("RTMX_AIRGAP", "")
	if airGapSelected(nil) {
		t.Fatal("expected air-gap off by default")
	}

	verifyAirgap = true
	if !airGapSelected(nil) {
		t.Fatal("flag should enable air-gap")
	}
	verifyAirgap = false

	t.Setenv("RTMX_AIRGAP", "1")
	if !airGapSelected(nil) {
		t.Fatal("RTMX_AIRGAP=1 should enable air-gap")
	}
	t.Setenv("RTMX_AIRGAP", "")

	cfg := &config.Config{}
	cfg.RTMX.Verify.Airgap = true
	if !airGapSelected(cfg) {
		t.Fatal("verify.airgap config should enable air-gap")
	}
}

func TestNewBrokerSubmitterWrapsAirGapClient(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-069i") // AC3: shipped CLI selects AirGapClient

	t.Setenv("RTMX_AIRGAP", "1")
	s := newBrokerSubmitter(t.TempDir(), false)
	ag, ok := s.(*broker.AirGapClient)
	if !ok {
		t.Fatalf("submitter type %T, want *broker.AirGapClient", s)
	}
	dialed := false
	ag.Dial = func(network, address string) error {
		dialed = true
		return nil
	}
	if err := ag.TryOutbound("tcp", "example.com:443"); err != nil && !dialed {
		t.Fatalf("TryOutbound: %v", err)
	}
	if ag.OutboundCalls() == 0 {
		t.Fatal("expected outbound dial counter to increment")
	}
	// SubmitBatch must still refuse after a dial was recorded.
	_, err := ag.SubmitBatch([]string{"REQ-MONO-069i"}, strings.Repeat("a", 40))
	if err == nil || !strings.Contains(err.Error(), "outbound") {
		t.Fatalf("SubmitBatch after dial: err=%v", err)
	}
}

func TestWrapAirGapSubmitterIdempotent(t *testing.T) {
	c := broker.Client{RepoDir: t.TempDir()}
	w1 := wrapAirGapSubmitter(c)
	w2 := wrapAirGapSubmitter(w1)
	if _, ok := w2.(*broker.AirGapClient); !ok {
		t.Fatalf("got %T", w2)
	}
}
