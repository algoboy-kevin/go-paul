package registry

import (
	"reflect"
	"testing"
)

// TestDialectOf is the store taxonomy a naming convention is keyed on: the
// dialect DOC3 documents for each store, and opaque for a store paul reads no
// locator for. A store that is not in this table must not silently acquire one
// store's shape, which is the conflation this axis exists to stop.
func TestDialectOf(t *testing.T) {
	cases := []struct {
		store string
		want  Dialect
	}{
		{store: "prometheus", want: DialectSeries},
		{store: "postgres", want: DialectTable},
		{store: "clickhouse", want: DialectTable},
		{store: "parquet", want: DialectObject},
		{store: "s3", want: DialectObject},
		{store: "kafka", want: DialectTopic},
		{store: "bigquery", want: DialectOpaque},
		{store: "redis", want: DialectOpaque},
		{store: "", want: DialectOpaque},
	}
	for _, tc := range cases {
		if got := DialectOf(tc.store); got != tc.want {
			t.Fatalf("DialectOf(%q) = %q, want %q", tc.store, got, tc.want)
		}
	}
}

// TestSourceIdentifier is what a name convention is applied to: the family a
// series store knows, the table of a schema.table locator, the topic of a topic
// locator, and nothing at all for a path.
func TestSourceIdentifier(t *testing.T) {
	cases := []struct {
		name    string
		source  Source
		rowName string
		want    string
	}{
		{
			name:    "a prometheus row named after its family",
			source:  Source{Store: "prometheus"},
			rowName: "orders_total",
			want:    "orders_total",
		},
		{
			name:    "a prometheus locator that names the family",
			source:  Source{Store: "prometheus", Locator: "metrics: orders_accepted"},
			rowName: "orders_total",
			want:    "orders_accepted",
		},
		{
			name:    "a postgres table",
			source:  Source{Store: "postgres", Locator: "public.tenants"},
			rowName: "tenants",
			want:    "tenants",
		},
		{
			name:    "a clickhouse table",
			source:  Source{Store: "clickhouse", Locator: "analytics.events"},
			rowName: "events",
			want:    "events",
		},
		{
			name:    "a kafka topic with the dialect prefix",
			source:  Source{Store: "kafka", Locator: "topic: order-events"},
			rowName: "orders",
			want:    "order-events",
		},
		{
			name:    "a kafka topic written bare",
			source:  Source{Store: "kafka", Locator: "order-events"},
			rowName: "orders",
			want:    "order-events",
		},
		{
			name:    "a dataset path names no identifier",
			source:  Source{Store: "parquet", Locator: "s3://lake/fills/dt=*/"},
			rowName: "fills",
			want:    "",
		},
		{
			name:    "an opaque store names no identifier",
			source:  Source{Store: "bigquery", Locator: "proj.dataset.table"},
			rowName: "orders",
			want:    "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.source.Identifier(tc.rowName); got != tc.want {
				t.Fatalf("Identifier(%q) = %q, want %q", tc.rowName, got, tc.want)
			}
		})
	}
}

// TestPartitionKeys reads the one thing paul takes out of an object path: the
// Hive-style keys a dataset is split by.
func TestPartitionKeys(t *testing.T) {
	cases := []struct {
		locator string
		want    []string
	}{
		{locator: "s3://lake/fills/dt=*/", want: []string{"dt"}},
		{locator: "s3://lake/fills/venue=*/dt=*/", want: []string{"venue", "dt"}},
		{locator: "s3://lake/fills/", want: nil},
		{locator: "", want: nil},
		{locator: "public.tenants", want: nil},
	}
	for _, tc := range cases {
		if got := PartitionKeys(tc.locator); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("PartitionKeys(%q) = %v, want %v", tc.locator, got, tc.want)
		}
	}
}
