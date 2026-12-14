package registry

import (
	"fmt"
	"strings"
	"testing"
)

// validSeriesRow is a row that breaks no rule: one series, one Prometheus home,
// one authored bound, a dated verdict from a named artefact.
func validSeriesRow() Row {
	return Row{
		Shape: ShapeSeries, Unit: "count", Stability: StabilityInternal, Status: StatusActive,
		Producer: "internal/metrics.go:19", ProducerGroup: "internal/obs",
		Sources: []Source{{
			Store: StorePrometheus, Role: RolePrimary,
			CardinalityBound: intPtr(4), CardinalityNote: "symbols(2) * sides(2) = 4",
			Type: "counter", Labels: []string{"symbol"}, SeriesObserved: intPtr(3),
			Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:evidence",
		}},
	}
}

func registryWith(row Row) Registry {
	return Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"mm_fills_total": row}}
}

// TestValidateModelAcceptsAValidRow is the control: every rule below is a single
// change to this row, so a failing case cannot pass by being broken elsewhere.
func TestValidateModelAcceptsAValidRow(t *testing.T) {
	if violations := ValidateModel(registryWith(validSeriesRow())); len(violations) != 0 {
		t.Fatalf("ValidateModel() = %v, want no violations on a valid row", violations)
	}
}

// TestValidateModelRefusesWhatTheModelStates covers every rule a registry file
// must satisfy on its own. Each case changes one field of the valid row and the
// assertion names the row, the source and the field, because a reviewer has to be
// able to open the file and fix the line the message is about.
func TestValidateModelRefusesWhatTheModelStates(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(row *Row)
		field  string
		want   string
	}{
		{
			name:   "an unknown shape",
			mutate: func(row *Row) { row.Shape = "event" },
			field:  "shape",
			want:   "series, fact, snapshot",
		},
		{
			name:   "an unknown status",
			mutate: func(row *Row) { row.Status = Status("live") },
			field:  "status",
			want:   "proposed",
		},
		{
			name:   "an adopted row with no shape",
			mutate: func(row *Row) { row.Shape = "" },
			field:  "shape",
			want:   "gen cannot infer a shape",
		},
		{
			name:   "an adopted row with no canonical unit",
			mutate: func(row *Row) { row.Unit = "" },
			field:  "unit",
			want:   "canonical unit",
		},
		{
			name:   "a sample rate of zero",
			mutate: func(row *Row) { row.SampleRate = floatPtr(0) },
			field:  "sample_rate",
			want:   "(0, 1]",
		},
		{
			name:   "a sample rate above one",
			mutate: func(row *Row) { row.SampleRate = floatPtr(1.5) },
			field:  "sample_rate",
			want:   "(0, 1]",
		},
		{
			name:   "no sources at all",
			mutate: func(row *Row) { row.Sources = nil },
			field:  "sources",
			want:   "at least one home",
		},
		{
			name:   "two primaries",
			mutate: func(row *Row) { row.Sources = append(row.Sources, row.Sources[0]) },
			field:  "sources",
			want:   "2 primary sources, want exactly one",
		},
		{
			name:   "no primary",
			mutate: func(row *Row) { row.Sources[0].Role = RoleReplica },
			field:  "sources",
			want:   "no primary source",
		},
		{
			name:   "an unknown role",
			mutate: func(row *Row) { row.Sources[0].Role = Role("leader") },
			field:  "role",
			want:   "primary, replica",
		},
		{
			name: "a source shape that disagrees with the row",
			mutate: func(row *Row) {
				row.Sources[0].Shape = ShapeSnapshot
			},
			field: "shape",
			want:  "every source of a row shares the row's shape",
		},
		{
			name:   "a unit scale of zero",
			mutate: func(row *Row) { row.Sources[0].UnitScale = floatPtr(0) },
			field:  "unit_scale",
			want:   "positive multiplier",
		},
		{
			name:   "columns on a series",
			mutate: func(row *Row) { row.Sources[0].Columns = []Column{{Name: "symbol", Type: "string"}} },
			field:  "columns",
			want:   "columns belong to a fact or a snapshot",
		},
		{
			name: "a column with no type",
			mutate: func(row *Row) {
				row.Shape = ShapeFact
				row.Sources[0].Columns = []Column{{Name: "symbol"}}
			},
			field: "columns",
			want:  "R7.3",
		},
		{
			name:   "an unknown verdict",
			mutate: func(row *Row) { row.Sources[0].Verdict = Verdict("gone") },
			field:  "verdict",
			want:   "verified, declared, missing",
		},
		{
			name:   "an undated verdict",
			mutate: func(row *Row) { row.Sources[0].VerdictAsOf = "" },
			field:  "verdict_as_of",
			want:   "observation at a moment",
		},
		{
			name:   "a verdict dated in prose",
			mutate: func(row *Row) { row.Sources[0].VerdictAsOf = "last Tuesday" },
			field:  "verdict_as_of",
			want:   "RFC3339",
		},
		{
			name: "a declared verdict that names evidence",
			mutate: func(row *Row) {
				row.Sources[0].Verdict = VerdictDeclared
			},
			field: "evidence_run_id",
			want:  "declared means no adapter for this store ran",
		},
		{
			name:   "a verified verdict that names no evidence",
			mutate: func(row *Row) { row.Sources[0].EvidenceRunID = "" },
			field:  "evidence_run_id",
			want:   "nobody can re-check",
		},
		{
			name:   "a negative cardinality bound",
			mutate: func(row *Row) { row.Sources[0].CardinalityBound = intPtr(-1) },
			field:  "cardinality_bound",
			want:   "integer ceiling",
		},
		{
			name:   "a negative observed series count",
			mutate: func(row *Row) { row.Sources[0].SeriesObserved = intPtr(-1) },
			field:  "series_observed",
			want:   "observed series count",
		},
		{
			name:   "a source with no store",
			mutate: func(row *Row) { row.Sources[0].Store = "" },
			field:  "store",
			want:   "stores.allowed",
		},
		{
			name: "two sources for the same home",
			mutate: func(row *Row) {
				replica := row.Sources[0]
				replica.Role = RoleReplica
				row.Sources = append(row.Sources, replica)
			},
			field: "store",
			want:  "names the same home",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := validSeriesRow()
			tc.mutate(&row)
			violations := ValidateModel(registryWith(row))
			if len(violations) == 0 {
				t.Fatalf("ValidateModel() = no violations, want one naming %s", tc.field)
			}
			text := FormatViolations(violations)
			if !strings.Contains(text, `rows["mm_fills_total"]`) {
				t.Fatalf("violations = %q, want them to name the row", text)
			}
			if !strings.Contains(text, tc.field) {
				t.Fatalf("violations = %q, want them to name %s", text, tc.field)
			}
			if !strings.Contains(text, tc.want) {
				t.Fatalf("violations = %q, want them to say %q", text, tc.want)
			}
		})
	}
}

// TestLoadRefusesAFixtureThatBreaksTheModel proves the check is wired into the
// reader: a committed file with two primaries cannot be loaded, so gen refuses to
// build on it and a report refuses to render it.
func TestLoadRefusesAFixtureThatBreaksTheModel(t *testing.T) {
	row := `{
  "shape": "series", "unit": "count", "status": "active",
  "sources": [
    {"store": "prometheus", "role": "primary", "verdict": "declared", "verdict_as_of": "2026-11-30T09:00:00Z"},
    {"store": "prometheus", "role": "primary", "locator": "metrics: other", "verdict": "declared", "verdict_as_of": "2026-11-30T09:00:00Z"}
  ]
}`
	_, err := loadRow(t, row)
	if err == nil {
		t.Fatal("Load() error = nil, want a refusal for two primaries")
	}
	if !strings.Contains(err.Error(), "2 primary sources") || !strings.Contains(err.Error(), `rows["mm_x_usd"]`) {
		t.Fatalf("Load() error = %q, want it to name the row and the count", err)
	}
}

// testPolicy is the rule set the policy tests validate against: an open list of
// three stores, prometheus as its own locator, and the bound enforced.
func testPolicy() Policy {
	return Policy{
		AllowedStores:             []string{"prometheus", "parquet", "postgres"},
		NameIsLocator:             []string{"prometheus"},
		StrictFailsDeclaredPublic: true,
		RequireVerdictAsOf:        true,
		Verdicts:                  Verdicts(),
		EnforceBound:              true,
		MaxSeriesPerFamily:        90,
	}
}

// TestValidateAgainstAcceptsAKnownStoreAndItsLocator is the control for the
// policy rules.
func TestValidateAgainstAcceptsAKnownStoreAndItsLocator(t *testing.T) {
	row := validSeriesRow()
	row.Sources = append(row.Sources, Source{
		Store: "parquet", Locator: "s3://lake/fills/", Role: RoleReplica,
		Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z",
	})
	if violations := ValidateAgainst(registryWith(row), testPolicy()); len(violations) != 0 {
		t.Fatalf("ValidateAgainst() = %v, want no violations", violations)
	}
}

// TestValidateAgainstNamesAnUnknownStoreAndTheList asserts R9.1: a store the
// project does not list is a configuration error, and the message says which value
// and which list, because the fix is one line in rules.yaml.
func TestValidateAgainstNamesAnUnknownStoreAndTheList(t *testing.T) {
	row := validSeriesRow()
	row.Sources[0].Store = "clickhouse"
	row.Sources[0].Locator = "analytics.events"
	violations := ValidateAgainst(registryWith(row), testPolicy())
	if len(violations) == 0 {
		t.Fatal("ValidateAgainst() = no violations, want one for the unknown store")
	}
	text := FormatViolations(violations)
	for _, want := range []string{`"clickhouse"`, "prometheus, parquet, postgres", "stores.allowed", ".paul/rules.yaml"} {
		if !strings.Contains(text, want) {
			t.Fatalf("violations = %q, want them to contain %q", text, want)
		}
	}
}

// TestValidateAgainstRequiresALocatorExceptWhereTheNameIsOne asserts R9.2: every
// store but the one in name_is_locator needs coordinates.
func TestValidateAgainstRequiresALocatorExceptWhereTheNameIsOne(t *testing.T) {
	tests := []struct {
		name    string
		store   string
		locator string
		want    bool
	}{
		{name: "prometheus needs none", store: "prometheus", locator: "", want: false},
		{name: "postgres without a locator", store: "postgres", locator: "", want: true},
		{name: "postgres with one", store: "postgres", locator: "public.orders", want: false},
		{name: "parquet without one", store: "parquet", locator: "", want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := validSeriesRow()
			row.Sources[0].Store = tc.store
			row.Sources[0].Locator = tc.locator
			violations := ValidateAgainst(registryWith(row), testPolicy())
			if got := len(violations) > 0; got != tc.want {
				t.Fatalf("violations = %v, want a violation: %v", violations, tc.want)
			}
			if tc.want {
				text := FormatViolations(violations)
				if !strings.Contains(text, "locator") || !strings.Contains(text, tc.store) {
					t.Fatalf("violations = %q, want them to name the store and the locator", text)
				}
			}
		})
	}
}

// TestValidateAgainstFailsASeriesCountAboveItsBound is the rule the bound exists
// for: an exploded label domain has to fail one run after it happens, not be
// documentation with a number in it.
func TestValidateAgainstFailsASeriesCountAboveItsBound(t *testing.T) {
	row := validSeriesRow()
	row.Sources[0].CardinalityBound = intPtr(4)
	row.Sources[0].SeriesObserved = intPtr(5)

	violations := ValidateAgainst(registryWith(row), testPolicy())
	if len(violations) == 0 {
		t.Fatal("ValidateAgainst() = no violations, want one for 5 series over a bound of 4")
	}
	text := FormatViolations(violations)
	for _, want := range []string{"5", "4", "cardinality_bound"} {
		if !strings.Contains(text, want) {
			t.Fatalf("violations = %q, want them to contain %q", text, want)
		}
	}

	// Within the bound, and with the rule switched off, nothing fails — so the
	// assertion above is about the comparison rather than about the fields.
	within := validSeriesRow()
	within.Sources[0].CardinalityBound = intPtr(4)
	within.Sources[0].SeriesObserved = intPtr(4)
	if violations := ValidateAgainst(registryWith(within), testPolicy()); len(violations) != 0 {
		t.Fatalf("ValidateAgainst() = %v, want no violations at the bound", violations)
	}

	off := testPolicy()
	off.EnforceBound = false
	if violations := ValidateAgainst(registryWith(row), off); len(violations) != 0 {
		t.Fatalf("ValidateAgainst() = %v, want no violations with budget.enforce_bound false", violations)
	}
}

// TestViolationStringNamesRowSourceAndField keeps the message actionable: an
// operator gets the JSON path of the value to fix.
func TestViolationStringNamesRowSourceAndField(t *testing.T) {
	got := Violation{Row: "fills", Source: 1, Field: "locator", Problem: "is missing"}.String()
	want := `rows["fills"].sources[1].locator: is missing`
	if got != want {
		t.Fatalf("Violation.String() = %q, want %q", got, want)
	}
	if got := (Violation{Row: "fills", Source: -1, Field: "shape", Problem: "is missing"}).String(); got != `rows["fills"].shape: is missing` {
		t.Fatalf("row-level Violation.String() = %q", got)
	}
}

// TestFormatViolationsCountsThem keeps a multi-rule failure readable: the count
// first, then one indented line per rule.
func TestFormatViolationsCountsThem(t *testing.T) {
	text := FormatViolations([]Violation{
		{Row: "a", Source: -1, Field: "shape", Problem: "is missing"},
		{Row: "b", Source: 0, Field: "store", Problem: "is unknown"},
	})
	if !strings.HasPrefix(text, "2 rules broken:") {
		t.Fatalf("FormatViolations() = %q, want the count first", text)
	}
	if lines := strings.Count(text, "\n"); lines != 2 {
		t.Fatalf("FormatViolations() = %q, want one indented line per rule", text)
	}
}

// TestSortedIsStable keeps two reviewers reading the same list in the same order.
func TestSortedIsStable(t *testing.T) {
	got := Sorted([]Violation{
		{Row: "b", Source: 1, Field: "store"},
		{Row: "a", Source: 0, Field: "verdict"},
		{Row: "a", Source: -1, Field: "shape"},
	})
	want := []string{"a:shape", "a:verdict", "b:store"}
	for i, v := range got {
		if got := fmt.Sprintf("%s:%s", v.Row, v.Field); got != want[i] {
			t.Fatalf("Sorted()[%d] = %q, want %q", i, got, want[i])
		}
	}
}

// validFactRow is a fact row that breaks no rule: one S3 home, the declared
// schema identifier, the closed ev enum and the row-level reading gen records
// (S5).
func validFactRow() Row {
	return Row{
		Shape: ShapeFact, Unit: "count", Stability: StabilityInternal, Status: StatusActive,
		Schema: "rec1.orders.v1", Ev: []string{"intent_place", "result"},
		Sources: []Source{{
			Store: "s3", Locator: "s3://lake/orders/", Role: RolePrimary,
			Columns: []Column{{Name: "seq", Type: "int64"}},
			Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:evidence",
			RowsObserved: intPtr(1000), EvObserved: map[string]int{"intent_place": 100, "result": 900},
			SeqGapCount: intPtr(0),
		}},
	}
}

// TestValidateModelAcceptsAFactRow is the control for the cases below: schema,
// ev and the row-level reading are legal on a fact, so every refusal that follows
// is caused by the one field it changes.
func TestValidateModelAcceptsAFactRow(t *testing.T) {
	if violations := ValidateModel(registryWith(validFactRow())); len(violations) != 0 {
		t.Fatalf("ValidateModel() = %v, want no violations on a valid fact row", violations)
	}
}

// TestValidateModelRefusesAFactFieldOnANonFactRow covers S5's authored half: the
// schema identifier and the ev enum are a fact's identity, so a row whose shape
// is something else may not carry them, and an enum member has to be a name.
func TestValidateModelRefusesAFactFieldOnANonFactRow(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(row *Row)
		field  string
		want   string
	}{
		{
			name:   "a schema on a series row",
			mutate: func(row *Row) { row.Shape = ShapeSeries },
			field:  "schema",
			want:   "set shape: fact",
		},
		{
			name:   "a schema on a snapshot row",
			mutate: func(row *Row) { row.Shape = ShapeSnapshot },
			field:  "schema",
			want:   "shape is snapshot",
		},
		{
			name:   "a schema on a row nobody gave a shape",
			mutate: func(row *Row) { row.Shape = ""; row.Status = StatusProposed },
			field:  "schema",
			want:   "shape is unset",
		},
		{
			name:   "an ev enum on a snapshot row",
			mutate: func(row *Row) { row.Shape = ShapeSnapshot },
			field:  "ev",
			want:   "ev column",
		},
		{
			name:   "an ev value that is empty",
			mutate: func(row *Row) { row.Ev = []string{"intent_place", " "} },
			field:  "ev",
			want:   "value [1] is empty",
		},
		{
			name:   "an ev value listed twice",
			mutate: func(row *Row) { row.Ev = []string{"intent_place", "result", "result"} },
			field:  "ev",
			want:   `repeats value [1]`,
		},
		{
			name:   "an ev list with no values",
			mutate: func(row *Row) { row.Ev = []string{} },
			field:  "ev",
			want:   "is an empty list",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			row := validFactRow()
			test.mutate(&row)
			violations := ValidateModel(registryWith(row))
			for _, violation := range violations {
				if violation.Field == test.field && strings.Contains(violation.Problem, test.want) {
					return
				}
			}
			t.Fatalf("ValidateModel() = %v, want a %q violation naming %q", violations, test.field, test.want)
		})
	}
}
