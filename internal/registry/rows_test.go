package registry

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// factHomeRow is a fact with one S3 home, the shape a row summary is contracted
// for (S5): a fact's existence comes from rows, not from the schema the artefact
// listed.
func factHomeRow() Row {
	return Row{
		Shape: ShapeFact, Unit: "count", Stability: StabilityInternal, Status: StatusActive,
		Sources: []Source{{
			Store: "s3", Locator: "s3://lake/orders/", Role: RolePrimary,
			Columns: []Column{{Name: "seq", Type: "int64"}},
			Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z",
		}},
	}
}

// s3Summary is one manifest's row summary routed to the row's S3 home.
func s3Summary(summary *RowSummary) Observation {
	return Observation{Store: "s3", Family: "orders", Shape: ShapeFact, Rows: summary}
}

// s3Evidence is one manifest read, named the way gen names it: the digest of the
// bytes, so the verdicts it writes can be re-checked against the same artefact.
func s3Evidence() []Evidence { return []Evidence{{Store: "s3", RunID: "sha256:manifest"}} }

// TestMergeRecordsTheRowSummaryOfAFactHome asserts R12.1, R12.2, R12.3 and R12.6
// in one table: what a row summary makes the source say, and what the absence of
// one leaves untouched.
func TestMergeRecordsTheRowSummaryOfAFactHome(t *testing.T) {
	tests := []struct {
		name        string
		previous    *Row
		rows        *RowSummary
		wantRows    *int
		wantEv      map[string]int
		wantGaps    *int
		wantVerdict Verdict
	}{
		{
			// R12.1 and R12.3: every reported member reaches the source, and the
			// verdict is verified because rows were counted.
			name:        "a fact home whose artefact counted rows",
			rows:        &RowSummary{RowCount: 1000, Ev: map[string]int{"intent_place": 100, "result": 900}, MinSeq: intPtr(1), MaxSeq: intPtr(1000), SeqGapCount: intPtr(0)},
			wantRows:    intPtr(1000),
			wantEv:      map[string]int{"intent_place": 100, "result": 900},
			wantGaps:    intPtr(0),
			wantVerdict: VerdictVerified,
		},
		{
			// R12.2: something looked and counted nothing, which is missing and
			// not verified — the defect this contract exists to close.
			name:        "a fact home whose artefact counted no rows",
			rows:        &RowSummary{RowCount: 0},
			wantRows:    intPtr(0),
			wantEv:      nil,
			wantGaps:    nil,
			wantVerdict: VerdictMissing,
		},
		{
			// R12.6: no rows block is the 0.1.0 manifest, and none of the three
			// fields is written.
			name:        "a fact home with no row summary",
			rows:        nil,
			wantRows:    nil,
			wantEv:      nil,
			wantGaps:    nil,
			wantVerdict: VerdictVerified,
		},
		{
			// Only the reported optional members are written: a summary that
			// counted rows and nothing else must not invent 0 gaps.
			name:        "a summary that reported only a count",
			rows:        &RowSummary{RowCount: 7},
			wantRows:    intPtr(7),
			wantEv:      nil,
			wantGaps:    nil,
			wantVerdict: VerdictVerified,
		},
		{
			// S1: the fields are absent, never stale, when this run counted
			// nothing — an earlier count does not describe this artefact.
			name: "a count from an earlier run is not carried forward",
			previous: func() *Row {
				row := factHomeRow()
				row.Sources[0].RowsObserved = intPtr(500)
				row.Sources[0].EvObserved = map[string]int{"result": 500}
				row.Sources[0].SeqGapCount = intPtr(3)
				return &row
			}(),
			rows:        nil,
			wantRows:    nil,
			wantEv:      nil,
			wantGaps:    nil,
			wantVerdict: VerdictVerified,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			row := factHomeRow()
			if test.previous != nil {
				row = *test.previous
			}
			previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"orders": row}}

			got, err := Merge(previous, Input{
				View: ViewComplete, AsOf: testAsOf, Evidence: s3Evidence(),
				Observations: []Observation{s3Summary(test.rows)},
			})
			if err != nil {
				t.Fatalf("Merge() error = %v, want nil", err)
			}
			source := got.Rows["orders"].Sources[0]
			if !reflect.DeepEqual(source.RowsObserved, test.wantRows) {
				t.Fatalf("rows_observed = %v, want %v", deref(source.RowsObserved), deref(test.wantRows))
			}
			if !reflect.DeepEqual(source.EvObserved, test.wantEv) {
				t.Fatalf("ev_observed = %v, want %v", source.EvObserved, test.wantEv)
			}
			if !reflect.DeepEqual(source.SeqGapCount, test.wantGaps) {
				t.Fatalf("seq_gap_count = %v, want %v", deref(source.SeqGapCount), deref(test.wantGaps))
			}
			if source.Verdict != test.wantVerdict {
				t.Fatalf("verdict = %q, want %q", source.Verdict, test.wantVerdict)
			}
			// R12.1: the verdict names the artefact it came from, whether or not
			// that artefact carried a row summary.
			if source.EvidenceRunID != "sha256:manifest" || source.VerdictAsOf != "2026-12-14T00:00:00Z" {
				t.Fatalf("source = %+v, want the manifest digest and this run's date", source)
			}
		})
	}
}

// TestMergeRefusesARowSummaryOnANonFactHome keeps the reading where it is
// meaningful: rows are a fact's existence, and a series or snapshot home that
// carries a count has the wrong shape or the wrong artefact. Writing the count
// down quietly would verify a row the contract never examined.
func TestMergeRefusesARowSummaryOnANonFactHome(t *testing.T) {
	for _, shape := range []Shape{ShapeSeries, ShapeSnapshot, Shape("")} {
		row := factHomeRow()
		row.Shape = shape
		row.Unit = "count"
		previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"orders": row}}

		observation := s3Summary(&RowSummary{RowCount: 10})
		observation.Shape = ""
		_, err := Merge(previous, Input{
			View: ViewComplete, AsOf: testAsOf, Evidence: s3Evidence(),
			Observations: []Observation{observation},
		})
		if err == nil {
			t.Fatalf("Merge() error = nil for a row summary on a %q row, want a refusal", shape)
		}
		for _, want := range []string{"orders", "row summary", "set shape: fact"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %q, want it to name %q", err, want)
			}
		}
	}
}

// TestTheRowSummaryIsWrittenUnderTheDocumentedNames asserts what a reader of the
// committed file sees: the three field names S1 documents, and a registry the
// committed schema accepts — a value gen writes that the schema does not name
// would fail every later run.
func TestTheRowSummaryIsWrittenUnderTheDocumentedNames(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"orders": factHomeRow()}}
	withSummary, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: s3Evidence(),
		Observations: []Observation{s3Summary(&RowSummary{
			RowCount: 1000, Ev: map[string]int{"intent_place": 100, "result": 900}, SeqGapCount: intPtr(2),
		})},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	data, err := withSummary.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}
	document := string(data)
	for _, want := range []string{`"rows_observed": 1000`, `"ev_observed": {`, `"intent_place": 100`, `"result": 900`, `"seq_gap_count": 2`, `"verdict": "verified"`, `"evidence_run_id": "sha256:manifest"`} {
		if !strings.Contains(document, want) {
			t.Fatalf("registry = %s, want it to contain %s", document, want)
		}
	}
	defects, err := ValidateDocument(readFile(t, schemaPath(t)), data)
	if err != nil {
		t.Fatalf("ValidateDocument() error = %v, want nil", err)
	}
	if len(defects) > 0 {
		t.Fatalf("the registry gen writes does not satisfy %s:\n  %s", schemaPath(t), FormatDefects(defects))
	}

	// And the other half of R12.6: with no summary the file carries none of the
	// three names, so a reader can tell a counted home from an uncounted one.
	withoutSummary, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: s3Evidence(),
		Observations: []Observation{s3Summary(nil)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	data, err = withoutSummary.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}
	for _, unwanted := range []string{"rows_observed", "ev_observed", "seq_gap_count"} {
		if strings.Contains(string(data), unwanted) {
			t.Fatalf("registry = %s, want no %s when the artefact carried no row summary", data, unwanted)
		}
	}
}

// deref renders a count pointer for a failure message, so a nil reads as "absent"
// rather than as 0.
func deref(value *int) string {
	if value == nil {
		return "absent"
	}
	return strconv.Itoa(*value)
}
