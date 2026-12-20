//go:build !linux

package broker

import (
	"os"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestStartRunCgroupIsNoopOffLinux(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077b") // AC3: cgroup memory/pids bounds (soft-skip if unavailable)

	cg, err := startRunCgroup(os.Getpid(), runLimits{MaxMemoryBytes: 1 << 20, MaxPIDs: 4})
	if err != nil {
		t.Fatal(err)
	}
	if cg != nil {
		t.Fatal("non-Linux startRunCgroup must be a soft no-op")
	}
}
