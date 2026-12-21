package cmd

import (
	"reflect"
	"testing"

	"github.com/spf13/cobra"
)

// TestIngestResultsAliasDoesNotForkVerify locks REQ-MONO-080d AC2:
// ingest-results is optional. When present it must share verify's RunE
// so results ingest cannot fork a second code path.
func TestIngestResultsAliasDoesNotForkVerify(t *testing.T) {
	var verify *cobra.Command
	var alias *cobra.Command
	for _, c := range rootCmd.Commands() {
		switch c.Name() {
		case "verify":
			verify = c
		case "ingest-results":
			alias = c
		}
	}
	if verify == nil {
		t.Fatal("verify command missing")
	}
	if alias == nil {
		return
	}
	if alias.RunE == nil || verify.RunE == nil {
		t.Fatal("ingest-results and verify must both use RunE")
	}
	if reflect.ValueOf(alias.RunE).Pointer() != reflect.ValueOf(verify.RunE).Pointer() {
		t.Fatal("ingest-results must wrap the same RunE as verify --results")
	}
}
