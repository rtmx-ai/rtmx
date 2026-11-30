package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// DefaultCatalogDir is the admin-owned directory of default runners. It sits
// beside the registry and has the same trust rules: only an administrator
// writes it, and the broker refuses it when group or others can write it
// (REQ-MONO-073b).
func DefaultCatalogDir() string {
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\RTMX\catalog.d`
	}
	return "/etc/rtmx/catalog.d"
}

// CatalogEntry is one default runner. The repository can influence only
// whether Detect matches (by which files exist); the argv, environment, and
// working-directory rule are the administrator's. This keeps REQ-MONO-071j:
// the executed command never comes from the repository or the client.
type CatalogEntry struct {
	// Schema marks the entry format (REQ-MONO-075e). Absent means v0.
	Schema string `json:"schema,omitempty"`
	Name   string `json:"name"`
	// Detect lists files, relative to the project directory, that must all
	// exist in the snapshot for this entry to match.
	Detect  []string          `json:"detect"`
	Command []string          `json:"command"`
	Env     map[string]string `json:"env,omitempty"`
}

// Catalog resolves a runner for a snapshot nobody registered.
type Catalog struct {
	Dir string
	// Trust: see Registry.Trust.
	Trust *TrustPolicy
}

var catalogName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func validateCatalogEntry(e CatalogEntry) error {
	if !catalogName.MatchString(e.Name) {
		return fmt.Errorf("broker: invalid catalog entry name %q", e.Name)
	}
	if len(e.Detect) == 0 {
		return fmt.Errorf("broker: catalog entry %s needs at least one detect path", e.Name)
	}
	for _, d := range e.Detect {
		if err := ValidateProjectDir(d); err != nil || d == "" {
			return fmt.Errorf("broker: catalog entry %s: detect path %q must be a clean relative path", e.Name, d)
		}
	}
	if len(e.Command) == 0 || strings.TrimSpace(e.Command[0]) == "" {
		return fmt.Errorf("broker: catalog entry %s has no command", e.Name)
	}
	for k := range e.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") {
			return fmt.Errorf("broker: catalog entry %s: invalid environment variable name %q", e.Name, k)
		}
	}
	return nil
}

func (c Catalog) entryPath(name string) string { return filepath.Join(c.Dir, name+".json") }

// Add writes (or replaces) an entry. It is an administrator operation.
func (c Catalog) Add(e CatalogEntry) error {
	if err := validateCatalogEntry(e); err != nil {
		return err
	}
	if err := os.MkdirAll(c.Dir, 0o755); err != nil {
		return err
	}
	e.Schema = CatalogSchemaV1
	body, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return writeAdminFile(c.Dir, c.entryPath(e.Name), append(body, '\n'))
}

// DefaultCatalogEntries are the runners shipped with the broker. Go first.
// GOFLAGS=-buildvcs=false is required because snapshots carry a single commit
// and are owned by the verifier account, so VCS stamping cannot work.
func DefaultCatalogEntries() []CatalogEntry {
	return []CatalogEntry{{
		Name:    "go",
		Detect:  []string{"go.mod"},
		Command: []string{"go", "test", "-count=1", "./..."},
		Env:     map[string]string{"GOFLAGS": "-buildvcs=false"},
	}}
}

// WriteDefaults adds the default entries that are not present yet. It never
// overwrites an entry an administrator already has, so upgrade and repair keep
// local edits (REQ-MONO-073f).
func (c Catalog) WriteDefaults() error {
	for _, e := range DefaultCatalogEntries() {
		if _, err := os.Stat(c.entryPath(e.Name)); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := c.Add(e); err != nil {
			return err
		}
	}
	return nil
}

// load returns the entries in file-name order, refusing a writable directory
// or entry. A missing directory is an empty catalog.
func (c Catalog) load() ([]CatalogEntry, error) {
	if err := checkAdminDir("catalog", c.Dir, c.Trust); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	names, err := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var out []CatalogEntry
	for _, path := range names {
		if err := checkAdminFile("catalog", path, c.Trust); err != nil {
			return nil, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var e CatalogEntry
		if err := json.Unmarshal(raw, &e); err != nil {
			return nil, fmt.Errorf("broker: catalog entry %s: %w", path, err)
		}
		if err := checkEntrySchema("catalog", path, e.Schema, CatalogSchemaV1); err != nil {
			return nil, err
		}
		if err := validateCatalogEntry(e); err != nil {
			return nil, fmt.Errorf("%w (in %s)", err, path)
		}
		out = append(out, e)
	}
	return out, nil
}

// Match returns the first entry (in file-name order) whose detect files all
// exist under root/projectDir. It reports false with no error when nothing
// matches. A project directory or detect path that resolves outside root (a
// symlink in the snapshot) is refused.
func (c Catalog) Match(root, projectDir string) (Runner, bool, error) {
	if err := ValidateProjectDir(projectDir); err != nil {
		return Runner{}, false, err
	}
	entries, err := c.load()
	if err != nil {
		return Runner{}, false, err
	}
	if _, err := resolveInside(root, projectDir); err != nil {
		return Runner{}, false, err
	}
	for _, e := range entries {
		all := true
		for _, d := range e.Detect {
			p, err := resolveInside(root, filepath.Join(projectDir, filepath.FromSlash(d)))
			if err != nil {
				return Runner{}, false, err
			}
			if _, err := os.Stat(p); err != nil {
				all = false
				break
			}
		}
		if all {
			return Runner{Command: e.Command, Dir: projectDir, Env: e.Env, Source: SourceCatalog, Name: e.Name}, true, nil
		}
	}
	return Runner{}, false, nil
}

// resolveInside joins rel under root, follows symlinks, and refuses a result
// that is not inside root. A path that does not exist yet is resolved by its
// nearest existing ancestor, so absence is not an escape.
func resolveInside(root, rel string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	target := filepath.Join(realRoot, rel)
	probe := target
	for {
		real, err := filepath.EvalSymlinks(probe)
		if err == nil {
			if real != realRoot && !strings.HasPrefix(real, realRoot+string(filepath.Separator)) {
				return "", fmt.Errorf("broker: path %q resolves outside the snapshot", rel)
			}
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	return target, nil
}
