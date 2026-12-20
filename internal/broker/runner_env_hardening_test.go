package broker

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

// REQ-MONO-077a: in strict mode, runnerEnv strips untrusted directories from
// PATH, rejects security-sensitive extra env overrides, and Config.Run checks
// relative argv[0], shebang interpreters, and macOS Xcode shim targets.

func TestRunnerPathEnvDenylistAndShimHardening(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a")
	rtmx.Req(t, "REQ-GO-099")
	t.Run("strict_path_filter", TestRunnerPathFiltersUntrustedDirsInStrictMode)
	t.Run("denied_extra_env", TestRunnerEnvRejectsDeniedExtraVariables)
	t.Run("relative_escape", TestRunRefusesRelativeArgv0EscapingSnapshotUnderTrustPolicy)
	t.Run("shebang_interpreter", TestValidateExecutableRefusesUntrustedShebangInterpreter)
	t.Run("relative_script_shebang_and_symlink", TestValidateExecutableChecksRelativeScriptShebangAndSymlink)
	t.Run("shim_target", TestValidateExecutableRefusesUntrustedShimTarget)
}

func TestRunnerPathFiltersUntrustedDirsInStrictMode(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a") // AC1: strict PATH filters untrusted dirs
	if runtime.GOOS == "windows" {
		t.Skip("POSIX TrustPolicy")
	}

	base := t.TempDir()
	trustedDir := filepath.Join(base, "trusted")
	untrustedDir := filepath.Join(base, "writable")
	if err := os.MkdirAll(trustedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(untrustedDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(untrustedDir, 0o777); err != nil {
		t.Fatal(err)
	}

	tp := &TrustPolicy{TrustedUIDs: []uint32{uint32(os.Geteuid())}, StopAt: base}
	t.Setenv("PATH", untrustedDir+string(filepath.ListSeparator)+trustedDir)

	env, err := runnerEnv(t.TempDir(), nil, nil, tp)
	if err != nil {
		t.Fatal(err)
	}
	gotPath := envValue(env, "PATH")
	for _, entry := range filepath.SplitList(gotPath) {
		if entry == untrustedDir {
			t.Fatalf("untrusted directory %s leaked into runner PATH: %s", untrustedDir, gotPath)
		}
	}
	if !strings.Contains(gotPath, trustedDir) {
		t.Fatalf("trusted directory %s was dropped from runner PATH: %s", trustedDir, gotPath)
	}
}

func TestRunnerEnvRejectsDeniedExtraVariables(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a") // AC2: refuse PATH/LD_*/DYLD_*/DEVELOPER_DIR/GOTOOLCHAIN overrides

	denied := []string{
		"PATH",
		"path",
		"LD_PRELOAD",
		"LD_LIBRARY_PATH",
		"LD_AUDIT",
		"DYLD_INSERT_LIBRARIES",
		"DYLD_LIBRARY_PATH",
		"DYLD_FRAMEWORK_PATH",
		"DEVELOPER_DIR",
		"GOTOOLCHAIN",
	}
	for _, key := range denied {
		if _, err := runnerEnv(t.TempDir(), map[string]string{key: "evil"}, nil, nil); err == nil {
			t.Errorf("runnerEnv accepted denied extra variable %q", key)
		}
	}
	// Normal admin-set flags like GOFLAGS remain allowed.
	if _, err := runnerEnv(t.TempDir(), map[string]string{"GOFLAGS": "-buildvcs=false"}, nil, nil); err != nil {
		t.Errorf("runnerEnv rejected legitimate GOFLAGS: %v", err)
	}
}

func TestRunRefusesRelativeArgv0EscapingSnapshotUnderTrustPolicy(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a") // AC3: relative argv0 / shebang / symlink trust
	skipWindowsPack(t)

	id, sha, pack := runFixture(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	work := t.TempDir()
	tp := &TrustPolicy{TrustedUIDs: []uint32{uint32(os.Geteuid())}, StopAt: work}
	cfg := Config{
		WorkDir: work,
		Key:     priv,
		Command: []string{"../escape.sh"},
		Trust:   tp,
	}
	err := func() error {
		_, err := cfg.Run(okReq(id, sha, pack))
		return err
	}()
	if err == nil || !strings.Contains(err.Error(), "outside the snapshot") {
		t.Fatalf("relative argv[0] escaping the snapshot must be refused, got %v", err)
	}
}

func TestValidateExecutableRefusesUntrustedShebangInterpreter(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shebangs and TrustPolicy")
	}

	base := t.TempDir()
	trustedDir := filepath.Join(base, "bin")
	writableDir := filepath.Join(base, "writable")
	if err := os.MkdirAll(trustedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(writableDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(writableDir, 0o777); err != nil {
		t.Fatal(err)
	}

	badInterp := filepath.Join(writableDir, "fake-sh")
	if err := os.WriteFile(badInterp, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(trustedDir, "run-tests")
	if err := os.WriteFile(script, []byte("#!"+badInterp+"\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	tp := &TrustPolicy{TrustedUIDs: []uint32{uint32(os.Geteuid())}, StopAt: base}
	if err := validateExecutable(script, base, trustedDir, tp); err == nil {
		t.Fatal("script whose shebang points to a writable interpreter must be refused")
	}

	// Same script pointing to a trusted interpreter succeeds.
	goodInterp := filepath.Join(trustedDir, "good-sh")
	if err := os.WriteFile(goodInterp, []byte("ELF"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!"+goodInterp+"\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := validateExecutable(script, base, trustedDir, tp); err != nil {
		t.Fatalf("script with trusted shebang interpreter was refused: %v", err)
	}
}

func TestValidateExecutableRefusesUntrustedShimTarget(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a") // AC4: macOS /usr/bin shim backing target checked
	if runtime.GOOS == "windows" {
		t.Skip("POSIX TrustPolicy")
	}

	base := t.TempDir()
	trustedDir := filepath.Join(base, "bin")
	writableDir := filepath.Join(base, "xcode-writable")
	if err := os.MkdirAll(trustedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(writableDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(writableDir, 0o777); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(trustedDir, "git")
	if err := os.WriteFile(shim, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	badTarget := filepath.Join(writableDir, "git")
	if err := os.WriteFile(badTarget, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	goodTarget := filepath.Join(trustedDir, "real-git")
	if err := os.WriteFile(goodTarget, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	tp := &TrustPolicy{TrustedUIDs: []uint32{uint32(os.Geteuid())}, StopAt: base}
	old := resolveShimTarget
	t.Cleanup(func() { resolveShimTarget = old })

	resolveShimTarget = func(exe string) (string, bool, error) {
		if exe == shim {
			return badTarget, true, nil
		}
		return "", false, nil
	}
	if err := validateExecutable(shim, base, trustedDir, tp); err == nil {
		t.Fatal("shim resolving to a developer-writable target must be refused")
	}

	resolveShimTarget = func(exe string) (string, bool, error) {
		if exe == shim {
			return goodTarget, true, nil
		}
		return "", false, nil
	}
	if err := validateExecutable(shim, base, trustedDir, tp); err != nil {
		t.Fatalf("shim resolving to a trusted target was refused: %v", err)
	}
}

func TestValidateExecutableChecksRelativeScriptShebangAndSymlink(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-077a")
	rtmx.Req(t, "REQ-GO-099")
	if runtime.GOOS == "windows" {
		t.Skip("POSIX TrustPolicy")
	}

	base := t.TempDir()
	runDir := filepath.Join(base, "run")
	writableDir := filepath.Join(base, "writable")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(writableDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(writableDir, 0o777); err != nil {
		t.Fatal(err)
	}
	badInterp := filepath.Join(writableDir, "evil-sh")
	if err := os.WriteFile(badInterp, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Committed relative script inside runDir pointing to an untrusted shebang.
	relScript := filepath.Join(runDir, "run.sh")
	if err := os.WriteFile(relScript, []byte("#!"+badInterp+"\necho pwn\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlink inside runDir escaping to a developer-writable directory.
	relLink := filepath.Join(runDir, "escape.sh")
	if err := os.Symlink(badInterp, relLink); err != nil {
		t.Fatal(err)
	}

	tp := &TrustPolicy{TrustedUIDs: []uint32{uint32(os.Geteuid())}, StopAt: base}
	if err := validateExecutable("./run.sh", runDir, "", tp); err == nil {
		t.Fatal("relative snapshot script with untrusted shebang must be refused")
	}
	if err := validateExecutable("./escape.sh", runDir, "", tp); err == nil {
		t.Fatal("relative snapshot symlink escaping runDir must be refused")
	}
}
