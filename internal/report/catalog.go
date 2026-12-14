package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// CatalogVersion is the version of the `paul inventory --json` document. It
// changes when a reader of the old document would misread the new one, which is
// not the same event as a row field being added: that is registry.SchemaVersion's
// job, and it is carried beside this one so a notebook can pin both.
const CatalogVersion = 1

// Catalog is the machine-readable inventory: every row the registry declares, with
// the fields the registry declares on it, so a notebook reads the contract instead
// of parsing Markdown (R6.3).
//
// It carries no field of its own on a row — the rows are registry.Row, which is why
// a field that the registry does not declare cannot appear here — and the derived
// part is limited to the per-store counts R9.3 asks for.
type Catalog struct {
	// InventoryVersion and RegistrySchemaVersion version the two contracts this
	// document sits between.
	InventoryVersion      int `json:"inventory_version"`
	RegistrySchemaVersion int `json:"registry_schema_version"`

	// View is how much of the estate the run that wrote the registry could see: a
	// partial view proves no absence, and a reader that ignores it will call a row
	// missing that nobody could have seen.
	View registry.View `json:"view"`

	// Rows is one entry per data point, keyed by name.
	Rows map[string]registry.Row `json:"rows"`

	// Stores is present only when --by-store was asked for: per store, how many
	// data points are verified, declared and missing. A store whose rows are all
	// declared is listed with a zero in verified rather than left out (R9.3).
	Stores []registry.StoreCount `json:"stores,omitempty"`
}

// CatalogJSON renders the catalog as one stable, versioned JSON object: two-space
// indent, map keys in name order (encoding/json sorts them), no HTML escaping so a
// definition stays readable, and a trailing newline. The same registry produces
// the same bytes.
func CatalogJSON(reg registry.Registry, byStore bool) ([]byte, error) {
	rows := reg.Rows
	if rows == nil {
		// `{}` rather than `null`: a reader that has to special-case an empty
		// registry is a reader someone will forget to fix.
		rows = map[string]registry.Row{}
	}
	catalog := Catalog{
		InventoryVersion:      CatalogVersion,
		RegistrySchemaVersion: reg.SchemaVersion,
		View:                  reg.View,
		Rows:                  rows,
	}
	if byStore {
		catalog.Stores = registry.Inventory(reg)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(catalog); err != nil {
		return nil, fmt.Errorf("report: encode the catalog: %w", err)
	}
	return buf.Bytes(), nil
}

// StoreCoverage is one store's verdict tally plus the shapes it holds. It is the
// table INVENTORY.md and `paul inventory --by-store` print.
//
// The counts are registry.Inventory's, taken as they are: the report decides no
// verdict, and a store the registry names appears here even when nobody has
// verified anything inside it.
type StoreCoverage struct {
	registry.StoreCount

	// Shapes are the shapes of the data points this store holds, in the model's
	// order, with unshaped rows last.
	Shapes []string
}

// Stores returns the per-store coverage in store order (by name), which is the
// order registry.Inventory sorts.
func Stores(reg registry.Registry) []StoreCoverage {
	counts := registry.Inventory(reg)
	out := make([]StoreCoverage, 0, len(counts))
	index := make(map[string]int, len(counts))
	for _, count := range counts {
		index[count.Store] = len(out)
		out = append(out, StoreCoverage{StoreCount: count})
	}
	for _, name := range reg.Names() {
		row := reg.Rows[name]
		for _, source := range row.Sources {
			i, known := index[source.Store]
			if !known {
				continue
			}
			out[i].Shapes = addShape(out[i].Shapes, string(row.Shape))
		}
	}
	for i := range out {
		out[i].Shapes = sortedShapes(out[i].Shapes)
	}
	return out
}

// addShape adds a shape to a store's list once.
func addShape(shapes []string, shape string) []string {
	if shape == "" {
		shape = Unassigned
	}
	for _, have := range shapes {
		if have == shape {
			return shapes
		}
	}
	return append(shapes, shape)
}

// sortedShapes orders shapes the way the model lists them, so the same registry
// renders the same cell twice, and puts unassigned last.
func sortedShapes(shapes []string) []string {
	order := make(map[string]int, len(registry.Shapes())+1)
	for i, shape := range registry.Shapes() {
		order[shape] = i
	}
	order[Unassigned] = len(order)
	sorted := make([]string, len(shapes))
	copy(sorted, shapes)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && order[sorted[j]] < order[sorted[j-1]]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	return sorted
}

// InventoryText renders the terminal answer: what the catalog holds, and with
// byStore the per-store table DOC3 draws (R9.3).
func InventoryText(reg registry.Registry, byStore bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "paul inventory: %d data points, view %s, schema_version %d\n", len(reg.Rows), orDash(string(reg.View)), reg.SchemaVersion)
	fmt.Fprintf(&b, "  stability  %s\n", stabilityTally(reg))
	fmt.Fprintf(&b, "  shape      %s\n", shapeTally(reg))
	if !byStore {
		b.WriteString("  --json prints every row with the fields the registry declares; --by-store prints per-store coverage\n")
		return b.String()
	}

	stores := Stores(reg)
	if len(stores) == 0 {
		b.WriteString("\nno store is named: the registry declares no source\n")
		return b.String()
	}
	fmt.Fprintf(&b, "\n%-12s %9s %9s %8s %6s  %s\n", "store", "verified", "declared", "missing", "total", "shapes")
	for _, store := range stores {
		fmt.Fprintf(&b, "%-12s %9d %9d %8d %6d  %s\n",
			store.Store, store.Verified, store.Declared, store.Missing, store.Total(), strings.Join(store.Shapes, ", "))
	}
	if unverified := unverifiedStores(stores); len(unverified) > 0 {
		fmt.Fprintf(&b, "\nNothing has verified a data point in %s.\nNo adapter has run for %s, so every row there is declared — unproven, not gone.\n",
			joinWords(unverified), plural(len(unverified), "that store", "those stores"))
	}
	fmt.Fprintf(&b, "\n--json writes the same rows as one versioned object (inventory_version %d, registry schema_version %d).\n",
		CatalogVersion, reg.SchemaVersion)
	return b.String()
}
