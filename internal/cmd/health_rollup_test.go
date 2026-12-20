package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
	"github.com/spf13/cobra"
)

func writeRollupProject(t *testing.T, dir, csvBody, remotesYAML string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".rtmx"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "rtmx:\n  database: .rtmx/database.csv\n"
	if remotesYAML != "" {
		cfg += "  sync:\n    remotes:\n" + remotesYAML
	}
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "config.yaml"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	header := "req_id,category,subcategory,requirement_text,target_value,test_module,test_function,validation_method,status,priority,phase,notes,effort_weeks,dependencies,blocks,assignee,sprint,started_date,completed_date,requirement_file,external_id\n"
	if err := os.WriteFile(filepath.Join(dir, ".rtmx", "database.csv"), []byte(header+csvBody), 0o644); err != nil {
		t.Fatal(err)
	}
}

func remoteYAML(alias, path string) string {
	return "      " + alias + ":\n        repo: example/" + alias + "\n        database: .rtmx/database.csv\n        path: " + path + "\n"
}

func runHealthIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	var jsonOutput, rollup bool
	root := &cobra.Command{Use: "rtmx", SilenceUsage: true, SilenceErrors: true}
	cmd := &cobra.Command{
		Use: "health",
		RunE: func(cmd *cobra.Command, args []string) error {
			healthJSON = jsonOutput
			healthRollup = rollup
			defer func() { healthJSON = false; healthRollup = false }()
			return runHealth(cmd, args)
		},
	}
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "output as JSON")
	cmd.Flags().BoolVar(&rollup, "rollup", false, "sync-backed cross-repo health rollup")
	root.AddCommand(cmd)
	return executeCommand(root, append([]string{"health"}, args...)...)
}

// TestHealthRollupReflectsChildAndFailsClosed covers REQ-MONO-081b AC1.
func TestHealthRollupReflectsChildAndFailsClosed(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-081b")
	t.Setenv("RTMX_ENTITLEMENT", "team")

	parent := t.TempDir()
	child := t.TempDir()
	writeRollupProject(t, child, "REQ-FW-001,CORE,,firmware req,,,,,PARTIAL,HIGH,1,,,,,,,,,,\n", "")
	writeRollupProject(t, parent,
		"REQ-SYS-001,CORE,,system req,,,,,COMPLETE,HIGH,1,,,sync:firmware:REQ-FW-001,,,,,,,\n",
		remoteYAML("firmware", child),
	)

	out, err := runHealthIn(t, parent, "--rollup")
	if err != nil && !strings.Contains(out, "firmware") {
		t.Fatalf("rollup should still report the child: err=%v\n%s", err, out)
	}
	if !strings.Contains(out, "firmware") {
		t.Fatalf("rollup missing child alias firmware:\n%s", out)
	}
	if !strings.Contains(out, "PARTIAL") && !strings.Contains(strings.ToLower(out), "partial") {
		t.Fatalf("rollup should reflect child PARTIAL status:\n%s", out)
	}

	missing := filepath.Join(t.TempDir(), "gone")
	writeRollupProject(t, parent,
		"REQ-SYS-001,CORE,,system req,,,,,COMPLETE,HIGH,1,,,sync:firmware:REQ-FW-001,,,,,,,\n",
		remoteYAML("firmware", missing),
	)
	failOut, failErr := runHealthIn(t, parent, "--rollup")
	if failErr == nil {
		t.Fatalf("unreachable child must exit non-zero:\n%s", failOut)
	}
	if !strings.Contains(failOut, "firmware") {
		t.Fatalf("unreachable child must be named in output:\n%s", failOut)
	}
}

// TestHealthRollupDoesNotOmitFailedChildren covers REQ-MONO-081b AC2.
func TestHealthRollupDoesNotOmitFailedChildren(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-081b")
	t.Setenv("RTMX_ENTITLEMENT", "enterprise")

	parent := t.TempDir()
	okChild := t.TempDir()
	writeRollupProject(t, okChild, "REQ-FW-001,CORE,,firmware req,,,,,COMPLETE,HIGH,1,,,,,,,,,,\n", "")
	writeRollupProject(t, parent,
		"REQ-SYS-001,CORE,,system req,,,,,COMPLETE,HIGH,1,,,sync:firmware:REQ-FW-001|sync:ghost:REQ-GH-001,,,,,,,\n",
		remoteYAML("firmware", okChild),
	)

	out, err := runHealthIn(t, parent, "--rollup")
	if err == nil {
		t.Fatalf("unauthorized child must keep the aggregate from going green:\n%s", out)
	}
	if !strings.Contains(out, "ghost") {
		t.Fatalf("unauthorized child ghost was omitted from the aggregate:\n%s", out)
	}
	if !strings.Contains(out, "firmware") {
		t.Fatalf("reachable child firmware missing from aggregate:\n%s", out)
	}
	if strings.Contains(out, "Status: HEALTHY") || strings.Contains(out, `"status":"HEALTHY"`) {
		t.Fatalf("aggregate reported HEALTHY while a child failed:\n%s", out)
	}
}

// TestHealthRollupCapsDepthAtImmediateChildren covers REQ-MONO-081b AC3.
func TestHealthRollupCapsDepthAtImmediateChildren(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-081b")
	t.Setenv("RTMX_ENTITLEMENT", "team")

	parent := t.TempDir()
	child := t.TempDir()
	grandchild := t.TempDir()
	writeRollupProject(t, grandchild, "REQ-AV-001,CORE,,avionics req,,,,,COMPLETE,HIGH,1,,,,,,,,,,\n", "")
	writeRollupProject(t, child,
		"REQ-FW-001,CORE,,firmware req,,,,,COMPLETE,HIGH,1,,,sync:avionics:REQ-AV-001,,,,,,,\n",
		remoteYAML("avionics", grandchild),
	)
	writeRollupProject(t, parent,
		"REQ-SYS-001,CORE,,system req,,,,,COMPLETE,HIGH,1,,,sync:firmware:REQ-FW-001,,,,,,,\n",
		remoteYAML("firmware", child),
	)

	out, err := runHealthIn(t, parent, "--rollup")
	if err != nil && !strings.Contains(out, "firmware") {
		t.Fatalf("depth-1 rollup failed before reporting firmware: %v\n%s", err, out)
	}
	if !strings.Contains(out, "firmware") {
		t.Fatalf("immediate child firmware missing:\n%s", out)
	}
	if strings.Contains(out, "avionics") {
		t.Fatalf("rollup walked past immediate children into avionics:\n%s", out)
	}
}

// TestLocalHealthStaysNeverGates covers REQ-MONO-081b AC4.
func TestLocalHealthStaysNeverGates(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-081b")
	t.Setenv("RTMX_ENTITLEMENT", "")

	parent := t.TempDir()
	child := t.TempDir()
	writeRollupProject(t, child, "REQ-FW-001,CORE,,firmware req,,,,,COMPLETE,HIGH,1,,,,,,,,,,\n", "")
	writeRollupProject(t, parent,
		"REQ-SYS-001,CORE,,system req,,,,,COMPLETE,HIGH,1,,,sync:firmware:REQ-FW-001,,,,,,,\n",
		remoteYAML("firmware", child),
	)

	out, err := runHealthIn(t, parent)
	if err != nil && strings.Contains(strings.ToLower(err.Error()+out), "entitlement") {
		t.Fatalf("local health must stay never_gates: %v\n%s", err, out)
	}
	if strings.Contains(out, "crossrepo_rollup") {
		t.Fatalf("local health must not run Sync-backed rollup:\n%s", out)
	}
	if strings.Contains(strings.ToLower(out), "orphaned") && strings.Contains(out, "sync:firmware:REQ-FW-001") {
		t.Fatalf("local health treated a sync: link as an orphaned dependency:\n%s", out)
	}

	denied, denyErr := runHealthIn(t, parent, "--rollup")
	if denyErr == nil {
		t.Fatalf("rollup without Team/Enterprise must fail closed:\n%s", denied)
	}
	if !strings.Contains(strings.ToLower(denyErr.Error()+denied), "team or enterprise") {
		t.Fatalf("rollup denial should name Team or Enterprise: %v\n%s", denyErr, denied)
	}
}
