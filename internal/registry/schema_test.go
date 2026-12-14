package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// schemaPath is the committed schema, read from the repository rather than
// restated here: the file is the contract, and a test that used a private copy of
// it would pass while the real one drifted.
func schemaPath(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", ".paul", "schema", "registry.schema.json")
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

// TestGoldenRegistriesSatisfyTheSchema is the verification step S1 names: the
// golden registries under testdata/ validate against the committed schema.
func TestGoldenRegistriesSatisfyTheSchema(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	goldens, err := filepath.Glob(filepath.Join("..", "..", "testdata", "golden", "*.json"))
	if err != nil {
		t.Fatalf("glob goldens: %v", err)
	}
	if len(goldens) == 0 {
		t.Fatal("no golden registry found under testdata/golden")
	}
	for _, path := range goldens {
		t.Run(filepath.Base(path), func(t *testing.T) {
			defects, err := ValidateDocument(schema, readFile(t, path))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if len(defects) != 0 {
				t.Fatalf("%s does not satisfy %s:\n  %s", path, schemaPath(t), FormatDefects(defects))
			}
		})
	}
}

// TestSchemaCatchesAMissingGeneratedField asserts the S1 rule that a row with a
// generated field no source supplies fails validation.
func TestSchemaCatchesAMissingGeneratedField(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	body := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_x_usd": {"type": "gauge", "labels": [], "emitted": "absent", "status": "proposed"}
  }
}`
	defects, err := ValidateDocument(schema, []byte(body))
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v, want nil", err)
	}
	if !hasDefect(defects, "rows.mm_x_usd.series_observed") {
		t.Fatalf("defects = %v, want one naming rows.mm_x_usd.series_observed", defects)
	}
}

// TestSchemaCatchesAnUnnamedField asserts that a field nobody declared cannot ride
// along in a row: an authored field gen might overwrite would otherwise hide here.
func TestSchemaCatchesAnUnnamedField(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	body := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_x_usd": {"type": "gauge", "labels": [], "series_observed": 1, "emitted": "exists", "status": "active", "cardinality": 60}
  }
}`
	defects, err := ValidateDocument(schema, []byte(body))
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v, want nil", err)
	}
	if len(defects) == 0 {
		t.Fatal("defects = none, want a defect for the field cardinality")
	}
	if !strings.Contains(FormatDefects(defects), "cardinality") {
		t.Fatalf("defects = %v, want one naming cardinality", FormatDefects(defects))
	}
}

// TestSchemaRefusesTwoShapesAtOnce proves the row discrimination: a metric row may
// not claim the event store, and an event row must carry its promoted columns.
func TestSchemaRefusesTwoShapesAtOnce(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	tests := []struct {
		name string
		row  string
	}{
		{
			name: "metric row claiming the parquet store",
			row:  `{"type": "gauge", "labels": [], "series_observed": 1, "emitted": "exists", "status": "active", "store": "parquet"}`,
		},
		{
			name: "event row without promoted columns",
			row:  `{"store": "parquet", "status": "active"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"schema_version": 1, "view": "complete", "rows": {"mm_x": ` + tc.row + `}}`
			defects, err := ValidateDocument(schema, []byte(body))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if len(defects) == 0 {
				t.Fatalf("defects = none, want a refusal for %s", tc.row)
			}
		})
	}
}

// TestSchemaRejectsAnUnknownStability keeps the committed schema honest about the
// authored axis: the three levels are the only ones a row may carry, so a file
// written before the generalisation (a numeric tier, a trading-book name) fails
// validation instead of riding along.
func TestSchemaRejectsAnUnknownStability(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	for _, stability := range []string{`"beta"`, `"strategy"`, `0`, `2`} {
		t.Run(stability, func(t *testing.T) {
			body := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_x_usd": {"type": "gauge", "labels": [], "series_observed": 1, "emitted": "exists", "status": "active", "stability": ` + stability + `}
  }
}`
			defects, err := ValidateDocument(schema, []byte(body))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if !hasDefect(defects, "rows.mm_x_usd.stability") {
				t.Fatalf("defects = %v, want one naming rows.mm_x_usd.stability", FormatDefects(defects))
			}
		})
	}
}

// TestSchemaAcceptsEveryStabilityLevel is the other half: the schema and the Go
// constants agree, so a registry paul writes validates.
func TestSchemaAcceptsEveryStabilityLevel(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	for _, level := range StabilityLevels() {
		body := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_x_usd": {"type": "gauge", "labels": [], "series_observed": 1, "emitted": "exists", "status": "active", "stability": "` + level + `", "producer_group": "internal/obs"}
  }
}`
		defects, err := ValidateDocument(schema, []byte(body))
		if err != nil {
			t.Fatalf("ValidateDocument() error = %v, want nil", err)
		}
		if len(defects) != 0 {
			t.Fatalf("stability %q: defects = %s, want none", level, FormatDefects(defects))
		}
	}
}

// TestSchemaRefusesAKeywordItCannotCheck keeps the validator honest: a schema that
// grows a construct nobody implements must fail loudly instead of checking nothing.
func TestSchemaRefusesAKeywordItCannotCheck(t *testing.T) {
	schema := []byte(`{"type": "object", "if": {"required": ["x"]}}`)
	if _, err := ValidateDocument(schema, []byte(`{}`)); err == nil {
		t.Fatal("ValidateDocument() error = nil, want a refusal for the unsupported keyword if")
	}
}

func TestValidateDocumentRejectsMalformedInput(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		doc    string
	}{
		{name: "schema is not JSON", schema: "{", doc: "{}"},
		{name: "document is not JSON", schema: "{}", doc: "{"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateDocument([]byte(tc.schema), []byte(tc.doc)); err == nil {
				t.Fatal("ValidateDocument() error = nil, want an error")
			}
		})
	}
}

func hasDefect(defects []Defect, path string) bool {
	for _, d := range defects {
		if d.Path == path {
			return true
		}
	}
	return false
}
