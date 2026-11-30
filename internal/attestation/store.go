package attestation

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// reqIDPattern limits requirement IDs used as file names. It rejects path
// separators and traversal so a hostile database cannot write outside Dir.
var reqIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Store keeps one attestation Record per requirement under Dir
// (REQ-MONO-072i), normally .rtmx/attestations.
type Store struct {
	Dir string
}

func (s Store) path(reqID string) (string, error) {
	if !reqIDPattern.MatchString(reqID) || reqID == "." || reqID == ".." {
		return "", fmt.Errorf("attestation: invalid requirement id %q", reqID)
	}
	return filepath.Join(s.Dir, reqID+".json"), nil
}

// Save writes rec atomically. The file is committed with the RTM so reviewers
// and CI see the same evidence.
func (s Store) Save(rec Record) error {
	p, err := s.path(rec.RequirementID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".att-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, p)
}

// Load returns the stored record, or (nil, nil) when none exists. A present
// but unreadable or corrupt file is an error: it must never read as attested.
func (s Store) Load(reqID string) (*Record, error) {
	p, err := s.path(reqID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rec Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("attestation: %s: %w", p, err)
	}
	return &rec, nil
}
