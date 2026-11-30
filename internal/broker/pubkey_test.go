package broker

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

func TestPublicKeyPathDerivedFromKeyPath(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	got := PublicKeyPath(filepath.Join("var", "lib", "rtmx", "verify.key"))
	want := filepath.Join("var", "lib", "rtmx", "verify.pub")
	if got != want {
		t.Fatalf("PublicKeyPath = %q, want %q", got, want)
	}
}

func TestWriteAndLoadPublicKeyRoundTrip(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "verify.pub")
	if err := WritePublicKey(path, priv); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o644 {
			t.Fatalf("public key mode = %v, want 0644 (developers must read it)", st.Mode().Perm())
		}
	}
	got, err := LoadPublicKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(pub) {
		t.Fatal("loaded public key does not match the private key's public half")
	}
}

func TestLoadPublicKeyRejectsWrongSize(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	path := filepath.Join(t.TempDir(), "verify.pub")
	if err := os.WriteFile(path, []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPublicKey(path); err == nil {
		t.Fatal("wrong-size public key accepted")
	}
}

func TestLoadPublicKeyMissingIsDistinguishable(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	_, err := LoadPublicKey(filepath.Join(t.TempDir(), "absent.pub"))
	if err == nil || !IsPublicKeyMissing(err) {
		t.Fatalf("err = %v, want a missing-public-key error", err)
	}
}

// The daemon publishes its public key at startup so installs created by
// 2.0.x, which never wrote one, gain it on the next service reload.
func TestServePublishesPublicKeyAtStartup(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-072i")

	if runtime.GOOS == "windows" {
		t.Skip("unix socket protocol")
	}
	dir, _ := gitRepo(t)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(t.TempDir(), "verify.pub")
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("rtmx-pub-%d.sock", os.Getpid()))
	defer func() { _ = os.Remove(sock) }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = Serve(ctx, ServeConfig{
			SocketPath:    sock,
			WorkDir:       dir,
			Command:       okCommand(),
			Key:           priv,
			PublicKeyPath: pubPath,

			AllowSameUserRunner: true,
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !SocketReachable(sock) {
		if time.Now().After(deadline) {
			t.Fatal("broker socket never became reachable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, err := LoadPublicKey(pubPath)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Equal(pub) {
		t.Fatal("daemon published a public key that does not match its signing key")
	}
}
