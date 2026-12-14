package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// TestTheDocumentedShapeDescribesTheFixture keeps the schemas in .paul/schema/ and
// the fixtures the adapters are tested against from drifting apart: the documented
// shape is what an operator writes, and a fixture that does not satisfy it would
// teach the wrong dump. The second half proves the check discriminates: one
// undocumented key has to be a defect, or the schema is checking nothing.
func TestTheDocumentedShapeDescribesTheFixture(t *testing.T) {
	tests := []struct {
		name     string
		schema   string
		fixtures []string
	}{
		{
			name:     "catalog",
			schema:   "evidence.catalog.schema.json",
			fixtures: []string{"catalog.postgres.json", "catalog.clickhouse.json"},
		},
		{
			name:     "manifest",
			schema:   "evidence.manifest.schema.json",
			fixtures: []string{"manifest.s3.json", "manifest.rows.json", "manifest.rows-zero.json"},
		},
		{
			name:     "topics",
			schema:   "evidence.topics.schema.json",
			fixtures: []string{"topics.kafka.json"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			schemaPath := filepath.Join("..", "..", ".paul", "schema", test.schema)
			schema, err := os.ReadFile(schemaPath)
			if err != nil {
				t.Fatalf("read the documented shape: %v", err)
			}
			for _, name := range test.fixtures {
				doc, err := os.ReadFile(fixture(t, name))
				if err != nil {
					t.Fatalf("read the fixture: %v", err)
				}
				defects, err := registry.ValidateDocument(schema, doc)
				if err != nil {
					t.Fatalf("validate %s against %s: %v", name, test.schema, err)
				}
				if len(defects) > 0 {
					t.Fatalf("%s does not satisfy its documented shape %s:\n  %s",
						name, test.schema, registry.FormatDefects(defects))
				}
			}

			// The schema has to be discriminating: one key it does not document is
			// a defect, not a shrug.
			doc, err := os.ReadFile(fixture(t, test.fixtures[0]))
			if err != nil {
				t.Fatalf("read the fixture: %v", err)
			}
			var object map[string]any
			if err := json.Unmarshal(doc, &object); err != nil {
				t.Fatalf("decode the fixture: %v", err)
			}
			object["owner"] = "growth"
			mutated, err := json.Marshal(object)
			if err != nil {
				t.Fatalf("encode the mutated dump: %v", err)
			}
			defects, err := registry.ValidateDocument(schema, mutated)
			if err != nil {
				t.Fatalf("validate the mutated dump: %v", err)
			}
			if len(defects) == 0 {
				t.Fatalf("%s accepts an undocumented \"owner\" key: the documented shape checks nothing", test.schema)
			}
		})
	}
}
