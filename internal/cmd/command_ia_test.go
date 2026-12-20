package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// TestCommandIABootstrapSyncMigrateHelp REQ-MONO-078e AC1:
// bootstrap --help and sync --help distinguish import vs collaborate;
// migrate stays Python-to-Go only.
func TestCommandIABootstrapSyncMigrateHelp(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-078e")

	helpOf := func(cmd interface{ Help() error }, setOut func(*bytes.Buffer)) string {
		t.Helper()
		var buf bytes.Buffer
		setOut(&buf)
		if err := cmd.Help(); err != nil {
			t.Fatalf("help: %v", err)
		}
		return buf.String()
	}

	boot := helpOf(bootstrapCmd, func(buf *bytes.Buffer) {
		bootstrapCmd.SetOut(buf)
		bootstrapCmd.SetErr(buf)
	})
	syncHelp := helpOf(syncCmd, func(buf *bytes.Buffer) {
		syncCmd.SetOut(buf)
		syncCmd.SetErr(buf)
	})
	mig := helpOf(migrateCmd, func(buf *bytes.Buffer) {
		migrateCmd.SetOut(buf)
		migrateCmd.SetErr(buf)
	})

	for _, needle := range []string{"One-shot import", "rtmx sync", "rtmx migrate"} {
		if !strings.Contains(boot, needle) {
			t.Errorf("bootstrap help missing %q:\n%s", needle, boot)
		}
	}
	if !strings.Contains(boot, "not ongoing collaboration") {
		t.Errorf("bootstrap help must say it is not ongoing collaboration:\n%s", boot)
	}

	for _, needle := range []string{"Ongoing collaboration", "rtmx bootstrap", "one-shot import"} {
		if !strings.Contains(syncHelp, needle) {
			t.Errorf("sync help missing %q:\n%s", needle, syncHelp)
		}
	}

	for _, needle := range []string{"Python-to-Go", "rtmx bootstrap", "rtmx sync"} {
		if !strings.Contains(mig, needle) {
			t.Errorf("migrate help missing %q:\n%s", needle, mig)
		}
	}
}
