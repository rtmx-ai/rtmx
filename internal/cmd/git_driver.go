package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/csvmerge"
	"github.com/spf13/cobra"
)

var gitDriverCmd = &cobra.Command{
	Use:   "git-driver <ancestor> <ours> <theirs> [marker-size] [pathname]",
	Short: "Git merge driver for req_id-keyed RTM CSV files",
	Long: `Perform a 3-way semantic merge of RTM CSV rows keyed by req_id.

Git invokes this driver as:
  rtmx git-driver %O %A %B %L %P

The merged result is written to the ours path. Offline Git-only projects
use this driver. Sync-connected projects refuse Git CSV merge and must
merge through the room until sync-protocol lists parent_id / ALM fields.

This command is not rtmx bootstrap (one-shot import) and not rtmx sync
(ongoing collaboration).`,
	Args: cobra.MinimumNArgs(3),
	RunE: runGitDriver,
}

func init() {
	rootCmd.AddCommand(gitDriverCmd)
}

func runGitDriver(cmd *cobra.Command, args []string) error {
	if connected, reason := projectSyncConnected(); connected {
		return NewExitError(1, reason)
	}

	basePath, oursPath, theirsPath := args[0], args[1], args[2]

	merged, err := csvmerge.MergeFiles(basePath, oursPath, theirsPath)
	if err != nil {
		return NewExitError(1, err.Error())
	}
	if err := os.WriteFile(oursPath, merged, 0o644); err != nil {
		return fmt.Errorf("write merged CSV: %w", err)
	}
	return nil
}

func projectSyncConnected() (bool, string) {
	cwd, err := os.Getwd()
	if err != nil {
		return false, ""
	}
	cfg, err := config.LoadFromDir(cwd)
	if err != nil || cfg == nil {
		return false, ""
	}
	url := strings.TrimSpace(cfg.RTMX.Sync.URL)
	room := strings.TrimSpace(cfg.RTMX.Sync.Room)
	if url == "" && room == "" {
		return false, ""
	}
	return true, "this project is Sync-connected; merge RTM CSV through the room until sync-protocol lists parent_id / ALM fields"
}
