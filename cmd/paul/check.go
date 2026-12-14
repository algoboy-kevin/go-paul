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

// errNotConformant is the verdict, not a malfunction: the estate does not conform,
// and every finding has already been written to the command's output. It is a
// distinct error so a caller can tell a failing estate from a run that could not
// start.
var errNotConformant = errors.New("check: the estate does not conform")

// printError writes err the way the command tree writes an error — the tree's
// prefix, one line, on stderr — and hands the error back unchanged so the caller
// can still classify and return it.
//
// check silences cobra's printer because its verdict is an error too and must not
// be printed over the report (errNotConformant). The price of that silence is that
// no layer above prints anything for check either, so the command prints every
// error it means to be read: the ones runCheck returns, the flag cobra cannot
// parse and the argument it does not take. One printer for all three is what keeps
// the message from appearing twice.
func printError(cmd *cobra.Command, err error) error {
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "%s %v\n", cmd.ErrPrefix(), err)
	}
	return err
}

// noCheckArgs is noArgs for a command that silences cobra's printer: a positional
// argument check does not take is raised after flag parsing and before RunE, so
// nothing in RunE can report it and cobra would stay silent. It prints the refusal
// and returns it classified as the usage error it is.
func noCheckArgs(cmd *cobra.Command, args []string) error {
	return printError(cmd, noArgs(cmd, args))
}

// checkOptions is everything one `paul check` run reads from the command line.
type checkOptions struct {
	lang             string
	exposition       string
	registryPath     string
	schemaPath       string
	rulesPath        string
	typeRegistryPath string
	root             string
	diff             string
	json             bool
	strict           bool
}

func newCheckCommand() *cobra.Command {
	opts := checkOptions{}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "verify the registry against the evidence and the rules",
		Long: `Verify the committed registry without writing anything: the exit code is the verdict.

check compares the registry against everything it claims about the world. A family
the source declares and no row claims fails and is named (R2.1); a row whose
primary home the evidence does not show fails and is named, unless its authored
status is idle, which is a data point that has not observed yet (R2.2). A row
whose authored half is missing a field is reported with the row, the field and the
fix (R1.3).

Stability is a dependency rule, not a label. A row that promises something to a
consumer may not carry a word the project listed in
stability.forbidden_words_in_public_names, and may not share its producer group
with a row at a level it is forbidden to depend on, unless the project allowlists
the group (R3). paul ships neither a word nor a level of its own: the rule set in
.paul/rules.yaml is the whole policy.

A fact is checked against one envelope and every column against a type, whatever
store holds it (R7). Every threshold — the label budget, the cardinality budget,
the counter suffix, the unit suffixes — comes from .paul/rules.yaml, and a rule key
paul does not know is an error rather than a rule that silently does nothing (S2).

--type-registry supplies the declared type registry the service already writes: per
type a schema identifier, its typed columns and its closed ev enum. With it, a fact
row must name a schema the registry declares, its columns must be declared by that
type, and its ev enum must equal the type's; a malformed registry is an error
naming the entry and the fix. Without the flag, require_declared_type is still
reported as not enforced in v0.1.0, because there is no second schema to compare a
row against (R11, S4).

Naming is checked per store: naming holds a shared default and naming.stores one
block per store that overrides it, because a family name in Prometheus, a table in
Postgres and a topic in Kafka are not the same kind of name. A convention stated
for one store never fires on a source in another, a source with no generated type
is still checked for the shapes its store has, and a configured rule that cannot
run — a column convention for a series store, or allow_dimensionless: true, which
switches the unit rule off — is printed as a notice on every run instead of being
dropped.

Every run prints dead_count, idle_count and unknown_count. dead_count is the number
of rows whose evidence is absent while their status is active; it is a one-way
ratchet when rules.ratchet.fail_on_dead_delta is true, so it may fall and may not
grow.

--diff REV is the ratchet: a violation that already stood at REV is reported as
grandfathered and does not fail the gate, so an existing estate can be adopted
without a big-bang cleanup. Dead rows are never grandfathered silently. --strict
also fails a public row whose primary home nobody has verified.

check writes nothing, fixes nothing, and never calls a row absent from a partial
view: an evidence-only view cannot see a data point that has not observed yet, so
its silence proves nothing (R5.4).`,
		Args: noCheckArgs,
		// The verdict is the exit code and the report is the answer, so the
		// command silences cobra's printer and says what went wrong itself: a
		// second "does not conform" over the report would be noise. That silence
		// is per command and covers every error the command raises, including the
		// flag and the argument cobra rejects before RunE, so those two are
		// printed by the command's own flag error func and Args validator (see
		// printError) and a run that could not start still says why.
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			err := runCheck(cmd.OutOrStdout(), opts)
			switch {
			case err == nil, errors.Is(err, errNotConformant):
				// A verdict is not a malfunction: the code carries it and the
				// findings are on the report already.
				return err
			default:
				return printError(cmd, err)
			}
		},
	}

	// A flag cobra cannot parse is raised before RunE, so it never reaches the
	// printing in RunE: the command's flag error func prints it instead of
	// inheriting the root's, which is silent here by design. It is the same
	// class as the root's — a bad flag is a usage error, never a verdict.
	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return printError(cmd, asUsageError(err))
	})

	flags := cmd.Flags()
	flags.StringVar(&opts.lang, "lang", "go", "extractor that reads declarations: go or scrape (scrape reads only the evidence, which makes the run a partial view)")
	flags.StringVar(&opts.exposition, "exposition", "", "Prometheus text exposition to take existence from: a saved /metrics file or an http(s) URL; without it, drift is not judged")
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to check")
	flags.StringVar(&opts.schemaPath, "schema", "", "registry JSON Schema to validate against (default: <registry directory>/schema/registry.schema.json)")
	flags.StringVar(&opts.rulesPath, "rules", filepath.Join(".paul", "rules.yaml"), "rule set to enforce")
	flags.StringVar(&opts.typeRegistryPath, "type-registry", "", "declared type registry that enforces rules.events.require_declared_type: per type a schema, its typed columns and its closed ev enum (S4); without it the rule stays the 0.1.0 notice")
	flags.StringVar(&opts.root, "root", ".", "source tree to read for --lang go")
	flags.StringVar(&opts.diff, "diff", "", "revision whose violations are grandfathered, such as origin/wave/1-v0.1.0")
	flags.BoolVar(&opts.json, "json", false, "write the report as one JSON document")
	flags.BoolVar(&opts.strict, "strict", false, "also fail a public row whose primary home nobody has verified (needs stores.strict_fails_declared_public)")
	return cmd
}

func runCheck(out io.Writer, opts checkOptions) error {
	rules, err := check.LoadRules(opts.rulesPath)
	if err != nil {
		return asUsageError(fmt.Errorf("check: %w", err))
	}

	// The declared type registry is an input, read before anything else so a
	// malformed file is refused instead of producing a report nobody can trust.
	var typeRegistry *check.TypeRegistry
	if strings.TrimSpace(opts.typeRegistryPath) != "" {
		types, err := check.LoadTypeRegistry(opts.typeRegistryPath)
		if err != nil {
			return asUsageError(fmt.Errorf("check: %w", err))
		}
		typeRegistry = &types
	}

	reg, err := registry.Load(opts.registryPath)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return asUsageError(fmt.Errorf("check: %s does not exist: run paul gen first, then author the rows it discovers", opts.registryPath))
	default:
		return asUsageError(fmt.Errorf("check: %w", err))
	}

	// The exact bytes, because the schema is checked against the file as committed
	// rather than against the struct paul decoded from it.
	registryDoc, err := os.ReadFile(opts.registryPath)
	if err != nil {
		return asUsageError(fmt.Errorf("check: read %s: %w", opts.registryPath, err))
	}
	schemaPath := opts.schemaPath
	if schemaPath == "" {
		schemaPath = filepath.Join(filepath.Dir(opts.registryPath), "schema", "registry.schema.json")
	}
	schemaDoc, err := os.ReadFile(schemaPath)
	if err != nil {
		return asUsageError(fmt.Errorf("check: read the registry schema: %w (the schema is part of the contract; copy .paul/schema/registry.schema.json next to the registry)", err))
	}

	registryAbs, err := filepath.Abs(opts.registryPath)
	if err != nil {
		return fmt.Errorf("check: resolve %s: %w", opts.registryPath, err)
	}

	in := check.Input{
		Registry:     reg,
		RegistryDoc:  registryDoc,
		SchemaDoc:    schemaDoc,
		RegistryPath: registryAbs,
		Rules:        rules,
		TypeRegistry: typeRegistry,
		Root:         opts.root,
		Strict:       opts.strict,
		// A partial registry cannot support an absence verdict at all (R5.4).
		Partial: reg.View == registry.ViewPartial,
	}

	if strings.TrimSpace(opts.exposition) != "" {
		extractor, ok := extract.Lookup(opts.lang)
		if !ok {
			return asUsageError(fmt.Errorf("check: --lang %q is not an extractor: available: %s", opts.lang, strings.Join(extract.Langs(), ", ")))
		}
		expositionBytes, err := exposition.Read(opts.exposition)
		if err != nil {
			return asUsageError(fmt.Errorf("check: %w", err))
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
			// The extractor cannot see a data point that has not observed yet, so its
			// silence proves nothing.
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
				return asUsageError(fmt.Errorf("check: %w", err))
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
