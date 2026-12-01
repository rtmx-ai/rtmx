package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ErrUnregistered means no administrator registered a verification command for
// the repository. The broker fails closed rather than guess one.
var ErrUnregistered = errors.New("broker: repository is not registered")

// Where a resolved command came from (REQ-MONO-073b / 073f).
const (
	SourceRegistry = "registry"
	SourceCatalog  = "catalog"
)

// Runner is what the broker executes for one project: an admin-chosen argv, the
// project directory (relative to the repository root, "" for the root), and
// optional admin-chosen environment variables.
type Runner struct {
	Command []string
	Dir     string
	Env     map[string]string
	Source  string
	// Name is the catalog entry that matched (empty for registry entries).
	Name string
	// LocalDev enables the admin-opted-in local-dev execution tier for this
	// project (REQ-MONO-077f). Key isolation via rtmx-runner remains active.
	LocalDev bool
}

// RegisterOptions configures optional administrator-only settings on a
// registered project entry.
type RegisterOptions struct {
	LocalDev bool
}

// DefaultRegistryDir is the admin-owned directory of per-project verification
// commands. Only an administrator writes it; the developer, and so the agent
// being verified, cannot choose or edit what the verifier runs (REQ-MONO-071j).
func DefaultRegistryDir() string {
	if runtime.GOOS == "windows" {
		return `C:\ProgramData\RTMX\projects.d`
	}
	return "/etc/rtmx/projects.d"
}

// Registry maps (repository identity, project directory) to the verifier's
// test command.
type Registry struct {
	Dir string
	// Trust, when set, also requires the directory and entries to be owned by
	// a trusted account along their whole path (REQ-MONO-076d).
	Trust *TrustPolicy
}

type registryEntry struct {
	// Schema marks the entry format (REQ-MONO-075e). Absent means v0.
	Schema string `json:"schema,omitempty"`
	RepoID string `json:"repo_id"`
	// Dir is the project directory relative to the repository root. Absent in
	// entries written before project directories existed: those mean the root
	// (REQ-MONO-073c).
	Dir      string   `json:"dir,omitempty"`
	Command  []string `json:"command"`
	LocalDev bool     `json:"local_dev,omitempty"`
}

func checkRepoID(id string) error {
	if !shaPattern.MatchString(id) {
		return fmt.Errorf("broker: invalid repository id %q (want the root commit SHA)", id)
	}
	return nil
}

// projectDirSegment is one path segment of a project directory. The set is
// deliberately small: it keeps the value usable as a file-name component and
// leaves no room for traversal, separators, or surprises.
var projectDirSegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidateProjectDir accepts "" (the repository root) or a clean relative path
// of safe segments. It rejects absolute paths, "." and ".." segments, empty
// segments, backslashes, and anything under .git.
func ValidateProjectDir(dir string) error {
	if dir == "" {
		return nil
	}
	for _, seg := range strings.Split(dir, "/") {
		switch {
		case seg == "" || seg == "." || seg == "..":
			return fmt.Errorf("broker: invalid project directory %q (want a clean relative path)", dir)
		case strings.EqualFold(seg, ".git"):
			return fmt.Errorf("broker: invalid project directory %q (.git is not a project)", dir)
		case !projectDirSegment.MatchString(seg):
			return fmt.Errorf("broker: invalid project directory %q (segment %q has unsupported characters)", dir, seg)
		}
	}
	return nil
}

func (r Registry) entryPath(id, dir string) string {
	if dir == "" {
		return filepath.Join(r.Dir, id+".json")
	}
	// '+' is not a valid segment character, so the mapping is unambiguous.
	return filepath.Join(r.Dir, id+"@"+strings.ReplaceAll(dir, "/", "+")+".json")
}

// Register records command for the repository root. It is RegisterProject with
// an empty directory.
func (r Registry) Register(id string, command []string) error {
	return r.RegisterProject(id, "", command)
}

// RegisterProject records command for project dir inside repo id. The CLI
// calls it only from an elevated `rtmx broker register`.
func (r Registry) RegisterProject(id, dir string, command []string) error {
	return r.RegisterProjectWithOptions(id, dir, command, RegisterOptions{})
}

// RegisterProjectWithOptions records command and admin-only options for project
// dir inside repo id.
func (r Registry) RegisterProjectWithOptions(id, dir string, command []string, opts RegisterOptions) error {
	if err := checkRepoID(id); err != nil {
		return err
	}
	if err := ValidateProjectDir(dir); err != nil {
		return err
	}
	if len(command) == 0 || strings.TrimSpace(command[0]) == "" {
		return fmt.Errorf("broker: a verification command is required")
	}
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	body, err := json.MarshalIndent(registryEntry{
		Schema:   RegistrySchemaV1,
		RepoID:   id,
		Dir:      dir,
		Command:  command,
		LocalDev: opts.LocalDev,
	}, "", "  ")
	if err != nil {
		return err
	}
	return writeAdminFile(r.Dir, r.entryPath(id, dir), append(body, '\n'))
}

// writeAdminFile writes body to path atomically with mode 0644 (world-readable,
// not group- or world-writable).
func writeAdminFile(dir, path string, body []byte) error {
	tmp, err := os.CreateTemp(dir, ".reg-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(body); err != nil {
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

// checkAdminDir refuses a directory that group or others can write, so a
// non-administrator cannot redirect the verifier. A missing directory is
// reported as os.ErrNotExist.
func checkAdminDir(kind, dir string, trust *TrustPolicy) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	di, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if di.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("broker: %s directory %s is group- or world-writable; refusing", kind, dir)
	}
	if trust != nil {
		return trust.CheckPath(kind, dir)
	}
	return nil
}

// checkAdminFile is checkAdminDir for one entry.
func checkAdminFile(kind, path string, trust *TrustPolicy) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("broker: %s entry %s is group- or world-writable; refusing", kind, path)
	}
	if trust != nil {
		return trust.CheckPath(kind, path)
	}
	return nil
}

// Lookup returns the registered command for the repository root of repo id.
// It is kept for callers that predate project directories.
func (r Registry) Lookup(id string) ([]string, error) {
	rn, err := r.Resolve(id, "")
	if err != nil {
		return nil, err
	}
	return rn.Command, nil
}

// Resolve returns the registered runner for project dir inside repo id. An
// entry or directory that group or others can write is refused. Entries
// written before project directories existed carry no dir and mean the root.
func (r Registry) Resolve(id, dir string) (Runner, error) {
	if err := checkRepoID(id); err != nil {
		return Runner{}, err
	}
	if err := ValidateProjectDir(dir); err != nil {
		return Runner{}, err
	}
	if err := checkAdminDir("registry", r.Dir, r.Trust); errors.Is(err, os.ErrNotExist) {
		return Runner{}, unregistered(id, dir)
	} else if err != nil {
		return Runner{}, err
	}
	path := r.entryPath(id, dir)
	if err := checkAdminFile("registry", path, r.Trust); errors.Is(err, os.ErrNotExist) {
		return Runner{}, unregistered(id, dir)
	} else if err != nil {
		return Runner{}, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// On Windows the permission check above is a no-op, so absence surfaces here.
		return Runner{}, unregistered(id, dir)
	}
	if err != nil {
		return Runner{}, err
	}
	var e registryEntry
	if err := json.Unmarshal(raw, &e); err != nil {
		return Runner{}, fmt.Errorf("broker: registry entry %s: %w", path, err)
	}
	if err := checkEntrySchema("registry", path, e.Schema, RegistrySchemaV1); err != nil {
		return Runner{}, err
	}
	if e.RepoID != id {
		return Runner{}, fmt.Errorf("broker: registry entry %s names repo %q, expected %q", path, e.RepoID, id)
	}
	if e.Dir != dir {
		return Runner{}, fmt.Errorf("broker: registry entry %s names project directory %q, expected %q", path, e.Dir, dir)
	}
	if len(e.Command) == 0 || strings.TrimSpace(e.Command[0]) == "" {
		return Runner{}, fmt.Errorf("broker: registry entry %s has no command", path)
	}
	return Runner{Command: e.Command, Dir: e.Dir, Source: SourceRegistry, LocalDev: e.LocalDev}, nil
}

func unregistered(id, dir string) error {
	where := id
	if dir != "" {
		where = id + " (project " + dir + ")"
	}
	return fmt.Errorf("%w: %s; an administrator registers it with `rtmx broker register` (verification command is admin-owned, never taken from the repository or the client)", ErrUnregistered, where)
}
