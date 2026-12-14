package check

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// TypeRegistry is a declared type registry: the file `paul check --type-registry`
// reads, holding one entry per event type a service already declares at write
// time (S4, R11).
//
// It is an input to check, never a product of paul: the artifact already exists in
// the service that rejects unknown types at write time, and handing it to paul
// turns `rules.events.require_declared_type` from a notice into a comparison.
type TypeRegistry struct {
	Types []TypeSpec `json:"types"`
}

// TypeSpec is one declared event type: the schema identifier a fact row carries,
// the typed columns the type declares, and the closed enum of its ev column.
type TypeSpec struct {
	// Type is the recorder's own type id (R1, R8, …). It is display only: a row
	// is matched on Schema, so a service that numbers its types differently still
	// reads.
	Type string `json:"type,omitempty"`

	// Schema is the type's schema identifier, exactly as a fact row's authored
	// schema carries it (rec1.orders.v1). Required and unique in the file.
	Schema string `json:"schema"`

	// Columns is the typed column list the type declares, in the registry's
	// {name, type} shape. Empty means the entry states no column contract, and
	// then no column is judged.
	Columns []registry.Column `json:"columns,omitempty"`

	// Ev is the closed enum of values the fact's ev column may carry. It is
	// compared with the row's authored ev list as a set.
	Ev []string `json:"ev,omitempty"`
}

// Get returns the entry declared for schema.
func (r TypeRegistry) Get(schema string) (TypeSpec, bool) {
	for _, spec := range r.Types {
		if spec.Schema == schema {
			return spec, true
		}
	}
	return TypeSpec{}, false
}

// Schemas returns the declared schema identifiers in file order, for messages
// that tell a reader what the registry actually holds.
func (r TypeRegistry) Schemas() []string {
	schemas := make([]string, 0, len(r.Types))
	for _, spec := range r.Types {
		schemas = append(schemas, spec.Schema)
	}
	return schemas
}

// LoadTypeRegistry reads a declared type registry and refuses one the checker
// could not compare against.
//
// The decode is strict, as every other evidence shape: an unknown key is a typo
// or a file from a tool paul does not read, and dropping it silently would match
// rows against a registry the operator did not write. The rules JSON Schema
// cannot state — a non-empty types list, a unique schema per entry, a column type
// a reader can decode, a unique non-empty ev value — are refused here too, each
// error naming the file, the entry and the fix, because a registry is repaired by
// a person with an editor, not by paul guessing.
func LoadTypeRegistry(path string) (TypeRegistry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return TypeRegistry{}, fmt.Errorf("read the type registry %s: %w (pass --type-registry the file the service declares its event types in)", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var types TypeRegistry
	if err := dec.Decode(&types); err != nil {
		return TypeRegistry{}, fmt.Errorf("%s: %w (a key the type-registry schema does not name is an error, not a warning; see .paul/schema/type-registry.schema.json)", path, err)
	}
	if err := types.validate(path); err != nil {
		return TypeRegistry{}, err
	}
	return types, nil
}

// validate refuses a registry no check could act on. Every message names the
// entry and the fix, the same standard the findings are held to.
func (r TypeRegistry) validate(path string) error {
	if len(r.Types) == 0 {
		return fmt.Errorf("%s: types is empty: declare at least one type ({\"schema\": \"rec1.orders.v1\", \"ev\": [\"intent_place\", \"result\"]}), because an empty registry compares a fact row against nothing", path)
	}
	seen := make(map[string]int, len(r.Types))
	for i, spec := range r.Types {
		where := fmt.Sprintf("types[%d]", i)
		if strings.TrimSpace(spec.Schema) == "" {
			return fmt.Errorf("%s: %s has no schema: every entry names the schema identifier a fact row carries, such as \"rec1.orders.v1\"", path, where)
		}
		if first, duplicate := seen[spec.Schema]; duplicate {
			return fmt.Errorf("%s: %s repeats schema %q from types[%d]: a schema names exactly one type, so remove one entry or give it the schema it really carries (a duplicate is a config error, not a second declaration)",
				path, where, spec.Schema, first)
		}
		seen[spec.Schema] = i
		for j, column := range spec.Columns {
			if strings.TrimSpace(column.Name) == "" {
				return fmt.Errorf("%s: %s.columns[%d] has no name: every column of a declared type names the column a fact home carries, such as \"run_id\"", path, where, j)
			}
			if !IsParquetType(column.Type) {
				return fmt.Errorf("%s: %s.columns[%d] (%q) has type %q, want one of %s: a name with a type no reader decodes cannot make a tape self-verifying (R7.3)",
					path, where, j, column.Name, column.Type, strings.Join(ParquetTypes, ", "))
			}
		}
		evSeen := make(map[string]int, len(spec.Ev))
		for j, value := range spec.Ev {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%s: %s.ev[%d] is empty: name the values the fact's ev column carries (intent_place, result, …), because an empty enum member cannot be observed and cannot be declared", path, where, j)
			}
			if first, duplicate := evSeen[value]; duplicate {
				return fmt.Errorf("%s: %s.ev[%d] repeats %q from ev[%d]: the enum is a set, so list each value once", path, where, j, value, first)
			}
			evSeen[value] = j
		}
	}
	return nil
}
