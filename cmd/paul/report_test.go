package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// reportFixture is the small estate the goldens under testdata/report/golden are
// rendered from: every shape at every stability level, a multi-home row, a row
// nobody has authored, and two stores nobody has an adapter for.
//
// It is a rendering fixture, not a conformant estate, and it is deliberately
// awkward in three places `paul check` fails: `new_family` has no stability, owner
// or definition, `mm_order_latency_seconds` is active and its primary home is
// missing, and `mm_fills_total` shares a producer group with an experimental row.
// Those are exactly the states a report must surface instead of hiding — the
// unassigned bucket, the two columns that disagree, and the group conflict — so the
// goldens would be worth less if the fixture were clean.
func reportFixture(t *testing.T) (registryPath, rulesPath string) {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "testdata", "report")
	return filepath.Join(dir, "registry.json"), filepath.Join(dir, "rules.yaml")
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

// TestReportReproducesTheGoldenDocumentsByteForByte is R6.1 and R6.2 at the
// command's edge: the fixture registry renders exactly the committed goldens, and a
// second run over the same registry changes no byte — which is what leaves a
// working tree clean instead of churning.
func TestReportReproducesTheGoldenDocumentsByteForByte(t *testing.T) {
	root := repoRoot(t)
	registryPath, rulesPath := reportFixture(t)
	docs := t.TempDir()

	stdout, err := run(t, "report", "--registry", registryPath, "--rules", rulesPath, "--docs", docs)
	if err != nil {
		t.Fatalf("report error = %v, want nil\n%s", err, stdout)
	}
	for _, want := range []string{"9 data points", "2 facts", "INVENTORY.md", "EVENTS.md"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}

	golden := filepath.Join(root, "testdata", "report", "golden")
	for _, name := range []string{"INVENTORY.md", "EVENTS.md"} {
		got := mustRead(t, filepath.Join(docs, name))
		want := mustRead(t, filepath.Join(golden, name))
		if !bytes.Equal(got, want) {
			t.Fatalf("%s does not match the golden byte for byte:\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
		}
	}

	// The second run is the one that matters: same registry, same bytes, so
	// `git status` stays clean.
	if stdout, err := run(t, "report", "--registry", registryPath, "--rules", rulesPath, "--docs", docs); err != nil {
		t.Fatalf("second report error = %v, want nil\n%s", err, stdout)
	}
	for _, name := range []string{"INVENTORY.md", "EVENTS.md"} {
		again := mustRead(t, filepath.Join(docs, name))
		golden := mustRead(t, filepath.Join(root, "testdata", "report", "golden", name))
		if !bytes.Equal(again, golden) {
			t.Fatalf("%s changed on the second run over an unchanged registry", name)
		}
	}
}

// TestReportKeepsTheCommittedDocumentsCurrent runs the command over the
// repository's own registry and compares the result with what is committed, so a
// stale catalog is a red test rather than a document that quietly disagrees with
// the contract.
func TestReportKeepsTheCommittedDocumentsCurrent(t *testing.T) {
	root := repoRoot(t)
	docs := t.TempDir()
	if stdout, err := run(t, "report",
		"--registry", filepath.Join(root, ".paul", "registry.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--docs", docs,
	); err != nil {
		t.Fatalf("report error = %v, want nil\n%s", err, stdout)
	}
	for _, name := range []string{"INVENTORY.md", "EVENTS.md"} {
		got := mustRead(t, filepath.Join(docs, name))
		want := mustRead(t, filepath.Join(root, ".paul", "docs", name))
		if !bytes.Equal(got, want) {
			t.Fatalf(".paul/docs/%s is stale: run `paul report` and commit the result:\n--- got ---\n%s\n--- committed ---\n%s",
				name, got, want)
		}
	}
}

// TestInventoryJSONReproducesTheGoldenCatalog is R6.3: one versioned object holding
// every row with the fields the registry declares, with and without the per-store
// counts.
func TestInventoryJSONReproducesTheGoldenCatalog(t *testing.T) {
	root := repoRoot(t)
	registryPath, _ := reportFixture(t)
	golden := filepath.Join(root, "testdata", "report", "golden")

	for _, tc := range []struct {
		name string
		args []string
		file string
	}{
		{name: "every row", args: []string{"--json"}, file: "catalog.json"},
		{name: "with per-store counts", args: []string{"--json", "--by-store"}, file: "catalog-by-store.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"inventory", "--registry", registryPath}, tc.args...)
			stdout, err := run(t, args...)
			if err != nil {
				t.Fatalf("inventory error = %v, want nil", err)
			}
			want := mustRead(t, filepath.Join(golden, tc.file))
			if stdout != string(want) {
				t.Fatalf("inventory %v does not match %s:\n--- got ---\n%s\n--- want ---\n%s", tc.args, tc.file, stdout, want)
			}
		})
	}
}

// TestReportAndInventoryAgreeRowForRow compares the two verbs the card pairs: the
// JSON catalog and the two documents list the same rows, each exactly once, and a
// fact appears where its shape says it does.
func TestReportAndInventoryAgreeRowForRow(t *testing.T) {
	registryPath, rulesPath := reportFixture(t)
	docs := t.TempDir()
	if stdout, err := run(t, "report", "--registry", registryPath, "--rules", rulesPath, "--docs", docs); err != nil {
		t.Fatalf("report error = %v, want nil\n%s", err, stdout)
	}
	catalogOut, err := run(t, "inventory", "--registry", registryPath, "--json")
	if err != nil {
		t.Fatalf("inventory error = %v, want nil", err)
	}
	var catalog struct {
		Rows map[string]struct {
			Shape string `json:"shape"`
		} `json:"rows"`
	}
	if err := json.Unmarshal([]byte(catalogOut), &catalog); err != nil {
		t.Fatalf("decode the catalog: %v", err)
	}

	inventory := string(mustRead(t, filepath.Join(docs, "INVENTORY.md")))
	events := string(mustRead(t, filepath.Join(docs, "EVENTS.md")))
	listings := 0
	for name, row := range catalog.Rows {
		inInventory := strings.Count(inventory, "### `"+name+"`")
		inEvents := strings.Count(events, "### `"+name+"`")
		listings += inInventory + inEvents
		if inInventory+inEvents != 1 {
			t.Errorf("%s appears %d times (%d in INVENTORY.md, %d in EVENTS.md), want exactly once",
				name, inInventory+inEvents, inInventory, inEvents)
			continue
		}
		if row.Shape == "fact" && inEvents != 1 {
			t.Errorf("%s is a fact in the catalog but is not in EVENTS.md", name)
		}
		if row.Shape != "fact" && inInventory != 1 {
			t.Errorf("%s is a %q in the catalog but is not in INVENTORY.md", name, row.Shape)
		}
	}
	if listings != len(catalog.Rows) {
		t.Fatalf("the documents list %d rows, the catalog has %d", listings, len(catalog.Rows))
	}
}

// TestInventoryByStoreShowsAStoreWithNoVerifiedRow is R9.3's own sentence at the
// command's edge: the fixture's Postgres and Parquet homes have no adapter, and both
// appear with a zero in verified rather than being left out — a reader can see which
// store is unverified instead of assuming all of them are watched.
func TestInventoryByStoreShowsAStoreWithNoVerifiedRow(t *testing.T) {
	registryPath, _ := reportFixture(t)

	text, err := run(t, "inventory", "--registry", registryPath, "--by-store")
	if err != nil {
		t.Fatalf("inventory error = %v, want nil", err)
	}
	for _, want := range []string{
		"store         verified  declared  missing  total  shapes",
		"postgres             0         2        0      2  series, snapshot",
		"parquet              0         3        0      3  series, fact",
		"kafka                1         0        0      1  fact",
		"Nothing has verified a data point in `parquet`, `postgres` or `s3`.",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("inventory --by-store does not contain %q:\n%s", want, text)
		}
	}

	jsonOut, err := run(t, "inventory", "--registry", registryPath, "--json", "--by-store")
	if err != nil {
		t.Fatalf("inventory --json --by-store error = %v, want nil", err)
	}
	var doc struct {
		Stores []struct {
			Store    string `json:"store"`
			Verified int    `json:"verified"`
			Declared int    `json:"declared"`
			Missing  int    `json:"missing"`
		} `json:"stores"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatalf("decode the catalog: %v", err)
	}
	found := map[string]bool{}
	for _, store := range doc.Stores {
		found[store.Store] = true
		if store.Store == "postgres" {
			if store.Verified != 0 || store.Declared != 2 {
				t.Errorf("postgres = %+v, want 0 verified and 2 declared", store)
			}
		}
	}
	for _, store := range []string{"prometheus", "postgres", "parquet", "kafka", "s3"} {
		if !found[store] {
			t.Errorf("store %q is absent from --by-store: a store with nothing verified is the one a reader must see", store)
		}
	}
}

// TestInventoryWithoutByStoreHasNoStoreCounts keeps the flag honest: the counts are
// an answer to a question, not decoration on every run.
func TestInventoryWithoutByStoreHasNoStoreCounts(t *testing.T) {
	registryPath, _ := reportFixture(t)
	stdout, err := run(t, "inventory", "--registry", registryPath)
	if err != nil {
		t.Fatalf("inventory error = %v, want nil", err)
	}
	if !strings.Contains(stdout, "paul inventory: 9 data points") {
		t.Fatalf("stdout = %q, want the catalog summary", stdout)
	}
	if strings.Contains(stdout, "verified") {
		t.Fatalf("stdout = %q, want no per-store table without --by-store", stdout)
	}
}

// TestReportAndInventoryNameAMissingRegistry covers the first-run mistake: both
// verbs say which file is missing and what writes it, instead of a bare ENOENT.
func TestReportAndInventoryNameAMissingRegistry(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "registry.json")
	rulesPath, _ := reportFixture(t)

	for _, args := range [][]string{
		{"report", "--registry", missing, "--rules", rulesPath, "--docs", t.TempDir()},
		{"inventory", "--registry", missing},
		{"inventory", "--registry", missing, "--json"},
	} {
		_, err := run(t, args...)
		if err == nil {
			t.Fatalf("%v: error = nil, want a refusal naming the missing registry", args)
		}
		for _, want := range []string{missing, "paul gen"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%v: error = %q, want it to contain %q", args, err, want)
			}
		}
	}
}
