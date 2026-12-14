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
	if c.in.Rules.Events.RequireDeclaredType {
		// The key is read so a rule file that names it loads, but v0.1.0 has no
		// second schema for a fact to disagree with: the row itself is the declared
		// type (R7.2's artifact was retired with the store model). Saying so on every
		// run is the difference between a gap and a rule a reader believes is
		// enforced.
		c.notice("rules.events.require_declared_type is not enforced in v0.1.0: a fact row is its own declared type, so there is no separate event-type registry to disagree with (R7.2 has no artifact)")
	}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		for i, source := range row.Sources {
			if row.Shape == registry.ShapeFact {
				c.checkEnvelope(name, row, i, source)
			}
			if c.in.Rules.Events.RequireTypedPromotedColumns {
				c.checkColumnTypes(name, row, i, source)
			}
		}
	}
}

// checkEnvelope reports each required envelope column a fact's source does not
// declare (R7.1).
func (c *checker) checkEnvelope(name string, row registry.Row, i int, source registry.Source) {
	have := make(map[string]bool, len(source.Columns))
	for _, column := range source.Columns {
		have[column.Name] = true
	}
	for _, field := range c.in.Rules.Events.RequiredEnvelope {
		if field == "" || have[field] {
			continue
		}
		c.add(Violation{
			Code:    CodeEnvelopeField,
			Rule:    "R7.1 / rules.events.required_envelope",
			Row:     name,
			Subject: field,
			Detail: fmt.Sprintf("the %s home of the fact %q declares no %q column, so a row of it cannot be ordered, typed or joined on that field",
				source.Store, name, field),
			Fix: fmt.Sprintf("add {\"name\": %q, \"type\": \"int64\"} to rows[%q].sources[%d].columns (or the type the payload really carries)",
				field, name, i),
			Source: row.Producer,
		})
	}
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
