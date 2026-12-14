package check

import (
	"fmt"
)

// checkEvents checks the event store against one envelope and one type registry
// (R7).
//
// The event store is the second half of the two-store law: a datum that is a fact
// is an event, and an event that cannot be joined later was never worth writing.
// So the envelope fields are required by name, a type the schema uses has to exist
// in the registry, and every promoted column carries a Parquet type, because a
// name alone cannot make a tape self-verifying.
func (c *checker) checkEvents() {
	schema := c.in.EventSchema
	if schema == nil {
		c.notice("events not checked: no event schema was supplied")
		return
	}

	// R7.1: every required envelope field, by name.
	for _, field := range c.in.Rules.Events.RequiredEnvelope {
		if schema.HasEnvelopeField(field) {
			continue
		}
		c.add(Violation{
			Code:    CodeEnvelopeField,
			Rule:    "R7.1 / rules.events.required_envelope",
			Subject: field,
			Detail:  fmt.Sprintf("the event envelope has no %s field, so an event of this store cannot be joined on it", field),
			Fix:     fmt.Sprintf("add %q to envelope in .paul/schema/event-envelope.json: every event carries it", field),
			Source:  c.in.EventSchemaPath,
		})
	}

	// R7.3: a promoted column carries a type, not just a name.
	if c.in.Rules.Events.RequireTypedPromotedColumns {
		for _, name := range c.in.Registry.Names() {
			row := c.in.Registry.Rows[name]
			if !row.IsEvent() {
				continue
			}
			for _, column := range row.PromotedColumns {
				if IsParquetType(column.ParquetType) {
					continue
				}
				c.add(Violation{
					Code:    CodeColumnType,
					Rule:    "R7.3 / rules.events.require_typed_promoted_columns",
					Row:     name,
					Subject: column.Name,
					Detail:  fmt.Sprintf("promoted column %s of event %s carries no Parquet type (it says %q)", column.Name, name, column.ParquetType),
					Fix:     fmt.Sprintf("set parquet_type on rows[%q].promoted_columns[%q] to one of %v", name, column.Name, ParquetTypes),
					Source:  row.Producer,
				})
			}
		}
		for _, typeName := range schema.TypeNames() {
			for _, column := range schema.Types[typeName].PromotedColumns {
				if IsParquetType(column.ParquetType) {
					continue
				}
				c.add(Violation{
					Code:    CodeColumnType,
					Rule:    "R7.3 / rules.events.require_typed_promoted_columns",
					Subject: typeName + "." + column.Name,
					Detail:  fmt.Sprintf("promoted column %s of event type %s carries no Parquet type (it says %q)", column.Name, typeName, column.ParquetType),
					Fix:     fmt.Sprintf("set parquet_type on types.%s.promoted_columns[%q] to one of %v", typeName, column.Name, ParquetTypes),
					Source:  c.in.EventSchemaPath,
				})
			}
		}
	}

	// R7.2: a type the schema uses must be a row the registry declares.
	declared := map[string]bool{}
	for _, typeName := range schema.TypeNames() {
		declared[typeName] = true
		row, ok := c.in.Registry.Rows[typeName]
		if ok && row.IsEvent() {
			continue
		}
		if !c.in.Rules.Events.RequireDeclaredType {
			continue
		}
		detail := fmt.Sprintf("the event schema declares type %s and the registry has no event row of that name", typeName)
		if ok {
			detail = fmt.Sprintf("the event schema declares type %s and the registry has a row of that name that is not an event (store %q)", typeName, row.Store)
		}
		c.add(Violation{
			Code:    CodeEventType,
			Rule:    "R7.2 / rules.events.require_declared_type",
			Subject: typeName,
			Detail:  detail,
			Fix:     fmt.Sprintf("declare rows[%q] with store: parquet and its promoted columns in .paul/registry.json", typeName),
			Source:  c.in.EventSchemaPath,
		})
	}

	// The other direction is a notice rather than a violation: an event row the
	// schema does not declare has no shape to read a tape back with, but no
	// requirement names it yet, so paul reports it instead of inventing a gate.
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if !row.IsEvent() || declared[name] {
			continue
		}
		c.notice("event row %s is in the registry and the event schema declares no type of that name: a tape read back through the schema will not resolve it", name)
	}
}
