package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/algoboy-kevin/go-paul/internal/extract"
	"github.com/algoboy-kevin/go-paul/internal/extract/exposition"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// genOptions is everything one `paul gen` run reads from the command line.
type genOptions struct {
	lang         string
	exposition   string
	registryPath string
	schemaPath   string
	rulesPath    string
	root         string
	gitSHA       string
	verdictAsOf  string
}

func newGenCommand() *cobra.Command {
	opts := genOptions{}
	cmd := &cobra.Command{
		Use:   "gen",
		Short: "write the registry from the source tree and an evidence store",
		Long: `Write .paul/registry.json: the generated half comes from the source tree and the
evidence, the authored half is preserved exactly as a human wrote it.

A row has a row half (what the data point is) and a source half (where it
physically lives, once per home). Generated: producer and producer_group on the
row; type, labels, series_observed, columns, verdict, verdict_as_of and
evidence_run_id on each source. Authored: shape, stability, unit, definition,
consumer, owner, status, aggregation, window, retention, sample_rate,
row_estimated, and each source's store, locator, role, unit_scale,
cardinality_bound, cardinality_note and why. gen never writes an authored field.

shape is authored and never derived from where the data lives. A verdict is
three-valued and dated: verified (an adapter looked at that store and found it),
missing (it looked and it was not there), or declared (no adapter for that store
ran, which only a human writes). A store nobody looked at is declared, never
missing, because silence from an adapter nobody ran is not evidence of absence.

A run also writes .paul/registry.stamp.json with the commit, the registry digest,
the registry commit and the evidence digest, so a tape resolves against the
contract that produced it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runGen(cmd.OutOrStdout(), opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.lang, "lang", "go", "extractor that reads declarations: go or scrape")
	flags.StringVar(&opts.exposition, "exposition", "", "evidence for the prometheus store: a saved /metrics file or an http(s) URL")
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to write")
	flags.StringVar(&opts.schemaPath, "schema", "", "registry JSON Schema to validate against (default: <registry directory>/schema/registry.schema.json)")
	flags.StringVar(&opts.rulesPath, "rules", "", "rule set to validate the registry against (default: <registry directory>/rules.yaml)")
	flags.StringVar(&opts.root, "root", ".", "source tree to read for --lang go")
	flags.StringVar(&opts.gitSHA, "git-sha", "", "commit to stamp (default: HEAD of the repository at --root)")
	flags.StringVar(&opts.verdictAsOf, "verdict-as-of", "", "moment the evidence was read, RFC3339 (default: now); every verdict this run writes carries it")
	return cmd
}

func runGen(out io.Writer, opts genOptions) error {
	if strings.TrimSpace(opts.exposition) == "" {
		return errors.New("gen: --exposition is required: pass a saved /metrics file or an http(s) URL; a verdict about the prometheus store comes from its evidence and never from a source scan (R4)")
	}
	extractor, ok := extract.Lookup(opts.lang)
	if !ok {
		return fmt.Errorf("gen: --lang %q is not an extractor: available: %s", opts.lang, strings.Join(extract.Langs(), ", "))
	}

	expositionBytes, err := exposition.Read(opts.exposition)
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	asOf, err := verdictAsOf(opts.verdictAsOf, time.Now())
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	result, err := extractor.Extract(extract.Options{
		Root:           opts.root,
		ExpositionPath: opts.exposition,
		Exposition:     expositionBytes,
	})
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	view := registry.ViewComplete
	if !extractor.ReadsSource() {
		view = registry.ViewPartial
	}

	previous, err := registry.Load(opts.registryPath)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		previous = registry.New()
	default:
		// Never overwrite a registry paul cannot read: that file holds the only
		// copy of the authored half.
		return fmt.Errorf("gen: %w", err)
	}

	next, err := registry.Merge(previous, registry.Input{
		View: view,
		AsOf: asOf,
		// The exposition is the prometheus store's evidence, and its digest is the
		// run identity every verdict it writes names.
		Evidence:     []registry.Evidence{{Store: registry.StorePrometheus, RunID: registry.EvidenceRunID(expositionBytes)}},
		Descriptors:  result.Descriptors,
		Observations: result.Observations,
	})
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	schemaPath := opts.schemaPath
	if schemaPath == "" {
		schemaPath = filepath.Join(filepath.Dir(opts.registryPath), "schema", "registry.schema.json")
	}
	data, err := next.Marshal()
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}
	schema, err := os.ReadFile(schemaPath)
	if err != nil {
		return fmt.Errorf("gen: read the registry schema: %w (the schema is part of the contract; copy .paul/schema/registry.schema.json next to the registry)", err)
	}
	defects, err := registry.ValidateDocument(schema, data)
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}
	if len(defects) > 0 {
		return fmt.Errorf("gen: the registry paul built does not satisfy %s:\n  %s", schemaPath, registry.FormatDefects(defects))
	}

	rulesPath := opts.rulesPath
	if rulesPath == "" {
		rulesPath = filepath.Join(filepath.Dir(opts.registryPath), "rules.yaml")
	}
	policy, err := registry.LoadPolicy(rulesPath)
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}
	if violations := registry.Sorted(registry.ValidateAgainst(next, policy)); len(violations) > 0 {
		return fmt.Errorf("gen: the registry paul built breaks %d rule(s):\n  %s", len(violations), registry.FormatViolations(violations))
	}

	if err := registry.SaveBytes(opts.registryPath, data); err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	gitSHA := opts.gitSHA
	if gitSHA == "" {
		gitSHA, err = registry.GitSHA(opts.root)
		if err != nil {
			return fmt.Errorf("gen: %w", err)
		}
	}
	stamp := registry.NewStamp(gitSHA, gitSHA, data, expositionBytes, time.Now())
	if err := registry.WriteStamp(registry.StampPath(opts.registryPath), stamp); err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	if view == registry.ViewPartial {
		fmt.Fprintf(out, "gen: partial view (--lang %s): an unobserved family writes nothing to an exposition, so no source is marked missing and none can be called dead (R5.4)\n", extractor.Lang())
	}
	fmt.Fprintf(out, "gen: %d rows, view %s, %d declarations from %s, evidence read as of %s\n",
		len(next.Rows), next.View, len(result.Descriptors), extractor.Lang(), asOf.UTC().Format(time.RFC3339))
	printInventory(out, next)
	fmt.Fprintf(out, "gen: wrote %s and %s (commit %s)\n", opts.registryPath, registry.StampPath(opts.registryPath), gitSHA)
	return nil
}

// printInventory prints one line per store: how many of its data points were
// verified, how many were missing, and how many nobody looked at, because a store
// whose adapter never ran is unverified and not dead (R4.5).
func printInventory(out io.Writer, r registry.Registry) {
	counts := registry.Inventory(r)
	if len(counts) == 0 {
		return
	}
	for _, count := range counts {
		line := fmt.Sprintf("gen: store %s: %d verified, %d missing, %d declared",
			count.Store, count.Verified, count.Missing, count.Declared)
		if count.Declared > 0 {
			line += " (no adapter ran for this store: declared is not missing)"
		}
		fmt.Fprintln(out, line)
	}
}

// verdictAsOf reads the moment the evidence was read. A verdict that cannot be
// dated is not written: an undated verdict is misread as a broken contract years
// later, when the data is fine and the sensor was lost since (R4.6).
func verdictAsOf(value string, now time.Time) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return now, nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("--verdict-as-of %q is not an RFC3339 timestamp (2026-12-14T00:00:00Z): %w", value, err)
	}
	return parsed, nil
}
