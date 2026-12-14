package evidence

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// fixture returns the path of one evidence fixture, in the shape the cards
// document.
func fixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("..", "..", "testdata", "evidence", name)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fixture %s: %v", path, err)
	}
	return path
}

// TestEveryAdapterReadsItsDocumentedShape is the acceptance criterion for the
// dumps themselves: one fixture per documented shape, read by the adapter that
// owns it, with the store, the as-of and the objects it has to produce.
func TestEveryAdapterReadsItsDocumentedShape(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		fixture string
		store   string
		asOf    string
		objects []string
		columns map[string][]string
	}{
		{
			name:    "catalog reads a PostgreSQL information_schema dump",
			key:     "postgres",
			fixture: "catalog.postgres.json",
			store:   "postgres",
			asOf:    "2026-12-14T00:00:00Z",
			objects: []string{"public.tenants", "public.invoices"},
			columns: map[string][]string{
				"public.tenants":  {"id", "plan", "created_at"},
				"public.invoices": {"id", "total_minor"},
			},
		},
		{
			name:    "catalog serves ClickHouse from the same shape",
			key:     "clickhouse",
			fixture: "catalog.clickhouse.json",
			store:   "clickhouse",
			asOf:    "2026-12-14T00:00:00Z",
			objects: []string{"analytics.events"},
			columns: map[string][]string{
				"analytics.events": {"ts_ns", "type"},
			},
		},
		{
			name:    "catalog reads an adapter-name key and takes the store from the dump",
			key:     "catalog",
			fixture: "catalog.postgres.json",
			store:   "postgres",
			asOf:    "2026-12-14T00:00:00Z",
			objects: []string{"public.tenants", "public.invoices"},
			columns: map[string][]string{
				"public.tenants":  {"id", "plan", "created_at"},
				"public.invoices": {"id", "total_minor"},
			},
		},
		{
			name:    "manifest reads one object per Parquet file",
			key:     "s3",
			fixture: "manifest.s3.json",
			store:   "s3",
			asOf:    "2026-12-14T00:00:00Z",
			objects: []string{"s3://lake/fills/dt=2026-12-13/part-0.parquet", "s3://lake/fills/dt=2026-12-14/part-0.parquet", "s3://lake/http/requests/dt=2026-12-14/part-0.parquet"},
			columns: map[string][]string{
				"s3://lake/fills/dt=2026-12-13/part-0.parquet": {"size_bytes", "ts_ns"},
			},
		},
		{
			name:    "manifest reads an adapter-name key",
			key:     "manifest",
			fixture: "manifest.s3.json",
			store:   "s3",
			asOf:    "2026-12-14T00:00:00Z",
			objects: []string{"s3://lake/fills/dt=2026-12-13/part-0.parquet", "s3://lake/fills/dt=2026-12-14/part-0.parquet", "s3://lake/http/requests/dt=2026-12-14/part-0.parquet"},
			columns: map[string][]string{
				"s3://lake/fills/dt=2026-12-13/part-0.parquet": {"size_bytes", "ts_ns"},
			},
		},
		{
			name:    "topics reads a Kafka topic listing",
			key:     "kafka",
			fixture: "topics.kafka.json",
			store:   "kafka",
			asOf:    "2026-12-14T00:00:00Z",
			objects: []string{"order-events"},
		},
		{
			name:    "prometheus reads a saved exposition",
			key:     "prometheus",
			fixture: "estate.prom",
			store:   "prometheus",
			objects: []string{"http_requests_total"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reading, err := Open(test.key, fixture(t, test.fixture))
			if err != nil {
				t.Fatalf("Open(%q) error = %v, want nil", test.key, err)
			}
			if reading.Store != test.store {
				t.Fatalf("store = %q, want %q", reading.Store, test.store)
			}
			if reading.AsOf != test.asOf {
				t.Fatalf("as_of = %q, want %q", reading.AsOf, test.asOf)
			}
			if got, want := len(reading.Objects), len(test.objects); got != want {
				t.Fatalf("%d objects, want %d (%v)", got, want, test.objects)
			}
			for i, key := range test.objects {
				if reading.Objects[i].Key != key {
					t.Fatalf("objects[%d].Key = %q, want %q", i, reading.Objects[i].Key, key)
				}
			}
			for key, want := range test.columns {
				var got []string
				for _, object := range reading.Objects {
					if object.Key != key {
						continue
					}
					for _, column := range object.Columns {
						got = append(got, column.Name)
					}
				}
				if strings.Join(got, ",") != strings.Join(want, ",") {
					t.Fatalf("%s columns = %v, want %v", key, got, want)
				}
			}
			// The run identity is a digest of the bytes that were read, never a
			// clock: two runs over the same dump produce the same verdicts.
			if !strings.HasPrefix(reading.RunID(), "sha256:") {
				t.Fatalf("RunID() = %q, want a sha256: digest of the artefact", reading.RunID())
			}
			if reading.RunID() != reading.RunID() {
				t.Fatal("RunID() is not stable across two calls")
			}
		})
	}
}

// TestThePrometheusReadingCarriesSeriesCountsAndLabels is the half no JSON dump
// has: an exposition is a set of series, so the reading reports the count and the
// label set the store knows, which is what cardinality_bound is checked against.
func TestThePrometheusReadingCarriesSeriesCountsAndLabels(t *testing.T) {
	reading, err := Open("prometheus", fixture(t, "estate.prom"))
	if err != nil {
		t.Fatalf("Open error = %v", err)
	}
	if len(reading.Objects) != 1 {
		t.Fatalf("%d objects, want 1", len(reading.Objects))
	}
	object := reading.Objects[0]
	if object.Shape != "series" {
		t.Fatalf("shape = %q, want series: an exposition is a set of series", object.Shape)
	}
	if object.Type != "counter" {
		t.Fatalf("type = %q, want counter from the # TYPE line", object.Type)
	}
	if object.Series != 2 {
		t.Fatalf("series = %d, want the two label sets the exposition shows", object.Series)
	}
	if len(object.Labels) != 1 || object.Labels[0] != "route" {
		t.Fatalf("labels = %v, want [route]", object.Labels)
	}
}

// TestAMalformedDumpNamesTheFileTheRecordAndTheFix is the acceptance criterion
// for a dump an operator typed by hand: the error has to say which file, which
// record, and what to write instead, because that is the only way a dump gets
// repaired.
func TestAMalformedDumpNamesTheFileTheRecordAndTheFix(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		body    string
		want    []string
		fixture string
	}{
		{
			name: "a table with no name",
			key:  "catalog",
			body: `{"tables":[{"schema":"public","name":"orders","columns":[{"name":"id","type":"int8"}]},{"schema":"public","columns":[{"name":"id","type":"int8"}]}]}`,
			want: []string{"tables[1] has no name", `{"schema":"public","name":"orders"}`},
		},
		{
			name: "a table with no columns",
			key:  "catalog",
			body: `{"tables":[{"schema":"public","name":"orders","columns":[]}]}`,
			want: []string{"tables[0] (public.orders) has no columns", "information_schema.columns"},
		},
		{
			name: "a column with no type",
			key:  "catalog",
			body: `{"tables":[{"schema":"public","name":"orders","columns":[{"name":"id"}]}]}`,
			want: []string{"column \"id\" has no type", "R7.3"},
		},
		{
			name: "a dump that names no tables at all",
			key:  "catalog",
			body: `{"tables":[]}`,
			want: []string{"lists no tables", "information_schema.tables"},
		},
		{
			name: "a key the shape does not have",
			key:  "catalog",
			body: `{"tables":[{"schema":"public","name":"orders","columns":[{"name":"id","type":"int8"}],"owner":"growth"}]}`,
			want: []string{"unknown field \"owner\"", "evidence.catalog.schema.json"},
		},
		{
			name: "a store this adapter does not read",
			key:  "catalog",
			body: `{"store":"kafka","tables":[{"schema":"public","name":"orders","columns":[{"name":"id","type":"int8"}]}]}`,
			want: []string{`store "kafka" is not one this adapter reads`, "postgres, mysql, bigquery, clickhouse"},
		},
		{
			name: "an as-of that is not a timestamp",
			key:  "catalog",
			body: `{"as_of":"yesterday","tables":[{"schema":"public","name":"orders","columns":[{"name":"id","type":"int8"}]}]}`,
			want: []string{"as_of \"yesterday\"", "RFC3339"},
		},
		{
			name: "an object with no path",
			key:  "manifest",
			body: `{"objects":[{"columns":{"ts_ns":"int64"}}]}`,
			want: []string{"objects[0] has no path", "s3://bucket/fills/dt=2026-01-01/part-0.parquet"},
		},
		{
			name: "an object with no schema",
			key:  "manifest",
			body: `{"objects":[{"path":"s3://lake/fills/dt=2026-12-14/part-0.parquet","columns":{}}]}`,
			want: []string{"has no columns", "Parquet schema"},
		},
		{
			name: "a topic with no name",
			key:  "topics",
			body: `{"topics":[{"partitions":3}]}`,
			want: []string{"topics[0] has no name", `{"name":"order-events","partitions":12}`},
		},
		{
			name: "a topic with no partition count",
			key:  "topics",
			body: `{"topics":[{"name":"order-events"}]}`,
			want: []string{"has no partitions", "kafka-topics.sh --describe"},
		},
		{
			name: "a topic with no partitions",
			key:  "topics",
			body: `{"topics":[{"name":"order-events","partitions":0}]}`,
			want: []string{"0 partitions, want at least 1"},
		},
		{
			name: "a file that is not JSON at all",
			key:  "topics",
			body: "order-events 12",
			want: []string{"evidence.topics.schema.json"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "dump.json")
			if err := os.WriteFile(path, []byte(test.body), 0o644); err != nil {
				t.Fatalf("write the dump: %v", err)
			}
			_, err := Open(test.key, path)
			if err == nil {
				t.Fatal("Open error = nil, want a refusal that names the record")
			}
			text := err.Error()
			if !strings.Contains(text, path) {
				t.Fatalf("error = %q, want it to name the file %q", text, path)
			}
			for _, want := range test.want {
				if !strings.Contains(text, want) {
					t.Fatalf("error = %q, want it to contain %q", text, want)
				}
			}
		})
	}
}

// TestAMalformedExpositionNamesTheLineAndTheFix covers the one shape that is text:
// a dropped series would read as an absent one, so a bad line stops the run.
func TestAMalformedExpositionNamesTheLineAndTheFix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.txt")
	if err := os.WriteFile(path, []byte("# TYPE\nhttp_requests_total 1\n"), 0o644); err != nil {
		t.Fatalf("write the exposition: %v", err)
	}
	_, err := Open("prometheus", path)
	if err == nil {
		t.Fatal("Open error = nil, want a refusal for the malformed TYPE line")
	}
	for _, want := range []string{path, "exposition line 1", "# TYPE <family> <type>"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
}

// TestAnEvidenceKeyMayNameAStoreOrAnAdapter covers the flag's spelling: a person
// types the store they dumped, and falls back to the adapter name when they do
// not know the store's spelling.
func TestAnEvidenceKeyMayNameAStoreOrAnAdapter(t *testing.T) {
	tests := []struct {
		key     string
		store   string
		fixture string
	}{
		{key: "postgres", store: "postgres", fixture: "catalog.postgres.json"},
		{key: "catalog", store: "postgres", fixture: "catalog.postgres.json"},
		{key: "s3", store: "s3", fixture: "manifest.s3.json"},
		{key: "manifest", store: "s3", fixture: "manifest.s3.json"},
		{key: "parquet", store: "parquet", fixture: "manifest.s3.json"},
		{key: "kafka", store: "kafka", fixture: "topics.kafka.json"},
		{key: "topics", store: "kafka", fixture: "topics.kafka.json"},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			reading, err := Open(test.key, fixture(t, test.fixture))
			if err != nil {
				t.Fatalf("Open(%q) error = %v, want nil", test.key, err)
			}
			if reading.Store != test.store {
				t.Fatalf("store = %q, want %q", reading.Store, test.store)
			}
		})
	}
}

// TestAnUnknownEvidenceKeyListsTheStoresAndTheAdapters is the error an operator
// with a typo reads: it names both spellings paul accepts.
func TestAnUnknownEvidenceKeyListsTheStoresAndTheAdapters(t *testing.T) {
	_, err := Open("elasticsearch", fixture(t, "catalog.postgres.json"))
	if err == nil {
		t.Fatal("Open error = nil, want a refusal for an unknown key")
	}
	for _, want := range []string{`"elasticsearch"`, "one of", "postgres", "catalog", "manifest"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
}

// fakeAdapter is a fifth adapter that lives only in this test file: it is the
// proof of the acceptance criterion "adding one more adapter touches no file
// outside internal/evidence plus the registration list", because Register from
// init() is the registration list.
type fakeAdapter struct{}

func (fakeAdapter) Name() string     { return "fixture" }
func (fakeAdapter) Stores() []string { return []string{"redis"} }
func (fakeAdapter) Read(path, store string) (Reading, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Reading{}, err
	}
	return Reading{Store: "redis", Path: path, Artefact: data, Objects: []Object{{Key: "session:1"}}}, nil
}

func init() { Register(fakeAdapter{}) }

func TestAddingAnAdapterIsOneFileAndOneRegistration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(path, []byte("session:1\n"), 0o644); err != nil {
		t.Fatalf("write the dump: %v", err)
	}

	reading, err := Open("redis", path)
	if err != nil {
		t.Fatalf("Open(redis) error = %v, want the newly registered adapter to serve it", err)
	}
	if reading.Store != "redis" || len(reading.Objects) != 1 || reading.Objects[0].Key != "session:1" {
		t.Fatalf("reading = %+v, want the fake adapter's own objects", reading)
	}
	if _, ok := Lookup("redis"); !ok {
		t.Fatal("Lookup(redis) = false, want the registered adapter")
	}
	found := false
	for _, store := range Stores() {
		if store == "redis" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Stores() = %v, want it to list redis", Stores())
	}
}

// TestOpenRefusesAReadingThatBreaksTheAdapterContract covers the checks a fifth
// adapter inherits for free: the store must be one it serves, the artefact must
// have bytes, and every object needs a key.
func TestOpenRefusesAReadingThatBreaksTheAdapterContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.txt")
	if err := os.WriteFile(path, []byte("session:1\n"), 0o644); err != nil {
		t.Fatalf("write the dump: %v", err)
	}

	tests := []struct {
		name    string
		reading Reading
		want    string
	}{
		{
			name:    "a store the adapter does not serve",
			reading: Reading{Store: "kafka", Path: path, Artefact: []byte("x")},
			want:    `want one of redis`,
		},
		{
			name:    "no bytes read",
			reading: Reading{Store: "redis", Path: path},
			want:    "read no bytes",
		},
		{
			name:    "an object with no key",
			reading: Reading{Store: "redis", Path: path, Artefact: []byte("x"), Objects: []Object{{}}},
			want:    "object 0 has no key",
		},
		{
			name:    "the same object twice",
			reading: Reading{Store: "redis", Path: path, Artefact: []byte("x"), Objects: []Object{{Key: "a"}, {Key: "a"}}},
			want:    "a appears twice",
		},
		{
			name:    "a column with no type",
			reading: Reading{Store: "redis", Path: path, Artefact: []byte("x"), Objects: []Object{{Key: "a", Columns: []registry.Column{{Name: "id"}}}}},
			want:    `column "id" has no type`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := checkReading(fakeAdapter{}, test.reading)
			if err == nil {
				t.Fatal("checkReading error = nil, want a refusal")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want it to contain %q", err, test.want)
			}
		})
	}
}
