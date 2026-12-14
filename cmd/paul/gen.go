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
	root         string
	gitSHA       string
}

func newGenCommand() *cobra.Command {
	opts := genOptions{}
	cmd := &cobra.Command{
		Use:   "gen",
		Short: "write the registry from the source tree and an exposition",
		Long: `Write .paul/registry.json: the generated half comes from the source tree and the
exposition, the authored half is preserved exactly as a human wrote it.

A row carries three groups of fields. Generated (type, unit, labels,
series_observed, producer, producer_group, emitted) is rewritten on every run.
Authored (stability, store, definition, consumer, owner, status, aggregation,
window, cardinality_bound) is written by a human and never overwritten. Event
rows also carry promoted_columns, which gen preserves.

emitted is the exposition's verdict and nothing else: a series is exists only if
the exposition contains it. A declared family that the exposition does not show is
absent, and its authored status is left alone -- that disagreement is what check
exists to report.

A run also writes .paul/registry.stamp.json with the commit, the registry digest
and the exposition digest, so a tape resolves against the contract that produced
it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runGen(cmd.OutOrStdout(), opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.lang, "lang", "go", "extractor that reads declarations: go or scrape")
	flags.StringVar(&opts.exposition, "exposition", "", "Prometheus text exposition to take existence from: a saved /metrics file or an http(s) URL")
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to write")
	flags.StringVar(&opts.schemaPath, "schema", "", "registry JSON Schema to validate against (default: <registry directory>/schema/registry.schema.json)")
	flags.StringVar(&opts.root, "root", ".", "source tree to read for --lang go")
	flags.StringVar(&opts.gitSHA, "git-sha", "", "commit to stamp (default: HEAD of the repository at --root)")
	return cmd
}

func runGen(out io.Writer, opts genOptions) error {
	if strings.TrimSpace(opts.exposition) == "" {
		return errors.New("gen: --exposition is required: pass a saved /metrics file or an http(s) URL; emission is decided by the exposition and never by a source scan (R4)")
	}
	extractor, ok := extract.Lookup(opts.lang)
	if !ok {
		return fmt.Errorf("gen: --lang %q is not an extractor: available: %s", opts.lang, strings.Join(extract.Langs(), ", "))
	}

	expositionBytes, err := exposition.Read(opts.exposition)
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
		View:         view,
		Descriptors:  result.Descriptors,
		Observations: result.Observations,
	})
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	data, err := next.Marshal()
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	schemaPath := opts.schemaPath
	if schemaPath == "" {
		schemaPath = filepath.Join(filepath.Dir(opts.registryPath), "schema", "registry.schema.json")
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
	stamp := registry.NewStamp(gitSHA, data, expositionBytes, time.Now())
	if err := registry.WriteStamp(registry.StampPath(opts.registryPath), stamp); err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	if view == registry.ViewPartial {
		fmt.Fprintf(out, "gen: partial view (--lang %s): an unobserved family writes nothing to the exposition, so no row is marked absent and none can be called dead (R5.4)\n", extractor.Lang())
	}
	exists, absent := 0, 0
	for _, name := range next.Names() {
		if next.Rows[name].Emitted == registry.EmittedExists {
			exists++
		} else {
			absent++
		}
	}
	fmt.Fprintf(out, "gen: %d rows, %d exists, %d absent, view %s, %d descriptors from %s\n",
		len(next.Rows), exists, absent, next.View, len(result.Descriptors), extractor.Lang())
	fmt.Fprintf(out, "gen: wrote %s and %s (commit %s)\n", opts.registryPath, registry.StampPath(opts.registryPath), gitSHA)
	return nil
}
