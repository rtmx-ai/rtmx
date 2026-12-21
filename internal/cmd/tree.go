package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/config"
	"github.com/rtmx-ai/rtmx/internal/database"
	"github.com/spf13/cobra"
)

func newTreeCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "tree [req_id]",
		Short: "Print allocation hierarchy from parent_id",
		Long: `Walk first-class parent_id allocation (REQ-MONO-078d).

This is a net-new command. It does not use Child Requirements dependencies.
A hierarchy cycle is rejected. A SPEC-OBJECT under two parents is reported
and is not collapsed to one parent_id.`,
		Args: cobra.MaximumNArgs(1),
		RunE: runTree,
	}
}

var treeCmd = newTreeCmd()

func init() {
	rootCmd.AddCommand(treeCmd)
}

func loadHierarchyDB() (*database.Database, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("failed to get working directory: %w", err)
	}
	cfg, err := config.LoadFromDir(cwd)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}
	root := config.ProjectRoot(cwd)
	dbPath := cfg.DatabasePath(root)
	db, err := database.Load(dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load database: %w", err)
	}
	if err := db.ValidateHierarchy(); err != nil {
		return nil, err
	}
	return db, nil
}

func runTree(cmd *cobra.Command, args []string) error {
	db, err := loadHierarchyDB()
	if err != nil {
		return err
	}
	children := db.ChildrenByParent()
	var roots []string
	if len(args) == 1 {
		if db.Get(args[0]) == nil {
			return fmt.Errorf("requirement %q not found", args[0])
		}
		roots = []string{args[0]}
	} else {
		roots = db.HierarchyRoots()
	}
	var b strings.Builder
	var walk func(id string, depth int)
	walk = func(id string, depth int) {
		req := db.Get(id)
		indent := strings.Repeat("  ", depth)
		level := ""
		if req != nil && req.AllocationLevel != "" {
			level = " [" + req.AllocationLevel + "]"
		}
		fmt.Fprintf(&b, "%s%s%s\n", indent, id, level)
		for _, child := range children[id] {
			walk(child, depth+1)
		}
	}
	for _, root := range roots {
		walk(root, 0)
	}
	cmd.Print(b.String())
	return nil
}
