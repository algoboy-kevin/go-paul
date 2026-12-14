package all_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/algoboy-kevin/go-paul/internal/extract"
	_ "github.com/algoboy-kevin/go-paul/internal/extract/all"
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

func estateInputs(t *testing.T) (root string, exposition []byte, authored registry.Registry) {
	t.Helper()
	root = repoRoot(t)
	exposition, err := os.ReadFile(filepath.Join(root, "testdata", "exposition", "estate.prom"))
	if err != nil {
		t.Fatalf("read exposition: %v", err)
	}
	authored, err = registry.Load(filepath.Join(root, "testdata", "registry", "estate.authored.json"))
	if err != nil {
		t.Fatalf("load authored registry: %v", err)
	}
	return root, exposition, authored
}

// TestCatalogueRegistersEachExtractorOnce proves the seam has one entry per
// language and that each entry describes itself honestly.
func TestCatalogueRegistersEachExtractorOnce(t *testing.T) {
	langs := extract.Langs()
	want := []string{"go", "scrape"}
	if !reflect.DeepEqual(langs, want) {
		t.Fatalf("Langs() = %v, want %v", langs, want)
	}
	for _, lang := range langs {
		e, ok := extract.Lookup(lang)
		if !ok {
			t.Fatalf("Lookup(%q) = false, want the registered extractor", lang)
		}
		if e.Lang() != lang {
			t.Fatalf("Lookup(%q).Lang() = %q, want them to agree", lang, e.Lang())
		}
	}
	if go_, _ := extract.Lookup("go"); !go_.ReadsSource() {
		t.Fatal("the go extractor must read source: it is what makes a view complete")
	}
	if scrape, _ := extract.Lookup("scrape"); scrape.ReadsSource() {
		t.Fatal("the scrape extractor must not claim to read source")
	}
	if _, ok := extract.Lookup("rust"); ok {
		t.Fatal("Lookup(rust) = true, want an unknown language to be absent")
	}
}

// TestBothExtractorsProduceTheSameRowsExceptProvenance is R5's test: on equivalent
// input the two extractors' rows agree on every field a check or a report reads,
// and differ only in producer, which is provenance and not contract.
func TestBothExtractorsProduceTheSameRowsExceptProvenance(t *testing.T) {
	root, exposition, authored := estateInputs(t)

	merged := map[string]registry.Registry{}
	// A scrape-only run speaks only about families it observed; the rest are rows
	// it cannot judge, and R5's "the row set may not be the same" is exactly why.
	observedByScrape := map[string]bool{}
	for _, e := range extract.All() {
		result, err := e.Extract(extract.Options{
			Root:           filepath.Join(root, "testdata", "source"),
			ExpositionPath: "testdata/exposition/estate.prom",
			Exposition:     exposition,
		})
		if err != nil {
			t.Fatalf("%s Extract() error = %v, want nil", e.Lang(), err)
		}
		view := registry.ViewComplete
		if !e.ReadsSource() {
			view = registry.ViewPartial
		}
		next, err := registry.Merge(authored, registry.Input{
			View:         view,
			AsOf:         time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
			Evidence:     []registry.Evidence{{Store: registry.StorePrometheus, RunID: registry.EvidenceRunID(exposition)}},
			Descriptors:  result.Descriptors,
			Observations: result.Observations,
		})
		if err != nil {
			t.Fatalf("%s Merge() error = %v, want nil", e.Lang(), err)
		}
		merged[e.Lang()] = next
		if !e.ReadsSource() {
			for _, o := range result.Observations {
				observedByScrape[o.Family] = true
			}
		}
	}

	goRows, scrapeRows := merged["go"].Rows, merged["scrape"].Rows
	common := 0
	for name, goRow := range goRows {
		scrapeRow, ok := scrapeRows[name]
		if !ok || !observedByScrape[name] {
			continue // a family only one extractor could speak about; R5 allows that
		}
		common++
		// Producer and producer_group are provenance, not contract: the Go
		// extractor can name the file and the component, a scraper cannot, and
		// R3.2 is what reads the group.
		goRow.Producer, scrapeRow.Producer = "", ""
		goRow.ProducerGroup, scrapeRow.ProducerGroup = "", ""
		if !reflect.DeepEqual(goRow, scrapeRow) {
			t.Fatalf("%s differs between extractors:\n go: %+v\n scrape: %+v", name, goRow, scrapeRow)
		}
	}
	if common < 4 {
		t.Fatalf("the two extractors share %d rows, want at least the four families the exposition shows", common)
	}

	// Producer and producer_group are the fields that must differ, and only on
	// the rows the Go extractor declared.
	declared := 0
	for name, row := range goRows {
		if row.Producer != "" {
			declared++
			if !strings.Contains(row.Producer, ":") {
				t.Fatalf("%s producer = %q, want file:line", name, row.Producer)
			}
			if row.ProducerGroup == "" {
				t.Fatalf("%s producer_group is empty, want the component that declares it: R3.2 compares it across rows", name)
			}
		}
	}
	if declared != 5 {
		t.Fatalf("the go extractor set a producer on %d rows, want the five declarations", declared)
	}

	for name, row := range scrapeRows {
		if !observedByScrape[name] {
			continue // a row the authored fixture carries and this run never saw
		}
		if row.Producer != "" || row.ProducerGroup != "" {
			t.Fatalf("%s carries provenance (%q / %q): a scraper cannot know which file or component declares a family", name, row.Producer, row.ProducerGroup)
		}
	}
}

// TestNoFileOutsideALanguagePackageNamesIt is the property R5.1 protects: the core,
// the CLI and the schema never mention a language, so adding one cannot change a
// check. The single exception is the catalogue, which is one blank import per
// language and no logic.
func TestNoFileOutsideALanguagePackageNamesIt(t *testing.T) {
	root := repoRoot(t)
	languagePackages := []string{
		filepath.Join("internal", "extract", "go"),
		filepath.Join("internal", "extract", "scrape"),
	}
	exempt := []string{
		filepath.Join("internal", "extract", "all"),
	}
	for _, lang := range languagePackages {
		exempt = append(exempt, lang)
	}

	var offenders []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			name := entry.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "testdata" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		for _, prefix := range exempt {
			if strings.HasPrefix(relative, prefix+string(filepath.Separator)) {
				return nil
			}
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, lang := range languagePackages {
			if strings.Contains(string(body), filepath.ToSlash(lang)) {
				offenders = append(offenders, filepath.ToSlash(relative))
				break
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk the tree: %v", err)
	}
	if len(offenders) != 0 {
		t.Fatalf("these files name a language package, so adding a language would touch them: %v", offenders)
	}
}

// TestTheCoreImportsNoExtractor is the other half of R5.1: package registry, which
// owns the row model, the merge rule and the schema, cannot reach an extractor.
func TestTheCoreImportsNoExtractor(t *testing.T) {
	root := repoRoot(t)
	entries, err := os.ReadDir(filepath.Join(root, "internal", "registry"))
	if err != nil {
		t.Fatalf("read internal/registry: %v", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(root, "internal", "registry", entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		if strings.Contains(string(body), "internal/extract") {
			t.Fatalf("internal/registry/%s names the extract package: the core must stay language-blind", entry.Name())
		}
	}
}
