// Command paul keeps a repository's telemetry contract compliant.
//
// It reads the code and the exposition a service produces, compares them
// against a committed registry, and fails when they drift. It is a static
// binary: no network, no daemon, no language model at runtime.
package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	// The extractor catalogue: every language registers itself from its own
	// package, so the command tree names none of them.
	_ "github.com/algoboy-kevin/go-paul/internal/extract/all"
	"github.com/algoboy-kevin/go-paul/internal/version"
)

func main() {
	if err := newRootCommand().Execute(); err != nil {
		os.Exit(1)
	}
}

// newRootCommand builds the command tree. It takes no arguments and reads no
// globals so a test can execute it with its own stdout/stderr.
func newRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "paul",
		Short: "keep a repository's telemetry contract compliant",
		Long: `paul keeps the telemetry a service emits and the contract it promises in step.

The contract is a committed registry of every metric and event the service
produces: its name, type, unit, labels, stability, definition, owner and status.
paul generates the mechanical half from the code and the exposition, and checks
it against the authored half, so a series cannot appear, vanish or change shape
without the registry changing with it.

A data point has a shape (series, fact or snapshot) and one or more sources: one
primary home and any number of replicas. Where it lives is never inferred from
what it is. A store paul has no evidence for is declared, never missing, because
nobody looked is not the same as looked and gone.

Exit codes are the same for every command, so a pipeline needs no parser:
  0  nothing to report
  1  findings: drift, a rule broken, a criterion not met
  2  a usage or configuration error: bad flag, unreadable rule set, bad schema

None of them downloads anything or opens a connection: gen and check read files
an operator produces, which is why paul is safe to run in a sandbox and on a
laptop with no network.`,
		SilenceUsage:  true,
		SilenceErrors: false,
	}

	root.AddCommand(newGenCommand())
	root.AddCommand(newCheckCommand())
	root.AddCommand(newReportCommand())
	root.AddCommand(newInventoryCommand())

	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "print the version of this build",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.String())
			return err
		},
	})

	return root
}
