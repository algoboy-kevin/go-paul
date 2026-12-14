package evidence

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// factAt is the registry half a manifest's row summary is evidence for: one fact
// with one S3 home at the dataset's locator (S5).
func factAt(locator string) registry.Row {
	return registry.Row{
		Shape: registry.ShapeFact, Unit: "count", Stability: registry.StabilityInternal, Status: registry.StatusActive,
		Sources: []registry.Source{{
			Store: "s3", Locator: locator, Role: registry.RolePrimary,
			Columns: []registry.Column{{Name: "seq", Type: "int64"}},
			Verdict: registry.VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z",
		}},
	}
}

// genRun merges one reading the way `paul gen` does: route the objects to the row
// that claims the home, then merge with the artefact's digest as the run
// identity.
func genRun(t *testing.T, row registry.Row, reading Reading) registry.Registry {
	t.Helper()
	previous := registry.New()
	previous.Rows["orders"] = row

	result, misses, err := Observations(previous, []Reading{reading})
	if err != nil {
		t.Fatalf("Observations() error = %v, want nil", err)
	}
	if len(misses) > 0 {
		t.Fatalf("misses = %v, want none", misses)
	}
	merged, err := registry.Merge(previous, registry.Input{
		View:         registry.ViewComplete,
		AsOf:         time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Evidence:     []registry.Evidence{{Store: reading.Store, RunID: reading.RunID()}},
		Observations: result.Observations,
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	return merged
}

// TestAManifestRowSummaryBecomesTheRowsReading asserts R12.1 and R12.3 end to end:
// the manifest's per-file summaries become the home's reading (the dataset's rows
// are the sum of its partitions), the verdict is verified because rows were
// counted, and the verdict names the manifest's own digest.
func TestAManifestRowSummaryBecomesTheRowsReading(t *testing.T) {
	reading := mustOpen(t, "s3", "manifest.rows.json")
	// The fixture is two partitions: 600 + 400 rows, 100 intent_place and 900
	// result, sequences 1..1000, and 0 + 2 reported gaps.
	merged := genRun(t, factAt("s3://lake/orders/"), reading)
	source := merged.Rows["orders"].Sources[0]

	if source.RowsObserved == nil || *source.RowsObserved != 1000 {
		t.Fatalf("rows_observed = %v, want 1000: the home's rows are the sum of its partitions", derefCount(source.RowsObserved))
	}
	wantEv := map[string]int{"intent_place": 100, "result": 900}
	if len(source.EvObserved) != len(wantEv) {
		t.Fatalf("ev_observed = %v, want %v", source.EvObserved, wantEv)
	}
	for value, count := range wantEv {
		if source.EvObserved[value] != count {
			t.Fatalf("ev_observed[%q] = %d, want %d (ev_observed = %v)", value, source.EvObserved[value], count, source.EvObserved)
		}
	}
	if source.SeqGapCount == nil || *source.SeqGapCount != 2 {
		t.Fatalf("seq_gap_count = %v, want 2: the partitions reported 0 and 2 gaps", derefCount(source.SeqGapCount))
	}
	if source.Verdict != registry.VerdictVerified {
		t.Fatalf("verdict = %q, want verified: rows were counted", source.Verdict)
	}
	if source.EvidenceRunID != reading.RunID() {
		t.Fatalf("evidence_run_id = %q, want %q: the verdict names the manifest artefact", source.EvidenceRunID, reading.RunID())
	}
	if source.VerdictAsOf != "2026-12-14T00:00:00Z" {
		t.Fatalf("verdict_as_of = %q, want the run's moment", source.VerdictAsOf)
	}
}

// TestAManifestThatCountedNoRowsIsMissing asserts R12.2: a rows block reporting
// row_count 0 means something looked and counted nothing, which is missing and
// never verified — the whole point of the contract.
func TestAManifestThatCountedNoRowsIsMissing(t *testing.T) {
	reading := mustOpen(t, "s3", "manifest.rows-zero.json")
	merged := genRun(t, factAt("s3://lake/order_cancels/"), reading)
	source := merged.Rows["orders"].Sources[0]

	if source.Verdict != registry.VerdictMissing {
		t.Fatalf("verdict = %q, want missing for a summary that counted 0 rows", source.Verdict)
	}
	if source.RowsObserved == nil || *source.RowsObserved != 0 {
		t.Fatalf("rows_observed = %v, want 0: the artefact looked and counted nothing", derefCount(source.RowsObserved))
	}
	if source.EvObserved != nil || source.SeqGapCount != nil {
		t.Fatalf("source = %+v, want no ev_observed or seq_gap_count the artefact did not report", source)
	}
	if source.EvidenceRunID != reading.RunID() {
		t.Fatalf("evidence_run_id = %q, want the manifest digest %q", source.EvidenceRunID, reading.RunID())
	}
}

// TestAManifestWithoutARowsBlockKeepsTheColumnsOnlyVerdict asserts R12.6: the
// 0.1.0 manifest still parses and still verifies on its columns, and none of the
// three row-level fields is written.
func TestAManifestWithoutARowsBlockKeepsTheColumnsOnlyVerdict(t *testing.T) {
	// The columns-only fixture lists the same kind of dataset without summaries.
	reading := mustOpen(t, "s3", "manifest.s3.json")
	// The fills dataset declares ts_ns and size_bytes, so this row asks the
	// columns-only path to prove existence and nothing about its own columns.
	row := factAt("s3://lake/fills/")
	row.Sources[0].Columns = nil
	merged := genRun(t, row, reading)
	source := merged.Rows["orders"].Sources[0]

	if source.Verdict != registry.VerdictVerified {
		t.Fatalf("verdict = %q, want verified: the columns are the 0.1.0 evidence", source.Verdict)
	}
	if source.RowsObserved != nil || source.EvObserved != nil || source.SeqGapCount != nil {
		t.Fatalf("source = %+v, want none of rows_observed, ev_observed or seq_gap_count", source)
	}
}

// TestARowSummaryThatCoversOnlySomeObjectsIsRefused refuses a listing where only
// some files of one home carry a summary: their sum would be written down as the
// home's row count, which is a guess rather than a reading.
func TestARowSummaryThatCoversOnlySomeObjectsIsRefused(t *testing.T) {
	first := Object{Key: "s3://lake/orders/dt=2026-12-13/part-0.parquet", Columns: []registry.Column{{Name: "seq", Type: "int64"}}}
	second := Object{Key: "s3://lake/orders/dt=2026-12-14/part-0.parquet", Columns: []registry.Column{{Name: "seq", Type: "int64"}}}
	summarised := first
	summarised.Rows = &registry.RowSummary{RowCount: 600}

	tests := []struct {
		name    string
		objects []Object
		missing string
	}{
		{name: "the first object is counted and the second is not", objects: []Object{summarised, second}, missing: second.Key},
		{name: "the second object is counted and the first is not", objects: []Object{first, func() Object {
			object := second
			object.Rows = &registry.RowSummary{RowCount: 400}
			return object
		}()}, missing: first.Key},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := registry.New()
			previous.Rows["orders"] = factAt("s3://lake/orders/")
			_, _, err := Observations(previous, []Reading{{
				Store: "s3", Path: "manifest.json", Artefact: []byte("{}"), Objects: test.objects,
			}})
			if err == nil {
				t.Fatal("Observations() error = nil, want a refusal for a partly counted home")
			}
			for _, want := range []string{test.missing, "rows block", "every object of the dataset"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

// TestARowSummaryThatReportsDifferentMembersIsRefused is the same rule for the
// optional members: a home whose files report ev counts in one partition and not
// in the other cannot be counted for ev either.
func TestARowSummaryThatReportsDifferentMembersIsRefused(t *testing.T) {
	withEv := Object{
		Key:     "s3://lake/orders/dt=2026-12-13/part-0.parquet",
		Columns: []registry.Column{{Name: "seq", Type: "int64"}},
		Rows:    &registry.RowSummary{RowCount: 600, Ev: map[string]int{"result": 540}},
	}
	withoutEv := Object{
		Key:     "s3://lake/orders/dt=2026-12-14/part-0.parquet",
		Columns: []registry.Column{{Name: "seq", Type: "int64"}},
		Rows:    &registry.RowSummary{RowCount: 400},
	}
	previous := registry.New()
	previous.Rows["orders"] = factAt("s3://lake/orders/")
	_, _, err := Observations(previous, []Reading{{
		Store: "s3", Path: "manifest.json", Artefact: []byte("{}"), Objects: []Object{withEv, withoutEv},
	}})
	if err == nil {
		t.Fatal("Observations() error = nil, want a refusal for a half-reported row summary")
	}
	for _, want := range []string{"ev", "disagree about the row summary"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", err, want)
		}
	}
}

// TestAMalformedRowSummaryIsRefused covers the summary a person writes by hand: an
// unknown key, no count, a negative count and an empty ev value each have to stop
// the run with the object's path, because gen would otherwise record a number
// nobody counted.
func TestAMalformedRowSummaryIsRefused(t *testing.T) {
	tests := []struct {
		name string
		rows string
		want []string
	}{
		{
			name: "a key the documented shape does not name",
			rows: `{"row_count": 10, "sev_gap_count": 2}`,
			want: []string{"objects[0]", "s3://lake/orders/dt=2026-12-14/part-0.parquet", "sev_gap_count"},
		},
		{
			name: "no row count at all",
			rows: `{"ev": {"result": 10}}`,
			want: []string{"objects[0]", "no row_count"},
		},
		{
			name: "a negative row count",
			rows: `{"row_count": -1}`,
			want: []string{"objects[0]", "row_count is -1"},
		},
		{
			name: "a negative gap count",
			rows: `{"row_count": 10, "seq_gap_count": -3}`,
			want: []string{"objects[0]", "seq_gap_count is -3"},
		},
		{
			name: "an ev value with no name",
			rows: `{"row_count": 10, "ev": {"": 10}}`,
			want: []string{"objects[0]", "ev names a value that is empty"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeManifest(t, `{"objects":[{"path":"s3://lake/orders/dt=2026-12-14/part-0.parquet","columns":{"seq":"int64"},"rows":`+test.rows+`}]}`)
			_, err := Open("s3", path)
			if err == nil {
				t.Fatal("Open() error = nil, want a refusal for a malformed row summary")
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

// writeManifest saves one manifest to a temp file, the way an operator would.
func writeManifest(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// derefCount renders a count pointer for a failure message, so an absent reading
// reads as "absent" rather than as 0.
func derefCount(value *int) string {
	if value == nil {
		return "absent"
	}
	return strconv.Itoa(*value)
}
