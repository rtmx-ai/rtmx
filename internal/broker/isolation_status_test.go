package broker

import (
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-076b: a client can tell whether the daemon contains repository code,
// and is warned when it does not.

func TestIsolationWarningByDaemonKind(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")

	if w := (DaemonStatus{Isolation: string(IsolationRunnerAccount)}).IsolationWarning(); w != "" {
		t.Errorf("an isolated daemon must not warn: %q", w)
	}
	for name, st := range map[string]DaemonStatus{
		"same-user": {Isolation: string(IsolationSameUser)},
		"legacy":    {Legacy: true},
		"predates":  {Version: "2.1.0"}, // hello answered but no isolation field
	} {
		w := st.IsolationWarning()
		if !strings.Contains(w, "signing key") {
			t.Errorf("%s: warning should say test code can reach the signing key: %q", name, w)
		}
		if !strings.Contains(w, "attests") {
			t.Errorf("%s: warning should say what the attestation then means: %q", name, w)
		}
	}
}

func TestHelloReportsIsolation(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-076b")

	sock, _ := startServeBroker(t, ServeConfig{Command: okCommand()})
	st, err := Hello(sock)
	if err != nil {
		t.Fatal(err)
	}
	if st.Isolation != string(IsolationSameUser) {
		t.Fatalf("a daemon started with the explicit opt-out reports %q, want same-user", st.Isolation)
	}
}
