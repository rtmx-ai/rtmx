package broker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-075e: registry and catalog entries carry a schema marker; entries
// without one load as v0; entries newer than this daemon are refused with the
// daemon version and a remedy, never guessed at.

const repoIDForSchemaTests = "3e4e769338c395da497f2f09fb7b2ecb467d9b80"

func readFileT(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNewRegistryEntriesCarryTheSchemaMarker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075e")

	r := Registry{Dir: t.TempDir()}
	if err := r.RegisterProject(repoIDForSchemaTests, "rtmx", []string{"go", "test", "./..."}); err != nil {
		t.Fatal(err)
	}
	body := readFileT(t, r.entryPath(repoIDForSchemaTests, "rtmx"))
	if !strings.Contains(body, `"schema": "`+RegistrySchemaV1+`"`) {
		t.Fatalf("new entry has no schema marker:\n%s", body)
	}
	if _, err := r.Resolve(repoIDForSchemaTests, "rtmx"); err != nil {
		t.Fatalf("entry with marker does not load: %v", err)
	}
}

func TestUnversionedRegistryEntriesStillLoadAsV0(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075e")

	r := Registry{Dir: t.TempDir()}
	// What the first 2.1.0-dev registry wrote (2.0.x had no registry).
	legacy := `{"repo_id":"` + repoIDForSchemaTests + `","command":["make","test"]}`
	if err := os.WriteFile(r.entryPath(repoIDForSchemaTests, ""), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	rn, err := r.Resolve(repoIDForSchemaTests, "")
	if err != nil {
		t.Fatalf("legacy entry refused: %v", err)
	}
	if strings.Join(rn.Command, " ") != "make test" {
		t.Fatalf("command = %v", rn.Command)
	}
}

func TestNewerRegistrySchemaIsRefusedWithARemedy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075e")

	r := Registry{Dir: t.TempDir()}
	future := `{"schema":"rtmx.registry/v2","repo_id":"` + repoIDForSchemaTests + `","command":["make","test"]}`
	if err := os.WriteFile(r.entryPath(repoIDForSchemaTests, ""), []byte(future), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := r.Resolve(repoIDForSchemaTests, "")
	if err == nil {
		t.Fatal("an entry with an unknown newer schema was accepted")
	}
	msg := err.Error()
	for _, want := range []string{"rtmx.registry/v2", "upgrade", BuildVersion} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should mention %q: %s", want, msg)
		}
	}
}

func TestCatalogEntriesCarryAndHonorTheSchemaMarker(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075e")

	dir := filepath.Join(t.TempDir(), "catalog.d")
	c := Catalog{Dir: dir}
	if err := c.WriteDefaults(); err != nil {
		t.Fatal(err)
	}
	if body := readFileT(t, c.entryPath("go")); !strings.Contains(body, `"schema": "`+CatalogSchemaV1+`"`) {
		t.Fatalf("default catalog entry has no schema marker:\n%s", body)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An entry written before the marker existed still matches.
	legacy := `{"name":"go","detect":["go.mod"],"command":["go","test","./..."]}`
	if err := os.WriteFile(c.entryPath("go"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := c.Match(root, ""); err != nil || !ok {
		t.Fatalf("legacy catalog entry: ok=%v err=%v", ok, err)
	}

	future := `{"schema":"rtmx.catalog/v2","name":"go","detect":["go.mod"],"command":["go","test","./..."]}`
	if err := os.WriteFile(c.entryPath("go"), []byte(future), 0o644); err != nil {
		t.Fatal(err)
	}
	_, _, err := c.Match(root, "")
	if err == nil || !strings.Contains(err.Error(), "upgrade") || !strings.Contains(err.Error(), "rtmx.catalog/v2") {
		t.Fatalf("newer catalog schema should be refused with a remedy: %v", err)
	}
}
