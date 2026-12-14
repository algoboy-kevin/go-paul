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

// TestTheSchemaAcceptsBothProducerShapes pins the widened pattern: producer is
// file:line for a declaration paul read and hand:file:line for a name a human
// declared, and the prefix does not open the door to a half-written value.
func TestTheSchemaAcceptsBothProducerShapes(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	document := func(producer string) []byte {
		return []byte(`{"schema_version":2,"view":"complete","rows":{"mm_exposure_usd":{"producer":"` + producer + `","status":"proposed","sources":[{"store":"prometheus","role":"primary","verdict":"declared","verdict_as_of":"2026-12-14T00:00:00Z"}]}}}`)
	}

	tests := []struct {
		name     string
		producer string
		want     bool // true: the schema must refuse it
	}{
		{name: "read from source", producer: "metrics/operations.go:45"},
		{name: "declared by hand", producer: "hand:metrics/operations.go:45"},
		{name: "a hand prefix with no line", producer: "hand:", want: true},
		{name: "a hand prefix with no colon", producer: "hand:metrics.go", want: true},
		{name: "a hand prefix and line zero", producer: "hand:metrics.go:0", want: true},
		{name: "a hand prefix and a trailing colon", producer: "hand:metrics.go:", want: true},
		{name: "no position at all", producer: "metrics.go", want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defects, err := ValidateDocument(schema, document(test.producer))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if test.want {
				if len(defects) == 0 {
					t.Fatalf("producer %q was accepted, want the schema to refuse it", test.producer)
				}
				if !strings.Contains(FormatDefects(defects), "producer") {
					t.Fatalf("defects = %s, want one about producer", FormatDefects(defects))
				}
				return
			}
			if len(defects) != 0 {
				t.Fatalf("producer %q was refused: %s", test.producer, FormatDefects(defects))
			}
		})
	}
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

// TestTheContractFixturesSatisfyTheSchema is S1's other verification: the seven
// use-case contracts DOC4 §1 wrote out first are files the schema can express.
func TestTheContractFixturesSatisfyTheSchema(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	contracts, err := filepath.Glob(filepath.Join("..", "..", "testdata", "contracts", "*", "registry.json"))
	if err != nil {
		t.Fatalf("glob contracts: %v", err)
	}
	if len(contracts) != 7 {
		t.Fatalf("found %d contract fixtures under testdata/contracts, want the seven in DOC4 §1", len(contracts))
	}
	for _, path := range contracts {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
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

// schemaDoc is one row that satisfies the schema, so each case below is a single
// change to it.
const schemaDoc = `{
  "schema_version": 2,
  "view": "complete",
  "rows": {
    "mm_x_usd": {
      "shape": "series",
      "unit": "count",
      "status": "active",
      "sources": [
        {"store": "prometheus", "role": "primary", "type": "gauge", "labels": ["venue"],
         "series_observed": 2, "verdict": "verified", "verdict_as_of": "2026-12-14T00:00:00Z",
         "evidence_run_id": "sha256:x"}
      ]
    }
  }
}`

// TestSchemaAcceptsTheModelDoc is the control: every case below is one edit of a
// document that passes.
func TestSchemaAcceptsTheModelDoc(t *testing.T) {
	defects, err := ValidateDocument(readFile(t, schemaPath(t)), []byte(schemaDoc))
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v, want nil", err)
	}
	if len(defects) != 0 {
		t.Fatalf("defects = %v, want none", defects)
	}
}

// TestSchemaCatchesWhatTheFileMustSay covers the shapes the schema owns: a field
// nobody declared, a missing required field, an enum paul does not know, a number
// out of range.
func TestSchemaCatchesWhatTheFileMustSay(t *testing.T) {
	tests := []struct {
		name    string
		replace [2]string
		path    string
	}{
		{
			name:    "a field the schema does not name",
			replace: [2]string{`"unit": "count",`, `"unit": "count", "emitted": "exists",`},
			path:    "rows.mm_x_usd.emitted",
		},
		{
			name:    "no sources",
			replace: [2]string{`"sources": [`, `"unused": [`},
			path:    "rows.mm_x_usd.sources",
		},
		{
			name: "an empty source list",
			replace: [2]string{`"sources": [
        {"store": "prometheus", "role": "primary", "type": "gauge", "labels": ["venue"],
         "series_observed": 2, "verdict": "verified", "verdict_as_of": "2026-12-14T00:00:00Z",
         "evidence_run_id": "sha256:x"}
      ]`, `"sources": []`},
			path: "rows.mm_x_usd.sources",
		},
		{
			name:    "a shape paul does not know",
			replace: [2]string{`"shape": "series"`, `"shape": "event"`},
			path:    "rows.mm_x_usd.shape",
		},
		{
			name:    "a verdict paul does not know",
			replace: [2]string{`"verdict": "verified"`, `"verdict": "exists"`},
			path:    "rows.mm_x_usd.sources[0].verdict",
		},
		{
			name:    "a verdict with no date",
			replace: [2]string{`"verdict_as_of": "2026-12-14T00:00:00Z",`, ``},
			path:    "rows.mm_x_usd.sources[0].verdict_as_of",
		},
		{
			name:    "a sample rate above one",
			replace: [2]string{`"unit": "count",`, `"unit": "count", "sample_rate": 2,`},
			path:    "rows.mm_x_usd.sample_rate",
		},
		{
			name:    "a column type the model does not name",
			replace: [2]string{`"shape": "series"`, `"shape": "fact"`},
			path:    "rows.mm_x_usd.sources[0].columns[0].type",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc := strings.Replace(schemaDoc, tc.replace[0], tc.replace[1], 1)
			if tc.name == "a column type the model does not name" {
				doc = strings.Replace(doc, `"evidence_run_id": "sha256:x"`,
					`"evidence_run_id": "sha256:x", "columns": [{"name": "venue", "type": "varchar"}]`, 1)
			}
			defects, err := ValidateDocument(readFile(t, schemaPath(t)), []byte(doc))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if !hasDefect(defects, tc.path) {
				t.Fatalf("defects = %v, want one naming %s", defects, tc.path)
			}
		})
	}
}

// TestSchemaLeavesTheStoreListToTheRulesFile is DOC4's decision made visible: an
// unknown store is a configuration error naming the value and the list, so the
// schema accepts any store name and ValidateAgainst is what refuses it.
func TestSchemaLeavesTheStoreListToTheRulesFile(t *testing.T) {
	doc := strings.Replace(schemaDoc, `"store": "prometheus"`, `"store": "clickhouse"`, 1)
	defects, err := ValidateDocument(readFile(t, schemaPath(t)), []byte(doc))
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v, want nil", err)
	}
	if len(defects) != 0 {
		t.Fatalf("defects = %v, want none: a store the project does not list is a config error, not a schema error", defects)
	}
}

func hasDefect(defects []Defect, path string) bool {
	for _, defect := range defects {
		if defect.Path == path {
			return true
		}
	}
	return false
}

// factSchemaDoc is one fact row that satisfies the schema: the declared identity
// (schema, ev) and the row-level reading gen records (S5). Each case below is one
// edit of it.
const factSchemaDoc = `{
  "schema_version": 2,
  "view": "complete",
  "rows": {
    "orders": {
      "shape": "fact",
      "unit": "count",
      "status": "active",
      "schema": "rec1.orders.v1",
      "ev": ["intent_place", "result"],
      "sources": [
        {"store": "s3", "locator": "s3://lake/orders/", "role": "primary",
         "columns": [{"name": "seq", "type": "int64"}],
         "verdict": "verified", "verdict_as_of": "2026-12-14T00:00:00Z",
         "evidence_run_id": "sha256:x", "rows_observed": 1000,
         "ev_observed": {"intent_place": 100, "result": 900}, "seq_gap_count": 0}
      ]
    }
  }
}`

// TestSchemaAcceptsTheFactFields pins the five 0.2.0 members the model writes and
// the row summary the manifest evidence shape documents: a schema that does not
// name them would fail every gen run that records a row summary.
func TestSchemaAcceptsTheFactFields(t *testing.T) {
	defects, err := ValidateDocument(readFile(t, schemaPath(t)), []byte(factSchemaDoc))
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v, want nil", err)
	}
	if len(defects) != 0 {
		t.Fatalf("defects = %v, want none: a fact row with a row summary is a shape paul writes", defects)
	}
}

// TestSchemaRefusesWhatAFactReadingMustNotSay proves the new members are checked
// rather than merely named: a negative count, an empty enum, an enum member with
// no name and an unknown key all have to be defects.
func TestSchemaRefusesWhatAFactReadingMustNotSay(t *testing.T) {
	tests := []struct {
		name    string
		replace [2]string
		path    string
	}{
		{
			name:    "a negative row count",
			replace: [2]string{`"rows_observed": 1000`, `"rows_observed": -1`},
			path:    "rows.orders.sources[0].rows_observed",
		},
		{
			name:    "a negative sequence gap count",
			replace: [2]string{`"seq_gap_count": 0`, `"seq_gap_count": -2`},
			path:    "rows.orders.sources[0].seq_gap_count",
		},
		{
			name:    "an ev count below zero",
			replace: [2]string{`"result": 900`, `"result": -900`},
			path:    "rows.orders.sources[0].ev_observed.result",
		},
		{
			name:    "an empty ev enum",
			replace: [2]string{`"ev": ["intent_place", "result"],`, `"ev": [],`},
			path:    "rows.orders.ev",
		},
		{
			name:    "an ev member with no name",
			replace: [2]string{`"ev": ["intent_place", "result"],`, `"ev": ["intent_place", ""],`},
			path:    "rows.orders.ev[1]",
		},
		{
			name:    "a row key the schema does not name",
			replace: [2]string{`"schema": "rec1.orders.v1",`, `"schema": "rec1.orders.v1", "events": [],`},
			path:    "rows.orders.events",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			doc := strings.Replace(factSchemaDoc, test.replace[0], test.replace[1], 1)
			if doc == factSchemaDoc {
				t.Fatalf("the case did not change the document: %q is not in it", test.replace[0])
			}
			defects, err := ValidateDocument(readFile(t, schemaPath(t)), []byte(doc))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if !hasDefect(defects, test.path) {
				t.Fatalf("defects = %v, want one naming %s", defects, test.path)
			}
		})
	}
}
