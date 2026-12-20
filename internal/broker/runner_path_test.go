package broker

import (
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076e: the runner's PATH carries no language toolchain the broker
// installed. Only the Go toolchain copy (a Go project's own compiler) is there.
func TestRunnerPathCarriesNoMachineLanguageToolchain(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076e") // AC3: runner PATH has no machine Python toolchain
	if runtime.GOOS == "windows" {
		t.Skip("POSIX PATH")
	}
	if strings.Contains(runnerPath(), "/opt/rtmx/toolchain/python") {
		t.Fatalf("runner PATH includes a machine Python toolchain: %s", runnerPath())
	}
}
