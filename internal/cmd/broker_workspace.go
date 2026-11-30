package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/broker"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// registerTarget is one project to register: its directory relative to the git
// root ("" for the root) and the command the broker will run for it.
type registerTarget struct {
	Dir     string
	Command []string
}

// registerPlan is what `register --workspace` will do. It is computed the same
// way before and after elevation, so the user approves what is then applied.
type registerPlan struct {
	RepoID  string
	Targets []registerTarget
	Skipped []string // project directories with no detectable runner
}

// projectTarget resolves the repository root, its identity, and the project
// directory (relative to the root) for a register call. subdir, when set,
// overrides the directory implied by repo's position in the repository.
func projectTarget(repo, subdir string) (root, id, dir string, err error) {
	id, err = broker.RepoIdentity(repo)
	if err != nil {
		return "", "", "", fmt.Errorf("%s is not a git repository with at least one commit: %w", repo, err)
	}
	root, err = broker.RepoRoot(repo)
	if err != nil {
		return "", "", "", err
	}
	if subdir != "" {
		dir = filepath.ToSlash(filepath.Clean(subdir))
	} else if dir, err = broker.ProjectPrefix(repo); err != nil {
		return "", "", "", err
	}
	if err := broker.ValidateProjectDir(dir); err != nil {
		return "", "", "", err
	}
	return root, id, dir, nil
}

// workspaceFile is the part of rtmx.yaml that lists workspace projects.
type workspaceFile struct {
	RTMX struct {
		Workspace struct {
			Projects []struct {
				Name string `yaml:"name"`
				Path string `yaml:"path"`
			} `yaml:"projects"`
		} `yaml:"workspace"`
	} `yaml:"rtmx"`
}

// workspaceProjectDirs finds the workspace definition at or above repo (up to
// the git root) and returns each project's directory relative to the git root.
func workspaceProjectDirs(repo, gitRoot string) ([]string, error) {
	realRoot, err := filepath.EvalSymlinks(gitRoot)
	if err != nil {
		return nil, err
	}
	cur, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return nil, err
	}
	for {
		for _, name := range []string{"rtmx.yaml", filepath.Join(".rtmx", "config.yaml")} {
			raw, err := os.ReadFile(filepath.Join(cur, name))
			if err != nil {
				continue
			}
			var wf workspaceFile
			if err := yaml.Unmarshal(raw, &wf); err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Join(cur, name), err)
			}
			if len(wf.RTMX.Workspace.Projects) == 0 {
				continue
			}
			seen := map[string]bool{}
			var dirs []string
			for _, p := range wf.RTMX.Workspace.Projects {
				abs := filepath.Join(cur, filepath.FromSlash(p.Path))
				rel, err := filepath.Rel(realRoot, abs)
				if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					return nil, fmt.Errorf("workspace project %q (%s) is outside the repository", p.Name, p.Path)
				}
				rel = filepath.ToSlash(rel)
				if rel == "." {
					rel = ""
				}
				if !seen[rel] {
					seen[rel] = true
					dirs = append(dirs, rel)
				}
			}
			return dirs, nil
		}
		if cur == realRoot {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil, fmt.Errorf("no workspace.projects found in rtmx.yaml at or above %s; register one project with `rtmx broker register`", repo)
}

// planWorkspace detects a runner for every workspace project. Projects whose
// runner cannot be proven by a build file are skipped, never guessed.
func planWorkspace(repo string) (registerPlan, error) {
	root, id, _, err := projectTarget(repo, "")
	if err != nil {
		return registerPlan{}, err
	}
	dirs, err := workspaceProjectDirs(repo, root)
	if err != nil {
		return registerPlan{}, err
	}
	plan := registerPlan{RepoID: id}
	for _, d := range dirs {
		if err := broker.ValidateProjectDir(d); err != nil {
			plan.Skipped = append(plan.Skipped, d)
			continue
		}
		name, rest := detectRegisterCommand(filepath.Join(root, filepath.FromSlash(d)))
		if name == "" {
			plan.Skipped = append(plan.Skipped, d)
			continue
		}
		plan.Targets = append(plan.Targets, registerTarget{Dir: d, Command: append([]string{name}, rest...)})
	}
	sort.Slice(plan.Targets, func(i, j int) bool { return plan.Targets[i].Dir < plan.Targets[j].Dir })
	sort.Strings(plan.Skipped)
	return plan, nil
}

func displayDir(d string) string {
	if d == "" {
		return "(root)"
	}
	return d
}

func printRegisterPlan(cmd *cobra.Command, plan registerPlan) {
	cmd.Printf("repository %s\n", plan.RepoID)
	for _, t := range plan.Targets {
		cmd.Printf("  register %-20s %s\n", displayDir(t.Dir), strings.Join(t.Command, " "))
	}
	for _, d := range plan.Skipped {
		cmd.Printf("  skipped  %-20s no recognizable build file; register it explicitly: rtmx broker register --subdir %s -- <test command>\n", displayDir(d), d)
	}
}

// runBrokerRegisterWorkspace prints the plan, then elevates exactly once (or
// writes directly when the registry directory is explicit or we are root).
func runBrokerRegisterWorkspace(cmd *cobra.Command, repo string) error {
	plan, err := planWorkspace(repo)
	if err != nil {
		return err
	}
	printRegisterPlan(cmd, plan)
	if len(plan.Targets) == 0 {
		return fmt.Errorf("no workspace project has a detectable test runner; register each with `rtmx broker register --subdir <dir> -- <test command>`")
	}
	if brokerRegistryDir == "" && !broker.IsPrivileged() {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		elevated := []string{exe, "broker", "register", "--workspace", "--repo", repo}
		if err := broker.ElevateOS(elevated); err != nil {
			return fmt.Errorf("%w\n(register needs administrator rights; run: sudo rtmx broker register --workspace --repo %s)", err, repo)
		}
		return nil
	}
	reg := broker.Registry{Dir: registryDirOrDefault()}
	for _, t := range plan.Targets {
		if err := reg.RegisterProject(plan.RepoID, t.Dir, t.Command); err != nil {
			return err
		}
	}
	cmd.Printf("registered %d project(s)\n", len(plan.Targets))
	return nil
}
