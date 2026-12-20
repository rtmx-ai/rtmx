package broker

import (
	"errors"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

var errElevateDenied = errors.New("denied")

func TestVerifyDegradedBrokerElevatesAtMostOnceThenCompletes(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071i")

	health := HealthDegraded
	calls := 0
	opts := EnsureOptions{
		SocketPath: "degraded.sock",
		MarkerDir:  t.TempDir(),
		Reachable:  func(string) bool { return true },
		Health:     func() string { return health },
		Elevate: func(argv []string) error {
			calls++
			if len(argv) < 3 || argv[1] != "broker" || argv[2] != "repair" {
				t.Fatalf("argv = %v, want broker repair", argv)
			}
			health = HealthHealthy
			return nil
		},
	}
	if err := EnsureBrokerInstalled(opts); err != nil {
		t.Fatalf("degraded broker repair: %v", err)
	}
	if calls != 1 {
		t.Fatalf("elevate calls = %d, want 1", calls)
	}
	if err := EnsureBrokerInstalled(opts); err != nil {
		t.Fatalf("second verify after repair: %v", err)
	}
	if calls != 1 {
		t.Fatalf("second verify elevated again: calls = %d", calls)
	}
}

func TestVerifyHealthyBrokerNeverElevates(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071i")

	elevated := false
	err := EnsureBrokerInstalled(EnsureOptions{
		SocketPath: "healthy.sock",
		MarkerDir:  t.TempDir(),
		Reachable:  func(string) bool { return true },
		Health:     func() string { return HealthHealthy },
		Elevate: func([]string) error {
			elevated = true
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if elevated {
		t.Fatal("healthy broker must not prompt for elevation")
	}
}

func TestVerifyElevateFailureYieldsRepairRemediation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071i")

	err := EnsureBrokerInstalled(EnsureOptions{
		SocketPath: "unhealthy.sock",
		MarkerDir:  t.TempDir(),
		Reachable:  func(string) bool { return true },
		Health:     func() string { return HealthDegraded },
		Elevate:    func([]string) error { return errElevateDenied },
	})
	if err == nil {
		t.Fatal("expected elevate failure")
	}
	msg := err.Error()
	if !strings.Contains(msg, "rtmx broker repair") {
		t.Fatalf("elevate failure = %q, want 071g remediation rtmx broker repair", msg)
	}
	if strings.Contains(msg, "denied") && !strings.Contains(msg, "rtmx broker repair") {
		t.Fatalf("bare elevate error without remediation: %q", msg)
	}
}
