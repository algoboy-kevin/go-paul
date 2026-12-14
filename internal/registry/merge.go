package registry

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Descriptor is what source code declares about one data point: the family it
// names, its type, the unit the declaration states and the provenance of the
// declaration. It grants no existence — only evidence does (R4).
//
// Producer is provenance — "file:line" — and is empty for an extractor that is
// language-blind. ProducerGroup names the component that declares the family — a
// module, a package, a component — and is empty for the same reason.
type Descriptor struct {
	// Store is the store the declaration writes to. A Prometheus client's
	// declaration belongs to prometheus; an extractor that reads SQL or an event
	// schema would name its own store.
	Store         string
	Name          string
	Type          string
	Unit          string
	Labels        []string
	Producer      string
	ProducerGroup string

	// Deferred marks a naming.dynamic_names site whose family set the author left
	// to the evidence (`family: dynamic`). A deferred descriptor names no family:
	// Name is empty, Producer is the site, and the merge attributes every evidence
	// family of that store no declaration claims to it — as its own descriptor,
	// with producer hand:<site>. It is a site, not a data point, so it never
	// becomes a row by itself.
	Deferred bool
}

// Observation is what one store's evidence says about one data point: how many
// series it had, the type and label set the store knows, and the shape that
// store's evidence implies. A run reports what it saw, and nothing else.
//
// Shape is what makes the "every source shares the row's shape" rule checkable: a
// Prometheus exposition implies a series, a table catalogue implies a fact or a
// snapshot, and a row whose authored shape disagrees with the evidence is a
// mistake one of them has to fix.
//
// ProducerGroup exists here so an extractor that can name the component has
// somewhere to put it; an exposition cannot, so scrape leaves it empty and the
// merge leaves the row's group empty rather than inventing one.
type Observation struct {
	Store         string
	Family        string
	Shape         Shape
	Type          string
	Unit          string
	Labels        []string
	Series        int
	ProducerGroup string

	// Rows is the row summary the artefact reported for this home, and nil when
	// it reported none. Columns prove a schema; a row summary is the only thing
	// that proves anything wrote a row (S5), so its presence is what lets the
	// merge call a fact verified instead of trusting the schema.
	Rows *RowSummary
}

// RowSummary is the row-level reading one evidence artefact reported for one
// home: the rows it counted, the `ev` enum those rows carried, and the sequence
// span and gap count it saw.
//
// Only the fields the artefact reported are present. RowCount always is — a
// summary that counted nothing says 0, and that 0 is a reading, not an absence —
// while the rest are pointers and a nil map so "not reported" stays
// distinguishable from "reported zero". MinSeq and MaxSeq are carried for
// completeness and are not written to the registry: S1 names three generated
// fields, and inventing a fourth here would put a value in the contract that the
// contract does not describe.
type RowSummary struct {
	RowCount    int
	Ev          map[string]int
	MinSeq      *int
	MaxSeq      *int
	SeqGapCount *int
}

// Evidence is one adapter's read of one store in this run: which store looked,
// and which artefact it read.
//
// RunID identifies the bytes, not the clock — a digest of the exposition, say —
// so two runs over the same evidence produce the same registry and a tape can
// re-check the verdict years later (R4.6).
type Evidence struct {
	Store string
	RunID string
}

// Input is one gen run: where the view came from, when it was taken, and what it
// saw.
type Input struct {
	View View

	// AsOf is the moment the evidence was read. Every verdict this run writes
	// carries it, because a verdict is an observation at a moment (R4.6).
	AsOf time.Time

	Descriptors  []Descriptor
	Observations []Observation

	// Evidence is the adapters that ran, whether or not they found anything. A
	// store in this list was looked at; a store absent from it stays declared,
	// never missing, because silence from an adapter nobody ran is not evidence.
	Evidence []Evidence

	// Stats, when not nil, receives what this run decided by attribution rather
	// than by a declaration. gen prints it, because a family the evidence named is
	// a row nobody wrote down and a count that grows unprinted is a count nobody
	// reviews.
	Stats *MergeStats
}

// MergeStats is what one merge had to decide without a declaration.
type MergeStats struct {
	// AttributedFamilies is how many evidence families this run attributed to a
	// deferred site (`family: dynamic`): families whose names came from the
	// artefact because no declaration could state them.
	AttributedFamilies int

	// DeferredUnexercised lists the `family: dynamic` sites this run attributed
	// nothing to because the artefact does not reach them. An unexercised
	// deferral at a position the evidence demonstrably reaches is stale and the
	// merge refuses it; one at a position the artefact never reached is
	// unexercised, not stale, and the run says so instead of failing.
	DeferredUnexercised []DeferredSite
}

// DeferredSite is one `family: dynamic` site the merge left unexercised, with the
// store whose evidence would have named its families.
type DeferredSite struct {
	Store string
	Site  string
}

// runFacts is what one run has to say about one row: the declarations and the
// evidence routed to it.
type runFacts struct {
	descriptors  []Descriptor
	observations []Observation
}

// Merge returns the registry this run writes.
//
// The rules live here, in one place, because they are the contract:
//
//   - a row may be named after the dashboard rather than the family, so
//     declarations and evidence are routed to a row through the source that
//     claims that family in that store (its locator, or its row name where the
//     store is its own locator);
//   - generated row fields (producer, producer_group) come from this run's
//     declarations; generated source fields (type, labels, series_observed,
//     verdict, verdict_as_of, evidence_run_id) come from this run's evidence;
//   - the row-level reading (rows_observed, ev_observed, seq_gap_count) is
//     written only from a row summary this run's evidence carried, and a fact
//     home whose summary counted no rows is missing rather than verified: a
//     schema proves what a type could write, never that it wrote anything (S5);
//   - authored fields are copied from the previous row untouched. The only
//     authored fields gen ever writes are status = proposed on a row that has no
//     status at all, and the store and role of a source it has to create for a
//     home nobody authored;
//   - shape is never written: it is authored, and evidence that disagrees with it
//     is an error rather than a silent reclassification;
//   - verdict is verified or missing from evidence, and declared only when a
//     human wrote it. gen never produces declared for a store it looked at;
//   - a verdict is dated, and a run that cannot date one refuses to write it.
func Merge(prev Registry, in Input) (Registry, error) {
	if in.View != ViewComplete && in.View != ViewPartial {
		return Registry{}, fmt.Errorf("registry: unknown view %q: a run is either complete (source plus evidence) or partial (evidence only)", in.View)
	}

	// A deferred site is a descriptor without a family: it is the one shape where
	// the merge, not the extractor, learns the names — from the evidence. It is
	// kept apart so that the row model never sees a nameless declaration.
	declared := make(map[string]Descriptor, len(in.Descriptors))
	descriptors := make([]Descriptor, 0, len(in.Descriptors))
	var deferred []Descriptor
	for _, d := range in.Descriptors {
		if d.Deferred {
			if d.Name != "" {
				return Registry{}, fmt.Errorf("registry: the deferred site %s names the family %q: a `family: dynamic` entry hands the names to the evidence and names none itself", d.Producer, d.Name)
			}
			if d.Store == "" {
				return Registry{}, fmt.Errorf("registry: the deferred site %s has no store: an extractor must say which store its declaration writes to", d.Producer)
			}
			if d.Producer == "" {
				return Registry{}, errors.New("registry: a deferred site has no position: the site is the only provenance an attributed family gets, so it must name file:line")
			}
			deferred = append(deferred, d)
			continue
		}
		if d.Name == "" {
			return Registry{}, errors.New("registry: a descriptor has no name: an extractor must resolve every metric name before the merge")
		}
		if d.Store == "" {
			return Registry{}, fmt.Errorf("registry: the descriptor for %s has no store: an extractor must say which store its declaration writes to", d.Name)
		}
		key := familyKey(d.Store, d.Name)
		if first, ok := declared[key]; ok && first.Type != d.Type {
			return Registry{}, fmt.Errorf("registry: %s is declared twice with different types (%q and %q): one family has one type", d.Name, first.Type, d.Type)
		}
		declared[key] = d
		descriptors = append(descriptors, d)
	}

	observed := make(map[string]Observation, len(in.Observations))
	for _, o := range in.Observations {
		if o.Family == "" {
			return Registry{}, errors.New("registry: an observation has no family name")
		}
		if o.Store == "" {
			return Registry{}, fmt.Errorf("registry: the observation of %s has no store: an evidence adapter must say which store it read", o.Family)
		}
		observed[familyKey(o.Store, o.Family)] = o
	}

	if in.View == ViewPartial {
		for key, d := range declared {
			if _, seen := observed[key]; !seen {
				return Registry{}, fmt.Errorf("registry: partial view: %s is declared but not observed, which an evidence-only extractor cannot produce", d.Name)
			}
		}
	}

	evidence := make(map[string]Evidence, len(in.Evidence))
	for _, e := range in.Evidence {
		if e.Store == "" {
			return Registry{}, errors.New("registry: an evidence entry has no store")
		}
		evidence[e.Store] = e
	}

	// A source claims a family in its store: the locator, or the row name where
	// the store's name is already the locator. Two rows claiming one home is a
	// registry error, not something to resolve by guessing.
	claimed := map[string]string{}
	for _, name := range prev.Names() {
		for _, source := range prev.Rows[name].Sources {
			family := source.Family(name)
			if source.Store == "" || family == "" {
				continue
			}
			key := familyKey(source.Store, family)
			if other, ok := claimed[key]; ok && other != name {
				return Registry{}, fmt.Errorf("registry: %s and %s both claim %s %q: one home holds one data point", other, name, source.Store, family)
			}
			claimed[key] = name
		}
	}
	route := func(store, family string) string {
		if name, ok := claimed[familyKey(store, family)]; ok {
			return name
		}
		return family
	}

	// The families the evidence names and no declaration states: only a deferred
	// site can account for them, and only when it is the one site of that store.
	// The span the artefact demonstrated decides whether an unexercised deferral
	// is stale (the evidence reaches the site) or merely unexercised (it does
	// not).
	attributed, err := attributeDeferred(in.View, deferred, declared, observed, declaredDemonstrated(declared, observed), in.Stats)
	if err != nil {
		return Registry{}, err
	}
	descriptors = append(descriptors, attributed...)
	if in.Stats != nil {
		in.Stats.AttributedFamilies = len(attributed)
	}

	facts := map[string]*runFacts{}
	rowFor := func(store, family string) *runFacts {
		name := route(store, family)
		if facts[name] == nil {
			facts[name] = &runFacts{}
		}
		return facts[name]
	}
	for _, d := range descriptors {
		f := rowFor(d.Store, d.Name)
		f.descriptors = append(f.descriptors, d)
	}
	for _, o := range in.Observations {
		f := rowFor(o.Store, o.Family)
		f.observations = append(f.observations, o)
	}

	out := Registry{SchemaVersion: SchemaVersion, View: in.View, Rows: make(map[string]Row, len(prev.Rows)+len(facts))}
	for name, row := range prev.Rows {
		out.Rows[name] = row
	}

	names := make([]string, 0, len(out.Rows)+len(facts))
	seen := make(map[string]bool, cap(names))
	for _, name := range prev.Names() {
		seen[name] = true
		names = append(names, name)
	}
	for name := range facts {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	sort.Strings(names)

	for _, name := range names {
		row := out.Rows[name]
		f := runFacts{}
		if facts[name] != nil {
			f = *facts[name]
		}
		// Every row goes through the rule, not only the ones this run has
		// declarations for: a row whose source is in a store the evidence covers and
		// that the evidence no longer shows is the dead row, and its verdict has to
		// change with the observation.
		merged, err := mergeRow(name, row, f, in, evidence)
		if err != nil {
			return Registry{}, err
		}
		row = merged
		if row.Status == "" {
			row.Status = StatusProposed
		}
		out.Rows[name] = row
	}
	return out, nil
}

// attributeDeferred turns a deferred site into the rows the evidence names.
//
// A `family: dynamic` entry says "this construction builds a family set only the
// artefact can name", so the evidence is the only source of the names. Every
// observed family of that store that no declaration claims is attributed to the
// site, and each becomes its own descriptor with producer hand:<site> — the shape
// an authored family already has, so a reader of the committed registry cannot
// mistake it for a name paul read.
//
// Two deferred sites for one store are refused rather than resolved: the evidence
// says a family exists, never which construction built it, and picking one would
// pin a name under a site that does not build it. A site the evidence gives nothing
// to is refused as well, in a complete view, when the artefact demonstrably reaches
// the site's declaration (demonstrated): an exemption that outlived its code is a
// comment nobody can review, and so is an entry whose families all carry a
// declaration. But a site the artefact never reached is a different fact: the
// capture is narrow, not the code stale, so the merge records it as
// deferred-unexercised and lets the run through.
func attributeDeferred(view View, deferred []Descriptor, declared map[string]Descriptor, observed map[string]Observation, demonstrated map[string]map[string]bool, stats *MergeStats) ([]Descriptor, error) {
	if len(deferred) == 0 {
		return nil, nil
	}
	byStore := make(map[string][]Descriptor, len(deferred))
	stores := make([]string, 0, len(deferred))
	for _, site := range deferred {
		if _, seen := byStore[site.Store]; !seen {
			stores = append(stores, site.Store)
		}
		byStore[site.Store] = append(byStore[site.Store], site)
	}
	sort.Strings(stores)

	var out []Descriptor
	for _, store := range stores {
		sites := byStore[store]
		if len(sites) > 1 {
			positions := make([]string, 0, len(sites))
			for _, site := range sites {
				positions = append(positions, site.Producer)
			}
			sort.Strings(positions)
			return nil, fmt.Errorf("registry: %d naming.dynamic_names entries defer their families to the evidence for the %s store (%s): the evidence says a family exists and never which construction built it, so paul attributes none of them — state the family each site builds, or keep one deferred entry per store",
				len(sites), store, strings.Join(positions, ", "))
		}
		site := sites[0]
		families := make([]string, 0, len(observed))
		for _, o := range observed {
			if o.Store != store {
				continue
			}
			families = append(families, o.Family)
		}
		sort.Strings(families)
		attributed := 0
		for _, family := range families {
			if _, claimed := declared[familyKey(store, family)]; claimed {
				// A parsed declaration or another dynamic_names entry names this
				// family: it belongs to that declaration, not to the site.
				continue
			}
			out = append(out, Descriptor{
				Store:         store,
				Name:          family,
				Type:          site.Type,
				Unit:          site.Unit,
				Producer:      HandPrefix + site.Producer,
				ProducerGroup: site.ProducerGroup,
				// No Labels: the row's set is the evidence's, and merge writes
				// it from the observation. A descriptor that stated one here
				// would be paul inventing the set it just deferred.
			})
			attributed++
		}
		if attributed == 0 && view == ViewComplete {
			if demonstrated[store][ProducerFile(site.Producer)] {
				return nil, fmt.Errorf("registry: the naming.dynamic_names entry at %s defers its families to the evidence, and no family in this run's %s evidence is unclaimed: every one the site could name is already declared elsewhere, or the evidence shows none — state the family the construction builds, or remove the entry; an exemption that names nothing is a comment nobody can review",
					site.Producer, store)
			}
			// The artefact never reached the site's declaration, so the empty
			// answer is a fact about the capture, not about the code: record it
			// as deferred-unexercised instead of calling the entry stale.
			if stats != nil {
				stats.DeferredUnexercised = append(stats.DeferredUnexercised, DeferredSite{Store: store, Site: site.Producer})
			}
		}
	}
	return out, nil
}

// declaredDemonstrated returns, per store, the declaration files the evidence
// demonstrably reaches: the producer position of every declared family the
// evidence observed. It is the merge's view of the same arithmetic
// registry.Spans does on a finished registry, before the rows exist.
func declaredDemonstrated(declared map[string]Descriptor, observed map[string]Observation) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for key, d := range declared {
		if _, seen := observed[key]; !seen {
			continue
		}
		file := ProducerFile(d.Producer)
		if file == "" {
			continue
		}
		if out[d.Store] == nil {
			out[d.Store] = map[string]bool{}
		}
		out[d.Store][file] = true
	}
	return out
}

// mergeRow applies one run's declarations and evidence to one row.
func mergeRow(name string, row Row, facts runFacts, in Input, evidence map[string]Evidence) (Row, error) {
	// verdictStamp is the moment a verdict this run writes was observed, and it
	// refuses to be zero: an undated verdict is the defect R4.6 names.
	verdictStamp := func(store string, i int) (string, string, error) {
		ev, looked := evidence[store]
		if !looked {
			return "", "", fmt.Errorf("registry: %s sources[%d]: this run has no %s evidence, yet it would write a verdict about that store: declare the store's adapter or leave the source alone", name, i, store)
		}
		if ev.RunID == "" {
			return "", "", fmt.Errorf("registry: %s sources[%d]: the %s evidence named no artefact, so the verdict could never be re-checked (R4.6): pass the evidence run identity", name, i, store)
		}
		if in.AsOf.IsZero() {
			return "", "", fmt.Errorf("registry: %s sources[%d]: a verdict must be dated, and the run has no as-of time: pass the moment the %s evidence was read", name, i, store)
		}
		return in.AsOf.UTC().Format(time.RFC3339), ev.RunID, nil
	}

	for _, d := range facts.descriptors {
		row.Producer = d.Producer
		row.ProducerGroup = d.ProducerGroup
	}
	if len(facts.descriptors) == 0 && len(facts.observations) > 0 {
		// The evidence shows a family this run's source does not declare: there is
		// no provenance to record, and keeping yesterday's would name a file that
		// no longer declares it.
		row.Producer = ""
		row.ProducerGroup = ""
	}

	descriptorUnits := map[string]string{}
	for _, d := range facts.descriptors {
		descriptorUnits[d.Store] = d.Unit
	}

	// A declaration names a home: a family the source declares for the prometheus
	// store has a prometheus source even when this run's evidence did not show it.
	// The verdict for that home is decided below, from what the evidence said.
	for _, d := range facts.descriptors {
		if row.SourceIndex(d.Store) >= 0 {
			continue
		}
		if _, looked := evidence[d.Store]; !looked {
			return Row{}, fmt.Errorf("registry: %s: %s is declared in source for the %s store, and this run has no %s evidence: paul will not write a verdict it did not observe — run that store's adapter, or author the row's sources by hand",
				name, d.Name, d.Store, d.Store)
		}
		role := RolePrimary
		if _, primaries := row.Primary(); primaries > 0 {
			role = RoleReplica
		}
		row.Sources = append(row.Sources, Source{Store: d.Store, Role: role})
	}

	seenStore := map[string]bool{}
	for _, o := range facts.observations {
		if row.Shape != "" && o.Shape != "" && o.Shape != row.Shape {
			return Row{}, fmt.Errorf("registry: %s: the %s evidence for %q shows a %s, but the row's shape is %s: every source of a row shares the row's shape, and a stream and a snapshot of the same fact are two data points",
				name, o.Store, o.Family, o.Shape, row.Shape)
		}
		idx := row.SourceIndex(o.Store)
		if idx < 0 {
			// Evidence for a home nobody authored. gen may create the source, but
			// it may not decide the role beyond the one default that keeps the row
			// valid: primary when the row has no primary yet, replica otherwise.
			role := RolePrimary
			if _, primaries := row.Primary(); primaries > 0 {
				role = RoleReplica
			}
			row.Sources = append(row.Sources, Source{Store: o.Store, Role: role})
			idx = len(row.Sources) - 1
		}
		stamp, run, err := verdictStamp(o.Store, idx)
		if err != nil {
			return Row{}, err
		}
		source := &row.Sources[idx]
		source.Type = o.Type
		source.Labels = canonicalLabels(o.Labels)
		series := o.Series
		source.SeriesObserved = &series
		// The row-level reading is rewritten with the verdict that covers it: a
		// rows_observed from an earlier run would date a count this run's
		// artefact never took (S1: absent, never stale, when the run had no row
		// summary).
		source.RowsObserved, source.EvObserved, source.SeqGapCount = nil, nil, nil
		source.Verdict = VerdictVerified
		source.VerdictAsOf = stamp
		source.EvidenceRunID = run
		seenStore[o.Store] = true

		if err := applyRowSummary(name, row, idx, source, o.Rows); err != nil {
			return Row{}, err
		}

		if err := checkUnitScale(name, row, idx, *source, o, descriptorUnits[o.Store]); err != nil {
			return Row{}, err
		}
	}

	if in.View == ViewComplete {
		for i := range row.Sources {
			store := row.Sources[i].Store
			if _, looked := evidence[store]; !looked || seenStore[store] {
				continue
			}
			stamp, run, err := verdictStamp(store, i)
			if err != nil {
				return Row{}, err
			}
			row.Sources[i].Verdict = VerdictMissing
			row.Sources[i].VerdictAsOf = stamp
			row.Sources[i].EvidenceRunID = run
			zero := 0
			row.Sources[i].SeriesObserved = &zero
			// Nothing this run counted, so nothing this run may report: the
			// reading an earlier run took is not evidence about this one.
			row.Sources[i].RowsObserved = nil
			row.Sources[i].EvObserved = nil
			row.Sources[i].SeqGapCount = nil
		}
	}
	return row, nil
}

// applyRowSummary writes one observation's row-level reading onto a source and
// decides the verdict that reading supports: a fact home that counted rows is
// verified, one whose summary counted none is missing — something looked and
// counted nothing, which is a different fact from nobody looking (R12.2, R12.3).
//
// It is the only place these three fields are written, so a row summary cannot
// reach the registry without the shape rule that makes it meaningful: rows are a
// fact's reading, and a series or a snapshot home that carries one has either
// the wrong shape or the wrong artefact, which is a question for a human rather
// than something to write down quietly.
func applyRowSummary(name string, row Row, i int, source *Source, summary *RowSummary) error {
	if summary == nil {
		return nil
	}
	if row.Shape != ShapeFact {
		shape := string(row.Shape)
		if shape == "" {
			shape = "unset"
		}
		return fmt.Errorf("registry: %s sources[%d] (%s): this run's evidence carries a row summary for that home, and the row's shape is %s: rows are a fact's reading (S5) — set shape: fact, or drop the rows block from the artefact",
			name, i, source.Store, shape)
	}
	count := summary.RowCount
	source.RowsObserved = &count
	if summary.SeqGapCount != nil {
		gaps := *summary.SeqGapCount
		source.SeqGapCount = &gaps
	}
	if summary.Ev != nil {
		observed := make(map[string]int, len(summary.Ev))
		for value, rows := range summary.Ev {
			observed[value] = rows
		}
		source.EvObserved = observed
	}
	if count > 0 {
		source.Verdict = VerdictVerified
	} else {
		source.Verdict = VerdictMissing
	}
	return nil
}

// checkUnitScale enforces the one rule that keeps two homes comparable: the row's
// canonical unit is the meaning, and a home that physically stores a different
// scale states the multiplier. Without it a replica in minor currency units under
// a major-unit row is off by 100 with a clean pass (R9.4).
func checkUnitScale(name string, row Row, i int, source Source, o Observation, declaredUnit string) error {
	physical := o.Unit
	if physical == "" {
		physical = declaredUnit
	}
	if physical == "" || row.Unit == "" || physical == row.Unit {
		return nil
	}
	if source.UnitScale != nil {
		return nil
	}
	return fmt.Errorf("registry: %s sources[%d] (%s): the store reports unit %q while the row's canonical unit is %q, and the source declares no unit_scale: state the multiplier (100 when the copy is in minor units), or correct the row's unit — otherwise every reader of that copy is off by that factor",
		name, i, o.Store, physical, row.Unit)
}

// familyKey identifies one data point inside one store.
func familyKey(store, family string) string { return store + "\x00" + family }

// canonicalLabels returns the label set in one order, because a label set has no
// order and two extractors that disagree about it would produce two registries
// for the same declaration.
func canonicalLabels(labels []string) []string {
	out := make([]string, 0, len(labels))
	seen := make(map[string]bool, len(labels))
	for _, label := range labels {
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		out = append(out, label)
	}
	sort.Strings(out)
	return out
}
