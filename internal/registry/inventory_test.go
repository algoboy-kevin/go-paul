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
			Shape: ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:x"}},
		},
		"missing_metric": {
			Shape: ShapeSeries, Unit: "count", Status: StatusActive,
			Sources: []Source{{Store: StorePrometheus, Role: RolePrimary,
				Verdict: VerdictMissing, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:x"}},
		},
		"unlooked_metric": {
			Shape: ShapeSeries, Unit: "count", Status: StatusActive,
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
		{Store: "postgres", Verified: 0, Declared: 1, Missing: 0},
		{Store: StorePrometheus, Verified: 1, Declared: 1, Missing: 1},
		{Store: "s3", Verified: 0, Declared: 1, Missing: 0},
	}
	if got := Inventory(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("Inventory() = %+v, want %+v", got, want)
	}
	if total := Inventory(r)[1].Total(); total != 3 {
		t.Fatalf("Total() = %d, want the three Prometheus data points", total)
	}
}

// TestInventoryOfAnEmptyRegistryIsEmpty keeps a fresh registry from inventing a
// store row.
func TestInventoryOfAnEmptyRegistryIsEmpty(t *testing.T) {
	if got := Inventory(New()); len(got) != 0 {
		t.Fatalf("Inventory(New()) = %+v, want nothing", got)
	}
}
