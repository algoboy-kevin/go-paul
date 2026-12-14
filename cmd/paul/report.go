package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/algoboy-kevin/go-paul/internal/check"
	"github.com/algoboy-kevin/go-paul/internal/registry"
	"github.com/algoboy-kevin/go-paul/internal/report"
)

// reportOptions is everything one `paul report` run reads from the command line.
type reportOptions struct {
	registryPath string
	rulesPath    string
	docsDir      string
}

func newReportCommand() *cobra.Command {
	opts := reportOptions{}
	cmd := &cobra.Command{
		Use:   "report",
		Short: "render INVENTORY.md and EVENTS.md from the registry",
		Long: `Render the human tables from the committed registry, and nothing else.

INVENTORY.md lists every data point that is a series or a snapshot, in one section
per stability level — the promise the row carries, never a domain's layers — with
the authored half the catalog acts on (shape, unit, definition, owner, consumer,
status, aggregation, window, sample_rate, retention, row_estimated) and one line
per physical home (store, locator, role, verdict, as of, unit_scale; and for a
series its type, labels, series_observed and cardinality_bound, with a non-series
home's typed columns beside it). EVENTS.md lists every fact with the envelope
rules.events.required_envelope names — or says the rule set declares none — and
each home's typed columns, so a reader can join a tape without opening the code.
The generated row-level reading of a fact home (rows_observed, ev_observed,
seq_gap_count) and a fact's declared schema and ev are the contract's own fields:
this catalog does not restate them, and paul check is what judges them.

status and verdict stay two columns: "declared and idle" (nobody has looked, and it
has not observed yet) and "declared and dead" are different answers.

A row nobody has authored a promise for is rendered as unassigned rather than
guessed into a level, and check is what fails it.

Rendering is deterministic: the same registry produces byte-identical files, so a
regenerated report is either a no-op or a reviewable diff (R6.2).`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runReport(cmd.OutOrStdout(), opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to render")
	flags.StringVar(&opts.rulesPath, "rules", filepath.Join(".paul", "rules.yaml"), "rule set that names the fact envelope EVENTS.md renders")
	flags.StringVar(&opts.docsDir, "docs", "docs", "directory the two documents are written to (default: the repository's docs/ root)")
	return cmd
}

func runReport(out io.Writer, opts reportOptions) error {
	reg, err := registry.Load(opts.registryPath)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return asUsageError(fmt.Errorf("report: %s does not exist: run paul gen first, then author the rows it discovers", opts.registryPath))
	default:
		return asUsageError(fmt.Errorf("report: %w", err))
	}

	// The envelope is a fact's join key, and the rule set owns the list (DOC3: the
	// envelope is the rule set's list), so it is read through the same loader check
	// uses rather than restated in the renderer: a hardcoded six-column envelope
	// would be a second contract that drifts the first time a project adds a field.
	rules, err := check.LoadRules(opts.rulesPath)
	if err != nil {
		return asUsageError(fmt.Errorf("report: %w", err))
	}

	files := report.Render(reg, report.Options{Envelope: rules.Events.RequiredEnvelope})
	paths, err := report.Write(opts.docsDir, files)
	if err != nil {
		return fmt.Errorf("report: %w", err)
	}

	facts := 0
	for _, row := range reg.Rows {
		if row.Shape == registry.ShapeFact {
			facts++
		}
	}
	fmt.Fprintf(out, "report: %d data points, %d %s: wrote %s and %s\n",
		len(reg.Rows), facts, plural(facts, "fact", "facts"), paths[0], paths[1])
	return nil
}

// plural picks the word that agrees with n, for the one line a run prints.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
