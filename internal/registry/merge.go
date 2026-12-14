package registry

import (
	"errors"
	"fmt"
	"sort"
)

// Descriptor is what a source or an exposition declares about one metric family:
// everything in the generated half except emission, which only an exposition may
// grant (R4).
//
// Producer is provenance — "file:line" — and is empty for an extractor that is
// language-blind, because a scraper cannot know which file declared a series.
// ProducerGroup names the component that declares the family — a module, a
// package, a component — and is empty for the same reason.
type Descriptor struct {
	Name          string
	Type          string
	Unit          string
	Labels        []string
	Producer      string
	ProducerGroup string
}

// Observation is one family's presence in an exposition: how many series it had
// at scrape time, and what the exposition said about its shape for a family the
// source did not declare.
//
// ProducerGroup exists here so an extractor that can name the component has
// somewhere to put it; an exposition cannot, so scrape leaves it empty and the
// merge leaves the row's group empty rather than inventing one.
type Observation struct {
	Family        string
	Type          string
	Unit          string
	Labels        []string
	Series        int
	ProducerGroup string
}

// Input is one gen run: where the view came from and what it saw.
type Input struct {
	View         View
	Descriptors  []Descriptor
	Observations []Observation
}

// Merge returns the registry this run writes.
//
// The rules live here, in one place, because they are the contract:
//
//   - generated fields (type, unit, labels, series_observed, producer,
//     producer_group) are rewritten from this run's descriptors and observations;
//   - authored fields are copied from the previous row untouched. The only
//     authored field gen ever writes is status = proposed, on a row that has no
//     status at all;
//   - emitted is granted by the exposition alone. A row the exposition does not
//     show is absent in a complete view; in a partial view it keeps the last
//     verdict this registry recorded, because an exposition-only extractor could
//     not have seen an unobserved vector in the first place (R5.4);
//   - an event row (store parquet, or promoted columns) is preserved whole: the
//     Prometheus exposition cannot speak about an event.
func Merge(prev Registry, in Input) (Registry, error) {
	if in.View != ViewComplete && in.View != ViewPartial {
		return Registry{}, fmt.Errorf("registry: unknown view %q: a run is either complete (source plus exposition) or partial (exposition only)", in.View)
	}

	descriptors := make(map[string]Descriptor, len(in.Descriptors))
	for _, d := range in.Descriptors {
		if d.Name == "" {
			return Registry{}, errors.New("registry: a descriptor has no name: an extractor must resolve every metric name before the merge")
		}
		if first, ok := descriptors[d.Name]; ok && first.Type != d.Type {
			return Registry{}, fmt.Errorf("registry: %s is declared twice with different types (%q and %q): one family has one type", d.Name, first.Type, d.Type)
		}
		descriptors[d.Name] = d
	}

	observations := make(map[string]Observation, len(in.Observations))
	for _, o := range in.Observations {
		if o.Family == "" {
			return Registry{}, errors.New("registry: an observation has no family name")
		}
		observations[o.Family] = o
	}

	if in.View == ViewPartial {
		for name := range descriptors {
			if _, seen := observations[name]; !seen {
				return Registry{}, fmt.Errorf("registry: partial view: %s is declared but not observed, which an exposition-only extractor cannot produce", name)
			}
		}
	}

	out := Registry{SchemaVersion: SchemaVersion, View: in.View, Rows: make(map[string]Row, len(prev.Rows)+len(descriptors))}
	for name, row := range prev.Rows {
		out.Rows[name] = row
	}

	names := make([]string, 0, len(out.Rows)+len(descriptors)+len(observations))
	seen := make(map[string]bool, cap(names))
	add := func(name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		names = append(names, name)
	}
	for name := range out.Rows {
		add(name)
	}
	for name := range descriptors {
		add(name)
	}
	for name := range observations {
		add(name)
	}
	sort.Strings(names)

	for _, name := range names {
		row := out.Rows[name]
		descriptor, declared := descriptors[name]
		observation, observed := observations[name]

		if row.IsEvent() {
			if declared || observed {
				return Registry{}, fmt.Errorf("registry: %s is an event row (store parquet) and also a metric family: one name is either a series or an event", name)
			}
			out.Rows[name] = row
			continue
		}

		switch {
		case declared:
			row.Type = descriptor.Type
			row.Unit = descriptor.Unit
			row.Labels = canonicalLabels(descriptor.Labels)
			row.Producer = descriptor.Producer
			row.ProducerGroup = descriptor.ProducerGroup
		case observed:
			// The source says nothing about this family — either the run is
			// exposition-only, or the family is emitted by something paul cannot
			// read. The exposition is then the only witness of its shape, and
			// there is no provenance to record.
			row.Type = observation.Type
			row.Unit = observation.Unit
			row.Labels = canonicalLabels(observation.Labels)
			row.Producer = ""
			row.ProducerGroup = observation.ProducerGroup
		}

		switch {
		case observed:
			row.SeriesObserved = observation.Series
			row.Emitted = EmittedExists
		case in.View == ViewComplete:
			// Declared but not emitted, or a dead row: the exposition could have
			// seen it and did not.
			row.SeriesObserved = 0
			row.Emitted = EmittedAbsent
		}

		if row.Status == "" {
			row.Status = StatusProposed
		}
		out.Rows[name] = row
	}

	return out, nil
}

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
