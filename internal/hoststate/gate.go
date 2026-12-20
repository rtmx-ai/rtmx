package hoststate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Pin records the last accepted hashes of host-state writers and upgrade
// fixtures (REQ-MONO-071k).
type Pin struct {
	Writers  map[string]string `json:"writers"`
	Fixtures map[string]string `json:"fixtures"`
}

// FileSHA256 returns the hex SHA-256 of path.
func FileSHA256(path string) (string, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	// Normalize newlines so Windows checkouts hash the same as Unix.
	body = bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// LoadPin reads a GATE.json pin file.
func LoadPin(path string) (Pin, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Pin{}, err
	}
	var pin Pin
	if err := json.Unmarshal(raw, &pin); err != nil {
		return Pin{}, err
	}
	return pin, nil
}

// Check fails when a host-state writer changed without a fixture update, or
// when pins no longer match the tree.
func Check(root string, pin Pin) error {
	writerChanged, err := hashesDiffer(root, pin.Writers)
	if err != nil {
		return err
	}
	fixtureChanged, err := hashesDiffer(root, pin.Fixtures)
	if err != nil {
		return err
	}
	if writerChanged && !fixtureChanged {
		return fmt.Errorf("host-state writer changed without an upgrade fixture update")
	}
	if writerChanged || fixtureChanged {
		return fmt.Errorf("host-state GATE.json pins are stale; update fixtures and refresh testdata/host-state/GATE.json")
	}
	return nil
}

func hashesDiffer(root string, pinned map[string]string) (bool, error) {
	if len(pinned) == 0 {
		return false, fmt.Errorf("host-state pin is empty")
	}
	changed := false
	for rel, want := range pinned {
		got, err := FileSHA256(filepath.Join(root, rel))
		if err != nil {
			return false, fmt.Errorf("host-state path %s: %w", rel, err)
		}
		if got != want {
			changed = true
		}
	}
	return changed, nil
}
