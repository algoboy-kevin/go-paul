package scrape_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/algoboy-kevin/go-paul/internal/extract"
	"github.com/algoboy-kevin/go-paul/internal/extract/scrape"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

// TestExtractFromAnotherLanguagesExposition asserts R5.3: a fixture written by a
// non-Go service produces valid rows and carries no language-specific field.
func TestExtractFromAnotherLanguagesExposition(t *testing.T) {
	root := repoRoot(t)
	body, err := os.ReadFile(filepath.Join(root, "testdata", "exposition", "python_service.prom"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	result, err := scrape.New().Extract(extract.Options{ExpositionPath: "testdata/exposition/python_service.prom", Exposition: body})
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}
	if len(result.Descriptors) != 4 {
		t.Fatalf("descriptors = %+v, want four families", result.Descriptors)
	}
	for _, d := range result.Descriptors {
		// The only field a language could leak into is producer, and a scraper has
		// none to give.
		if d.Producer != "" {
			t.Fatalf("%s producer = %q, want empty: a scraper cannot know a file", d.Name, d.Producer)
		}
	}

	// The rows are valid: they go through the same merge and the committed schema
	// as a Go run's rows do.
	merged, err := registry.Merge(registry.New(), registry.Input{
		View: registry.ViewPartial,
		AsOf: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Evidence: []registry.Evidence{{
			Store: registry.StorePrometheus,
			RunID: registry.EvidenceRunID(body),
		}},
		Descriptors:  result.Descriptors,
		Observations: result.Observations,
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	data, err := merged.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}
	schema, err := os.ReadFile(filepath.Join(root, ".paul", "schema", "registry.schema.json"))
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	defects, err := registry.ValidateDocument(schema, data)
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v", err)
	}
	if len(defects) != 0 {
		t.Fatalf("scrape rows do not satisfy the schema:\n  %s", registry.FormatDefects(defects))
	}

	for _, d := range result.Descriptors {
		if strings.Contains(strings.ToLower(d.Name), "go_") {
			t.Fatalf("%s: the language of the service leaked into a row name", d.Name)
		}
	}
}

// TestExtractKeepsTheHistogramFamilyWhole covers the case a naive reader gets
// wrong: one histogram is one family, not one per le bucket.
func TestExtractKeepsTheHistogramFamilyWhole(t *testing.T) {
	body := `# TYPE api_request_seconds histogram
api_request_seconds_bucket{handler="/positions",le="0.005"} 12
api_request_seconds_bucket{handler="/positions",le="+Inf"} 1043
api_request_seconds_sum{handler="/positions"} 421.5
api_request_seconds_count{handler="/positions"} 1043
`
	result, err := scrape.New().Extract(extract.Options{ExpositionPath: "fixture", Exposition: []byte(body)})
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}
	if len(result.Descriptors) != 1 {
		t.Fatalf("descriptors = %+v, want one family", result.Descriptors)
	}
	d := result.Descriptors[0]
	if d.Name != "api_request_seconds" || d.Type != "histogram" || strings.Join(d.Labels, ",") != "handler" {
		t.Fatalf("descriptor = %+v, want api_request_seconds histogram over handler", d)
	}
	if len(result.Observations) != 1 || result.Observations[0].Series != 1 {
		t.Fatalf("observations = %+v, want one observation of one series", result.Observations)
	}
}

// TestExtractIsAPartialView is half of R5.4: the extractor reports that it cannot
// see the whole estate.
func TestExtractIsAPartialView(t *testing.T) {
	if scrape.New().ReadsSource() {
		t.Fatal("ReadsSource() = true, want false: an exposition-only run is a partial view")
	}
	if scrape.New().Lang() != "scrape" {
		t.Fatalf("Lang() = %q, want scrape", scrape.New().Lang())
	}
}

func TestExtractFailsOnAMalformedExposition(t *testing.T) {
	_, err := scrape.New().Extract(extract.Options{ExpositionPath: "broken", Exposition: []byte("mm_x{venue=binance} 1\n")})
	if err == nil {
		t.Fatal("Extract() error = nil, want an error naming the file and the line")
	}
	if !strings.Contains(err.Error(), "broken") {
		t.Fatalf("Extract() error = %v, want it to name the exposition", err)
	}
}
