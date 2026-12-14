package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/algoboy-kevin/go-paul/internal/evidence"
	"github.com/algoboy-kevin/go-paul/internal/extract"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// genOptions is everything one `paul gen` run reads from the command line.
type genOptions struct {
	lang         string
	evidence     []string
	exposition   string
	registryPath string
	schemaPath   string
	rulesPath    string
	root         string
	gitSHA       string
	verdictAsOf  string
	// envelope is --envelope: the project's fact envelope, stated. envelopeSet
	// says whether the operator passed the flag at all, so a flag passed with no
	// columns is refused instead of silently read as "derive one".
	envelope    string
	envelopeSet bool
	// proposeEnvelope is --propose-envelope: ask gen for the project's envelope
	// and fail when this run has no fact home to derive one from.
	proposeEnvelope bool
}

func newGenCommand() *cobra.Command {
	opts := genOptions{}
	cmd := &cobra.Command{
		Use:   "gen",
		Short: "write the registry from the source tree and the evidence dumps",
		Long: `Write .paul/registry.json: the generated half comes from the source tree and the
evidence, the authored half is preserved exactly as a human wrote it.

A row has a row half (what the data point is) and a source half (where it
physically lives, once per home). Generated: producer and producer_group on the
row; type, labels, series_observed, verdict, verdict_as_of and evidence_run_id on
each source, plus the row-level reading of a fact home — rows_observed,
ev_observed and seq_gap_count — when the artefact carried a row summary. Authored:
shape, stability, unit, definition, consumer, owner, status, aggregation, window,
retention, sample_rate, row_estimated, a fact's schema and ev, and each source's
store, locator, role, unit_scale, cardinality_bound, cardinality_note and why. gen
never writes an authored field.

shape is authored and never derived from where the data lives. A verdict is
three-valued and dated: verified (an adapter looked at that store and found it),
missing (it looked and it was not there), or declared (no adapter for that store
ran, which only a human writes). A store nobody looked at is declared, never
missing, because silence from an adapter nobody ran is not evidence of absence.

The fact envelope is the project's own list, never paul's (S3, R10). A run that
observes a fact home proposes one line on standard output:

  gen: events.required_envelope: [schema, run_id, seq, wall_ns, mono_ns]

--envelope k1,k2,... states the list instead (order preserved, a duplicate is an
error): every fact home this run observed must declare every column, and one that
does not is named with the columns it reports. Without --envelope gen intersects
the columns of the fact homes it observed and proposes the result, in the order of
the fact row whose name sorts first. --propose-envelope asks for the proposal and
fails when this run has no fact home to derive one from; a run that sees no fact
home says nothing about the envelope otherwise. gen never writes .paul/rules.yaml:
the value is authored policy and the operator pastes the line.

Evidence is one file per store, repeated as often as the run has one:

  --evidence prometheus=./metrics.txt
  --evidence postgres=./information_schema.json
  --evidence s3=./parquet-manifest.json
  --evidence kafka=./topics.json

The key left of the = is either a store name or an adapter name (prometheus,
catalog, manifest, topics); an adapter reads the stores its dump shape covers, so
--evidence catalog=... serves postgres, mysql, bigquery and clickhouse. A dump may
also name its own store and the moment it was taken ("store", "as_of"), and gen
then dates the verdict from the artefact rather than from its own clock.

A run also writes .paul/registry.stamp.json with the commit, the registry digest,
the registry commit and the evidence digest, so a tape resolves against the
contract that produced it.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// A flag the operator passed with no columns is a mistake to name, not
			// an instruction to derive one silently.
			opts.envelopeSet = cmd.Flags().Changed("envelope")
			return runGen(cmd.OutOrStdout(), opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.lang, "lang", "go", "extractor that reads declarations: go or scrape")
	flags.StringArrayVar(&opts.evidence, "evidence", nil, "evidence dump for one store, repeatable: <store>=<path> or <adapter>=<path> (stores: prometheus, postgres, mysql, bigquery, clickhouse, s3, parquet, kafka; adapters: prometheus, catalog, manifest, topics)")
	flags.StringVar(&opts.exposition, "exposition", "", "deprecated: the same as --evidence prometheus=<path>, kept for one release")
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to write")
	flags.StringVar(&opts.schemaPath, "schema", "", "registry JSON Schema to validate against (default: <registry directory>/schema/registry.schema.json)")
	flags.StringVar(&opts.rulesPath, "rules", "", "rule set to validate the registry against (default: <registry directory>/rules.yaml)")
	flags.StringVar(&opts.root, "root", ".", "source tree to read for --lang go")
	flags.StringVar(&opts.gitSHA, "git-sha", "", "commit to stamp (default: HEAD of the repository at --root)")
	flags.StringVar(&opts.verdictAsOf, "verdict-as-of", "", "moment the evidence was read, RFC3339 (default: the dump's own as_of where it has one, else now); every verdict this run writes carries it")
	flags.StringVar(&opts.envelope, "envelope", "", "the project's fact envelope, stated as a comma-separated column list (order preserved): every fact home this run observed must declare every column. Empty derives a proposal from the fact homes this run observed (S3)")
	flags.BoolVar(&opts.proposeEnvelope, "propose-envelope", false, "require an envelope proposal: fail when this run observed no fact home to derive one from, and name --envelope as the fix")
	return cmd
}

func runGen(out io.Writer, opts genOptions) error {
	requests, err := evidenceRequests(opts.evidence, opts.exposition)
	if err != nil {
		return asUsageError(fmt.Errorf("gen: %w", err))
	}
	if len(requests) == 0 {
		return asUsageError(errors.New("gen: no evidence: pass --evidence <store>=<path> at least once, e.g. --evidence prometheus=./metrics.txt --evidence postgres=./information_schema.json; a verdict about a store comes from its evidence and never from a source scan (R4). --exposition is the deprecated alias for the prometheus store"))
	}
	if opts.exposition != "" {
		fmt.Fprintln(out, "gen: warning: --exposition is deprecated and is read as --evidence prometheus=<path>; it is removed in the next release")
	}
	extractor, ok := extract.Lookup(opts.lang)
	if !ok {
		return asUsageError(fmt.Errorf("gen: --lang %q is not an extractor: available: %s", opts.lang, strings.Join(extract.Langs(), ", ")))
	}

	readings := make([]evidence.Reading, 0, len(requests))
	byStore := map[string]string{}
	for _, request := range requests {
		reading, err := evidence.Open(request.key, request.path)
		if err != nil {
			return asUsageError(fmt.Errorf("gen: --evidence %s=%s: %w", request.key, request.path, err))
		}
		if first, ok := byStore[reading.Store]; ok {
			return asUsageError(fmt.Errorf("gen: two dumps for the %s store (%s and %s): one run reads one dump per store, because the second would silently decide the verdicts the first found", reading.Store, first, request.path))
		}
		byStore[reading.Store] = request.path
		readings = append(readings, reading)
	}

	asOf, err := runAsOf(opts.verdictAsOf, readings, time.Now())
	if err != nil {
		return asUsageError(fmt.Errorf("gen: %w", err))
	}

	rulesPath := opts.rulesPath
	if rulesPath == "" {
		rulesPath = filepath.Join(filepath.Dir(opts.registryPath), "rules.yaml")
	}
	// The rule set is read before the source is: naming.dynamic_names is authored
	// policy the source read has to honour, and a policy loaded after the walk
	// would be a policy the walk already ignored.
	policy, err := registry.LoadPolicy(rulesPath)
	if err != nil {
		return asUsageError(fmt.Errorf("gen: %w", err))
	}
	// A source-reading extractor accepts the authored exemptions through this
	// seam. The command names no language: the interface is declared here, in
	// language-agnostic terms, and an extractor that does not read source simply
	// does not implement it.
	if namer, ok := extractor.(dynamicNamer); ok {
		extractor = namer.WithDynamicNames(policy.DynamicNames)
	} else if len(policy.DynamicNames) > 0 {
		// An allowlist is matched against code, so a language-blind run cannot use
		// it — and cannot check it. Saying so once is the difference between "the
		// exemption did nothing" and "the exemption was ignored".
		fmt.Fprintf(out, "gen: warning: --lang %s reads no source, so the %d naming.dynamic_names entries cannot be matched against a declaration and none is used\n",
			extractor.Lang(), len(policy.DynamicNames))
	}

	// The exposure extractors read the same exposition a scraper would, so the
	// prometheus reading is their input too: one read, one digest, one run
	// identity for the verdicts and for the stamp.
	expositionPath, expositionBytes := "", []byte(nil)
	if reading, ok := findReading(readings, registry.StorePrometheus); ok {
		expositionPath, expositionBytes = reading.Path, reading.Artefact
	}
	if !extractor.ReadsSource() && expositionPath == "" {
		return fmt.Errorf("gen: --lang %s reads the prometheus exposition and this run has no prometheus evidence: pass --evidence prometheus=<path>", opts.lang)
	}

	result, err := extractor.Extract(extract.Options{
		Root:           opts.root,
		ExpositionPath: expositionPath,
		Exposition:     expositionBytes,
	})
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	previous, err := registry.Load(opts.registryPath)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		previous = registry.New()
	default:
		// Never overwrite a registry paul cannot read: that file holds the only
		// copy of the authored half.
		return asUsageError(fmt.Errorf("gen: %w", err))
	}

	// An extractor that reads the exposition has already turned it into
	// observations, with the series counts and label sets it saw; routing the same
	// exposition again would only duplicate them. Every other store's dump becomes
	// observations here, and this is where a declared column the store does not
	// report stops the run.
	routed, misses, err := evidence.Observations(previous, notReported(readings, result.Observations))
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}
	if len(misses) > 0 {
		return fmt.Errorf("gen: %s", evidence.FormatMisses(misses))
	}

	view := registry.ViewComplete
	if !extractor.ReadsSource() {
		view = registry.ViewPartial
	}

	var stats registry.MergeStats
	next, err := registry.Merge(previous, registry.Input{
		View: view,
		AsOf: asOf,
		// Every adapter that ran is named, whether or not it found anything: a
		// store in this list was looked at, and a store absent from it stays
		// declared rather than becoming missing (R4.5).
		Evidence:     evidenceRunIDs(readings),
		Descriptors:  result.Descriptors,
		Observations: append(result.Observations, routed.Observations...),
		Stats:        &stats,
	})
	if err != nil {
		return fmt.Errorf("gen: %w", err)
	}

	// The fact envelope is the project's own list, so gen states or proposes it
	// against the registry this run just built and never writes the rule set: the
	// value is authored policy and the operator pastes the line (S3, R10). It runs
	// before anything is saved, so a list a fact home cannot honour stops the run
	// with the registry untouched.
	if err := proposeEnvelope(out, next, readings, opts); err != nil {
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
		return asUsageError(fmt.Errorf("gen: read the registry schema: %w (the schema is part of the contract; copy .paul/schema/registry.schema.json next to the registry)", err))
	}
	defects, err := registry.ValidateDocument(schema, data)
	if err != nil {
		return asUsageError(fmt.Errorf("gen: %w", err))
	}
	if len(defects) > 0 {
		return fmt.Errorf("gen: the registry paul built does not satisfy %s:\n  %s", schemaPath, registry.FormatDefects(defects))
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
	// The exemption count is printed every run, like check's idle_count: a name
	// paul did not read is a row a human vouched for, and a list that grows
	// without a number beside it is a list nobody reviews.
	fmt.Fprintf(out, "gen: %d names resolved by hand (naming.dynamic_names in %s)\n", handResolved(result.Descriptors), rulesPath)
	// A label set the author deferred to the evidence is printed for the same
	// reason: `labels: dynamic` is not an empty set, and a reader of this output
	// has to be able to see how many rows are waiting for evidence to state
	// theirs.
	fmt.Fprintf(out, "gen: %d families with evidence-decided labels (naming.dynamic_names in %s)\n", deferredLabelFamilies(policy.DynamicNames), rulesPath)
	// A family attributed to a `family: dynamic` site is a row whose name came
	// from the artefact, not from the source or from a human, so it is counted
	// where the other exemptions are counted: a number that grows without being
	// printed is a number nobody reviews.
	fmt.Fprintf(out, "gen: %d families attributed to dynamic sites (naming.dynamic_names in %s)\n", stats.AttributedFamilies, rulesPath)
	// A site that deferred its families and got none because the artefact never
	// reached it is a state a reader has to see: silence from a narrow capture is
	// not proof that the deferral rotted, and it is not nothing either.
	for _, site := range stats.DeferredUnexercised {
		count := storeCount(next, site.Store)
		fmt.Fprintf(out, "gen: naming.dynamic_names: %s deferred its families to the evidence, and this artefact covered %d of %d rows (%d%%), so nothing was attributed; the deferral is unexercised, not stale\n",
			site.Site, count.Covered, count.Total(), count.CoveragePercent())
	}
	if len(stats.DeferredUnexercised) > 0 {
		fmt.Fprintf(out, "gen: %d naming.dynamic_names site(s) deferred-unexercised (the artefact does not reach them; the entry is not stale until the evidence covers it)\n",
			len(stats.DeferredUnexercised))
	}
	printEvidence(out, readings)
	printUnclaimed(out, routed.Unclaimed)
	printInventory(out, next)
	fmt.Fprintf(out, "gen: wrote %s and %s (commit %s)\n", opts.registryPath, registry.StampPath(opts.registryPath), gitSHA)
	return nil
}

// dynamicNamer is the seam a source-reading extractor implements to accept the
// authored naming.dynamic_names allowlist. It lives here, in language-agnostic
// terms, so `gen` never names a language: the Go extractor happens to implement
// it, and an extractor that does not read source need not.
type dynamicNamer interface {
	WithDynamicNames([]registry.DynamicName) extract.Extractor
}

// factHome is one fact home this run's evidence reached: the fact row, the store
// that holds it, the coordinates it lives at, and the columns the registry
// declares for it.
//
// The column list is the home's declared list, which gen proves against the dump on
// every run: evidence.Observations refuses a declared column the store does not
// report, so every column here is one the store carries. It is the list `check`
// judges and the list a reader of the registry has, so it is the list an envelope
// must be satisfied by — a proposal built from a store's extra columns would name a
// column no fact row declares, and `paul check` would refuse the very list this
// command printed.
type factHome struct {
	row     string
	store   string
	locator string
	columns []string
}

// factHomes returns the fact homes this run's evidence reached, in registry order:
// the fact rows by name, each row's sources in source order.
//
// A home is this run's when its store had evidence this run (S3: "each source of
// each shape: fact row whose store this run has evidence for"). A home whose column
// list is empty is skipped: a dump that reports no columns — a bare topic listing —
// cannot state an envelope, and an empty set would collapse the intersection to
// nothing while looking like an answer.
func factHomes(r registry.Registry, readings []evidence.Reading) []factHome {
	observed := make(map[string]bool, len(readings))
	for _, reading := range readings {
		observed[reading.Store] = true
	}
	var homes []factHome
	for _, name := range r.Names() {
		row := r.Rows[name]
		if row.Shape != registry.ShapeFact {
			continue
		}
		for _, source := range row.Sources {
			if !observed[source.Store] || len(source.Columns) == 0 {
				continue
			}
			columns := make([]string, 0, len(source.Columns))
			seen := make(map[string]bool, len(source.Columns))
			for _, column := range source.Columns {
				if seen[column.Name] {
					continue
				}
				seen[column.Name] = true
				columns = append(columns, column.Name)
			}
			homes = append(homes, factHome{row: name, store: source.Store, locator: source.Locator, columns: columns})
		}
	}
	return homes
}

// deriveEnvelope is the proposal: every column all of this run's fact homes carry,
// in the order of the fact row whose name sorts first (S3, R10.2).
//
// A column one home does not carry is that home's promoted column, not the
// project's envelope: an envelope is what a row of any home can be ordered, joined
// and typed by, so the answer is an intersection and never a union.
func deriveEnvelope(homes []factHome) []string {
	first := homes[0]
	count := make(map[string]int, len(first.columns))
	for _, column := range first.columns {
		count[column]++
	}
	for _, home := range homes[1:] {
		have := make(map[string]bool, len(home.columns))
		for _, column := range home.columns {
			have[column] = true
		}
		for _, column := range first.columns {
			if have[column] {
				count[column]++
			}
		}
	}
	shared := make([]string, 0, len(first.columns))
	for _, column := range first.columns {
		if count[column] == len(homes) {
			shared = append(shared, column)
		}
	}
	return shared
}

// statedEnvelope reads --envelope: a comma-separated column list, order preserved.
// An empty entry and a duplicate are refused by name, because both mean the
// operator's list is not the list paul would write. Both are usage errors — the
// flag value is malformed and no run could start from it — while a well-formed list
// a fact home cannot honour is a finding about the estate and stays exit 1 (S3).
func statedEnvelope(value string) ([]string, error) {
	columns := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	for _, raw := range strings.Split(value, ",") {
		column := strings.TrimSpace(raw)
		if column == "" {
			return nil, asUsageError(fmt.Errorf("--envelope %q has an empty column: pass a comma-separated list such as --envelope schema,run_id,seq", value))
		}
		if seen[column] {
			return nil, asUsageError(fmt.Errorf("--envelope names the column %q twice: an envelope is a set of columns, so name each one once", column))
		}
		seen[column] = true
		columns = append(columns, column)
	}
	return columns, nil
}

// checkStatedEnvelope refuses a listed column a fact home does not declare (R10.3).
//
// The message names the row, the home's store and coordinates, the missing column
// and the columns the home really reports, because the operator has two fixes and
// needs all four facts to choose: drop the column from --envelope, or make the
// recorder write it.
func checkStatedEnvelope(columns []string, homes []factHome) error {
	for _, home := range homes {
		have := make(map[string]bool, len(home.columns))
		for _, column := range home.columns {
			have[column] = true
		}
		for _, column := range columns {
			if have[column] {
				continue
			}
			return fmt.Errorf("--envelope names the column %q, and the %s home of the fact %q (%s) reports [%s]: a column a home does not carry cannot be in the project's envelope — drop %q from --envelope, or make the recorder write it",
				column, home.store, home.row, orLocator(home.locator), strings.Join(home.columns, ", "), column)
		}
	}
	return nil
}

// orLocator renders the coordinates of a home for a message, because a row may have
// two homes in one store and the store name alone would name both.
func orLocator(locator string) string {
	if strings.TrimSpace(locator) == "" {
		return "no locator"
	}
	return locator
}

// emitEnvelope prints the one line an operator pastes into .paul/rules.yaml, in
// both modes: the list is the answer, and its shape is the rule set's own syntax.
func emitEnvelope(out io.Writer, columns []string) {
	fmt.Fprintf(out, "gen: events.required_envelope: [%s]\n", strings.Join(columns, ", "))
}

// proposeEnvelope states or proposes the project's fact envelope, or returns why it
// cannot (S3, R10).
//
// It never writes the rule set: the envelope is authored policy, and a tool that
// edited its own gate would be a gate nobody reviewed. A run that observed no fact
// home says nothing about the envelope unless the operator asked for one with
// --propose-envelope, because an estate with no fact row has no envelope to state
// and inventing one from a series' labels would be paul imposing a shape.
func proposeEnvelope(out io.Writer, r registry.Registry, readings []evidence.Reading, opts genOptions) error {
	if opts.envelopeSet && opts.proposeEnvelope {
		return errors.New("--envelope states the project's envelope and --propose-envelope asks gen to derive one: pass one of the two")
	}
	homes := factHomes(r, readings)
	if opts.envelopeSet {
		columns, err := statedEnvelope(opts.envelope)
		if err != nil {
			return err
		}
		if err := checkStatedEnvelope(columns, homes); err != nil {
			return err
		}
		emitEnvelope(out, columns)
		return nil
	}
	if len(homes) == 0 {
		if !opts.proposeEnvelope {
			return nil
		}
		return errors.New("there is no fact home in this run to derive the envelope from: no fact row in the registry has evidence in this run, and paul proposes an envelope only from columns it observed — pass --envelope k1,k2,... to state the project's envelope, or run the adapter for the store a fact home lives in")
	}
	derived := deriveEnvelope(homes)
	if len(derived) == 0 {
		return fmt.Errorf("the %d fact homes this run observed share no column (%s): there is no envelope paul could propose — pass --envelope k1,k2,... to state the columns every home must carry",
			len(homes), strings.Join(homeLabels(homes), ", "))
	}
	emitEnvelope(out, derived)
	return nil
}

// homeLabels names each fact home for a message: the row and the store it lives in.
func homeLabels(homes []factHome) []string {
	labels := make([]string, 0, len(homes))
	for _, home := range homes {
		labels = append(labels, home.row+" in "+home.store)
	}
	return labels
}

// handResolved counts the declarations whose provenance a human declared. It is
// the exemption count `gen` prints every run, and it counts names rather than
// positions: one construction may build several families.
func handResolved(descriptors []registry.Descriptor) int {
	count := 0
	for _, descriptor := range descriptors {
		if registry.IsHandProducer(descriptor.Producer) {
			count++
		}
	}
	return count
}

// deferredLabelFamilies counts the authored families whose label set the author
// handed to the evidence (`labels: dynamic`).
//
// It counts families rather than entries: the same family listed at two positions
// is one row waiting for one label set, and the number is a reader's estimate of how
// much of the registry is still waiting to be told what it carries.
//
// An entry that defers the family name itself (`family: dynamic`) is not counted
// here: it states no family to key on, its labels are the evidence's by definition,
// and the families it does produce are counted by the attribution line instead.
func deferredLabelFamilies(entries []registry.DynamicName) int {
	families := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if entry.DefersFamily() {
			continue
		}
		if entry.Labels.Deferred() {
			families[entry.Family] = true
		}
	}
	return len(families)
}

// evidenceRequest is one --evidence flag, split into the key the operator wrote
// and the path they pointed it at.
type evidenceRequest struct {
	key  string
	path string
}

// evidenceRequests parses the repeatable flag and folds the deprecated one in.
//
// The deprecated flag is not merely accepted: it is read as exactly what it now
// is, one prometheus evidence entry, so a script that passes it keeps producing
// the same registry and an operator gets one warning per run instead of a silent
// change of meaning.
func evidenceRequests(values []string, exposition string) ([]evidenceRequest, error) {
	requests := make([]evidenceRequest, 0, len(values)+1)
	seen := map[string]string{}
	add := func(key, path, flag string) error {
		key, path = strings.TrimSpace(key), strings.TrimSpace(path)
		if key == "" || path == "" {
			return fmt.Errorf("%s %q names only half of store=path: pass the store and the dump, e.g. --evidence postgres=./information_schema.json", flag, key+"="+path)
		}
		if first, ok := seen[key]; ok {
			return fmt.Errorf("%s names %s twice (%s and %s): one store has one dump per run", flag, key, first, path)
		}
		seen[key] = path
		requests = append(requests, evidenceRequest{key: key, path: path})
		return nil
	}
	for _, value := range values {
		key, path, ok := strings.Cut(value, "=")
		if !ok {
			return nil, fmt.Errorf("--evidence %q is not store=path: pass the store and the dump, e.g. --evidence postgres=./information_schema.json", value)
		}
		if err := add(key, path, "--evidence"); err != nil {
			return nil, err
		}
	}
	if exposition != "" {
		if err := add(registry.StorePrometheus, exposition, "--exposition"); err != nil {
			return nil, fmt.Errorf("%w (--exposition is the deprecated alias for --evidence prometheus=<path>)", err)
		}
	}
	return requests, nil
}

// findReading returns the reading for one store.
func findReading(readings []evidence.Reading, store string) (evidence.Reading, bool) {
	for _, reading := range readings {
		if reading.Store == store {
			return reading, true
		}
	}
	return evidence.Reading{}, false
}

// notReported drops the readings whose store the extractor already turned into
// observations, so the same evidence is not described twice.
func notReported(readings []evidence.Reading, observations []registry.Observation) []evidence.Reading {
	reported := make(map[string]bool, len(observations))
	for _, observation := range observations {
		reported[observation.Store] = true
	}
	out := make([]evidence.Reading, 0, len(readings))
	for _, reading := range readings {
		if reported[reading.Store] {
			continue
		}
		out = append(out, reading)
	}
	return out
}

// evidenceRunIDs names every artefact this run read, in store order.
func evidenceRunIDs(readings []evidence.Reading) []registry.Evidence {
	out := make([]registry.Evidence, 0, len(readings))
	for _, reading := range readings {
		out = append(out, registry.Evidence{Store: reading.Store, RunID: reading.RunID()})
	}
	return out
}

// runAsOf is the moment every verdict this run writes is dated at.
//
// One run writes one moment: a registry whose sources were dated at six different
// times reads as six observations that happened to be written together. So the
// operator's --verdict-as-of wins, a dump's own `as_of` is used when the dumps
// agree, and dumps taken at different moments stop the run and ask which moment
// the registry describes, rather than dating some evidence with a time it was
// never observed (R4.6).
func runAsOf(value string, readings []evidence.Reading, now time.Time) (time.Time, error) {
	if strings.TrimSpace(value) != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return time.Time{}, fmt.Errorf("--verdict-as-of %q is not an RFC3339 timestamp (2026-12-14T00:00:00Z): %w", value, err)
		}
		return parsed, nil
	}
	var moment time.Time
	dated := make([]string, 0, len(readings))
	for _, reading := range readings {
		if reading.AsOf == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, reading.AsOf)
		if err != nil {
			return time.Time{}, fmt.Errorf("%s: as_of %q is not an RFC3339 timestamp (2026-12-14T00:00:00Z): %w", reading.Path, reading.AsOf, err)
		}
		dated = append(dated, reading.Store+" "+parsed.UTC().Format(time.RFC3339))
		if moment.IsZero() {
			moment = parsed
			continue
		}
		if !moment.Equal(parsed) {
			sort.Strings(dated)
			return time.Time{}, fmt.Errorf("the dumps were taken at different moments (%s): a run dates every verdict with one moment, so pass --verdict-as-of to say which moment this registry describes", strings.Join(dated, ", "))
		}
	}
	if moment.IsZero() {
		return now, nil
	}
	return moment, nil
}

// printEvidence prints one line per dump, because an operator who passed four and
// sees three has a typo, and one who passed a month-old dump should see its date.
func printEvidence(out io.Writer, readings []evidence.Reading) {
	for _, reading := range readings {
		line := fmt.Sprintf("gen: evidence %s: %s (%s)", reading.Store, reading.Path, reading.RunID())
		if reading.AsOf != "" {
			line += fmt.Sprintf(", as of %s", reading.AsOf)
		}
		fmt.Fprintln(out, line)
	}
}

// printUnclaimed reports the objects a dump showed that no row addresses. They
// are not turned into rows — a table's locator is authored material — and they are
// not silently dropped either, because a dump that is checking less than its owner
// thinks is the failure this product exists to prevent.
func printUnclaimed(out io.Writer, unclaimed []evidence.Unclaimed) {
	byStore := map[string][]string{}
	for _, object := range unclaimed {
		byStore[object.Store] = append(byStore[object.Store], object.Key)
	}
	stores := make([]string, 0, len(byStore))
	for store := range byStore {
		stores = append(stores, store)
	}
	sort.Strings(stores)
	for _, store := range stores {
		keys := byStore[store]
		sort.Strings(keys)
		shown := keys
		suffix := ""
		if len(shown) > 3 {
			shown = shown[:3]
			suffix = fmt.Sprintf(" and %d more", len(keys)-3)
		}
		fmt.Fprintf(out, "gen: store %s: %d object(s) in the dump belong to no row (%s%s): add the row, or drop the object from the dump — gen verifies the registry and never invents coordinates for a home nobody documented\n",
			store, len(keys), strings.Join(shown, ", "), suffix)
	}
}

// printInventory prints one line per store: how many of its data points were
// verified, how many were missing, and how many nobody looked at, because a store
// whose adapter never ran is unverified and not dead (R4.5).
//
// For a store the run did look at, the line also says how much of the store the
// artefact could speak to. A narrow capture — one package of a service, one
// portfolio of a book — leaves every other row `missing`, and a reader who sees
// only the missing count concludes the estate is dead. The span is the difference
// between "these rows stopped emitting" and "this artefact never reached them",
// and it is arithmetic on what the run already knows: no new rule, no new key.
func printInventory(out io.Writer, r registry.Registry) {
	counts := registry.Inventory(r)
	if len(counts) == 0 {
		return
	}
	for _, count := range counts {
		if count.Declared > 0 {
			// No adapter ran for this store, so there is no artefact to speak of a
			// span: the row is unproven, not absent (R4.5).
			fmt.Fprintf(out, "gen: store %s: %d verified, %d missing, %d declared (no adapter ran for this store: declared is not missing)\n",
				count.Store, count.Verified, count.Missing, count.Declared)
			continue
		}
		line := fmt.Sprintf("gen: store %s: %d verified, %d missing of %d %s",
			count.Store, count.Verified, count.Missing, count.Total(), pluralRows(count.Total()))
		if count.Covered != count.Total() {
			line += fmt.Sprintf(" - this artefact covered %d (%d%%): the rest are missing because the evidence is narrow, not because they stopped emitting",
				count.Covered, count.CoveragePercent())
		}
		fmt.Fprintln(out, line)
	}
}

// storeCount returns one store's tally, and a zero tally when the registry names
// that store nowhere.
func storeCount(r registry.Registry, store string) registry.StoreCount {
	for _, count := range registry.Inventory(r) {
		if count.Store == store {
			return count
		}
	}
	return registry.StoreCount{Store: store}
}

// pluralRows picks the word that agrees with n.
func pluralRows(n int) string {
	if n == 1 {
		return "row"
	}
	return "rows"
}
