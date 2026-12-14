package evidence

import (
	"fmt"

	"github.com/algoboy-kevin/go-paul/internal/extract/exposition"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// prometheusAdapter reads a saved `/metrics` body: the same text exposition a
// scraper sees, captured by an operator.
//
// It proves two things and says so: a family is present when at least one series
// of it was exposed, and how many distinct series (label sets) it had, which is
// the number that shows an exploded label. It cannot prove that an unexposed
// family does not exist — an unobserved vector writes nothing at all, not even a
// `# HELP` line — which is why a run whose only extractor is the exposition is a
// partial view and never calls an absent family dead (R5.4). With a source
// extractor the family set is complete, and absence becomes a real `missing`.
//
// It reuses internal/extract/exposition rather than parsing text twice: the
// reader that decides what a family is for a scrape is the reader that decides it
// for a verdict, so the two can never disagree. That reader also accepts an
// http(s) URL, which is a pre-existing ability of paul's exposition reader and
// not something this card added; a saved file is the first-class input (R4.3).
type prometheusAdapter struct{}

// prometheusStores is the one store an exposition describes.
var prometheusStores = []string{registry.StorePrometheus}

func (prometheusAdapter) Name() string     { return "prometheus" }
func (prometheusAdapter) Stores() []string { return prometheusStores }

// Read parses one exposition. store is the store the operator named, or empty
// when they named the adapter.
func (prometheusAdapter) Read(path, store string) (Reading, error) {
	if store != "" && store != registry.StorePrometheus {
		return Reading{}, fmt.Errorf("%s: store %q is not one this adapter reads: an exposition is the prometheus store's evidence", path, store)
	}
	data, err := exposition.Read(path)
	if err != nil {
		return Reading{}, err
	}
	families, err := exposition.Parse(data)
	if err != nil {
		return Reading{}, fmt.Errorf("%s: %w (fix the line the exposition names, or re-save /metrics: a series silently skipped here would read as an absent one)", path, err)
	}
	objects := make([]Object, 0, len(families))
	for _, family := range families {
		objects = append(objects, Object{
			Key: family.Name,
			// An exposition is a set of series: that is the shape this evidence
			// implies, and a row authored with another shape disagrees with it.
			Shape:  registry.ShapeSeries,
			Type:   family.Type,
			Unit:   family.Unit,
			Labels: family.Labels,
			Series: family.Series,
		})
	}
	// An exposition carries no timestamp of its own — the scrape was the moment,
	// and a saved file does not record it — so the run's as-of (--verdict-as-of,
	// or the moment gen ran) dates these verdicts. A dump that does record one
	// (`as_of` in the JSON shapes) is preferred over the clock.
	return Reading{Store: registry.StorePrometheus, Path: path, Artefact: data, Objects: objects}, nil
}

func init() { Register(prometheusAdapter{}) }
