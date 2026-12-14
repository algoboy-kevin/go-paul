package registry

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// testAsOf is the moment the fixtures' evidence was read. Every verdict a run
// writes carries it, so pinning it makes the output comparable.
var testAsOf = time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)

// promEvidence is one Prometheus adapter run over a fixture exposition.
func promEvidence(runID string) []Evidence {
	return []Evidence{{Store: StorePrometheus, RunID: runID}}
}

// promSeries is an observation of one Prometheus family.
func promSeries(family string, series int, labels ...string) Observation {
	return Observation{
		Store:  StorePrometheus,
		Family: family,
		Shape:  ShapeSeries,
		Type:   "gauge",
		Labels: labels,
		Series: series,
	}
}

// evidenceFor is the run identity a verdict carries: a declared verdict names
// none, because nobody looked.
func evidenceFor(verdict Verdict) string {
	if verdict == VerdictDeclared {
		return ""
	}
	return "sha256:earlier"
}

// primaryPrometheus is a row half plus one declared Prometheus home, the normal
// case for a series.
func primaryPrometheus(shape Shape, unit string, verdict Verdict) Row {
	return Row{
		Shape: shape, Unit: unit, Stability: StabilityInternal, Status: StatusActive,
		Sources: []Source{{
			Store: StorePrometheus, Role: RolePrimary,
			Verdict: verdict, VerdictAsOf: "2026-11-30T09:00:00Z",
			EvidenceRunID: evidenceFor(verdict),
		}},
	}
}

// TestMergeRewritesTheGeneratedHalf asserts R1.1: the generated half comes from
// this run, not from what the file said before — type, labels and the observed
// series count on the source, provenance on the row, and the verdict with the
// moment it was observed.
func TestMergeRewritesTheGeneratedHalf(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"mm_portfolio_nav_usd": {
			// Every generated value here is stale.
			Producer: "internal/old.go:1", ProducerGroup: "internal/retired",
			Shape: ShapeSeries, Unit: "major_currency_units", Stability: StabilityInternal, Status: StatusActive,
			Sources: []Source{{
				Store: StorePrometheus, Role: RolePrimary,
				Type: "counter", Labels: []string{"old_label"}, SeriesObserved: intPtr(99),
				Verdict: VerdictMissing, VerdictAsOf: "2026-01-01T00:00:00Z", EvidenceRunID: "sha256:old",
			}},
		},
	}}

	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors: []Descriptor{{
			Store: StorePrometheus, Name: "mm_portfolio_nav_usd", Type: "gauge",
			Unit: "major_currency_units", Labels: []string{"venue", "symbol"},
			Producer: "internal/metrics.go:19", ProducerGroup: "internal/obs",
		}},
		Observations: []Observation{promSeries("mm_portfolio_nav_usd", 2, "venue", "symbol")},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}

	row := got.Rows["mm_portfolio_nav_usd"]
	want := Source{
		Store: StorePrometheus, Role: RolePrimary,
		Type: "gauge", Labels: []string{"symbol", "venue"}, SeriesObserved: intPtr(2),
		Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:new",
	}
	if !reflect.DeepEqual(row.Sources[0], want) {
		t.Fatalf("source = %+v, want %+v", row.Sources[0], want)
	}
	if row.Producer != "internal/metrics.go:19" || row.ProducerGroup != "internal/obs" {
		t.Fatalf("provenance = %q / %q, want this run's declaration", row.Producer, row.ProducerGroup)
	}
}

// TestMergePreservesTheAuthoredHalf asserts R1.2: every authored field on a row
// and on its sources survives a gen run unchanged.
func TestMergePreservesTheAuthoredHalf(t *testing.T) {
	tests := []struct {
		name string
		row  Row
		in   Input
	}{
		{
			name: "fully authored series row",
			row: Row{
				Shape: ShapeSeries, Stability: StabilityPublic, Unit: "count",
				Definition: "count of fills acknowledged by the venue", Consumer: "the execution panel",
				Owner: "kevin", Status: StatusActive, Aggregation: "cumulative", Window: "1h",
				SampleRate: floatPtr(0.1), RowEstimated: intPtr(120),
				Sources: []Source{{
					Store: StorePrometheus, Role: RolePrimary, UnitScale: floatPtr(2),
					CardinalityBound: intPtr(4), CardinalityNote: "symbols(2) * sides(2) = 4",
					Why:     "first emits on the next session",
					Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z",
				}},
			},
			in: Input{
				View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
				Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "mm_x", Type: "gauge"}},
				Observations: []Observation{promSeries("mm_x", 1)},
			},
		},
		{
			name: "a fact row no adapter in this run can speak about",
			row: Row{
				Shape: ShapeFact, Stability: StabilityPublic, Unit: "minor_currency_units",
				Definition: "one row per authorisation attempt", Consumer: "audit", Owner: "money",
				Status: StatusActive, Retention: "7y", SampleRate: floatPtr(1),
				Sources: []Source{{
					Store: "postgres", Locator: "public.authorisations", Role: RolePrimary,
					Columns: []Column{{Name: "ts_ns", Type: "int64"}, {Name: "amount_minor", Type: "int64"}},
					Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z",
				}},
			},
			// A complete view with only the Prometheus adapter: the fact row's home
			// was never looked at, so nothing about it is rewritten.
			in: Input{
				View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
				Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "mm_other", Type: "gauge"}},
				Observations: []Observation{promSeries("mm_other", 1)},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"mm_x": tc.row}}
			got, err := Merge(previous, tc.in)
			if err != nil {
				t.Fatalf("Merge() error = %v, want nil", err)
			}
			if gotRow, wantRow := authoredRowHalf(got.Rows["mm_x"]), authoredRowHalf(tc.row); !reflect.DeepEqual(gotRow, wantRow) {
				t.Fatalf("authored row half changed\n got: %+v\nwant: %+v", gotRow, wantRow)
			}
			for i := range tc.row.Sources {
				gotSource := authoredSourceHalf(got.Rows["mm_x"].Sources[i])
				wantSource := authoredSourceHalf(tc.row.Sources[i])
				if !reflect.DeepEqual(gotSource, wantSource) {
					t.Fatalf("authored source half changed\n got: %+v\nwant: %+v", gotSource, wantSource)
				}
			}
			if len(got.Rows["mm_x"].Sources) != len(tc.row.Sources) {
				t.Fatalf("sources = %d, want the %d authored homes", len(got.Rows["mm_x"].Sources), len(tc.row.Sources))
			}
		})
	}
}

// authoredRowHalf projects a row onto the fields a human writes, so a test about
// preservation cannot pass by accident because a generated field happened to
// match.
func authoredRowHalf(r Row) Row {
	return Row{
		Shape: r.Shape, Stability: r.Stability, Unit: r.Unit, Definition: r.Definition,
		Consumer: r.Consumer, Owner: r.Owner, Status: r.Status, Aggregation: r.Aggregation,
		Window: r.Window, Retention: r.Retention, SampleRate: r.SampleRate, RowEstimated: r.RowEstimated,
	}
}

// authoredSourceHalf projects a source onto the fields a human writes.
func authoredSourceHalf(s Source) Source {
	return Source{
		Store: s.Store, Locator: s.Locator, Role: s.Role, Shape: s.Shape, UnitScale: s.UnitScale,
		CardinalityBound: s.CardinalityBound, CardinalityNote: s.CardinalityNote, Why: s.Why,
	}
}

// TestMergeNeverWritesShapeOrStabilityOrUnit asserts the axes gen must not decide:
// shape is authored (deriving it from the store was the defect), stability is the
// promise a human makes, and unit is the canonical meaning of the number.
func TestMergeNeverWritesShapeOrStabilityOrUnit(t *testing.T) {
	got, err := Merge(New(), Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "go_goroutines", Type: "gauge"}},
		Observations: []Observation{promSeries("go_goroutines", 1)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row := got.Rows["go_goroutines"]
	if row.Shape != "" {
		t.Fatalf("shape = %q on a row nobody authored, want empty: shape is never inferred from the store", row.Shape)
	}
	if row.Stability != "" {
		t.Fatalf("stability = %q on a row nobody authored, want empty: gen must not decide a promise", row.Stability)
	}
	if row.Unit != "" {
		t.Fatalf("unit = %q on a row nobody authored, want empty: the canonical unit is authored", row.Unit)
	}
	if row.Status != StatusProposed {
		t.Fatalf("status = %q, want proposed: a discovered row claims nothing", row.Status)
	}
}

// TestMergeGrantsVerifiedOnlyFromTheEvidence asserts R4.1: evidence that shows the
// data point is what makes a source verified, and the verdict carries the moment
// and the artefact it came from (R4.6).
func TestMergeGrantsVerifiedOnlyFromTheEvidence(t *testing.T) {
	got, err := Merge(New(), Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "mm_fills_total", Type: "counter"}},
		Observations: []Observation{promSeries("mm_fills_total", 3)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	source := got.Rows["mm_fills_total"].Sources[0]
	if source.Verdict != VerdictVerified {
		t.Fatalf("verdict = %q, want verified", source.Verdict)
	}
	if source.SeriesObserved == nil || *source.SeriesObserved != 3 {
		t.Fatalf("series_observed = %v, want 3", source.SeriesObserved)
	}
	if source.VerdictAsOf != "2026-12-14T00:00:00Z" || source.EvidenceRunID != "sha256:new" {
		t.Fatalf("verdict is not dated by the run: %q / %q", source.VerdictAsOf, source.EvidenceRunID)
	}
}

// TestMergeWritesMissingWhenTheAdapterLookedAndItWasNotThere asserts R4.2: a
// declaration in source grants nothing, and a family the evidence did not show is
// missing — with the run that looked named on it.
func TestMergeWritesMissingWhenTheAdapterLookedAndItWasNotThere(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"mm_order_latency_seconds": primaryPrometheus(ShapeSeries, "seconds", VerdictVerified),
	}}
	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "mm_order_latency_seconds", Type: "histogram"}},
		Observations: []Observation{promSeries("mm_fills_total", 1)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	source := got.Rows["mm_order_latency_seconds"].Sources[0]
	if source.Verdict != VerdictMissing {
		t.Fatalf("verdict = %q, want missing: the exposition could have shown it and did not", source.Verdict)
	}
	if source.SeriesObserved == nil || *source.SeriesObserved != 0 {
		t.Fatalf("series_observed = %v, want 0", source.SeriesObserved)
	}
	if source.EvidenceRunID != "sha256:new" {
		t.Fatalf("evidence_run_id = %q, want the run that looked", source.EvidenceRunID)
	}
}

// TestMergeNeverWritesMissingForAStoreNobodyLookedAt is the whole reason the
// verdict has three values: a store with no adapter in this run stays declared, and
// a row whose Prometheus source is missing does not make its Parquet copy dead
// (R4.5).
func TestMergeNeverWritesMissingForAStoreNobodyLookedAt(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"fills": {
			Shape: ShapeFact, Unit: "count", Status: StatusActive,
			Sources: []Source{
				{Store: "postgres", Locator: "public.fills", Role: RolePrimary, Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"},
				{Store: "parquet", Locator: "s3://lake/fills/", Role: RoleReplica, Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"},
			},
		},
		"mm_fills_total": primaryPrometheus(ShapeSeries, "count", VerdictVerified),
	}}
	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{promSeries("mm_fills_total", 3)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	for i, source := range got.Rows["fills"].Sources {
		if source.Verdict != VerdictDeclared {
			t.Fatalf("sources[%d] (%s) verdict = %q, want declared: no adapter for that store ran, and declared is not missing",
				i, source.Store, source.Verdict)
		}
		if source.VerdictAsOf != "2026-11-30T09:00:00Z" {
			t.Fatalf("sources[%d] verdict_as_of = %q, want the authored date untouched", i, source.VerdictAsOf)
		}
	}
}

// TestMergePartialViewNeverWritesMissing asserts R5.4: an evidence-only run may
// not call a source missing, because an unobserved vector writes nothing to an
// exposition and its silence is no evidence.
func TestMergePartialViewNeverWritesMissing(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"mm_order_latency_seconds": primaryPrometheus(ShapeSeries, "seconds", VerdictVerified),
		"mm_health_ratio":          primaryPrometheus(ShapeSeries, "ratio", VerdictVerified),
	}}
	got, err := Merge(previous, Input{
		View: ViewPartial, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "mm_fills_total", Type: "counter"}},
		Observations: []Observation{promSeries("mm_fills_total", 3)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	if got.View != ViewPartial {
		t.Fatalf("view = %q, want %q: an evidence-only run declares itself a partial view", got.View, ViewPartial)
	}
	for _, name := range got.Names() {
		for i, source := range got.Rows[name].Sources {
			if source.Verdict == VerdictMissing {
				t.Fatalf("%s sources[%d] is missing in a partial view: silence is not proof of absence", name, i)
			}
		}
	}
}

// TestMergePartialViewRejectsAnUnobservedDescriptor guards the invariant that
// makes R5.4 true: an evidence-only extractor cannot hand the merge a family it
// did not observe.
func TestMergePartialViewRejectsAnUnobservedDescriptor(t *testing.T) {
	_, err := Merge(New(), Input{
		View: ViewPartial, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors: []Descriptor{{Store: StorePrometheus, Name: "mm_order_latency_seconds", Type: "histogram"}},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: a partial view cannot declare a family it never observed")
	}
}

// TestMergeRejectsAShapeThatDisagreesWithTheRow asserts R9.2: every source of a
// row shares the row's shape, and evidence of another shape is an error naming the
// row rather than a silent reclassification.
func TestMergeRejectsAShapeThatDisagreesWithTheRow(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"fills": {
			Shape: ShapeFact, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary, Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"}},
		},
	}}
	_, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{promSeries("fills", 3)},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: the row is a fact and the exposition shows a series")
	}
	if got := err.Error(); !strings.Contains(got, "fills") || !strings.Contains(got, "shape") {
		t.Fatalf("error = %q, want it to name the row and the disagreement", got)
	}
}

// TestMergeRefusesAVerdictItCannotDate asserts R4.6: a verdict is an observation
// at a moment, and a run with no as-of time cannot write one.
func TestMergeRefusesAVerdictItCannotDate(t *testing.T) {
	_, err := Merge(New(), Input{
		View: ViewComplete, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{promSeries("mm_fills_total", 3)},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: the run has no as-of time")
	}
	if got := err.Error(); !strings.Contains(got, "verdict") || !strings.Contains(got, "dated") {
		t.Fatalf("error = %q, want it to say a verdict must be dated", got)
	}
}

// TestMergeRefusesAVerdictWithNoEvidenceRun asserts the other half of R4.6: a
// verdict that names no artefact cannot be re-checked later.
func TestMergeRefusesAVerdictWithNoEvidenceRun(t *testing.T) {
	_, err := Merge(New(), Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: []Evidence{{Store: StorePrometheus}},
		Observations: []Observation{promSeries("mm_fills_total", 3)},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: the evidence names no artefact")
	}
}

// TestMergeRoutesEvidenceThroughTheLocator is DOC4 §1.2's case: the row is named
// after the dashboard and the store knows the family by another name, so the
// source's locator — not the row name — is what evidence matches.
func TestMergeRoutesEvidenceThroughTheLocator(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"webhook_delivery_failures_total": {
			Shape: ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{
				{Store: StorePrometheus, Locator: "metrics: webhook_failures", Role: RolePrimary,
					CardinalityBound: intPtr(4), Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"},
				{Store: "s3", Locator: "s3://lake/crm/metrics/webhook_failures/", Role: RoleReplica,
					Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"},
			},
		},
	}}
	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors:  []Descriptor{{Store: StorePrometheus, Name: "webhook_failures", Type: "counter", Labels: []string{"plan"}}},
		Observations: []Observation{promSeries("webhook_failures", 4, "plan")},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	if names := got.Names(); !reflect.DeepEqual(names, []string{"webhook_delivery_failures_total"}) {
		t.Fatalf("rows = %v, want the one authored row: the family is the locator, not a second data point", names)
	}
	source := got.Rows["webhook_delivery_failures_total"].Sources[0]
	if source.Verdict != VerdictVerified || source.SeriesObserved == nil || *source.SeriesObserved != 4 {
		t.Fatalf("source = %+v, want the primary verified with 4 series", source)
	}
	if got.Rows["webhook_delivery_failures_total"].Sources[1].Verdict != VerdictDeclared {
		t.Fatalf("the s3 replica was rewritten: %+v", got.Rows["webhook_delivery_failures_total"].Sources[1])
	}
}

// TestMergeCreatesTheSourceForAHomeNobodyAuthored covers the two roles gen may
// write: primary when the row has none, replica when it already has one.
func TestMergeCreatesTheSourceForAHomeNobodyAuthored(t *testing.T) {
	t.Run("a row with no sources gets a primary", func(t *testing.T) {
		got, err := Merge(New(), Input{
			View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
			Observations: []Observation{promSeries("go_goroutines", 1)},
		})
		if err != nil {
			t.Fatalf("Merge() error = %v, want nil", err)
		}
		source := got.Rows["go_goroutines"].Sources[0]
		if source.Store != StorePrometheus || source.Role != RolePrimary {
			t.Fatalf("source = %+v, want one primary prometheus home", source)
		}
	})

	t.Run("a row whose primary is another store gets a replica", func(t *testing.T) {
		previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
			"http_requests_total": {
				Shape: ShapeSeries, Unit: "count", Status: StatusActive,
				Sources: []Source{{Store: "postgres", Locator: "public.http_requests", Role: RolePrimary,
					Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"}},
			},
		}}
		got, err := Merge(previous, Input{
			View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
			Observations: []Observation{promSeries("http_requests_total", 2)},
		})
		if err != nil {
			t.Fatalf("Merge() error = %v, want nil", err)
		}
		sources := got.Rows["http_requests_total"].Sources
		if len(sources) != 2 {
			t.Fatalf("sources = %+v, want the postgres home plus the prometheus one", sources)
		}
		if sources[0].Role != RolePrimary || sources[1].Role != RoleReplica {
			t.Fatalf("roles = %q / %q, want primary then replica: two primaries is not a row", sources[0].Role, sources[1].Role)
		}
	})
}

// TestMergeRejectsTwoRowsClaimingOneHome refuses the registry that would make one
// home ambiguous: two rows pointing at the same family in the same store.
func TestMergeRejectsTwoRowsClaimingOneHome(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"a": withLocator(primaryPrometheus(ShapeSeries, "count", VerdictDeclared), "metrics: shared"),
		"b": withLocator(primaryPrometheus(ShapeSeries, "count", VerdictDeclared), "metrics: shared"),
	}}
	_, err := Merge(previous, Input{View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new")})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: two rows claim one home")
	}
	if got := err.Error(); !strings.Contains(got, "one home holds one data point") {
		t.Fatalf("error = %q, want it to say the home is claimed twice", got)
	}
}

func withLocator(row Row, locator string) Row {
	row.Sources[0].Locator = locator
	return row
}

// TestMergeRefusesAMissingUnitScale asserts R9.4: a home that physically stores a
// different unit states the multiplier, and the run refuses to write the copy
// without one.
func TestMergeRefusesAMissingUnitScale(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"settlement_amount": primaryPrometheus(ShapeSeries, "major_currency_units", VerdictDeclared),
	}}
	in := Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{{
			Store: StorePrometheus, Family: "settlement_amount", Shape: ShapeSeries,
			Type: "gauge", Unit: "minor_currency_units", Labels: []string{"currency"}, Series: 41,
		}},
	}

	_, err := Merge(previous, in)
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: the store reports minor units under a major-unit row")
	}
	if got := err.Error(); !strings.Contains(got, "unit_scale") || !strings.Contains(got, "settlement_amount") {
		t.Fatalf("error = %q, want it to name the row and the field to fix", got)
	}

	declared := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"settlement_amount": withUnitScale(previous.Rows["settlement_amount"], 100),
	}}
	if _, err := Merge(declared, in); err != nil {
		t.Fatalf("Merge() with unit_scale 100 error = %v, want nil: a declared scale is the point", err)
	}
}

func withUnitScale(row Row, scale float64) Row {
	row.Sources[0].UnitScale = &scale
	return row
}

// TestMergeNeverWritesTheCardinalityBound asserts the split S1 makes: the bound is
// authored and series_observed is generated, so one field cannot do both jobs.
func TestMergeNeverWritesTheCardinalityBound(t *testing.T) {
	row := primaryPrometheus(ShapeSeries, "count", VerdictDeclared)
	row.Sources[0].CardinalityBound = intPtr(4)
	row.Sources[0].CardinalityNote = "symbols(2) * sides(2) = 4"
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"mm_fills_total": row}}

	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{promSeries("mm_fills_total", 3)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	source := got.Rows["mm_fills_total"].Sources[0]
	if source.CardinalityBound == nil || *source.CardinalityBound != 4 {
		t.Fatalf("cardinality_bound = %v, want the authored 4 untouched", source.CardinalityBound)
	}
	if source.CardinalityNote != "symbols(2) * sides(2) = 4" {
		t.Fatalf("cardinality_note = %q, want the human expression untouched", source.CardinalityNote)
	}
	if source.SeriesObserved == nil || *source.SeriesObserved != 3 {
		t.Fatalf("series_observed = %v, want the observed count 3", source.SeriesObserved)
	}
}

// TestMergeClearsProvenanceTheTreeNoLongerDeclares keeps provenance honest: a
// producer names a file that declares the family, and if this run's tree does not
// declare it, yesterday's producer is wrong.
func TestMergeClearsProvenanceTheTreeNoLongerDeclares(t *testing.T) {
	row := primaryPrometheus(ShapeSeries, "count", VerdictVerified)
	row.Producer = "internal/old.go:1"
	row.ProducerGroup = "internal/retired"
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"go_goroutines": row}}

	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{promSeries("go_goroutines", 1)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	gotRow := got.Rows["go_goroutines"]
	if gotRow.Producer != "" || gotRow.ProducerGroup != "" {
		t.Fatalf("provenance = %q / %q, want empty: nothing in this run's tree declares the family", gotRow.Producer, gotRow.ProducerGroup)
	}
}

// TestMergeNeverWritesDeclaredForAStoreItLookedAt is the whole point of the third
// value: declared means nobody looked, so a run that has evidence for a store
// writes only verified or missing about it. A human's declaration is replaced by
// what the adapter saw either way.
func TestMergeNeverWritesDeclaredForAStoreItLookedAt(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"observed": primaryPrometheus(ShapeSeries, "count", VerdictDeclared),
		"gone":     primaryPrometheus(ShapeSeries, "count", VerdictDeclared),
		"half":     primaryPrometheus(ShapeSeries, "count", VerdictDeclared),
	}}
	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Observations: []Observation{promSeries("observed", 1)},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	for _, name := range got.Names() {
		for i, source := range got.Rows[name].Sources {
			if source.Store != StorePrometheus {
				continue
			}
			if source.Verdict != VerdictVerified && source.Verdict != VerdictMissing {
				t.Fatalf("%s sources[%d] verdict = %q, want verified or missing: the prometheus adapter ran, so declared would claim nobody looked",
					name, i, source.Verdict)
			}
			if source.VerdictAsOf != "2026-12-14T00:00:00Z" || source.EvidenceRunID != "sha256:new" {
				t.Fatalf("%s sources[%d] = %q as of %q, want this run's date and artefact", name, i, source.Verdict, source.VerdictAsOf)
			}
		}
	}
}

// TestMergeKeepsADeclaredVectorAsMissingNotDead asserts R4.4 in the new
// vocabulary: a vector that has never observed a series is missing (the adapter
// looked), not dropped from the registry, and the authored status that exempts it
// from a conformance failure (idle) survives untouched.
func TestMergeKeepsADeclaredVectorAsMissingNotDead(t *testing.T) {
	idle := primaryPrometheus(ShapeSeries, "count", VerdictDeclared)
	idle.Status = StatusIdle
	idle.Sources[0].Why = "first emits when a symbol is wired"
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"mm_quote_usd": idle}}

	got, err := Merge(previous, Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors: []Descriptor{{Store: StorePrometheus, Name: "mm_quote_usd", Type: "gauge", Labels: []string{"symbol", "side"}}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row, present := got.Rows["mm_quote_usd"]
	if !present {
		t.Fatal("the row is missing: a vector that emitted nothing is kept, not dropped")
	}
	source := row.Sources[0]
	if source.Verdict != VerdictMissing || source.SeriesObserved == nil || *source.SeriesObserved != 0 {
		t.Fatalf("source = %+v, want missing with 0 series: the vector has not observed a series yet", source)
	}
	if row.Status != StatusIdle || source.Why == "" {
		t.Fatalf("row = %+v, want the authored idle and its why line untouched: idle is the exemption a check reads", row)
	}
}

// TestMergeRejectsATypeConflict refuses two declarations of one name with two
// types.
func TestMergeRejectsATypeConflict(t *testing.T) {
	_, err := Merge(New(), Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors: []Descriptor{
			{Store: StorePrometheus, Name: "mm_x", Type: "counter"},
			{Store: StorePrometheus, Name: "mm_x", Type: "gauge"},
		},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal for one family declared twice with different types")
	}
}

// TestMergeRejectsAnUnknownView refuses a view that is neither complete nor
// partial, so a caller cannot accidentally get the weaker semantics.
func TestMergeRejectsAnUnknownView(t *testing.T) {
	if _, err := Merge(New(), Input{View: View("trust-me"), AsOf: testAsOf}); err == nil {
		t.Fatal("Merge() error = nil, want a refusal for an unknown view")
	}
}

// TestMergeKeepsStableOrder proves the output does not depend on map iteration, so
// a golden file can be compared byte for byte.
func TestMergeKeepsStableOrder(t *testing.T) {
	in := Input{
		View: ViewComplete, AsOf: testAsOf, Evidence: promEvidence("sha256:new"),
		Descriptors: []Descriptor{
			{Store: StorePrometheus, Name: "mm_c", Type: "gauge"},
			{Store: StorePrometheus, Name: "mm_a", Type: "gauge"},
			{Store: StorePrometheus, Name: "mm_b", Type: "gauge"},
		},
	}
	first, err := Merge(New(), in)
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	firstBytes, err := first.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}
	for i := 0; i < 20; i++ {
		again, err := Merge(New(), in)
		if err != nil {
			t.Fatalf("Merge() error = %v, want nil", err)
		}
		againBytes, err := again.Marshal()
		if err != nil {
			t.Fatalf("Marshal() error = %v, want nil", err)
		}
		if string(againBytes) != string(firstBytes) {
			t.Fatalf("run %d produced different bytes:\n%s\nwant:\n%s", i, againBytes, firstBytes)
		}
	}
}

func intPtr(v int) *int           { return &v }
func floatPtr(v float64) *float64 { return &v }
