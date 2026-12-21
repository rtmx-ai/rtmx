package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func newTraceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "trace [req_id]",
		Short: "Trace allocation upstream or downstream via parent_id",
		Long: `Walk first-class parent_id allocation (REQ-MONO-078d).

This is a net-new command. It does not use Child Requirements dependencies.
--upstream walks toward roots. --downstream walks children. A hierarchy
cycle is rejected. A SPEC-OBJECT under two parents is reported.`,
		Args: cobra.ExactArgs(1),
		RunE: runTrace,
	}
	cmd.Flags().Bool("upstream", false, "walk parent_id toward roots")
	cmd.Flags().Bool("downstream", false, "walk parent_id children")
	return cmd
}

var traceCmd = newTraceCmd()

func init() {
	rootCmd.AddCommand(traceCmd)
}

func runTrace(cmd *cobra.Command, args []string) error {
	traceUpstream, _ := cmd.Flags().GetBool("upstream")
	traceDownstream, _ := cmd.Flags().GetBool("downstream")
	if traceUpstream == traceDownstream {
		return fmt.Errorf("specify exactly one of --upstream or --downstream")
	}
	db, err := loadHierarchyDB()
	if err != nil {
		return err
	}
	id := args[0]
	var ids []string
	if traceUpstream {
		ids, err = db.Upstream(id)
	} else {
		ids, err = db.Downstream(id)
	}
	if err != nil {
		return err
	}
	cmd.Println(id)
	for _, item := range ids {
		cmd.Println(item)
	}
	return nil
}
