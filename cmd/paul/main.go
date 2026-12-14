// Command paul keeps a repository's telemetry contract compliant.
//
// It reads the code and the exposition a service produces, compares them
// against a committed registry, and fails when they drift. It is a static
// binary: no network, no daemon, no language model at runtime.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	// The extractor catalogue: every language registers itself from its own
	// package, so the command tree names none of them.
	_ "github.com/algoboy-kevin/go-paul/internal/extract/all"
	"github.com/algoboy-kevin/go-paul/internal/version"
)

// The exit codes the root help promises, so a pipeline reads the code and never
// parses an error:
//
//	0  nothing to report
//	1  findings: drift, a rule broken, a criterion not met
//	2  a usage or configuration error: bad flag, unreadable rule set, bad schema
const (
	exitNothingToReport = 0
	exitFindings        = 1
	exitUsage           = 2
)

// usageError is a failure of the invocation or of its configuration — a bad flag, a
// mistyped command, a file paul was told to read that is missing, unreadable or
// malformed — as opposed to a verdict about the estate. It is a type and not a
// message, so the exit code never depends on matching error text, and it reports
// the wrapped error's own text: an operator who reads paul's stderr sees the
// message the layer below composed, unchanged.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }

func (e usageError) Unwrap() error { return e.err }

// asUsageError marks err as a usage or configuration failure without touching its
// message. The packages below the command tree know which file failed to open and
// why; only the command layer knows that this is a run which could not start rather
// than a verdict, so that is the layer that adds the class — and it adds nothing
// else.
func asUsageError(err error) error {
	if err == nil {
		return nil
	}
	if isUsageError(err) {
		return err
	}
	return usageError{err: err}
}

// isUsageError reports whether err belongs to the exit-2 class.
func isUsageError(err error) bool {
	var marked usageError
	return errors.As(err, &marked)
}

// noArgs is cobra.NoArgs with its error classified: a command that takes no
// positional argument and was given one is a usage error, not a failing estate.
func noArgs(cmd *cobra.Command, args []string) error {
	return asUsageError(cobra.NoArgs(cmd, args))
}

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stdout, os.Stderr))
}

// exitCode runs one command and turns its error into the code the root help
// promises. It is a function rather than a body of main so every class is testable
// in-process, without a subprocess per case.
func exitCode(args []string, stdout, stderr io.Writer) int {
	// cobra falls back to os.Args when it was handed no argument list, so "no
	// arguments" is stated as an empty list rather than as nil: `paul` alone must
	// print its help, never re-read the caller's arguments.
	if args == nil {
		args = []string{}
	}
	root := newRootCommand()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	// An argument that names no command is a usage error, and it is the one class
	// cobra decides before anything runs: Find is cobra's own lookup step, so
	// asking it is how a mistyped command is told apart from a command that ran
	// and failed, without matching error text. Execute still runs, so the operator
	// reads cobra's message with its suggestion.
	_, _, unknownCommand := root.Find(args)

	err := root.Execute()
	switch {
	case err == nil:
		return exitNothingToReport
	case unknownCommand != nil:
		return exitUsage
	case errors.Is(err, errNotConformant):
		// The findings are on the report already; the code is the whole verdict.
		return exitFindings
	case isUsageError(err):
		return exitUsage
	default:
		// A run that failed for a reason paul cannot classify is reported as a
		// failure, never as a clean run: a pipeline stops either way, and "could
		// not start" is still worth stopping for.
		return exitFindings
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

	// A flag cobra cannot parse is a usage error, never a verdict. The function is
	// inherited by every subcommand, so `paul check --bogus` is classified by the
	// same rule as `paul --bogus`, and neither has to spell the flag.
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return asUsageError(err)
	})

	root.AddCommand(newGenCommand())
	root.AddCommand(newCheckCommand())
	root.AddCommand(newReportCommand())
	root.AddCommand(newInventoryCommand())

	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "print the version of this build",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), version.String())
			return err
		},
	})

	return root
}
