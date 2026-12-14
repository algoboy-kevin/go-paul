package registry

import (
	"reflect"
	"testing"
)

// TestInventoryCountsEachStoreByVerdict is the model behind `inventory --by-store`
// (R9.3): per store, how many data points are verified, how many nobody looked at,
// and how many were looked for and not found.
func TestInventoryCountsEachStoreByVerdict(t *testing.T) {
	r := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"verified_metric": {
			Producer: "svc/metrics.go:10",
			Shape:    ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:x"}},
		},
		"missing_metric": {
			// Declared in the same file the evidence reached, so its absence is a
			// death inside the artefact's span, not a narrow capture.
			Producer: "svc/metrics.go:20",
			Shape:    ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictMissing, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:x"}},
		},
		"unlooked_metric": {
			// A declared row in another file: no observed family comes from it,
			// so the artefact never spoke to it.
			Producer: "svc/other.go:30",
			Shape:    ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"}},
		},
		"a_table": {
			Shape: ShapeSnapshot, Unit: "count", Status: StatusActive,
			Sources: []Source{
				{Store: "postgres", Locator: "public.tenants", Role: RolePrimary,
					Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"},
				{Store: "s3", Locator: "s3://lake/tenants/", Role: RoleReplica,
					Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"},
			},
		},
	}}

	want := []StoreCount{
		// A row that carries no producer position has nothing to scope by, so
		// the store's own silence stands: covered.
		{Store: "postgres", Verified: 0, Declared: 1, Missing: 0, Covered: 1, NotCovered: 0},
		{Store: StorePrometheus, Verified: 1, Declared: 1, Missing: 1, Covered: 2, NotCovered: 1},
		{Store: "s3", Verified: 0, Declared: 1, Missing: 0, Covered: 1, NotCovered: 0},
	}
	if got := Inventory(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("Inventory() = %+v, want %+v", got, want)
	}
	if total := Inventory(r)[1].Total(); total != 3 {
		t.Fatalf("Total() = %d, want the three Prometheus data points", total)
	}
}

// TestCoverageIsTheShareTheArtefactCouldSpeakTo is the coverage arithmetic PD-14
// adds: two of five rows are inside the artefact's span, so the store is 40%
// covered even though the other three are missing.
func TestCoverageIsTheShareTheArtefactCouldSpeakTo(t *testing.T) {
	missing := func(producer string) Row {
		return Row{Producer: producer, Shape: ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictMissing, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:x"}}}
	}
	r := Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{
		"cov_a": {Producer: "cov/metrics.go:10", Shape: ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:x"}}},
		"cov_b": missing("cov/metrics.go:20"),
		"cov_c": missing("cov/other.go:10"),
		"cov_d": missing("cov/other.go:20"),
		"cov_e": missing("cov/other.go:30"),
	}}

	counts := Inventory(r)
	if len(counts) != 1 {
		t.Fatalf("Inventory() = %+v, want the one prometheus store", counts)
	}
	count := counts[0]
	if count.Verified != 1 || count.Missing != 4 {
		t.Fatalf("counts = %+v, want 1 verified and 4 missing", count)
	}
	// cov_b shares cov_a's file, so the artefact demonstrably reaches it; the
	// three in other.go are outside the span.
	if count.Covered != 2 || count.NotCovered != 3 {
		t.Fatalf("covered/not_covered = %d/%d, want 2/3", count.Covered, count.NotCovered)
	}
	if got := count.CoveragePercent(); got != 40 {
		t.Fatalf("CoveragePercent() = %d, want 40", got)
	}
	if spans := Spans(r); !spans[StorePrometheus]["cov_b"] || spans[StorePrometheus]["cov_c"] {
		t.Fatalf("Spans() = %v, want cov_b inside the span and cov_c outside it", spans[StorePrometheus])
	}
}

// TestInventoryOfAnEmptyRegistryIsEmpty keeps a fresh registry from inventing a
// store row.
func TestInventoryOfAnEmptyRegistryIsEmpty(t *testing.T) {
	if got := Inventory(New()); len(got) != 0 {
		t.Fatalf("Inventory(New()) = %+v, want nothing", got)
	}
}
