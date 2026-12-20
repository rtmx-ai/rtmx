package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/hoststate"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestHostStateWriterChangeWithoutFixtureUpdateFailsCI(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	pin, err := hoststate.LoadPin(filepath.Join(root, "testdata", "host-state", "GATE.json"))
	if err != nil {
		t.Fatalf("host-state GATE.json missing: %v", err)
	}
	if err := hoststate.Check(root, pin); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".github", "workflows", "ci.yml")); err != nil {
		t.Fatal(err)
	}
}
