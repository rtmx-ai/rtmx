package broker

import (
	"bytes"
	"os"
	"runtime"
)

// RepairResult lists host-state paths that a repair actually changed.
type RepairResult struct {
	Changes []string
}

// RepairInstall converges a prior broker install to the desired state.
// Install, upgrade, and repair share this path (REQ-MONO-071h). Existing
// signing keys are preserved by Apply.
func RepairInstall(layout InstallLayout) error {
	_, err := RepairInstallReport(layout)
	return err
}

// RepairInstallReport applies the shared convergence path and reports which
// installed files changed. A second run against a converged install reports
// no changes.
func RepairInstallReport(layout InstallLayout) (RepairResult, error) {
	paths := layout.Paths
	if paths.VerifyBinary == "" {
		paths = DefaultPackagePaths()
		layout.Paths = paths
	}
	before := snapshotInstall(layout.Root, paths)
	if err := (InstallPlan{Layout: layout}).Apply(); err != nil {
		return RepairResult{}, err
	}
	after := snapshotInstall(layout.Root, paths)
	return RepairResult{Changes: diffInstallSnapshots(before, after)}, nil
}

type installSnapshot struct {
	files map[string][]byte
}

func snapshotInstall(root string, paths PackagePaths) installSnapshot {
	snap := installSnapshot{files: map[string][]byte{}}
	for _, p := range installSnapshotPaths(paths) {
		staged := resolvePath(root, p)
		body, err := os.ReadFile(staged)
		if err != nil {
			continue
		}
		snap.files[p] = body
	}
	if runtime.GOOS != "windows" && paths.SocketPath != "" {
		sock := resolvePath(root, paths.SocketPath)
		if fi, err := os.Stat(sock); err == nil {
			snap.files[paths.SocketPath+"#mode"] = []byte{byte(fi.Mode().Perm() >> 8), byte(fi.Mode().Perm())}
		}
	}
	return snap
}

func installSnapshotPaths(paths PackagePaths) []string {
	out := []string{paths.VerifyBinary, paths.KeyPath, paths.ManifestPath}
	if unit := unitPathFor(paths); unit != "" {
		out = append(out, unit)
	}
	if paths.KeyPath != "" {
		out = append(out, PublicKeyPath(paths.KeyPath))
	}
	return out
}

func diffInstallSnapshots(before, after installSnapshot) []string {
	seen := map[string]bool{}
	var changes []string
	for path, body := range after.files {
		seen[path] = true
		prev, ok := before.files[path]
		if !ok || !bytes.Equal(prev, body) {
			changes = append(changes, path)
		}
	}
	for path := range before.files {
		if !seen[path] {
			changes = append(changes, path)
		}
	}
	return changes
}
