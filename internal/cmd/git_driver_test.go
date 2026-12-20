package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func writeDriverCSV(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestGitDriverDisjointAdds REQ-MONO-079a AC1: CLI merge of disjoint req_id adds.
func TestGitDriverDisjointAdds(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	header := "req_id,category,requirement_text\n"
	base := writeDriverCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Shared base row\n")
	ours := writeDriverCSV(t, dir, "ours.csv", header+"REQ-A-001,SW,Shared base row\nREQ-A-002,SW,Added on ours\n")
	theirs := writeDriverCSV(t, dir, "theirs.csv", header+"REQ-A-001,SW,Shared base row\nREQ-A-003,SW,Added on theirs\n")

	if err := runGitDriver(gitDriverCmd, []string{base, ours, theirs, "7", "rtm_database.csv"}); err != nil {
		t.Fatalf("git-driver: %v", err)
	}
	got, err := os.ReadFile(ours)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, "REQ-A-002") || !strings.Contains(text, "REQ-A-003") {
		t.Fatalf("merged ours missing disjoint rows:\n%s", text)
	}
}

// TestGitDriverSameReqIDConflictDoesNotClobber REQ-MONO-079a AC2.
func TestGitDriverSameReqIDConflictDoesNotClobber(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	header := "req_id,category,requirement_text\n"
	base := writeDriverCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Original text\n")
	oursBody := header + "REQ-A-001,SW,Ours text\n"
	ours := writeDriverCSV(t, dir, "ours.csv", oursBody)
	theirs := writeDriverCSV(t, dir, "theirs.csv", header+"REQ-A-001,HW,Original text\n")

	err := runGitDriver(gitDriverCmd, []string{base, ours, theirs})
	if err == nil {
		t.Fatal("expected conflict exit")
	}
	got, readErr := os.ReadFile(ours)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != oursBody {
		t.Fatalf("conflict must not rewrite ours:\n%s", got)
	}
}

// TestGitDriverModifyVersusDeleteConflicts REQ-MONO-079a AC3.
func TestGitDriverModifyVersusDeleteConflicts(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	header := "req_id,category,requirement_text\n"
	base := writeDriverCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Original text\n")
	oursBody := header + "REQ-A-001,SW,Edited on ours\n"
	ours := writeDriverCSV(t, dir, "ours.csv", oursBody)
	theirs := writeDriverCSV(t, dir, "theirs.csv", header)

	err := runGitDriver(gitDriverCmd, []string{base, ours, theirs})
	if err == nil {
		t.Fatal("expected modify-versus-delete conflict")
	}
	got, readErr := os.ReadFile(ours)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != oursBody {
		t.Fatalf("modify-versus-delete must not rewrite ours:\n%s", got)
	}
}

// TestGitDriverMalformedCSVLeavesOursUnchanged REQ-MONO-079a AC4.
func TestGitDriverMalformedCSVLeavesOursUnchanged(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	header := "req_id,category,requirement_text\n"
	base := writeDriverCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Shared\n")
	oursBody := header + "REQ-A-001,SW,Shared\n"
	ours := writeDriverCSV(t, dir, "ours.csv", oursBody)
	theirs := writeDriverCSV(t, dir, "theirs.csv", "not,a,valid\n\"unterminated\n")

	err := runGitDriver(gitDriverCmd, []string{base, ours, theirs})
	if err == nil {
		t.Fatal("malformed CSV must exit non-zero")
	}
	got, readErr := os.ReadFile(ours)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != oursBody {
		t.Fatalf("malformed merge must not rewrite ours:\n%s", got)
	}
}

// TestGitDriverRefusesSyncConnectedProject REQ-MONO-079a AC5.
func TestGitDriverRefusesSyncConnectedProject(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-079a")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rtmx.yaml"), []byte("rtmx:\n  database: rtm_database.csv\n  sync:\n    url: https://sync.example.test/sync/acme/main\n    room: main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	header := "req_id,category,requirement_text\n"
	base := writeDriverCSV(t, dir, "base.csv", header+"REQ-A-001,SW,Shared\n")
	oursBody := header + "REQ-A-001,SW,Shared\nREQ-A-002,SW,Ours add\n"
	ours := writeDriverCSV(t, dir, "ours.csv", oursBody)
	theirs := writeDriverCSV(t, dir, "theirs.csv", header+"REQ-A-001,SW,Shared\nREQ-A-003,SW,Theirs add\n")

	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWd) })

	err = runGitDriver(gitDriverCmd, []string{base, ours, theirs, "7", "rtm_database.csv"})
	if err == nil {
		t.Fatal("Sync-connected project must refuse Git CSV merge")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "room") {
		t.Fatalf("refuse message must mention the room, got: %v", err)
	}
	got, readErr := os.ReadFile(ours)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != oursBody {
		t.Fatalf("Sync refuse must not rewrite ours:\n%s", got)
	}
}
