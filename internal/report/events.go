package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// writeEvents renders EVENTS.md: the envelope every fact carries, then every fact
// row with its declared type and its typed columns, so a reader can join a tape
// without opening the code (F3, R7).
//
// Facts are grouped by stability level like the inventory, because "every row
// appears in exactly one stability section" is a property of the report, not of
// one of its files (R6.1).
func writeEvents(b *strings.Builder, reg registry.Registry, envelope []string) {
	b.WriteString("# Events\n\n")
	b.WriteString(generatedNote)
	b.WriteString("\nEvery fact in the registry: something that happened once, read as rows. A fact row\n" +
		"is its own declared type — v0.1.0 keeps no second event-type registry — so the name\n" +
		"of each entry is the `type` value a tape carries and a reader joins on. A column\n" +
		"that is not in the envelope is a promoted column of this project.\n")

	facts := allFactNames(reg)
	if len(facts) == 0 {
		b.WriteString("\nThe registry declares no fact: a fact's shape is authored, so `paul gen` proposes the\n" +
			"row and a human decides to keep it.\n")
	} else {
		fmt.Fprintf(b, "\nThe registry declares %d %s (view %s): %s.\n", len(facts), plural(len(facts), "fact", "facts"), orDash(string(reg.View)), factTally(reg))
	}
	writeEnvelope(b, reg, envelope)
	set := envelopeSet(envelope)
	for _, level := range registry.StabilityLevels() {
		writeEventsSection(b, reg, level, set)
	}
	if len(factNames(reg, "")) > 0 {
		writeEventsSection(b, reg, "", set)
	}
}

// writeEnvelope renders the one envelope every fact carries, with the type the
// registry declares for each field and how many fact homes carry it. A field no
// home carries is visible here before `paul check` reports it.
//
// The field list is the rule set's (rules.events.required_envelope), because the
// registry declares a fact's columns but not which of them are the envelope:
// hardcoding the six here would be a second contract, and inferring them from the
// rows would mistake a promoted column for an envelope field the moment every fact
// declared one.
func writeEnvelope(b *strings.Builder, reg registry.Registry, envelope []string) {
	b.WriteString("\n## The envelope\n\n")
	if len(envelope) == 0 {
		// The project's own list or nothing: a built-in envelope printed here would
		// be a contract paul does not enforce, and a project that reads it would be
		// joining tapes on columns its recorder never wrote (S3, R10).
		b.WriteString("The rule set states no envelope: `.paul/rules.yaml` ships `events.required_envelope` as a\n" +
			"commented example and paul imposes no envelope of its own. `paul check` refuses a\n" +
			"registry that declares a fact while the key is unset (`event.envelope-unset`, R10.1).\n" +
			"Take this project's list from its own fact homes with `paul gen` and write it into the\n" +
			"rule set.\n")
		return
	}
	b.WriteString("Every fact carries these columns, whichever store holds it (R7.1). The list is\n" +
		"`rules.events.required_envelope`; the type is what the registry declares for it, and\n" +
		"\"declared by\" counts the fact homes that actually carry it.\n\n")

	types := map[string]map[string]bool{}
	declaredBy := map[string]int{}
	homes := 0
	for _, name := range reg.Names() {
		row := reg.Rows[name]
		if row.Shape != registry.ShapeFact {
			continue
		}
		for _, source := range row.Sources {
			homes++
			seen := map[string]bool{}
			for _, column := range source.Columns {
				if seen[column.Name] {
					// One home that names a column twice carries it once.
					continue
				}
				seen[column.Name] = true
				if !contains(envelope, column.Name) {
					continue
				}
				declaredBy[column.Name]++
				if column.Type != "" {
					if types[column.Name] == nil {
						types[column.Name] = map[string]bool{}
					}
					types[column.Name][column.Type] = true
				}
			}
		}
	}

	rows := make([][]string, 0, len(envelope))
	for _, field := range envelope {
		rows = append(rows, []string{
			cell(field),
			cell(orDash(strings.Join(sortedKeys(types[field]), ", "))),
			fmt.Sprintf("%d of %d", declaredBy[field], homes),
		})
	}
	table(b, []string{"field", "type", "declared by"}, rows)
	if homes == 0 {
		b.WriteString("\nNo fact home exists yet, so no home declares these columns.\n")
	}
}

// writeEventsSection renders one stability section of the fact table.
func writeEventsSection(b *strings.Builder, reg registry.Registry, level string, envelope map[string]bool) {
	fmt.Fprintf(b, "\n## %s\n\n", sectionName(level))
	if level == "" {
		b.WriteString("No stability level: nobody has decided what paul promises for these facts, so\n" +
			"`paul check` fails each of them (R3).\n\n")
	}
	names := factNames(reg, level)
	if len(names) == 0 {
		b.WriteString("No fact in the registry carries this promise.\n")
		return
	}
	index := make([][]string, 0, len(names))
	for _, name := range names {
		row := reg.Rows[name]
		index = append(index, []string{
			"`" + name + "`",
			cell(prose(row.Unit)),
			cell(prose(string(row.Status))),
			cell(verdictOf(row)),
			cell(prose(row.Owner)),
			cell(prose(row.Consumer)),
		})
	}
	table(b, []string{"name", "unit", "status", "verdict", "owner", "consumer"}, index)
	for _, name := range names {
		writeFactRow(b, name, reg.Rows[name], envelope)
	}
}

// writeFactRow renders one declared type: what it means, and one block per home
// holding its typed columns.
func writeFactRow(b *strings.Builder, name string, row registry.Row, envelope map[string]bool) {
	fmt.Fprintf(b, "\n### `%s`\n\n%s\n", name, prose(row.Definition))
	if bullets := rowDetail(row); len(bullets) > 0 {
		b.WriteString("\n")
		for _, bullet := range bullets {
			fmt.Fprintf(b, "- %s\n", bullet)
		}
	}
	for i, source := range row.Sources {
		fmt.Fprintf(b, "\n#### home %d · %s · %s\n\n", i+1, orDash(string(source.Role)), orDash(source.Store))
		fmt.Fprintf(b, "%s · %s as of %s\n\n", code(locatorOf(name, source)), orDash(string(source.Verdict)), orDash(source.VerdictAsOf))
		if len(source.Columns) == 0 {
			b.WriteString("No column is declared for this home: a fact without typed columns cannot be\n" +
				"read back, and `paul check` reports it (R7.3).\n")
			continue
		}
		writeColumns(b, source.Columns, envelope)
		if note := collapse(source.CardinalityNote); note != "" {
			fmt.Fprintf(b, "\n- cardinality note: %s\n", note)
		}
		if why := collapse(source.Why); why != "" {
			fmt.Fprintf(b, "\n- why: %s\n", why)
		}
	}
}

// factNames returns the fact rows at one stability level, in name order. The empty
// level is the unassigned bucket.
func factNames(reg registry.Registry, level string) []string {
	return namesMatching(reg, func(row registry.Row) bool {
		return row.Shape == registry.ShapeFact && row.Stability == level
	})
}

// allFactNames returns every fact row, whatever its level.
func allFactNames(reg registry.Registry) []string {
	return namesMatching(reg, func(row registry.Row) bool { return row.Shape == registry.ShapeFact })
}

// factTally counts the facts by promise, most promised first.
func factTally(reg registry.Registry) string {
	counts := make([]string, 0, len(registry.StabilityLevels())+1)
	for _, level := range registry.StabilityLevels() {
		level := level
		n := countRows(reg, func(row registry.Row) bool { return row.Shape == registry.ShapeFact && row.Stability == level })
		counts = append(counts, fmt.Sprintf("%d %s", n, level))
	}
	if n := countRows(reg, func(row registry.Row) bool { return row.Shape == registry.ShapeFact && row.Stability == "" }); n > 0 {
		counts = append(counts, fmt.Sprintf("%d %s", n, Unassigned))
	}
	return strings.Join(counts, ", ")
}

// envelopeSet turns the envelope list into the lookup the column table marks with.
func envelopeSet(envelope []string) map[string]bool {
	set := make(map[string]bool, len(envelope))
	for _, field := range envelope {
		set[field] = true
	}
	return set
}

// contains reports whether list holds want.
func contains(list []string, want string) bool {
	for _, have := range list {
		if have == want {
			return true
		}
	}
	return false
}

// sortedKeys returns a set's members in order, so two runs print the same cell.
func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
