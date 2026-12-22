package cmd

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/spf13/cobra"
)

func TestInitEmitsAuditRefsCISnippet(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	tmp := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	root := newTestRootCmd()
	buf := new(bytes.Buffer)
	root.SetOut(buf)
	root.SetErr(buf)
	root.SetArgs([]string{"init"})
	if err := root.Execute(); err != nil {
		t.Fatalf("init: %v\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), "rtmx audit refs") {
		t.Fatalf("init must offer rtmx audit refs as a CI step:\n%s", buf.String())
	}
}

func TestBootstrapAgentsEmitsAuditRefsCISnippet(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072f")

	restore := resetBootstrapAgentsFlags()
	t.Cleanup(restore)
	bootstrapAgentsEmit = false

	tmp := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	cmd := &cobra.Command{Use: "agents", RunE: runBootstrapAgents}
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	if err := runBootstrapAgents(cmd, nil); err != nil {
		t.Fatalf("bootstrap agents: %v\n%s", err, buf.String())
	}
	if !strings.Contains(buf.String(), "rtmx audit refs") {
		t.Fatalf("bootstrap agents must offer rtmx audit refs as a CI step:\n%s", buf.String())
	}
}
