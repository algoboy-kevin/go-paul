package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// externalFact is a fact row the way an exchange connector's own record looks: a
// wire shape this project does not write, marked external and carrying none of
// the envelope's five columns (R13.1).
func externalFact() Row {
	return Row{
		Shape: ShapeFact, Stability: StabilityInternal, Unit: "count",
		Definition: "one row per fill the exchange connector recorded",
		Owner:      "execution", Status: StatusActive,
		External: true,
		Sources: []Source{{
			Store: "parquet", Locator: "s3://lake/rec1/fills/dt=*/", Role: RolePrimary,
			Columns: []Column{
				{Name: "ts_ns", Type: "int64"},
				{Name: "decision_seq", Type: "int64"},
				{Name: "session_id", Type: "string"},
			},
			Verdict: VerdictDeclared, VerdictAsOf: "2026-12-15T00:00:00Z",
		}},
	}
}

// TestExternalSurvivesAMergeRunAndARoundTrip is R13.1: the flag is authored, so
// gen neither writes it nor drops it, it survives a write/read round trip, and an
// absent flag reads as false — an ordinary fact, not an override-able one.
func TestExternalSurvivesAMergeRunAndARoundTrip(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"rec1_fills": externalFact(),
		"job_runs": {
			Shape: ShapeFact, Stability: StabilityInternal, Unit: "count", Status: StatusActive,
			Sources: []Source{{
				Store: "parquet", Locator: "s3://lake/job_runs/dt=*/", Role: RolePrimary,
				Columns: []Column{{Name: "ts_ns", Type: "int64"}},
				Verdict: VerdictDeclared, VerdictAsOf: "2026-12-15T00:00:00Z",
			}},
		},
	}}

	// A gen run that reads no evidence about the warehouse: the fact rows are
	// left alone, which is exactly the run that must not rewrite the flag.
	merged, err := Merge(previous, Input{View: ViewPartial, AsOf: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	if !merged.Rows["rec1_fills"].External {
		t.Fatalf("rec1_fills external = false after a merge run, want true: gen must not write the authored flag")
	}
	if merged.Rows["job_runs"].External {
		t.Fatalf("job_runs external = true, want false: a flag nobody wrote must never appear")
	}

	doc, err := merged.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	if !strings.Contains(string(doc), `"external": true`) {
		t.Fatalf("registry bytes carry no external flag:\n%s", doc)
	}
	if strings.Contains(string(doc), `"job_runs"`) && strings.Contains(sectionOf(t, doc, "job_runs"), "external") {
		t.Fatalf("the row without the flag was written with one:\n%s", sectionOf(t, doc, "job_runs"))
	}

	path := filepath.Join(t.TempDir(), "registry.json")
	if err := os.WriteFile(path, doc, 0o644); err != nil {
		t.Fatalf("write the registry: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v, want nil: %v", err, FormatViolations(ValidateModel(merged)))
	}
	if !loaded.Rows["rec1_fills"].External {
		t.Fatalf("rec1_fills external = false after a round trip, want true")
	}
	if loaded.Rows["job_runs"].External {
		t.Fatalf("job_runs external = true after a round trip, want false")
	}
}

// sectionOf returns the JSON text of one row, so a check about that row cannot be
// satisfied by another row's field.
func sectionOf(t *testing.T, doc []byte, name string) string {
	t.Helper()
	text := string(doc)
	start := strings.Index(text, `"`+name+`": {`)
	if start < 0 {
		t.Fatalf("row %q is not in the document:\n%s", name, text)
	}
	rest := text[start:]
	if end := strings.Index(rest, "\n    }"); end >= 0 {
		return rest[:end]
	}
	return rest
}

// TestTheSchemaAcceptsTheExternalFactFlag is R13.1's schema half: the committed
// schema accepts `external` as a boolean, so a registry carrying it validates, and
// refuses a value of another type — a string or a number is not a flag.
func TestTheSchemaAcceptsTheExternalFactFlag(t *testing.T) {
	schema := readFile(t, schemaPath(t))
	document := func(external string) []byte {
		return []byte(`{"schema_version":2,"view":"complete","rows":{"rec1_fills":{"shape":"fact","external":` + external + `,"status":"active","sources":[{"store":"parquet","locator":"s3://lake/fills/dt=*/","role":"primary","verdict":"declared","verdict_as_of":"2026-12-15T00:00:00Z"}]}}}`)
	}

	tests := []struct {
		name     string
		external string
		refused  bool
	}{
		{name: "true", external: "true"},
		{name: "false", external: "false"},
		{name: "a string", external: `"yes"`, refused: true},
		{name: "a number", external: "1", refused: true},
		{name: "a list", external: `["ts_ns"]`, refused: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defects, err := ValidateDocument(schema, document(test.external))
			if err != nil {
				t.Fatalf("ValidateDocument() error = %v, want nil", err)
			}
			if test.refused {
				if len(defects) == 0 {
					t.Fatalf("external %s was accepted, want the schema to refuse it", test.external)
				}
				if !strings.Contains(FormatDefects(defects), "external") {
					t.Fatalf("defects = %s, want one about external", FormatDefects(defects))
				}
				return
			}
			if len(defects) != 0 {
				t.Fatalf("external %s was refused: %s", test.external, FormatDefects(defects))
			}
		})
	}
}

// TestTheModelRefusesExternalOnANonFact is R13.1's model half: only a fact may be
// external, because the flag is what allows an envelope mapping and a series has
// no rows for one to map.
func TestTheModelRefusesExternalOnANonFact(t *testing.T) {
	row := externalFact()
	row.Shape = ShapeSeries
	row.Sources[0].Columns = nil
	reg := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"rec1_fills": row}}

	found := false
	for _, violation := range ValidateModel(reg) {
		if violation.Field == "external" {
			found = true
			if !strings.Contains(violation.Problem, "only a fact can be external") {
				t.Fatalf("problem = %q, want it to say only a fact can be external", violation.Problem)
			}
		}
	}
	if !found {
		t.Fatalf("violations = %v, want one about external on a series row", ValidateModel(reg))
	}
}
