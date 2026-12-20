package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/rtmx-ai/rtmx/internal/sync"
)

func crossRepoRollupEntitled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("RTMX_ENTITLEMENT"))) {
	case "team", "enterprise", "on_prem":
		return true
	default:
		return false
	}
}

type rollupChild struct {
	Alias      string
	Path       string
	Status     string
	Completion float64
	Total      int
	Failed     bool
	Reason     string
}

// checkCrossRepoRollup aggregates immediate registered children only
// (REQ-MONO-081b). Depth is capped at 1: a child's remotes are not walked.
func checkCrossRepoRollup(db *database.Database, cfg *config.Config, root string, result *HealthResult) {
	aliases := linkedChildAliases(db, cfg)
	children := make([]rollupChild, 0, len(aliases))
	failed := 0
	for _, alias := range aliases {
		child := inspectRollupChild(alias, cfg, root)
		children = append(children, child)
		if child.Failed {
			failed++
		}
	}

	details := make([]map[string]interface{}, 0, len(children))
	parts := make([]string, 0, len(children))
	for _, child := range children {
		details = append(details, map[string]interface{}{
			"alias":      child.Alias,
			"status":     child.Status,
			"completion": child.Completion,
			"total":      child.Total,
			"failed":     child.Failed,
			"reason":     child.Reason,
		})
		if child.Failed {
			parts = append(parts, fmt.Sprintf("%s FAIL (%s)", child.Alias, child.Reason))
		} else {
			parts = append(parts, fmt.Sprintf("%s %s %.0f%% (%d reqs)", child.Alias, child.Status, child.Completion, child.Total))
		}
	}

	msg := "no linked child repositories"
	if len(parts) > 0 {
		msg = strings.Join(parts, "; ")
	}
	check := HealthCheck{
		Name:    "crossrepo_rollup",
		Message: msg,
		Details: details,
	}
	if failed > 0 {
		check.Status = CheckFail
		check.IsBlocking = true
	} else {
		check.Status = CheckPass
	}
	result.Checks = append(result.Checks, check)
}

func linkedChildAliases(db *database.Database, cfg *config.Config) []string {
	seen := map[string]struct{}{}
	for alias := range cfg.RTMX.Sync.Remotes {
		if alias != "" {
			seen[alias] = struct{}{}
		}
	}
	for _, req := range db.All() {
		for dep := range req.Dependencies {
			if !sync.IsResolvable(dep) {
				continue
			}
			alias, _, err := sync.ParseRef(dep)
			if err != nil || alias == "" {
				continue
			}
			seen[alias] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for alias := range seen {
		out = append(out, alias)
	}
	sort.Strings(out)
	return out
}

func inspectRollupChild(alias string, cfg *config.Config, root string) rollupChild {
	child := rollupChild{Alias: alias, Status: "FAIL", Failed: true}
	remote, ok := cfg.RTMX.Sync.Remotes[alias]
	if !ok {
		child.Reason = "unauthorized: remote is not registered"
		return child
	}
	if strings.TrimSpace(remote.Path) == "" {
		child.Reason = "unauthorized: remote has no local path"
		return child
	}
	path := remote.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	child.Path = path
	dbRel := remote.Database
	if dbRel == "" {
		dbRel = ".rtmx/database.csv"
	}
	dbPath := filepath.Join(path, dbRel)
	if _, err := os.Stat(dbPath); err != nil {
		child.Reason = "unreachable: " + err.Error()
		return child
	}
	db, err := database.Load(dbPath)
	if err != nil {
		child.Reason = "unreachable: " + err.Error()
		return child
	}
	child.Failed = false
	child.Total = db.Len()
	child.Completion = db.CompletionPercentage()
	counts := db.StatusCounts()
	switch {
	case counts[database.StatusPartial] > 0:
		child.Status = "PARTIAL"
	case counts[database.StatusMissing] > 0 || counts[database.StatusNotStarted] > 0:
		child.Status = "MISSING"
	case child.Total > 0 && counts[database.StatusComplete] == child.Total:
		child.Status = "COMPLETE"
	default:
		child.Status = "PARTIAL"
	}
	child.Reason = ""
	return child
}
