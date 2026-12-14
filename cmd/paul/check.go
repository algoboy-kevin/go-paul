package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/algoboy-kevin/go-paul/internal/check"
	"github.com/algoboy-kevin/go-paul/internal/extract"
	"github.com/algoboy-kevin/go-paul/internal/extract/exposition"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// errNotConformant is the verdict, not a malfunction: the estate does not
// conform, and every finding has already been written to the command's output.
// It is a distinct error so a caller can tell a failing estate from a run that
// could not start.
var errNotConformant = errors.New("check: the estate does not conform")

// checkOptions is everything one `paul check` run reads from the command line.
type checkOptions struct {
	lang         string
	exposition   string
	registryPath string
	schemaPath   string
	rulesPath    string
	eventsPath   string
	root         string
	diff         string
	json         bool
}

func newCheckCommand() *cobra.Command {
	opts := checkOptions{}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "verify the registry against the source, the exposition and the rules",
		Long: `Verify the committed registry without writing anything: the exit code is the verdict.

check compares the registry against everything it claims about the world. A
descriptor with no registry row fails and is named (R2.1); a row whose series the
exposition does not show fails and is named, unless its authored status is idle,
which is a vector that has not observed yet (R2.2). Tiers are a dependency rule:
a core row may not carry strategy vocabulary, whose Go package may not import the
package declaring a strategy row, and a strategy event inside the store must be
tier 2 (R3). The event store is checked against one envelope and a type registry,
and every promoted column carries a Parquet type (R7). A row whose authored half
is missing a field is reported with the field and the fix (R1.3).

Every run prints dead_count and idle_count. dead_count is the number of rows whose
series is absent while their status is active; it is a one-way ratchet when
rules.ratchet.fail_on_dead_delta is true, so it may fall and may not grow.

--diff REV is the ratchet: a violation that already stood at REV is reported as
grandfathered and does not fail the gate, so an existing estate can be adopted
without a big-bang cleanup. Dead rows are never grandfathered silently.

Every threshold comes from .paul/rules.yaml. check writes nothing, fixes nothing,
and never calls a series absent from a partial view: an exposition-only view
cannot see an unobserved vector, so its silence proves nothing (R5.4).`,
		Args: cobra.NoArgs,
		// The verdict is the exit code and the report is the answer, so the command
		// prints an error itself instead of letting the tree print a second copy of
		// "does not conform" over the report it just wrote. A run that could not start
		// still says why.
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := runCheck(cmd.OutOrStdout(), opts)
			if err != nil && !errors.Is(err, errNotConformant) {
				fmt.Fprintf(cmd.ErrOrStderr(), "Error: %v\n", err)
			}
			return err
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.lang, "lang", "go", "extractor that reads declarations: go or scrape (scrape reads only the exposition, which makes the run a partial view)")
	flags.StringVar(&opts.exposition, "exposition", "", "Prometheus text exposition to take existence from: a saved /metrics file or an http(s) URL; without it, drift is not judged")
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to check")
	flags.StringVar(&opts.schemaPath, "schema", "", "registry JSON Schema to validate against (default: <registry directory>/schema/registry.schema.json)")
	flags.StringVar(&opts.rulesPath, "rules", filepath.Join(".paul", "rules.yaml"), "rule set to enforce")
	flags.StringVar(&opts.eventsPath, "events", filepath.Join(".paul", "schema", "event-envelope.json"), "event-envelope schema to check events against")
	flags.StringVar(&opts.root, "root", ".", "source tree to read for --lang go")
	flags.StringVar(&opts.diff, "diff", "", "revision whose violations are grandfathered, such as origin/development")
	flags.BoolVar(&opts.json, "json", false, "write the report as one JSON document")
	return cmd
}

func runCheck(out io.Writer, opts checkOptions) error {
	rules, err := check.LoadRules(opts.rulesPath)
	if err != nil {
		return fmt.Errorf("check: %w", err)
	}

	reg, err := registry.Load(opts.registryPath)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("check: %s does not exist: run paul gen first, then author the rows it discovers", opts.registryPath)
	default:
		return fmt.Errorf("check: %w", err)
	}

	// The exact bytes, because the schema is checked against the file as committed
	// rather than against the struct paul decoded from it.
	registryDoc, err := os.ReadFile(opts.registryPath)
	if err != nil {
		return fmt.Errorf("check: read %s: %w", opts.registryPath, err)
	}
	schemaPath := opts.schemaPath
	if schemaPath == "" {
		schemaPath = filepath.Join(filepath.Dir(opts.registryPath), "schema", "registry.schema.json")
	}
	schemaDoc, err := os.ReadFile(schemaPath)
	if err != nil {
		return fmt.Errorf("check: read the registry schema: %w (the schema is part of the contract; copy .paul/schema/registry.schema.json next to the registry)", err)
	}

	registryAbs, err := filepath.Abs(opts.registryPath)
	if err != nil {
		return fmt.Errorf("check: resolve %s: %w", opts.registryPath, err)
	}
	eventsAbs, err := filepath.Abs(opts.eventsPath)
	if err != nil {
		return fmt.Errorf("check: resolve %s: %w", opts.eventsPath, err)
	}
	eventSchema, err := check.LoadEventSchema(opts.eventsPath)
	if err != nil {
		return fmt.Errorf("check: %w", err)
	}

	in := check.Input{
		Registry:        reg,
		RegistryDoc:     registryDoc,
		SchemaDoc:       schemaDoc,
		RegistryPath:    registryAbs,
		Rules:           rules,
		EventSchema:     eventSchema,
		EventSchemaPath: eventsAbs,
		Root:            opts.root,
		// A partial registry cannot support an absence verdict at all (R5.4).
		Partial: reg.View == registry.ViewPartial,
	}

	if strings.TrimSpace(opts.exposition) != "" {
		extractor, ok := extract.Lookup(opts.lang)
		if !ok {
			return fmt.Errorf("check: --lang %q is not an extractor: available: %s", opts.lang, strings.Join(extract.Langs(), ", "))
		}
		expositionBytes, err := exposition.Read(opts.exposition)
		if err != nil {
			return fmt.Errorf("check: %w", err)
		}
		result, err := extractor.Extract(extract.Options{
			Root:           opts.root,
			ExpositionPath: opts.exposition,
			Exposition:     expositionBytes,
		})
		if err != nil {
			return fmt.Errorf("check: %w", err)
		}
		in.Descriptors = result.Descriptors
		in.Observations = result.Observations
		in.Drift = true
		if !extractor.ReadsSource() {
			// The extractor cannot see an unobserved vector, so silence proves nothing.
			in.Partial = true
		}
	}

	strictRatchet := false
	if strings.TrimSpace(opts.diff) != "" {
		if rules.Ratchet.Mode == check.RatchetStrict {
			strictRatchet = true
		} else {
			base, err := check.LoadBase(opts.root, opts.diff, opts.registryPath)
			if err != nil {
				return fmt.Errorf("check: %w", err)
			}
			in.Base = base
		}
	}

	report, err := check.Run(in)
	if err != nil {
		return fmt.Errorf("check: %w", err)
	}
	if strictRatchet {
		report.Notices = append(report.Notices,
			"ratchet mode is strict in the rule set: --diff cannot grandfather anything, so every violation fails")
	}

	if opts.json {
		err = report.WriteJSON(out)
	} else {
		err = report.WriteText(out)
	}
	if err != nil {
		return err
	}
	if !report.OK() {
		return errNotConformant
	}
	return nil
}
