package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/internal/attestation"
	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// nonWorldWritableTempDir returns a temporary directory whose entire ancestor
// chain has no world-writable (0o002) bit. On macOS t.TempDir() lives under
// /var/folders (already non-world-writable); on Linux t.TempDir() lives under
// /tmp (mode 01777), so we place the test dir under $HOME or the working dir.
func nonWorldWritableTempDir(t *testing.T) string {
	t.Helper()
	candidates := []string{t.TempDir()}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, home)
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		candidates = append(candidates, wd)
	}
	for i, base := range candidates {
		if checkLocalDevExecutable(base, nil) != nil {
			continue
		}
		if i == 0 {
			return base
		}
		dir, err := os.MkdirTemp(base, ".rtmx-localdev-test-*")
		if err != nil {
			continue
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		return dir
	}
	t.Skip("no non-world-writable directory available for local-dev executable fixture")
	return ""
}

func TestLocalDevIsolatesKeyStampsTierAndDiagnosesHomePerms(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077f")
	rtmx.Req(t, "REQ-GO-105")
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	// Create a developer-owned 0755 tool (simulating Homebrew /opt/homebrew/bin)
	// that would fail strict root-only TrustPolicy.
	devBinDir := nonWorldWritableTempDir(t)
	devTool := filepath.Join(devBinDir, "dev-tool.sh")
	if err := os.WriteFile(devTool, []byte("#!/bin/sh\necho dev-ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// In strict mode (LocalDev=false), TrustPolicy refuses the developer-owned tool.
	strictCfg := Config{
		WorkDir: t.TempDir(),
		Key:     priv,
		Command: []string{devTool},
		Trust:   nobodyTrusted,
	}
	if _, err := strictCfg.Run(okReq(id, sha, pack)); err == nil || !strings.Contains(err.Error(), "not trustworthy") {
		t.Fatalf("strict mode must refuse developer-owned tool, got: %v", err)
	}

	// AC1 + AC3: In admin-opted-in local-dev mode (via daemon flag or registry
	// entry), the 0755 developer tool runs even under a strict TrustPolicy and
	// stamps signed tier: "local-dev".
	devCfg := Config{
		WorkDir:  t.TempDir(),
		Key:      priv,
		Command:  []string{devTool},
		Trust:    nobodyTrusted,
		LocalDev: true,
	}
	res, err := devCfg.Run(okReq(id, sha, pack))
	if err != nil {
		t.Fatalf("local-dev run (daemon flag) failed: %v", err)
	}
	if res.Attestation == nil {
		t.Fatal("expected signed attestation")
	}
	if res.Attestation.Schema != attestation.SchemaV2 {
		t.Fatalf("schema = %q, want %q", res.Attestation.Schema, attestation.SchemaV2)
	}
	if res.Attestation.Tier != attestation.TierLocalDev {
		t.Fatalf("tier = %q, want %q", res.Attestation.Tier, attestation.TierLocalDev)
	}
	if err := attestation.Verify(pub, *res.Attestation); err != nil {
		t.Fatalf("local-dev attestation failed Verify: %v", err)
	}

	// Same via admin-owned registry entry with local_dev: true.
	regDir := t.TempDir()
	if err := (Registry{Dir: regDir}).RegisterProjectWithOptions(id, "", []string{devTool}, RegisterOptions{LocalDev: true}); err != nil {
		t.Fatal(err)
	}
	regDevCfg := Config{
		WorkDir:  t.TempDir(),
		Key:      priv,
		Registry: &Registry{Dir: regDir},
	}
	regRes, err := regDevCfg.Run(okReq(id, sha, pack))
	if err != nil {
		t.Fatalf("local-dev run (registry entry) failed: %v", err)
	}
	if regRes.Attestation == nil || regRes.Attestation.Tier != attestation.TierLocalDev {
		t.Fatalf("registry local-dev attestation tier = %+v, want local-dev", regRes.Attestation)
	}

	// World-writable tools are STILL refused even in local-dev mode.
	if runtime.GOOS != "windows" {
		wwTool := filepath.Join(devBinDir, "world-writable.sh")
		if err := os.WriteFile(wwTool, []byte("#!/bin/sh\necho bad\n"), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(wwTool, 0o777); err != nil {
			t.Fatal(err)
		}
		wwCfg := Config{
			WorkDir:  t.TempDir(),
			Key:      priv,
			Command:  []string{wwTool},
			LocalDev: true,
		}
		if _, err := wwCfg.Run(okReq(id, sha, pack)); err == nil || !strings.Contains(err.Error(), "world-writable") || !strings.Contains(err.Error(), wwTool) {
			t.Fatalf("world-writable tool must be refused even in local-dev, got: %v", err)
		}

		// World-writable ancestor directory (e.g. /tmp or 0777 dir) is also refused.
		wwDir := filepath.Join(devBinDir, "ww-dir")
		if err := os.MkdirAll(wwDir, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(wwDir, 0o777); err != nil {
			t.Fatal(err)
		}
		toolInWWDir := filepath.Join(wwDir, "tool.sh")
		if err := os.WriteFile(toolInWWDir, []byte("#!/bin/sh\necho bad\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := checkLocalDevExecutable(toolInWWDir, nil); err == nil || !strings.Contains(err.Error(), "world-writable") {
			t.Fatalf("tool under world-writable ancestor must be refused, got: %v", err)
		}

		// AC4: 0750 and 0700 home-directory ancestors produce an actionable error
		// naming the blocked ancestor and NEVER suggesting chmod 755 ~.
		runner := &RunAs{Name: "rtmx-runner", UID: uint32(os.Geteuid()) + 9999, GID: uint32(os.Getegid()) + 9999}
		for _, mode := range []os.FileMode{0o750, 0o700} {
			// Place the fixture under a 0755 parent in /tmp so every ancestor
			// above alice-home is traversable by the synthetic runner account
			// on both macOS and Linux, ensuring alice-home itself is diagnosed.
			parent, err := os.MkdirTemp("/tmp", "rtmx-home-perm-*")
			if err != nil {
				parent = t.TempDir()
			} else {
				t.Cleanup(func() { _ = os.RemoveAll(parent) })
			}
			_ = os.Chmod(parent, 0o755)

			homeDir := filepath.Join(parent, "alice-home")
			toolDir := filepath.Join(homeDir, ".local", "bin")
			if err := os.MkdirAll(toolDir, 0o755); err != nil {
				t.Fatal(err)
			}
			uvTool := filepath.Join(toolDir, "uv")
			if err := os.WriteFile(uvTool, []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(homeDir, mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(homeDir, 0o755) })

			err = checkLocalDevExecutable(uvTool, runner)
			if err == nil {
				t.Fatalf("mode %04o home ancestor must be diagnosed as inaccessible to runner", mode)
			}
			msg := err.Error()
			if !strings.Contains(msg, "ancestor directory "+homeDir) {
				t.Errorf("mode %04o error must name blocked ancestor %q, got: %s", mode, homeDir, msg)
			}
			if !strings.Contains(msg, "0755") || !strings.Contains(msg, "ci") {
				t.Errorf("mode %04o error should recommend a 0755 prefix or ci tier, got: %s", mode, msg)
			}
			if strings.Contains(msg, "chmod 755") || strings.Contains(msg, "chmod +x ~") {
				t.Errorf("mode %04o error must NEVER recommend chmod 755 ~: %s", mode, msg)
			}
		}
	}
}
