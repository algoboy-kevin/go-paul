package report

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// writeInventory renders INVENTORY.md: every data point that is not a fact, in
// one section per stability level.
//
// The sections are named after the promise (`public`, `internal`,
// `experimental`), never after a domain's layers: paul is a general telemetry
// contract, so a CORE.md is meaningless to a CRM and a STRATEGY.md to a game
// (F3). A row whose promise nobody has authored gets its own clearly-marked
// section rather than being dropped or invented into a level.
func writeInventory(b *strings.Builder, reg registry.Registry) {
	b.WriteString("# Inventory\n\n")
	b.WriteString(generatedNote)
	b.WriteString("\nEvery data point in the registry, in one section per stability level — what paul\n" +
		"promises a consumer, not where the data lives. A series is described by its labels\n" +
		"and a snapshot by its typed columns; a fact is described in [EVENTS.md](EVENTS.md),\n" +
		"because a fact carries an envelope rather than a number at a time.\n")

	listed := allInventoryNames(reg)
	facts := len(reg.Rows) - len(listed)
	if len(reg.Rows) == 0 {
		b.WriteString("\nThe registry declares no data point yet: run `paul gen` to discover the families\n" +
			"the code declares, then author the rows it proposes.\n")
	} else {
		fmt.Fprintf(b, "\nThe registry declares %d data points (view %s): %d below and %d in [EVENTS.md](EVENTS.md).\n",
			len(reg.Rows), orDash(string(reg.View)), len(listed), facts)
		fmt.Fprintf(b, "  stability: %s\n", stabilityTally(reg))
		fmt.Fprintf(b, "  shape: %s\n", shapeTally(reg))
	}

	writeStoreCoverage(b, reg)
	for _, level := range registry.StabilityLevels() {
		writeInventorySection(b, reg, level)
	}
	if len(inventoryNames(reg, "")) > 0 {
		writeInventorySection(b, reg, "")
	}
}

// writeStoreCoverage renders the answer to "which of my stores is unverified?"
// (R9.3), the same table `paul inventory --by-store` prints. A store whose data
// points are all declared appears here with a zero in `verified`: omitting it is
// the assumption the table exists to prevent.
func writeStoreCoverage(b *strings.Builder, reg registry.Registry) {
	b.WriteString("\n## Store coverage\n\n")
	b.WriteString("How much of each store paul could verify: `verified` is an evidence adapter that\n" +
		"looked at the store and found the data point, `missing` one that looked and did not,\n" +
		"and `declared` a store no adapter ran for — documented and unproven, which is not the\n" +
		"same as gone (R9.3).\n\n")

	stores := Stores(reg)
	if len(stores) == 0 {
		b.WriteString("No store is named yet: the registry declares no source.\n")
		return
	}
	rows := make([][]string, 0, len(stores))
	for _, store := range stores {
		rows = append(rows, []string{
			cell(store.Store),
			strconv.Itoa(store.Total()),
			strconv.Itoa(store.Verified),
			strconv.Itoa(store.Declared),
			strconv.Itoa(store.Missing),
			cell(strings.Join(store.Shapes, ", ")),
		})
	}
	table(b, []string{"store", "data points", "verified", "declared", "missing", "shapes"}, rows)
	if unverified := unverifiedStores(stores); len(unverified) > 0 {
		fmt.Fprintf(b, "\nNothing has verified a data point in %s.\nNo adapter has run for %s, so every row there is declared — unproven, not gone.\n",
			joinWords(unverified), plural(len(unverified), "that store", "those stores"))
	}
}

// writeInventorySection renders one stability section: an index table a reader
// scans, then one entry per row with the fields a table cell cannot hold.
func writeInventorySection(b *strings.Builder, reg registry.Registry, level string) {
	fmt.Fprintf(b, "\n## %s\n\n", sectionName(level))
	if level == "" {
		b.WriteString("No stability level: nobody has decided what paul promises for these rows, so\n" +
			"`paul check` fails each of them (R3). They are listed rather than dropped, because a\n" +
			"catalog that hides a row is worse than one that admits it is unauthored.\n\n")
	}
	names := inventoryNames(reg, level)
	if len(names) == 0 {
		b.WriteString("No data point in the registry carries this promise.\n")
		return
	}
	index := make([][]string, 0, len(names))
	for _, name := range names {
		row := reg.Rows[name]
		index = append(index, []string{
			"`" + name + "`",
			cell(prose(string(row.Shape))),
			cell(prose(row.Unit)),
			cell(prose(string(row.Status))),
			cell(verdictOf(row)),
			cell(prose(row.Owner)),
			cell(prose(row.Consumer)),
		})
	}
	// status and verdict are two columns on purpose: "declared and idle" (nobody
	// has looked yet, and it has not observed) and "declared and dead" (it should
	// be emitting) are different answers, and a reader must not have to open the
	// definition to tell them apart.
	table(b, []string{"name", "shape", "unit", "status", "verdict", "owner", "consumer"}, index)
	for _, name := range names {
		writeInventoryRow(b, name, reg.Rows[name])
	}
}

// writeInventoryRow renders one data point: what it is, the row half that no
// table cell holds, and one line per physical home.
func writeInventoryRow(b *strings.Builder, name string, row registry.Row) {
	fmt.Fprintf(b, "\n### `%s`\n\n%s\n", name, prose(row.Definition))
	if bullets := rowDetail(row); len(bullets) > 0 {
		// A blank line, because a bullet list may not interrupt a paragraph in
		// Markdown: without it the provenance renders as one run-on line.
		b.WriteString("\n")
		for _, bullet := range bullets {
			fmt.Fprintf(b, "- %s\n", bullet)
		}
	}
	b.WriteString("\n")
	writeHomes(b, name, row)
}

// writeHomes renders the source table of one data point, plus the per-home notes
// and, for a snapshot, the typed columns of each home.
func writeHomes(b *strings.Builder, name string, row registry.Row) {
	series := row.Shape == registry.ShapeSeries
	header := []string{"source", "role", "store", "locator", "verdict", "as of", "unit_scale"}
	if series {
		// A series is described by its labels and its observed cardinality; a
		// snapshot by its columns, which are too long for a cell and get their own
		// table below.
		header = append(header, "type", "labels", "series_observed", "cardinality_bound")
	}
	lines := make([][]string, 0, len(row.Sources))
	for i, source := range row.Sources {
		line := []string{
			strconv.Itoa(i + 1),
			cell(string(source.Role)),
			cell(orDash(source.Store)),
			cell(locatorOf(name, source)),
			cell(orDash(string(source.Verdict))),
			cell(orDash(source.VerdictAsOf)),
			cell(scale(source.UnitScale)),
		}
		if series {
			line = append(line,
				cell(orDash(source.Type)),
				cell(orDash(strings.Join(source.Labels, ", "))),
				cell(number(source.SeriesObserved)),
				cell(number(source.CardinalityBound)),
			)
		}
		lines = append(lines, line)
	}
	table(b, header, lines)
	sourceNotes(b, row)

	for i, source := range row.Sources {
		if series || len(source.Columns) == 0 {
			continue
		}
		fmt.Fprintf(b, "\n#### source %d · %s · %s\n\n", i+1, orDash(source.Store), code(locatorOf(name, source)))
		writeColumns(b, source.Columns, nil)
	}
}

// inventoryNames returns the rows this document lists — every row that is not a
// fact — at one stability level, in name order. The empty level is the unassigned
// bucket.
func inventoryNames(reg registry.Registry, level string) []string {
	return namesMatching(reg, func(row registry.Row) bool {
		return row.Shape != registry.ShapeFact && row.Stability == level
	})
}

// allInventoryNames returns every row that is not a fact, whatever its level.
func allInventoryNames(reg registry.Registry) []string {
	return namesMatching(reg, func(row registry.Row) bool { return row.Shape != registry.ShapeFact })
}

// namesMatching returns the names of the rows that satisfy pred, in name order.
func namesMatching(reg registry.Registry, pred func(registry.Row) bool) []string {
	var names []string
	for _, name := range reg.Names() {
		if pred(reg.Rows[name]) {
			names = append(names, name)
		}
	}
	return names
}

// sectionName is the heading of one section: the level itself, or the word for a
// row nobody has promised anything about.
func sectionName(level string) string {
	if level == "" {
		return Unassigned
	}
	return level
}

// code renders a value as literal coordinates, or a dash when it has none.
func code(s string) string {
	if s == "-" {
		return s
	}
	return "`" + s + "`"
}

// stabilityTally counts the rows by promise, most promised first, with the
// unassigned bucket last and only when it holds something.
func stabilityTally(reg registry.Registry) string {
	counts := make([]string, 0, len(registry.StabilityLevels())+1)
	for _, level := range registry.StabilityLevels() {
		level := level
		counts = append(counts, fmt.Sprintf("%d %s", countRows(reg, func(row registry.Row) bool { return row.Stability == level }), level))
	}
	if n := countRows(reg, func(row registry.Row) bool { return row.Stability == "" }); n > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", n, Unassigned))
	}
	return strings.Join(counts, ", ")
}

// shapeTally counts the rows by shape, in the model's order, with unshaped rows
// last.
func shapeTally(reg registry.Registry) string {
	counts := make([]string, 0, len(registry.Shapes())+1)
	for _, shape := range registry.Shapes() {
		shape := registry.Shape(shape)
		counts = append(counts, fmt.Sprintf("%d %s", countRows(reg, func(row registry.Row) bool { return row.Shape == shape }), shape))
	}
	if n := countRows(reg, func(row registry.Row) bool { return row.Shape == "" }); n > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", n, Unassigned))
	}
	return strings.Join(counts, ", ")
}

// countRows counts the rows that satisfy pred.
func countRows(reg registry.Registry, pred func(registry.Row) bool) int {
	count := 0
	for _, row := range reg.Rows {
		if pred(row) {
			count++
		}
	}
	return count
}

// unverifiedStores names the stores nothing has looked at, in store order, so the
// report can say out loud what a table of zeros means.
func unverifiedStores(stores []StoreCoverage) []string {
	var names []string
	for _, store := range stores {
		if store.Verified == 0 && store.Total() > 0 {
			names = append(names, code(store.Store))
		}
	}
	return names
}

// plural picks the word that agrees with n.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
