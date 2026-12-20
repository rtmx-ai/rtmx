package agentpack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestMCPPublicContractAddsHealthBindingFields(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071b")

	root := filepath.Join("..", "..")
	contract, err := os.ReadFile(filepath.Join(root, "docs", "MCP_PUBLIC_CONTRACT.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(contract)
	for _, field := range []string{"project_root", "db_path", "binding_source"} {
		if !strings.Contains(text, field) {
			t.Fatalf("MCP_PUBLIC_CONTRACT.md missing additive health field %s", field)
		}
	}
	if !strings.Contains(text, "flag") || !strings.Contains(text, "ancestor") {
		t.Fatal("MCP_PUBLIC_CONTRACT.md should name binding sources flag and ancestor")
	}

	version, err := os.ReadFile(filepath.Join(root, "plugins", "rtmx", "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(string(version))
	if got == "2.1.0" {
		t.Fatal("additive MCP health fields require a pack minor bump from 2.1.0")
	}
}
