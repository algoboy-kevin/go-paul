package registry

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Violation is one rule failure, addressed the way a reviewer can act on it: the
// row, the source when it is about one home, the field, and what is wrong with
// it. A violation is not a schema violation (the schema is the shape of the
// file); it is a rule the model states and a file can still break.
type Violation struct {
	Row     string
	Source  int // -1 when the violation is about the row rather than one source
	Field   string
	Problem string
}

// String renders one violation as `rows["x"].sources[1].field: problem`, so an
// operator can open the file and fix the line the message names.
func (v Violation) String() string {
	where := fmt.Sprintf("rows[%q]", v.Row)
	if v.Source >= 0 {
		where += fmt.Sprintf(".sources[%d]", v.Source)
	}
	if v.Field != "" {
		where += "." + v.Field
	}
	return where + ": " + v.Problem
}

// FormatViolations renders violations one per line, indented for an error that
// names the field and the fix.
func FormatViolations(violations []Violation) string {
	lines := make([]string, 0, len(violations))
	for _, v := range violations {
		lines = append(lines, v.String())
	}
	if len(lines) == 1 {
		return lines[0]
	}
	return fmt.Sprintf("%d rules broken:\n  %s", len(lines), strings.Join(lines, "\n  "))
}

// ValidateModel returns every rule the registry breaks that the file alone
// answers: one primary source, every source sharing the row's shape, a positive
// unit_scale, columns only on a fact or a snapshot, a fact's schema and ev only
// on a fact row, a dated verdict that is not `declared` while naming evidence,
// and the authored half a row needs to be usable.
//
// It is separate from ValidateAgainst because these are not configuration: a file
// that breaks one is wrong on its own.
func ValidateModel(r Registry) []Violation {
	var violations []Violation
	for _, name := range r.Names() {
		row := r.Rows[name]
		violations = append(violations, validateRow(name, row)...)
	}
	return violations
}

func validateRow(name string, row Row) []Violation {
	var violations []Violation
	add := func(source int, field, format string, args ...any) {
		violations = append(violations, Violation{Row: name, Source: source, Field: field, Problem: fmt.Sprintf(format, args...)})
	}

	if row.Shape != "" && !IsKnownShape(row.Shape) {
		add(-1, "shape", "is %q, want one of %s (a data point is a number at a time, something that happened once, or a table of current rows)",
			row.Shape, strings.Join(Shapes(), ", "))
	}
	if row.Stability != "" && !IsKnownStability(row.Stability) {
		add(-1, "stability", "is %q, want one of %s (leave the field out until a human decides the promise)",
			row.Stability, strings.Join(StabilityLevels(), ", "))
	}
	if row.Status == "" {
		add(-1, "status", "is missing, want one of %s", strings.Join(Statuses(), ", "))
	} else if !IsKnownStatus(row.Status) {
		add(-1, "status", "is %q, want one of %s", row.Status, strings.Join(Statuses(), ", "))
	}

	// A row a human has adopted carries the shape and the canonical unit; a row
	// gen has just discovered is status proposed and claims neither, because shape
	// is authored and never inferred from the store.
	adopted := row.Status != "" && row.Status != StatusProposed
	if adopted && row.Shape == "" {
		add(-1, "shape", "is missing on a %s row: author it (%s) — gen cannot infer a shape from where the data lives",
			row.Status, strings.Join(Shapes(), ", "))
	}
	if adopted && row.Unit == "" {
		add(-1, "unit", "is missing on a %s row: name the canonical unit (%s, …) so every reader of every home divides by the same scale",
			row.Status, "seconds, bytes, count, ratio, major_currency_units")
	}
	if row.SampleRate != nil && !(*row.SampleRate > 0 && *row.SampleRate <= 1) {
		add(-1, "sample_rate", "is %v, want a number in (0, 1]: sampled data read as complete gives a wrong denominator", *row.SampleRate)
	}
	if row.RowEstimated != nil && *row.RowEstimated < 0 {
		add(-1, "row_estimated", "is %d, want an approximate row count of 0 or more", *row.RowEstimated)
	}

	// schema and ev are a fact's declared identity (S5): the type's schema
	// identifier and the closed set of values its ev column carries. A row whose
	// shape is something else has no rows to fire, so carrying them there is a
	// shape mistake or a leftover — either way a human has to say which.
	shape := string(row.Shape)
	if shape == "" {
		shape = "unset"
	}
	if row.Schema != "" && row.Shape != ShapeFact {
		add(-1, "schema", "is declared on a row whose shape is %s: schema is the fact type's identifier (rec1.orders.v1) and a fact is the only shape with rows — set shape: fact, or remove the field", shape)
	}
	if row.Ev != nil && len(row.Ev) == 0 {
		// A JSON "ev": [] decodes to an empty list, which the encoding then
		// drops: the author would believe the enum was recorded and no reader
		// would ever see it.
		add(-1, "ev", "is an empty list: list the closed set of values the fact's ev column carries (intent_place, result, …), or leave the field out — an unrecorded enum and an empty one read the same")
	}
	if len(row.Ev) > 0 {
		if row.Shape != ShapeFact {
			add(-1, "ev", "is declared on a row whose shape is %s: ev is the closed set of values of a fact's ev column — set shape: fact, or remove the field", shape)
		}
		seen := map[string]int{}
		for i, value := range row.Ev {
			if strings.TrimSpace(value) == "" {
				add(-1, "ev", "value [%d] is empty: name the value the fact's ev column carries, because an empty enum member cannot be observed and cannot be declared", i)
				continue
			}
			if first, ok := seen[value]; ok {
				add(-1, "ev", "value [%d] %q repeats value [%d]: the enum is a set, so list each value once", i, value, first)
				continue
			}
			seen[value] = i
		}
	}

	// external marks a fact type produced outside this project, so it is a fact
	// field the way schema and ev are (R13.1, S1): a series has no rows to fire
	// and nothing for an envelope override to map, so carrying it there is a
	// shape mistake a human has to name.
	if row.External && row.Shape != ShapeFact {
		add(-1, "external", "is true on a row whose shape is %s: only a fact can be external, because the envelope overrides it allows map a fact's own columns — set shape: fact, or remove the field", shape)
	}

	if len(row.Sources) == 0 {
		add(-1, "sources", "is empty: a data point names at least one home, with exactly one primary")
		return violations
	}

	primaries := 0
	seen := map[string]int{}
	for i, source := range row.Sources {
		if source.Role == RolePrimary {
			primaries++
		}
		violations = append(violations, validateSource(name, row, i, source)...)

		home := source.Store + "\x00" + source.Family(name)
		if source.Store != "" && source.Family(name) != "" {
			if first, ok := seen[home]; ok {
				add(i, "store", "names the same home as sources[%d] (%s %q): one data point has one entry per home",
					first, source.Store, source.Family(name))
			} else {
				seen[home] = i
			}
		}
	}
	switch primaries {
	case 1:
	case 0:
		add(-1, "sources", "has no primary source: one home is authoritative (role: primary) and any number are copies (role: replica)")
	default:
		add(-1, "sources", "has %d primary sources, want exactly one: a data point has one authoritative home and any number of replicas", primaries)
	}
	return violations
}

func validateSource(name string, row Row, i int, source Source) []Violation {
	var violations []Violation
	add := func(field, format string, args ...any) {
		violations = append(violations, Violation{Row: name, Source: i, Field: field, Problem: fmt.Sprintf(format, args...)})
	}

	if source.Store == "" {
		add("store", "is missing: name the store the data point lives in (the open list is stores.allowed in .paul/rules.yaml)")
	}
	if !IsKnownRole(source.Role) {
		add("role", "is %q, want one of %s", source.Role, strings.Join(Roles(), ", "))
	}
	if source.Shape != "" {
		if !IsKnownShape(source.Shape) {
			add("shape", "is %q, want one of %s", source.Shape, strings.Join(Shapes(), ", "))
		} else if row.Shape != "" && source.Shape != row.Shape {
			add("shape", "is %q but the row's shape is %q: every source of a row shares the row's shape — a stream and a snapshot of the same fact are two data points",
				source.Shape, row.Shape)
		}
	}
	if source.UnitScale != nil && !(*source.UnitScale > 0) {
		add("unit_scale", "is %v, want a positive multiplier from the row's canonical unit to what this home stores (1 when the homes agree, 100 for minor units under a major-unit row)",
			*source.UnitScale)
	}
	if source.CardinalityBound != nil && *source.CardinalityBound < 0 {
		add("cardinality_bound", "is %d, want the integer ceiling the observed series count is checked against", *source.CardinalityBound)
	}
	if source.SeriesObserved != nil && *source.SeriesObserved < 0 {
		add("series_observed", "is %d, want the observed series count", *source.SeriesObserved)
	}
	if len(source.Columns) > 0 {
		if row.Shape == ShapeSeries {
			add("columns", "has %d columns but the row's shape is series: columns belong to a fact or a snapshot, and a series is described by its labels",
				len(source.Columns))
		}
		for j, column := range source.Columns {
			if column.Name == "" {
				add("columns", "column %d has no name", j)
			}
			if column.Type == "" {
				add("columns", "column %q has no type: a name is not enough to read a tape back (R7.3)", column.Name)
			}
		}
	}

	if !IsKnownVerdict(source.Verdict) {
		add("verdict", "is %q, want one of %s (declared means nobody looked, which is not the same as missing)",
			source.Verdict, strings.Join(Verdicts(), ", "))
	}
	if source.VerdictAsOf == "" {
		add("verdict_as_of", "is missing for verdict %q: a verdict is an observation at a moment, and an undated one is misread as a broken contract",
			source.Verdict)
	} else if _, err := time.Parse(time.RFC3339, source.VerdictAsOf); err != nil {
		add("verdict_as_of", "is %q, want an RFC3339 timestamp such as 2026-12-14T00:00:00Z", source.VerdictAsOf)
	}
	if source.Verdict == VerdictDeclared && source.EvidenceRunID != "" {
		add("evidence_run_id", "is %q while the verdict is declared: declared means no adapter for this store ran, so there is no evidence run to name",
			source.EvidenceRunID)
	}
	if (source.Verdict == VerdictVerified || source.Verdict == VerdictMissing) && source.EvidenceRunID == "" {
		add("evidence_run_id", "is missing for verdict %q: name the evidence the verdict came from, or the verdict is an assertion nobody can re-check",
			source.Verdict)
	}
	return violations
}

// ValidateAgainst returns the rules the file cannot answer alone: the store list
// (stores.allowed), which stores need a locator (stores.name_is_locator), and the
// budget comparison between a generated series count and its authored bound
// (budget.enforce_bound).
//
// The policy is the configuration half of the contract, so an unknown store is a
// config error naming the value and the list — not a schema error — and adding a
// store is a rules.yaml change rather than a change to paul (R9.1).
func ValidateAgainst(r Registry, p Policy) []Violation {
	var violations []Violation
	add := func(name string, source int, field, format string, args ...any) {
		violations = append(violations, Violation{Row: name, Source: source, Field: field, Problem: fmt.Sprintf(format, args...)})
	}

	allowed := make(map[string]bool, len(p.AllowedStores))
	for _, store := range p.AllowedStores {
		allowed[store] = true
	}
	namedLocator := make(map[string]bool, len(p.NameIsLocator))
	for _, store := range p.NameIsLocator {
		namedLocator[store] = true
	}

	for _, name := range r.Names() {
		row := r.Rows[name]
		for i, source := range row.Sources {
			if source.Store != "" && len(allowed) > 0 && !allowed[source.Store] {
				add(name, i, "store", "is %q, which is not a store this project lists: add it to stores.allowed in .paul/rules.yaml or fix the row (known stores: %s)",
					source.Store, strings.Join(p.AllowedStores, ", "))
			}
			if source.Store != "" && source.Locator == "" && !namedLocator[source.Store] {
				add(name, i, "locator", "is missing for store %q: coordinates in the store's own dialect (%s) — only %s is its own locator, per stores.name_is_locator",
					source.Store, "public.orders, s3://bucket/dt=*/", strings.Join(p.NameIsLocator, ", "))
			}
			if p.EnforceBound && source.SeriesObserved != nil && source.CardinalityBound != nil &&
				*source.SeriesObserved > *source.CardinalityBound {
				add(name, i, "series_observed", "is %d, above the authored cardinality_bound of %d: a label domain grew, or the bound is stale — fix the labels or raise the bound in the same change",
					*source.SeriesObserved, *source.CardinalityBound)
			}
		}
	}
	return violations
}

// Sorted returns the violations in a stable order, so two runs and two reviewers
// read the same list.
func Sorted(violations []Violation) []Violation {
	out := make([]Violation, len(violations))
	copy(out, violations)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Row != out[j].Row {
			return out[i].Row < out[j].Row
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Field < out[j].Field
	})
	return out
}
