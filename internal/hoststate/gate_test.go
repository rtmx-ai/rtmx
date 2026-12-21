package hoststate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestHostStateGateFailsWhenWriterChangesWithoutFixtureUpdate(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	root := t.TempDir()
	writer := filepath.Join(root, "writer.go")
	fixture := filepath.Join(root, "fixture.json")
	if err := os.WriteFile(writer, []byte("package writer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pin := Pin{
		Writers:  map[string]string{"writer.go": HashFile(t, writer)},
		Fixtures: map[string]string{"fixture.json": HashFile(t, fixture)},
	}

	if err := os.WriteFile(writer, []byte("package writer\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := Check(root, pin)
	if err == nil {
		t.Fatal("gate must fail when a host-state writer changes without a fixture update")
	}

	if err := os.WriteFile(fixture, []byte("{\"updated\":true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Check(root, pin); err == nil {
		t.Fatal("gate must still fail until pins are refreshed after the fixture update")
	}
}

func TestHostStateGatePassesWhenPinsMatch(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-071k")

	root := t.TempDir()
	writer := filepath.Join(root, "writer.go")
	fixture := filepath.Join(root, "fixture.json")
	if err := os.WriteFile(writer, []byte("package writer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pin := Pin{
		Writers:  map[string]string{"writer.go": HashFile(t, writer)},
		Fixtures: map[string]string{"fixture.json": HashFile(t, fixture)},
	}
	if err := Check(root, pin); err != nil {
		t.Fatal(err)
	}
}

func HashFile(t *testing.T, path string) string {
	t.Helper()
	sum, err := FileSHA256(path)
	if err != nil {
		t.Fatal(err)
	}
	return sum
}
