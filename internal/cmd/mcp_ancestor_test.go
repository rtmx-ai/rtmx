package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestMCPAncestorDiscoveryFromProjectSubdirectory(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071a")

	root := setupMCPTestProject(t, testDBHeader)
	sub := filepath.Join(root, "pkg", "internal")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	rootDB := filepath.Join(root, ".rtmx", "database.csv")
	subDB := filepath.Join(sub, ".rtmx", "database.csv")

	stderr, err := runMCPStdioEOF(t, sub)
	if err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("mcp-server from subdirectory: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(stderr, rootDB) {
		t.Fatalf("expected ancestor database %s in stderr, got %q", rootDB, stderr)
	}
	if strings.Contains(stderr, subDB) {
		t.Fatalf("subdirectory database %s leaked into stderr: %q", subDB, stderr)
	}
}
