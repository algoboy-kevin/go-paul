package evidence

import (
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// registryFrom builds a registry from sources, named the way the tests read.
func registryFrom(rows map[string][]registry.Source) registry.Registry {
	r := registry.New()
	for name, sources := range rows {
		r.Rows[name] = registry.Row{Shape: registry.ShapeSnapshot, Status: registry.StatusActive, Sources: sources}
	}
	return r
}

// TestALocatorAddressesItsObject is the table behind routing: one string of
// coordinates per store, matched against the name that store uses, and nothing
// else interpreted.
func TestALocatorAddressesItsObject(t *testing.T) {
	tests := []struct {
		name    string
		locator string
		key     string
		want    bool
	}{
		{name: "a table is its own locator", locator: "public.tenants", key: "public.tenants", want: true},
		{name: "another table is not", locator: "public.tenants", key: "public.orders", want: false},
		{name: "the prometheus dialect prefix is dropped", locator: "metrics: http_requests", key: "http_requests", want: true},
		{name: "the kafka dialect prefix is dropped", locator: "topic: order-events", key: "order-events", want: true},
		{name: "the redis dialect prefix is dropped", locator: "keys: session:*", key: "session:1", want: true},
		{name: "a dataset is a prefix of its files", locator: "s3://lake/fills/", key: "s3://lake/fills/dt=2026-12-14/part-0.parquet", want: true},
		{name: "a prefix does not run into a longer name", locator: "s3://lake/fills/", key: "s3://lake/fillsets/part-0.parquet", want: false},
		{name: "a prefix needs the separator", locator: "s3://lake/fills/", key: "s3://lake/fills", want: false},
		{name: "a partition wildcard matches one segment", locator: "s3://lake/fills/dt=*/", key: "s3://lake/fills/dt=2026-12-14/part-0.parquet", want: true},
		{name: "a partition wildcard does not match another dataset", locator: "s3://lake/fills/dt=*/", key: "s3://lake/trades/dt=2026-12-14/part-0.parquet", want: false},
		{name: "a file wildcard matches the file segment", locator: "s3://lake/fills/dt=*/part-0.parquet", key: "s3://lake/fills/dt=2026-12-14/part-0.parquet", want: true},
		{name: "a file wildcard still needs the right depth", locator: "s3://lake/fills/dt=*/part-0.parquet", key: "s3://lake/fills/part-0.parquet", want: false},
		{name: "a wildcard segment matches an empty segment", locator: "s3://lake/*/part-0.parquet", key: "s3://lake//part-0.parquet", want: true},
		{name: "an empty locator addresses nothing", locator: "", key: "anything", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := matches(test.locator, test.key); got != test.want {
				t.Fatalf("matches(%q, %q) = %v, want %v", test.locator, test.key, got, test.want)
			}
		})
	}
}

// TestObservationsRouteToTheRowThatClaimsTheHome is the point of routing: evidence
// arrives named the way the store names it, and the row is called something else.
func TestObservationsRouteToTheRowThatClaimsTheHome(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"tenants": {{Store: "postgres", Locator: "public.tenants", Role: registry.RolePrimary}},
		"fills":   {{Store: "s3", Locator: "s3://lake/fills/dt=*/", Role: registry.RolePrimary}},
	})
	readings := []Reading{
		mustOpen(t, "postgres", "catalog.postgres.json"),
		mustOpen(t, "s3", "manifest.s3.json"),
	}
	result, misses, err := Observations(previous, readings)
	if err != nil {
		t.Fatalf("Observations error = %v, want nil", err)
	}
	if len(misses) > 0 {
		t.Fatalf("misses = %v, want none", misses)
	}
	families := map[string]bool{}
	for _, observation := range result.Observations {
		families[observation.Store+"/"+observation.Family] = true
	}
	for _, want := range []string{"postgres/tenants", "s3/fills"} {
		if !families[want] {
			t.Fatalf("observations = %v, want one routed to %q", families, want)
		}
	}
	// The two partitions of the dataset are one row's evidence, not two.
	count := 0
	for _, observation := range result.Observations {
		if observation.Store == "s3" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%d s3 observations, want 1: a dataset's partitions are one home", count)
	}
}

// TestADeclaredColumnTheStoreLacksIsAMiss is the acceptance criterion: a row that
// declares a column the catalogue does not have is a finding that names the
// column, the row and what the store does have.
func TestADeclaredColumnTheStoreLacksIsAMiss(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"tenants": {{
			Store: "postgres", Locator: "public.tenants", Role: registry.RolePrimary,
			Columns: []registry.Column{
				{Name: "id", Type: "string"},
				{Name: "plan_v2", Type: "string"},
			},
		}},
	})
	readings := []Reading{mustOpen(t, "postgres", "catalog.postgres.json")}

	_, misses, err := Observations(previous, readings)
	if err != nil {
		t.Fatalf("Observations error = %v, want nil: a missing column is a finding, not a crash", err)
	}
	if len(misses) != 1 {
		t.Fatalf("misses = %v, want exactly one for plan_v2", misses)
	}
	miss := misses[0]
	if miss.Row != "tenants" || miss.Column != "plan_v2" || miss.Store != "postgres" || miss.Object != "public.tenants" {
		t.Fatalf("miss = %+v, want rows[tenants] column plan_v2 in public.tenants (postgres)", miss)
	}
	text := FormatMisses(misses)
	for _, want := range []string{"tenants", "plan_v2", "public.tenants", "created_at", "id"} {
		if !strings.Contains(text, want) {
			t.Fatalf("FormatMisses = %q, want it to name %q", text, want)
		}
	}
	if strings.Contains(text, "list every") {
		t.Fatalf("FormatMisses = %q, want the fix, not a decoder error", text)
	}
}

// TestANonSeriesSourceIsCheckedAgainstColumnsAndASeriesAgainstLabels keeps the
// two halves of the model apart: a table is proved by its columns, a series by its
// labels, and a table's dump never says anything about a row's labels.
func TestANonSeriesSourceIsCheckedAgainstColumnsAndASeriesAgainstLabels(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"http_requests_total": {{
			Store: "prometheus", Locator: "metrics: http_requests_total", Role: registry.RolePrimary,
			Labels: []string{"route"},
		}},
	})
	readings := []Reading{mustOpen(t, "prometheus", "estate.prom")}

	result, misses, err := Observations(previous, readings)
	if err != nil {
		t.Fatalf("Observations error = %v, want nil", err)
	}
	if len(misses) > 0 {
		t.Fatalf("misses = %v, want none: labels are a series' contract, not a column list", misses)
	}
	if len(result.Observations) != 1 {
		t.Fatalf("%d observations, want 1", len(result.Observations))
	}
	observation := result.Observations[0]
	if observation.Family != "http_requests_total" || observation.Series != 2 {
		t.Fatalf("observation = %+v, want http_requests_total with its two series", observation)
	}
	if len(observation.Labels) != 1 || observation.Labels[0] != "route" {
		t.Fatalf("labels = %v, want [route]", observation.Labels)
	}
	if observation.Shape != registry.ShapeSeries {
		t.Fatalf("shape = %q, want series", observation.Shape)
	}
}

// TestADumpThatCannotReportColumnsDoesNotFailThem covers a topic listing: it has
// no notion of a column, so it verifies existence and leaves the row's declared
// columns unproven rather than calling them wrong.
func TestADumpThatCannotReportColumnsDoesNotFailThem(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"order-events": {{
			Store: "kafka", Locator: "topic: order-events", Role: registry.RolePrimary,
			Columns: []registry.Column{{Name: "ts_ns", Type: "int64"}},
		}},
	})
	readings := []Reading{mustOpen(t, "kafka", "topics.kafka.json")}

	result, misses, err := Observations(previous, readings)
	if err != nil {
		t.Fatalf("Observations error = %v, want nil", err)
	}
	if len(misses) > 0 {
		t.Fatalf("misses = %v, want none: a topic listing cannot disprove a column", misses)
	}
	if len(result.Observations) != 1 || result.Observations[0].Family != "order-events" {
		t.Fatalf("observations = %+v, want the topic routed to its row", result.Observations)
	}
}

// TestObjectsNoRowClaimsAreReportedNotInvented protects the authored half: a table
// in a dump that no row documents is reported, never turned into a row whose
// locator gen would have to invent.
func TestObjectsNoRowClaimsAreReportedNotInvented(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"tenants": {{Store: "postgres", Locator: "public.tenants", Role: registry.RolePrimary}},
	})
	result, _, err := Observations(previous, []Reading{mustOpen(t, "postgres", "catalog.postgres.json")})
	if err != nil {
		t.Fatalf("Observations error = %v, want nil", err)
	}
	if len(result.Unclaimed) != 1 || result.Unclaimed[0].Key != "public.invoices" {
		t.Fatalf("unclaimed = %+v, want public.invoices", result.Unclaimed)
	}
	for _, observation := range result.Observations {
		if observation.Family == "public.invoices" {
			t.Fatal("an unclaimed table became an observation: gen would have to invent its locator")
		}
	}
}

// TestTwoRowsClaimingOneHomeIsAnError mirrors the model's one-home rule from the
// evidence side: with two claimants there is no way to know which row the datum
// was meant for, and picking one would silently mis-verify the other.
func TestTwoRowsClaimingOneHomeIsAnError(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"tenants":  {{Store: "postgres", Locator: "public.tenants", Role: registry.RolePrimary}},
		"accounts": {{Store: "postgres", Locator: "public.tenants", Role: registry.RolePrimary}},
	})
	_, _, err := Observations(previous, []Reading{mustOpen(t, "postgres", "catalog.postgres.json")})
	if err == nil {
		t.Fatal("Observations error = nil, want a refusal for two rows claiming one home")
	}
	for _, want := range []string{"public.tenants", "accounts", "tenants"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", err, want)
		}
	}
}

// TestPartitionsThatDisagreeAboutAColumnTypeAreAnError is the schema-change case: a
// dataset whose files disagree about a column cannot be read by one decoder, so
// the run stops rather than averaging two schemas.
func TestPartitionsThatDisagreeAboutAColumnTypeAreAnError(t *testing.T) {
	previous := registryFrom(map[string][]registry.Source{
		"fills": {{Store: "s3", Locator: "s3://lake/fills/", Role: registry.RolePrimary}},
	})
	reading := Reading{
		Store:    "s3",
		Path:     "manifest.json",
		Artefact: []byte("{}"),
		Objects: []Object{
			{Key: "s3://lake/fills/dt=2026-12-13/part-0.parquet", Columns: []registry.Column{{Name: "ts_ns", Type: "int64"}}},
			{Key: "s3://lake/fills/dt=2026-12-14/part-0.parquet", Columns: []registry.Column{{Name: "ts_ns", Type: "string"}}},
		},
	}
	_, _, err := Observations(previous, []Reading{reading})
	if err == nil {
		t.Fatal("Observations error = nil, want a refusal for a dataset that changed a column type")
	}
	for _, want := range []string{`column "ts_ns"`, "int64", "string", "dt=2026-12-13"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", err, want)
		}
	}
}

// mustOpen reads one fixture the way gen does.
func mustOpen(t *testing.T, key, name string) Reading {
	t.Helper()
	reading, err := Open(key, fixture(t, name))
	if err != nil {
		t.Fatalf("Open(%q, %s) error = %v", key, name, err)
	}
	return reading
}
