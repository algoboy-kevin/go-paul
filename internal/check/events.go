package check

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// EventSchemaVersion is the only event-schema version this checker reads.
const EventSchemaVersion = 1

// ParquetTypes are the column types a promoted column may carry. A tape read back
// next month needs the type, not just the name (R7.3).
var ParquetTypes = []string{"int64", "float64", "string", "bool"}

// EventSchema is .paul/schema/event-envelope.json: the one envelope every event
// carries and the type registry the tape is read through.
//
// The envelope is a list of field names rather than a map to types because
// payload is not a scalar: it is the typed body an event of a given type carries,
// and its shape belongs to Types, not to the envelope.
type EventSchema struct {
	SchemaVersion int `json:"schema_version"`

	// Envelope is every field every event carries, in the order a tape writes it.
	Envelope []string `json:"envelope"`

	// Types maps an event type name to the promoted columns its payload carries.
	// An event type that is not here has no declared shape, and a type that is
	// here but not in the registry is an undeclared type (R7.2).
	Types map[string]EventType `json:"types"`
}

// EventType is one event type's payload shape.
type EventType struct {
	PromotedColumns []registry.PromotedColumn `json:"promoted_columns"`
}

// LoadEventSchema reads the event-envelope schema.
//
// An unknown key is an error here for the same reason it is in the rule set: a
// field of the contract that paul silently ignores is a field nobody checks.
func LoadEventSchema(path string) (*EventSchema, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("event schema: %w (pass --events with the path of .paul/schema/event-envelope.json)", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var s EventSchema
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("event schema: %s: %w (a key the schema does not name is a typo; the contract is fixed rather than extended by silence)", path, err)
	}
	if s.SchemaVersion != EventSchemaVersion {
		return nil, fmt.Errorf("event schema: %s: schema_version is %d, this paul reads %d", path, s.SchemaVersion, EventSchemaVersion)
	}
	if s.Types == nil {
		s.Types = map[string]EventType{}
	}
	if err := s.validate(); err != nil {
		return nil, fmt.Errorf("event schema: %s: %w", path, err)
	}
	return &s, nil
}

// validate refuses a schema the checker could not act on.
func (s EventSchema) validate() error {
	seen := make(map[string]bool, len(s.Envelope))
	for i, field := range s.Envelope {
		if field == "" {
			return fmt.Errorf("envelope[%d] is empty: an unnamed field cannot be joined on", i)
		}
		if seen[field] {
			return fmt.Errorf("envelope names %q twice: one field, one slot", field)
		}
		seen[field] = true
	}
	for _, name := range s.TypeNames() {
		for _, column := range s.Types[name].PromotedColumns {
			if column.Name == "" {
				return fmt.Errorf("types.%s has a promoted column with no name", name)
			}
		}
	}
	return nil
}

// TypeNames returns the declared event types in a stable order.
func (s EventSchema) TypeNames() []string {
	names := make([]string, 0, len(s.Types))
	for name := range s.Types {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// HasEnvelopeField reports whether the envelope declares field.
func (s EventSchema) HasEnvelopeField(field string) bool {
	for _, declared := range s.Envelope {
		if declared == field {
			return true
		}
	}
	return false
}

// IsParquetType reports whether t is a column type a tape can be read back with.
func IsParquetType(t string) bool {
	for _, allowed := range ParquetTypes {
		if allowed == t {
			return true
		}
	}
	return false
}
