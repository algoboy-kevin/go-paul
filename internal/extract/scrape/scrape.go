// Package scrape is the exposition extractor: it reads the Prometheus text
// exposition an operator points gen at and knows nothing else.
//
// It is language-blind on purpose. It cannot see a family that writes no series
// — an unobserved vector emits no HELP, no TYPE and no sample — so a run that
// uses it is a partial view, and its output must never call a row absent (R5.4).
package scrape

import (
	"fmt"

	"github.com/algoboy-kevin/go-paul/internal/extract"
	"github.com/algoboy-kevin/go-paul/internal/extract/exposition"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Extractor reads an exposition and nothing else.
type Extractor struct{}

// New returns the scrape extractor.
func New() Extractor { return Extractor{} }

// Lang is the --lang value that selects this extractor.
func (Extractor) Lang() string { return "scrape" }

// ReadsSource is false: this extractor sees only the exposition, so its silence
// about a family proves nothing.
func (Extractor) ReadsSource() bool { return false }

// Extract turns the exposition into descriptors and observations. Both come from
// the same bytes, which is why every family it reports is one it saw.
func (Extractor) Extract(opts extract.Options) (extract.Result, error) {
	families, err := exposition.Parse(opts.Exposition)
	if err != nil {
		return extract.Result{}, fmt.Errorf("scrape %s: %w", opts.ExpositionPath, err)
	}

	result := extract.Result{
		Descriptors:  make([]registry.Descriptor, 0, len(families)),
		Observations: make([]registry.Observation, 0, len(families)),
	}
	for _, f := range families {
		result.Descriptors = append(result.Descriptors, registry.Descriptor{
			Store:  registry.StorePrometheus,
			Name:   f.Name,
			Type:   f.Type,
			Unit:   f.Unit,
			Labels: f.Labels,
			// A scraper cannot know which file declared the series, and inventing
			// a producer would be a lie the Go extractor is here to tell.
			Producer: "",
			// The same goes for the component: an exposition says nothing about
			// which module, package or component declares a family, so the
			// merge leaves producer_group empty rather than guessing one.
			ProducerGroup: "",
		})
		result.Observations = append(result.Observations, registry.Observation{
			Store:  registry.StorePrometheus,
			Family: f.Name,
			// An exposition is a set of series: that is the shape this evidence
			// implies, and a row authored with another shape disagrees with it.
			Shape:  registry.ShapeSeries,
			Type:   f.Type,
			Unit:   f.Unit,
			Labels: f.Labels,
			Series: f.Series,
		})
	}
	return result, nil
}

func init() { extract.Register(New()) }
