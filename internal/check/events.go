package check

import (
	"fmt"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// ParquetTypes are the column types a promoted column may carry. A tape read back
// next month needs the type, not just the name (R7.3).
var ParquetTypes = []string{"int64", "float64", "string", "bool"}

// IsParquetType reports whether t is a column type a tape can be read back with.
func IsParquetType(t string) bool { return containsString(ParquetTypes, t) }

// checkEvents checks a fact against one envelope and every column against a type
// (R7.1, R7.3).
//
// The rule follows the shape, not the store: a fact in a warehouse, a queue or a
// database has the same requirements, and deriving them from the store is what
// made a fact outside one store unrepresentable. The envelope is the rule set's
// list, so a venue, a tenant or a device is a project's promoted column and never
// an envelope field paul insists on.
func (c *checker) checkEvents() {
	if c.in.Rules.Events.RequireDeclaredType && c.in.TypeRegistry == nil {
		// The key is read so a rule file that names it loads, but v0.1.0 has no
		// second schema for a fact to disagree with when no registry is supplied:
		// the row itself is the only declared type. Saying so on every run is the
		// difference between a gap and a rule a reader believes is enforced. With
		// --type-registry supplied the comparison runs instead and this notice is
		// retired (R11, S4).
		c.notice("rules.events.require_declared_type is not enforced in v0.1.0: a fact row is its own declared type, so there is no separate event-type registry to disagree with (R7.2 has no artifact)")
	}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.Shape == registry.ShapeFact && c.in.Rules.Events.RequireDeclaredType && c.in.TypeRegistry != nil {
			c.checkDeclaredType(name, row)
		}
		for i, source := range row.Sources {
			if row.Shape == registry.ShapeFact {
				c.checkEnvelope(name, row, i, source)
				c.checkEvEnum(name, row, source)
			}
			if c.in.Rules.Events.RequireTypedPromotedColumns {
				c.checkColumnTypes(name, row, i, source)
			}
		}
	}
}

// checkEnvelopeUnset refuses an estate that has a fact home while the rule set
// states no envelope (R10.1, S3).
//
// It is an estate-level question, not a per-fact one, and it runs before the
// per-fact checks in checkEvents: every envelope finding below compares a home
// against this list, so an estate with no list has nothing for them to compare.
//
// The envelope is the project's own list and paul ships it commented out, so an
// unset key is readable and correct for a repository with no fact home. The state
// that cannot be checked is a fact home with no envelope: a row of it cannot be
// ordered, joined or typed, and every envelope finding below would silently have
// nothing to compare against. One finding for the whole estate, because the fix is
// one edit of one file, and it is addressed to the key rather than to a row: the
// missing envelope is the rule set's, not one row's.
func (c *checker) checkEnvelopeUnset() {
	if len(c.in.Rules.Events.RequiredEnvelope) > 0 {
		return
	}
	facts := 0
	for _, name := range c.in.Registry.Names() {
		if c.in.Registry.Rows[name].Shape == registry.ShapeFact {
			facts++
		}
	}
	if facts == 0 {
		// No fact home: the shipped file is exactly right for this estate, so
		// there is nothing to refuse (R10.1, R10.5).
		return
	}
	c.add(Violation{
		Code:    CodeEnvelopeUnset,
		Rule:    "R10.1 / S3 / rules.events.required_envelope",
		Subject: "events.required_envelope",
		Detail: fmt.Sprintf("the rule set states no events.required_envelope and the registry declares %d fact row%s: the value .paul/rules.yaml ships, [schema, run_id, seq, wall_ns, mono_ns], is a commented example paul does not impose, so write the columns your recorder writes here or take this project's list from paul gen",
			facts, plural(facts)),
		Fix: "write the columns your recorder writes, e.g. events: required_envelope: [schema, run_id, seq, wall_ns, mono_ns]; or get this project's list from its own fact homes with paul gen --evidence <store>=<path> (paul gen --envelope k1,k2,... states it) and paste the line gen prints into .paul/rules.yaml",
	})
}

// checkEnvelope reports each required envelope column a fact's source does not
// declare (R7.1, R10.6).
//
// The list it walks is the project's own (rules.events.required_envelope), read
// from the loaded rule set: a built-in list here would be a second contract, and
// the detail names the list so a reader of the finding can see what the project
// declared without opening the rule set.
//
// One exemption exists and it is a declaration, not a store: a fact row marked
// external that the rule set maps the field for. The mapping was verified before
// this check ran (checkEnvelopeOverrides), a field it resolves is announced as a
// notice so a substitution is never a silent pass (R13.5), and a mapping that did
// not verify leaves its own finding rather than this one (R13.6). Every other row
// is judged exactly as R7.1 states it.
func (c *checker) checkEnvelope(name string, row registry.Row, i int, source registry.Source) {
	have := make(map[string]bool, len(source.Columns))
	for _, column := range source.Columns {
		have[column.Name] = true
	}
	envelope := c.envelopeText()
	for _, field := range c.in.Rules.Events.RequiredEnvelope {
		if field == "" || have[field] {
			continue
		}
		if row.External {
			if override, ok := c.envelopeOverrides[name][field]; ok {
				c.noticeEnvelopeOverride(name, source, field, override)
				continue
			}
			if _, stated := c.in.Rules.Events.EnvelopeOverrides[name][field]; stated {
				// The mapping exists and did not verify: its finding is
				// event.envelope-override-invalid, whose fix is the mapping.
				// Calling the field missing as well would give one defect two
				// fixes (R13.6).
				continue
			}
		}
		c.add(Violation{
			Code:    CodeEnvelopeField,
			Rule:    "R7.1 / rules.events.required_envelope",
			Row:     name,
			Subject: field,
			Detail: fmt.Sprintf("the %s home of the fact %q declares no %q column of this project's events.required_envelope %s, so a row of it cannot be ordered, typed or joined on that field",
				source.Store, name, field, envelope),
			Fix: fmt.Sprintf("add {\"name\": %q, \"type\": \"int64\"} to rows[%q].sources[%d].columns (or the type the payload really carries)",
				field, name, i),
			Source: row.Producer,
		})
	}
}

// checkEnvelopeOverrides verifies events.envelope_overrides against the registry
// before any fact row is judged (R13.2, R13.3 / S3).
//
// Each entry is checked against the whole estate rather than against one home,
// because what makes a mapping verifiable is the row (does it exist, is it an
// external fact) and the columns its sources declare. A mapping that passes is
// recorded for the envelope judgement; one that does not is
// event.envelope-override-invalid, once per row and field, because the fix is one
// line of the rule set or one column of one row.
//
// Nothing here is a load error: a rule set that states a mapping the registry
// cannot satisfy has to load for check to name the row, the field and the reason.
func (c *checker) checkEnvelopeOverrides() {
	c.envelopeOverrides = map[string]map[string]Override{}
	overrides := c.in.Rules.Events.EnvelopeOverrides
	if len(overrides) == 0 {
		return
	}
	required := make(map[string]bool, len(c.in.Rules.Events.RequiredEnvelope))
	for _, field := range c.in.Rules.Events.RequiredEnvelope {
		required[field] = true
	}
	envelope := c.envelopeText()
	names := make([]string, 0, len(overrides))
	for name := range overrides {
		names = append(names, name)
	}
	names = sortedByName(names)
	for _, name := range names {
		row, known := c.in.Registry.Rows[name]
		fields := make([]string, 0, len(overrides[name]))
		for field := range overrides[name] {
			fields = append(fields, field)
		}
		fields = sortedByName(fields)

		columns := rowColumnSet(row)
		claimed := make(map[string]string, len(fields))
		rowFix := fmt.Sprintf("declare external: true on rows[%q] if the fact type is produced outside this project (with shape: fact), or remove rows[%q].envelope_overrides: R13.3 is what keeps this check from becoming a general escape hatch", name, name)
		for _, field := range fields {
			override := overrides[name][field]
			valueFix := fmt.Sprintf("write rows[%q].envelope_overrides.%s as a column the row's sources declare, {constant: \"…\"} or {waived: \"why\"}, or remove it", name, field)
			rule, detail, fix := "", "", ""
			switch {
			case !known:
				rule, fix = "R13.3 / S3 / rules.events.envelope_overrides", rowFix
				detail = fmt.Sprintf("names the row %q, which this registry does not declare: an override that names no row is a policy nobody can review", name)
			case row.Shape != registry.ShapeFact || !row.External:
				rule, fix = "R13.3 / S3 / rules.events.envelope_overrides", rowFix
				detail = fmt.Sprintf("names the row %q, which is not an external fact row: only a fact declared external: true may be judged by a mapping, or check becomes a general escape hatch", name)
			case !required[field]:
				rule, fix = "R13.2 / S3 / rules.events.envelope_overrides", valueFix
				detail = fmt.Sprintf("maps %q, which is not in this project's events.required_envelope %s: a mapping of a field the project does not require satisfies nothing", field, envelope)
			case !override.stated():
				// A key written with no value decodes to nothing at all, and a
				// mapping that states nothing must not pass a field by omission.
				rule, fix = "R13.2 / S3 / rules.events.envelope_overrides", valueFix
				detail = `is empty, and a mapping is a column name, {constant: "…"} or {waived: "…"}`
			case override.Problem != "":
				rule, fix = "R13.2 / S3 / rules.events.envelope_overrides", valueFix
				detail = fmt.Sprintf("is not a usable mapping: it %s", override.Problem)
			case override.Column != "" && !columns[override.Column]:
				rule, fix = "R13.2 / S3 / rules.events.envelope_overrides", valueFix
				detail = fmt.Sprintf("maps %q to the column %q, and no source of the row declares that column: a substitution names a column the fact carries, so a mapping that stops resolving must fail rather than skip the field", field, override.Column)
			}
			if detail == "" && override.Column != "" {
				if first, seen := claimed[override.Column]; seen {
					rule, fix = "R13.2 / S3 / rules.events.envelope_overrides", valueFix
					detail = fmt.Sprintf("maps %q to the column %q, which rows[%q].envelope_overrides.%s already maps: one column cannot satisfy two envelope fields", field, override.Column, name, first)
				} else {
					claimed[override.Column] = field
				}
			}
			if detail != "" {
				c.add(Violation{
					Code:    CodeEnvelopeOverrideInvalid,
					Rule:    rule,
					Row:     name,
					Subject: field,
					Detail:  fmt.Sprintf("rows[%q].envelope_overrides.%s %s", name, field, detail),
					Fix:     fix,
					Source:  row.Producer,
				})
				continue
			}
			if c.envelopeOverrides[name] == nil {
				c.envelopeOverrides[name] = map[string]Override{}
			}
			c.envelopeOverrides[name][field] = override
		}
	}
}

// noticeEnvelopeOverride says what satisfied one envelope field of an external
// fact, so a substitution, a constant or a waiver is never a silent pass (R13.5).
// The field is printed the way the rule set relates it, so a reader can check the
// mapping against the row without opening either file.
func (c *checker) noticeEnvelopeOverride(name string, source registry.Source, field string, override Override) {
	switch {
	case override.Column != "":
		c.notice("events.envelope_overrides: %s: %s <- %s (the %s home of the fact declares no %s column)", name, field, override.Column, source.Store, field)
	case override.Constant != "":
		c.notice("events.envelope_overrides: %s: %s = %q (the %s home of the fact declares no %s column)", name, field, override.Constant, source.Store, field)
	default:
		c.notice("events.envelope_overrides: %s: %s waived: %s (the %s home of the fact declares no %s column)", name, field, override.Waived, source.Store, field)
	}
}

// envelopeText renders the project's declared envelope for a message, so a finding
// names the list it was judged against.
func (c *checker) envelopeText() string {
	return "[" + strings.Join(c.in.Rules.Events.RequiredEnvelope, ", ") + "]"
}

// rowColumnSet is every column the row's sources declare: the set a substitution
// has to be found in, whichever home the field is missing from.
func rowColumnSet(row registry.Row) map[string]bool {
	columns := map[string]bool{}
	for _, source := range row.Sources {
		for _, column := range source.Columns {
			columns[column.Name] = true
		}
	}
	return columns
}

// checkColumnTypes reports a column declared without a type a reader can decode
// (R7.3).
func (c *checker) checkColumnTypes(name string, row registry.Row, i int, source registry.Source) {
	for _, column := range source.Columns {
		if IsParquetType(column.Type) {
			continue
		}
		c.add(Violation{
			Code:    CodeColumnType,
			Rule:    "R7.3 / rules.events.require_typed_promoted_columns",
			Row:     name,
			Subject: column.Name,
			Detail: fmt.Sprintf("column %q of the %s home of %q carries no Parquet type (it says %q), and a name alone cannot make a tape self-verifying",
				column.Name, source.Store, name, column.Type),
			Fix: fmt.Sprintf("set rows[%q].sources[%d].columns[%q].type to one of %s",
				name, i, column.Name, strings.Join(ParquetTypes, ", ")),
			Source: row.Producer,
		})
	}
}

// checkEvEnum compares the ev enum a fact row declares with the ev counts the
// evidence recorded for one of its homes (R12.4, R12.5 / S5).
//
// The comparison is a set against a count, not two lists: a declared value the
// home never counted is a value the fact promises and does not carry
// (event.ev-unobserved), and a value the home counted but the row does not declare
// is an event the contract does not name (event.ev-undeclared).
//
// Only a home that recorded ev_observed is judged. gen writes the field only when
// its evidence carried a row summary, so its absence means nobody counted rows —
// silence is not evidence (R12.7, R5.4). seq_gap_count is recorded by gen and not
// judged in this release (S5).
func (c *checker) checkEvEnum(name string, row registry.Row, source registry.Source) {
	if len(row.Ev) == 0 || source.EvObserved == nil {
		return
	}
	declared := make(map[string]bool, len(row.Ev))
	for _, value := range row.Ev {
		declared[value] = true
		if source.EvObserved[value] > 0 {
			continue
		}
		c.add(Violation{
			Code:    CodeEvUnobserved,
			Rule:    "R12.4 / S5",
			Row:     name,
			Subject: value,
			Detail: fmt.Sprintf("the fact %q declares the ev value %q but its %s home counted 0 rows carrying it, so the declared value was never observed",
				name, value, source.Store),
			Fix: fmt.Sprintf("emit the %q event from the fact's producer, or drop %q from rows[%q].ev if the fact no longer carries it",
				value, value, name),
			Source: row.Producer,
		})
	}
	observed := sortedKeys(source.EvObserved)
	for _, value := range observed {
		if declared[value] {
			continue
		}
		c.add(Violation{
			Code:    CodeEvUndeclared,
			Rule:    "R12.5 / S5",
			Row:     name,
			Subject: value,
			Detail: fmt.Sprintf("the %s home of the fact %q counted %d row%s carrying the ev value %q, and rows[%q].ev does not declare it",
				source.Store, name, source.EvObserved[value], plural(source.EvObserved[value]), value, name),
			Fix: fmt.Sprintf("add %q to rows[%q].ev, the closed set of ev values the fact declares, or stop emitting it",
				value, name),
			Source: row.Producer,
		})
	}
}

// checkDeclaredType judges one fact row against the supplied type registry (R11,
// S4): the row names a schema the registry declares, its source columns are among
// the columns its type declares when the entry states them, and its ev enum equals
// the entry's as a set.
//
// Every finding here is a failing violation, never a notice: supplying the registry
// is what retires the 0.1.0 notice, and half-enforcing the rule would be the same
// gap the notice existed to confess.
func (c *checker) checkDeclaredType(name string, row registry.Row) {
	if row.Schema == "" {
		c.add(Violation{
			Code:   CodeSchemaMissing,
			Rule:   "R11.5 / S4 / rules.events.require_declared_type",
			Row:    name,
			Detail: fmt.Sprintf("the fact %q declares no schema and a type registry is supplied, so check has nothing to match the row against (%d type%s declared)", name, len(c.in.TypeRegistry.Types), plural(len(c.in.TypeRegistry.Types))),
			Fix:    fmt.Sprintf("author rows[%q].schema with the type schema this fact carries, one of %s", name, listQuoted(c.in.TypeRegistry.Schemas())),
			Source: row.Producer,
		})
		return
	}
	spec, ok := c.in.TypeRegistry.Get(row.Schema)
	if !ok {
		c.add(Violation{
			Code:    CodeUndeclaredType,
			Rule:    "R11.2 / S4 / rules.events.require_declared_type",
			Row:     name,
			Subject: row.Schema,
			Detail:  fmt.Sprintf("the fact %q declares the schema %q, and the supplied type registry declares %s: the row names a type the registry does not", name, row.Schema, listQuoted(c.in.TypeRegistry.Schemas())),
			Fix:     fmt.Sprintf("declare %q in the type registry, or set rows[%q].schema to a schema the registry declares", row.Schema, name),
			Source:  row.Producer,
		})
		return
	}
	c.checkDeclaredColumns(name, row, spec)
	c.checkDeclaredEv(name, row, spec)
}

// checkDeclaredColumns reports each column a fact home declares that its type does
// not (R11.3).
//
// The entry states the contract only when it lists columns: an entry with no
// columns says nothing about them, and inventing a failure from silence is the
// false inference paul exists to prevent. One finding per column and row, even
// when two homes declare the same undeclared column, because fixing the registry
// entry or the column is one act, not one per home.
func (c *checker) checkDeclaredColumns(name string, row registry.Row, spec TypeSpec) {
	if len(spec.Columns) == 0 {
		return
	}
	declared := make(map[string]bool, len(spec.Columns))
	names := make([]string, 0, len(spec.Columns))
	for _, column := range spec.Columns {
		declared[column.Name] = true
		names = append(names, column.Name)
	}
	reported := make(map[string]bool, len(row.Sources))
	for i, source := range row.Sources {
		for _, column := range source.Columns {
			if declared[column.Name] || reported[column.Name] {
				continue
			}
			reported[column.Name] = true
			c.add(Violation{
				Code:    CodeColumnUndeclared,
				Rule:    "R11.3 / S4 / rules.events.require_declared_type",
				Row:     name,
				Subject: column.Name,
				Detail: fmt.Sprintf("the %s home of the fact %q declares the column %q, and the type registry entry %q declares %s: a column the type does not name is a value no reader of that type can decode",
					source.Store, name, column.Name, spec.Schema, listQuoted(names)),
				Fix: fmt.Sprintf("add {\"name\": %q, \"type\": %q} to the type registry entry %q, or remove rows[%q].sources[%d].columns[%q] from the fact",
					column.Name, column.Type, spec.Schema, name, i, column.Name),
				Source: row.Producer,
			})
		}
	}
}

// checkDeclaredEv compares the ev enum a fact row declares with its type's enum
// (R11.4).
//
// The comparison is a set, not a list: two declarations of the same values in a
// different order disagree about nothing, while one side absent or empty against a
// non-empty other is a real disagreement and is named as such. The finding names
// both sets so a reader can see which side is wrong without opening either file.
func (c *checker) checkDeclaredEv(name string, row registry.Row, spec TypeSpec) {
	if evSetEqual(row.Ev, spec.Ev) {
		return
	}
	c.add(Violation{
		Code:    CodeEvMismatch,
		Rule:    "R11.4 / S4 / rules.events.require_declared_type",
		Row:     name,
		Subject: spec.Schema,
		Detail: fmt.Sprintf("the fact %q declares ev %s and the type registry entry %q declares ev %s: the row and the type disagree about the closed set of values the fact's ev column may carry",
			name, evSetText(row.Ev), spec.Schema, evSetText(spec.Ev)),
		Fix:    fmt.Sprintf("make rows[%q].ev and the type registry entry %q list the same values, or drop the entry's ev list if that type has no closed enum", name, spec.Schema),
		Source: row.Producer,
	})
}

// evSet returns the distinct values of an enum as a lookup, so a comparison is one
// pass per side and order cannot decide it.
func evSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

// evSetEqual reports whether two enums carry the same values, order-insensitive.
// One side empty and the other non-empty is not equal: "no enum" and "this enum"
// are different contracts.
func evSetEqual(a, b []string) bool {
	left, right := evSet(a), evSet(b)
	if len(left) != len(right) {
		return false
	}
	for value := range left {
		if !right[value] {
			return false
		}
	}
	return true
}

// evSetText renders an enum for a message: distinct values in the order the file
// lists them, and "no values" for an absent one, so a finding names both sides even
// when one of them is empty.
func evSetText(values []string) string {
	seen := make(map[string]bool, len(values))
	unique := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		unique = append(unique, value)
	}
	if len(unique) == 0 {
		return "no values"
	}
	return "[" + strings.Join(unique, ", ") + "]"
}
