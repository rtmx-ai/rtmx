package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-069b is superseded by REQ-MONO-076b: a dedicated account for the
// whole daemon was not a boundary, because repository test code ran as that
// account and could read the key it owned. The daemon now runs as root, owns
// the key, and executes repository code as an unprivileged runner account.

func TestPackagedUnitsRunTheDaemonAsRootWithARunnerAccount(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")

	for name, rel := range map[string]string{
		"systemd": filepath.Join("systemd", "verify.service"),
		"launchd": filepath.Join("launchd", "com.rtmx.verify.plist"),
	} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "packaging", rel))
		if err != nil {
			t.Fatal(err)
		}
		body := string(raw)
		if strings.Contains(body, "User=") || strings.Contains(body, "<key>UserName</key>") {
			t.Errorf("%s: the daemon must run as root (no User/UserName), it drops to the runner for repository code:\n%s", name, body)
		}
		if !strings.Contains(body, "--runner-user") || !strings.Contains(body, "rtmx-runner") {
			t.Errorf("%s: unit must pass --runner-user rtmx-runner:\n%s", name, body)
		}
	}
}
