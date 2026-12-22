// Command bench-config dumps benchmark YAML through yaml.v3 for run-benchmark.sh.
// REQ-BENCH-012: real YAML parser, not grep/awk/sed.
package main

import (
	"fmt"
	"os"

	"github.com/rtmx-ai/rtmx/internal/benchmark"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: bench-config dump <config.yaml>")
		fmt.Fprintln(os.Stderr, "       bench-config get <config.yaml> <dotted.key>")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "dump":
		if len(os.Args) != 3 {
			fmt.Fprintln(os.Stderr, "usage: bench-config dump <config.yaml>")
			os.Exit(2)
		}
		out, err := benchmark.DumpConfig(os.Args[2])
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(2)
		}
		fmt.Print(out)
	case "get":
		if len(os.Args) != 4 {
			fmt.Fprintln(os.Stderr, "usage: bench-config get <config.yaml> <dotted.key>")
			os.Exit(2)
		}
		out, err := benchmark.LookupFile(os.Args[2], os.Args[3])
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(2)
		}
		fmt.Println(out)
	default:
		fmt.Fprintf(os.Stderr, "unknown bench-config command %q\n", os.Args[1])
		os.Exit(2)
	}
}
