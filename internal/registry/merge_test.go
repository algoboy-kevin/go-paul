package registry

import (
	"reflect"
	"testing"
)

// These tests pin the merge rule: what gen rewrites, what it must never touch.

// TestMergeRewritesTheGeneratedHalf asserts R1.1: for a series that exists, the
// row's name, type, unit, labels, observed cardinality and producer come from this
// run's source and exposition, not from what the file said before.
func TestMergeRewritesTheGeneratedHalf(t *testing.T) {
	previous := Registry{
		SchemaVersion: SchemaVersion,
		View:          ViewComplete,
		Rows: map[string]Row{
			"mm_portfolio_nav_usd": {
				// Every generated value here is stale: an older tree had different
				// labels, a different unit and a different producer.
				Type:           "counter",
				Unit:           "quote",
				Labels:         []string{"old_label"},
				SeriesObserved: 99,
				Producer:       "internal/old.go:1",
				Emitted:        EmittedAbsent,
				Stability:      StabilityInternal,
				Status:         StatusActive,
			},
		},
	}

	got, err := Merge(previous, Input{
		View: ViewComplete,
		Descriptors: []Descriptor{{
			Name:     "mm_portfolio_nav_usd",
			Type:     "gauge",
			Unit:     "usd",
			Labels:   []string{"venue", "symbol"},
			Producer: "internal/metrics.go:19",
		}},
		Observations: []Observation{{
			Family: "mm_portfolio_nav_usd",
			Type:   "gauge",
			Unit:   "usd",
			Labels: []string{"venue", "symbol"},
			Series: 2,
		}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}

	row := got.Rows["mm_portfolio_nav_usd"]
	want := Row{
		Type:           "gauge",
		Unit:           "usd",
		Labels:         []string{"symbol", "venue"},
		SeriesObserved: 2,
		Producer:       "internal/metrics.go:19",
		Emitted:        EmittedExists,
		Stability:      StabilityInternal,
		Status:         StatusActive,
	}
	if !reflect.DeepEqual(row, want) {
		t.Fatalf("row = %+v, want %+v", row, want)
	}
}

// TestMergePreservesTheAuthoredHalf asserts R1.2: every authored field on a row
// survives a gen run unchanged.
func TestMergePreservesTheAuthoredHalf(t *testing.T) {
	tests := []struct {
		name string
		row  Row
	}{
		{
			name: "fully authored metric row",
			row: Row{
				Type: "counter", Labels: []string{}, Emitted: EmittedAbsent,
				Stability: StabilityPublic, Store: StorePrometheus,
				Definition: "count of fills acknowledged by the venue",
				Consumer:   "the core execution panel", Owner: "kevin",
				Status: StatusActive, Aggregation: "cumulative",
				CardinalityBound: "symbols(2) * sides(2) = 4",
			},
		},
		{
			name: "idle row that first emits on the next session",
			row: Row{
				Type: "gauge", Labels: []string{}, Emitted: EmittedAbsent,
				Stability: StabilityExperimental, Store: StorePrometheus,
				Definition: "shadow pick rate", Consumer: "strategy review", Owner: "kevin",
				Status: StatusIdle, Aggregation: "rolling", Window: "1h",
			},
		},
		{
			name: "deprecated row with a definition full of maths",
			row: Row{
				Type: "gauge", Labels: []string{}, Emitted: EmittedAbsent,
				Stability: StabilityInternal, Store: StorePrometheus,
				Definition: "sum(abs(q_i * mid_i)) / max(sum(abs(q_i)), x_eff)",
				Consumer:   "the portfolio dashboard", Owner: "kevin",
				Status: StatusDeprecated, Aggregation: "instant",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"mm_x_usd": tc.row}}
			got, err := Merge(previous, Input{
				View:         ViewComplete,
				Descriptors:  []Descriptor{{Name: "mm_x_usd", Type: tc.row.Type, Labels: []string{}, Producer: "internal/metrics.go:7"}},
				Observations: []Observation{{Family: "mm_x_usd", Type: tc.row.Type, Series: 1}},
			})
			if err != nil {
				t.Fatalf("Merge() error = %v, want nil", err)
			}
			gotAuthored, wantAuthored := authoredHalf(got.Rows["mm_x_usd"]), authoredHalf(tc.row)
			if !reflect.DeepEqual(gotAuthored, wantAuthored) {
				t.Fatalf("authored half changed\n got: %+v\nwant: %+v", gotAuthored, wantAuthored)
			}
		})
	}
}

// authoredHalf projects a row onto its authored fields, so a test about
// preservation cannot pass by accident because a generated field happened to match.
func authoredHalf(r Row) Row {
	return Row{
		Stability:        r.Stability,
		Store:            r.Store,
		Definition:       r.Definition,
		Consumer:         r.Consumer,
		Owner:            r.Owner,
		Status:           r.Status,
		Aggregation:      r.Aggregation,
		Window:           r.Window,
		CardinalityBound: r.CardinalityBound,
		PromotedColumns:  r.PromotedColumns,
	}
}

// TestMergeNeverWritesAnAuthoredStatus asserts R1.4: emission is written in the
// generated half while the authored status is untouched, so the two can never
// disagree about the same field.
func TestMergeNeverWritesAnAuthoredStatus(t *testing.T) {
	tests := []struct {
		name       string
		status     Status
		emitted    Emitted // what the exposition says now
		wantStatus Status
	}{
		{name: "active row that stopped emitting keeps active", status: StatusActive, emitted: EmittedAbsent, wantStatus: StatusActive},
		{name: "active row that emits keeps active", status: StatusActive, emitted: EmittedExists, wantStatus: StatusActive},
		{name: "idle row stays idle while absent", status: StatusIdle, emitted: EmittedAbsent, wantStatus: StatusIdle},
		{name: "deprecated row stays deprecated", status: StatusDeprecated, emitted: EmittedAbsent, wantStatus: StatusDeprecated},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
				"mm_x_usd": {Type: "gauge", Labels: []string{}, Emitted: EmittedExists, Status: tc.status},
			}}
			in := Input{View: ViewComplete, Descriptors: []Descriptor{{Name: "mm_x_usd", Type: "gauge"}}}
			if tc.emitted == EmittedExists {
				in.Observations = []Observation{{Family: "mm_x_usd", Type: "gauge", Series: 1}}
			}
			got, err := Merge(previous, in)
			if err != nil {
				t.Fatalf("Merge() error = %v, want nil", err)
			}
			if got.Rows["mm_x_usd"].Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q: gen must never write a status a human authored", got.Rows["mm_x_usd"].Status, tc.wantStatus)
			}
			if got.Rows["mm_x_usd"].Emitted != tc.emitted {
				t.Fatalf("emitted = %q, want %q: emission comes from the exposition alone", got.Rows["mm_x_usd"].Emitted, tc.emitted)
			}
		})
	}
}

// TestMergeGrantsExistsOnlyFromTheExposition asserts R4.1: a family in the
// exposition is exists.
func TestMergeGrantsExistsOnlyFromTheExposition(t *testing.T) {
	got, err := Merge(New(), Input{
		View:        ViewComplete,
		Descriptors: []Descriptor{{Name: "mm_fills_total", Type: "counter", Producer: "internal/metrics.go:26"}},
		Observations: []Observation{
			{Family: "mm_fills_total", Type: "counter", Series: 3},
		},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row := got.Rows["mm_fills_total"]
	if row.Emitted != EmittedExists {
		t.Fatalf("emitted = %q, want %q", row.Emitted, EmittedExists)
	}
	if row.SeriesObserved != 3 {
		t.Fatalf("series_observed = %d, want 3", row.SeriesObserved)
	}
}

// TestMergeLeavesADeclaredButUnobservedFamilyAbsent asserts R4.2: a descriptor in
// source grants nothing, and a family the exposition does not show is absent.
func TestMergeLeavesADeclaredButUnobservedFamilyAbsent(t *testing.T) {
	got, err := Merge(New(), Input{
		View: ViewComplete,
		Descriptors: []Descriptor{
			{Name: "mm_order_latency_seconds", Type: "histogram", Labels: []string{"venue"}, Producer: "internal/metrics.go:40"},
		},
		Observations: []Observation{{Family: "mm_fills_total", Type: "counter", Series: 1}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row := got.Rows["mm_order_latency_seconds"]
	if row.Emitted != EmittedAbsent {
		t.Fatalf("emitted = %q, want %q: a declaration in source is not evidence of emission", row.Emitted, EmittedAbsent)
	}
	if row.SeriesObserved != 0 {
		t.Fatalf("series_observed = %d, want 0", row.SeriesObserved)
	}
}

// TestMergeWritesAVectorThatNeverObservedAsAbsentNotDead asserts R4.4: a vector
// with dynamic labels emits nothing until its first observation, so its row is
// absent — not dropped, and not called dead — and the only thing that can excuse an
// absent row is the authored status idle, which gen itself must never write.
func TestMergeWritesAVectorThatNeverObservedAsAbsentNotDead(t *testing.T) {
	vector := Descriptor{Name: "mm_quote_usd", Type: "gauge", Labels: []string{"symbol", "side"}, Producer: "internal/metrics.go:9"}

	t.Run("an authored idle survives, so check can exempt it", func(t *testing.T) {
		previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
			"mm_quote_usd": {
				Type: "gauge", Labels: []string{"symbol", "side"}, Emitted: EmittedAbsent,
				Stability: StabilityInternal, Status: StatusIdle, Aggregation: "instant",
			},
		}}
		got, err := Merge(previous, Input{View: ViewComplete, Descriptors: []Descriptor{vector}})
		if err != nil {
			t.Fatalf("Merge() error = %v, want nil", err)
		}
		row := got.Rows["mm_quote_usd"]
		if row.Emitted != EmittedAbsent {
			t.Fatalf("emitted = %q, want %q: the vector has not observed a series yet", row.Emitted, EmittedAbsent)
		}
		if row.Status != StatusIdle {
			t.Fatalf("status = %q, want the authored idle untouched: it is the only exemption from the R2.2 failure", row.Status)
		}
	})

	t.Run("a vector nobody declared idle is proposed, never exempt", func(t *testing.T) {
		got, err := Merge(New(), Input{View: ViewComplete, Descriptors: []Descriptor{vector}})
		if err != nil {
			t.Fatalf("Merge() error = %v, want nil", err)
		}
		row := got.Rows["mm_quote_usd"]
		if row.Emitted != EmittedAbsent || row.Status != StatusProposed {
			t.Fatalf("row = %+v, want absent and proposed: gen must not excuse a row it has never seen emit", row)
		}
	})
}

// TestMergeWritesANewRowAsAbsentProposed covers the row nobody authored and no
// exposition shows: it is written, not dropped, and it claims nothing.
func TestMergeWritesANewRowAsAbsentProposed(t *testing.T) {
	got, err := Merge(New(), Input{
		View:        ViewComplete,
		Descriptors: []Descriptor{{Name: "mm_gms_shadow_picks_total", Type: "counter", Labels: []string{"model"}, Producer: "internal/metrics.go:48"}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row, present := got.Rows["mm_gms_shadow_picks_total"]
	if !present {
		t.Fatal("the row is missing: gen must write a declared family even when nobody authored it")
	}
	if row.Emitted != EmittedAbsent || row.Status != StatusProposed {
		t.Fatalf("row = %+v, want emitted %q status %q", row, EmittedAbsent, StatusProposed)
	}
	if row.Stability != "" || row.Definition != "" || row.Consumer != "" || row.Owner != "" {
		t.Fatalf("row = %+v, want no authored half invented", row)
	}
}

// TestMergeNeverWritesCardinalityBound asserts the split the spec makes: the bound
// is authored (an expression over label domains) and series_observed is generated
// (what the exposition had). One field cannot do both jobs.
func TestMergeNeverWritesCardinalityBound(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"mm_fills_total": {
			Type: "counter", Labels: []string{}, Emitted: EmittedExists, Status: StatusActive,
			CardinalityBound: "symbols(2) * sides(2) = 4",
		},
	}}
	got, err := Merge(previous, Input{
		View:         ViewComplete,
		Descriptors:  []Descriptor{{Name: "mm_fills_total", Type: "counter"}},
		Observations: []Observation{{Family: "mm_fills_total", Type: "counter", Series: 17}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row := got.Rows["mm_fills_total"]
	if row.CardinalityBound != "symbols(2) * sides(2) = 4" {
		t.Fatalf("cardinality_bound = %q, want the authored expression untouched", row.CardinalityBound)
	}
	if row.SeriesObserved != 17 {
		t.Fatalf("series_observed = %d, want the observed count 17", row.SeriesObserved)
	}
}

// TestMergePartialViewNeverMarksAbsent asserts R5.4: an exposition-only run may
// not call a row absent or dead, because an unobserved vector writes nothing to the
// exposition and its silence is no evidence.
func TestMergePartialViewNeverMarksAbsent(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		// Last run (complete) saw neither of these; this partial run cannot
		// re-decide, so their recorded verdict stands rather than becoming absent.
		"mm_order_latency_seconds": {Type: "histogram", Labels: []string{"venue"}, Emitted: EmittedExists, Status: StatusActive},
		"mm_health_ratio":          {Type: "gauge", Labels: []string{}, Emitted: EmittedExists, Status: StatusActive},
	}}

	got, err := Merge(previous, Input{
		View:        ViewPartial,
		Descriptors: []Descriptor{{Name: "mm_fills_total", Type: "counter"}},
		Observations: []Observation{
			{Family: "mm_fills_total", Type: "counter", Series: 3},
		},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	if got.View != ViewPartial {
		t.Fatalf("view = %q, want %q: a scrape-only run declares itself a partial view", got.View, ViewPartial)
	}
	for _, name := range got.Names() {
		if got.Rows[name].Emitted == EmittedAbsent {
			t.Fatalf("%s is absent in a partial view: an unobserved vector writes nothing to the exposition, so silence is not proof of absence", name)
		}
	}
}

// TestMergePartialViewRejectsAnUnobservedDescriptor guards the invariant that makes
// R5.4 true: an exposition-only extractor cannot hand the merge a family it did not
// observe.
func TestMergePartialViewRejectsAnUnobservedDescriptor(t *testing.T) {
	_, err := Merge(New(), Input{
		View:        ViewPartial,
		Descriptors: []Descriptor{{Name: "mm_order_latency_seconds", Type: "histogram"}},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal: a partial view cannot declare a family it never observed")
	}
}

// TestMergeCopiesTheProducerGroupFromTheDescriptor asserts the generated group:
// the component that declares a family is provenance and comes from this run's
// source, not from what the file said before (R1.1's rule, on the new field).
func TestMergeCopiesTheProducerGroupFromTheDescriptor(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"mm_fills_total": {
			Type: "counter", Labels: []string{}, Emitted: EmittedExists, Status: StatusActive,
			Producer: "internal/old.go:1", ProducerGroup: "internal/retired",
			Stability: StabilityPublic,
		},
	}}
	got, err := Merge(previous, Input{
		View: ViewComplete,
		Descriptors: []Descriptor{{
			Name: "mm_fills_total", Type: "counter",
			Producer: "internal/obs/metrics.go:41", ProducerGroup: "internal/obs",
		}},
		Observations: []Observation{{Family: "mm_fills_total", Type: "counter", Series: 1}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	row := got.Rows["mm_fills_total"]
	if row.ProducerGroup != "internal/obs" {
		t.Fatalf("producer_group = %q, want %q from this run's descriptor", row.ProducerGroup, "internal/obs")
	}
	if row.Stability != StabilityPublic {
		t.Fatalf("stability = %q, want the authored value untouched", row.Stability)
	}
}

// TestMergeLeavesTheProducerGroupEmptyForAFamilyOnlyTheExpositionKnows is the
// other half of the rule: a scraper cannot know which component declares a
// family, so the group stays empty instead of being invented.
func TestMergeLeavesTheProducerGroupEmptyForAFamilyOnlyTheExpositionKnows(t *testing.T) {
	tests := []struct {
		name string
		in   Input
	}{
		{
			name: "a complete view of a family nothing in the tree declares",
			in: Input{
				View:         ViewComplete,
				Observations: []Observation{{Family: "go_goroutines", Type: "gauge", Series: 1}},
			},
		},
		{
			name: "an exposition-only run",
			in: Input{
				View:         ViewPartial,
				Observations: []Observation{{Family: "go_goroutines", Type: "gauge", Series: 1}},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Merge(New(), tc.in)
			if err != nil {
				t.Fatalf("Merge() error = %v, want nil", err)
			}
			row := got.Rows["go_goroutines"]
			if row.ProducerGroup != "" {
				t.Fatalf("producer_group = %q, want empty: the exposition cannot name the component", row.ProducerGroup)
			}
			if row.Producer != "" {
				t.Fatalf("producer = %q, want empty: the exposition cannot name the file", row.Producer)
			}
		})
	}
}

// TestMergeNeverWritesStability asserts the authored promise is not a generated
// field: a family gen has just discovered carries no stability at all, and one a
// human authored keeps exactly what they wrote.
func TestMergeNeverWritesStability(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"mm_health_ratio": {
			Type: "gauge", Labels: []string{}, Emitted: EmittedExists,
			Stability: StabilityInternal, Status: StatusActive,
		},
	}}
	got, err := Merge(previous, Input{
		View: ViewComplete,
		Descriptors: []Descriptor{
			{Name: "mm_health_ratio", Type: "gauge", ProducerGroup: "internal/obs"},
			{Name: "mm_new_total", Type: "counter", ProducerGroup: "internal/obs"},
		},
		Observations: []Observation{
			{Family: "mm_health_ratio", Type: "gauge", Series: 1},
			{Family: "mm_new_total", Type: "counter", Series: 2},
		},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	if level := got.Rows["mm_health_ratio"].Stability; level != StabilityInternal {
		t.Fatalf("stability = %q, want the authored %q untouched", level, StabilityInternal)
	}
	if level := got.Rows["mm_new_total"].Stability; level != "" {
		t.Fatalf("stability = %q on a row nobody authored, want empty: gen must not decide a promise", level)
	}
}

// TestMergePreservesEventRows asserts the third group: an event row is preserved
// whole, because the Prometheus exposition cannot speak about an event.
func TestMergePreservesEventRows(t *testing.T) {
	fill := Row{
		Stability: StabilityPublic, Store: StoreParquet,
		Definition: "one fill acknowledged by a venue",
		Consumer:   "the execution review", Owner: "kevin",
		Status: StatusActive, Aggregation: "instant",
		PromotedColumns: []PromotedColumn{{Name: "fill_qty", ParquetType: "float64"}},
	}
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{"fill": fill}}

	got, err := Merge(previous, Input{
		View:         ViewComplete,
		Descriptors:  []Descriptor{{Name: "mm_fills_total", Type: "counter"}},
		Observations: []Observation{{Family: "mm_fills_total", Type: "counter", Series: 1}},
	})
	if err != nil {
		t.Fatalf("Merge() error = %v, want nil", err)
	}
	if !reflect.DeepEqual(got.Rows["fill"], fill) {
		t.Fatalf("event row = %+v, want it preserved whole as %+v", got.Rows["fill"], fill)
	}
}

// TestMergeRejectsOneNameAsBothEventAndMetric refuses a name that a scraper and an
// event store both claim: one name is either a series or an event.
func TestMergeRejectsOneNameAsBothEventAndMetric(t *testing.T) {
	previous := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"fill": {Store: StoreParquet, Status: StatusActive, PromotedColumns: []PromotedColumn{{Name: "fill_qty", ParquetType: "float64"}}},
	}}
	_, err := Merge(previous, Input{
		View:         ViewComplete,
		Observations: []Observation{{Family: "fill", Type: "gauge", Series: 1}},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal for a name that is both an event and a series")
	}
}

// TestMergeRejectsATypeConflict refuses two declarations of one name with two types.
func TestMergeRejectsATypeConflict(t *testing.T) {
	_, err := Merge(New(), Input{
		View: ViewComplete,
		Descriptors: []Descriptor{
			{Name: "mm_x", Type: "counter"},
			{Name: "mm_x", Type: "gauge"},
		},
	})
	if err == nil {
		t.Fatal("Merge() error = nil, want a refusal for one family declared twice with different types")
	}
}

// TestMergeRejectsAnUnknownView refuses a view that is neither complete nor
// partial, so a caller cannot accidentally get the weaker semantics.
func TestMergeRejectsAnUnknownView(t *testing.T) {
	if _, err := Merge(New(), Input{View: View("trust-me")}); err == nil {
		t.Fatal("Merge() error = nil, want a refusal for an unknown view")
	}
}

// TestMergeKeepsStableOrder proves the output does not depend on map iteration, so
// the golden file can be compared byte for byte.
func TestMergeKeepsStableOrder(t *testing.T) {
	in := Input{
		View: ViewComplete,
		Descriptors: []Descriptor{
			{Name: "mm_c", Type: "gauge"},
			{Name: "mm_a", Type: "gauge"},
			{Name: "mm_b", Type: "gauge"},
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
