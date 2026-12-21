package broker

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// errPublicKeyMissing marks a verifier public key that has not been published.
var errPublicKeyMissing = errors.New("broker: verifier public key not published")

// PublicKeyPath returns where the public half of keyPath is published,
// next to the private key: verify.key -> verify.pub (REQ-MONO-072i).
func PublicKeyPath(keyPath string) string {
	return strings.TrimSuffix(keyPath, filepath.Ext(keyPath)) + ".pub"
}

// DefaultPublicKeyPath is where developers read the verifier public key.
func DefaultPublicKeyPath() string {
	return PublicKeyPath(DefaultPackagePaths().KeyPath)
}

// WritePublicKey publishes the public half of priv at path, readable by all
// developers (mode 0644). The private key stays verifier-only.
func WritePublicKey(path string, priv ed25519.PrivateKey) error {
	if len(priv) != ed25519.PrivateKeySize {
		return fmt.Errorf("broker: invalid private key")
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return fmt.Errorf("broker: derive public key")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".pub-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(pub); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

func writeRetainedPublicKey(path string, pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return fmt.Errorf("broker: invalid public key")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, pub, 0o644)
}

// LoadPublicKey reads a raw 32-byte ed25519 public key.
func LoadPublicKey(path string) (ed25519.PublicKey, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w at %s", errPublicKeyMissing, path)
	}
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("broker: public key %s has %d bytes, want %d", path, len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// IsPublicKeyMissing reports whether err means no public key is published yet
// (an install older than 2.1, or a broker that has not been reloaded).
func IsPublicKeyMissing(err error) bool {
	return errors.Is(err, errPublicKeyMissing)
}
