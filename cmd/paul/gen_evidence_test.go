package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// estateSeed is the four-store registry the evidence fixtures describe: a
// Prometheus series with an S3 replica, a Prometheus series the exposition does
// not show, a Postgres snapshot, an S3 fact and a Kafka fact, all declared.
func estateSeed(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "testdata", "evidence", "estate.registry.json"))
	if err != nil {
		t.Fatalf("read the estate fixture: %v", err)
	}
	return data
}

// evidenceRun seeds the estate registry in a temp directory and runs gen over it
// with the evidence flags the test passes, so every test below asserts what an
// operator would see after a real run.
func evidenceRun(t *testing.T, seed []byte, args ...string) (registry.Registry, string, error) {
	t.Helper()
	root := repoRoot(t)
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	if err := os.WriteFile(registryPath, seed, 0o644); err != nil {
		t.Fatalf("seed the registry: %v", err)
	}
	tree := filepath.Join(dir, "tree")
	if err := os.MkdirAll(tree, 0o755); err != nil {
		t.Fatalf("create the source tree: %v", err)
	}
	base := []string{
		"gen",
		"--root", tree,
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--git-sha", testCommit,
	}
	stdout, err := run(t, append(base, args...)...)
	if err != nil {
		return registry.Registry{}, stdout, err
	}
	loaded, err := registry.Load(registryPath)
	if err != nil {
		t.Fatalf("load the registry gen wrote: %v", err)
	}
	return loaded, stdout, nil
}

// fixturePath names one evidence fixture.
func fixturePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "testdata", "evidence", name)
}

// source returns one row's source in one store, failing when the row has none.
func source(t *testing.T, r registry.Registry, row, store string) registry.Source {
	t.Helper()
	index := r.Rows[row].SourceIndex(store)
	if index < 0 {
		t.Fatalf("%s has no %s source: %+v", row, store, r.Rows[row].Sources)
	}
	return r.Rows[row].Sources[index]
}

// TestGenVerifiesOnlyTheStoreWhoseAdapterRan is the acceptance criterion the card
// calls the cheapest possible proof that declared is not missing: a catalogue-only
// run leaves every Prometheus row declared, and adding the Prometheus adapter with
// an exposition missing one series makes only that series missing.
func TestGenVerifiesOnlyTheStoreWhoseAdapterRan(t *testing.T) {
	catalogOnly := []string{"--evidence", "postgres=" + fixturePath(t, "catalog.postgres.json")}

	first, stdout, err := evidenceRun(t, estateSeed(t), catalogOnly...)
	if err != nil {
		t.Fatalf("catalogue-only gen error = %v, want nil\n%s", err, stdout)
	}
	if got := source(t, first, "public.tenants", "postgres"); got.Verdict != registry.VerdictVerified {
		t.Fatalf("public.tenants postgres verdict = %q, want verified: the catalogue was read", got.Verdict)
	}
	for _, row := range []string{"http_requests_total", "webhook_failures_total"} {
		got := source(t, first, row, "prometheus")
		if got.Verdict != registry.VerdictDeclared {
			t.Fatalf("%s prometheus verdict = %q, want declared: no prometheus adapter ran, so nobody looked", row, got.Verdict)
		}
		if got.VerdictAsOf != "2026-11-30T09:00:00Z" {
			t.Fatalf("%s prometheus verdict_as_of = %q, want the authored date untouched: a store nobody read may not be re-dated", row, got.VerdictAsOf)
		}
	}
	if got := source(t, first, "fills", "s3"); got.Verdict != registry.VerdictDeclared {
		t.Fatalf("fills s3 verdict = %q, want declared: no s3 adapter ran", got.Verdict)
	}
	for _, want := range []string{
		"gen: store prometheus: 0 verified, 0 missing, 2 declared (no adapter ran for this store: declared is not missing)",
		"gen: store s3: 0 verified, 0 missing, 2 declared (no adapter ran for this store: declared is not missing)",
		"gen: store kafka: 0 verified, 0 missing, 1 declared (no adapter ran for this store: declared is not missing)",
		"gen: store postgres: 1 verified, 0 missing of 1 row",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}

	withPrometheus := append(catalogOnly, "--evidence", "prometheus="+fixturePath(t, "estate.prom"))
	second, stdout, err := evidenceRun(t, estateSeed(t), withPrometheus...)
	if err != nil {
		t.Fatalf("gen with the exposition error = %v, want nil\n%s", err, stdout)
	}
	if got := source(t, second, "http_requests_total", "prometheus"); got.Verdict != registry.VerdictVerified {
		t.Fatalf("http_requests_total verdict = %q, want verified: the exposition shows it", got.Verdict)
	}
	// The row's other home was not read: its S3 replica stays declared while its
	// Prometheus primary is verified. Neither is missing (the PM's delta).
	if got := source(t, second, "http_requests_total", "s3"); got.Verdict != registry.VerdictDeclared {
		t.Fatalf("http_requests_total s3 replica verdict = %q, want declared: an adapter that did not look may not downgrade a home", got.Verdict)
	}
	for _, row := range []string{"webhook_failures_total"} {
		if got := source(t, second, row, "prometheus"); got.Verdict != registry.VerdictMissing {
			t.Fatalf("%s verdict = %q, want missing: the exposition was read and does not show it", row, got.Verdict)
		}
	}
	// And the series that is missing is the only one: the store's line counts
	// exactly the one series the exposition dropped.
	if !strings.Contains(stdout, "gen: store prometheus: 1 verified, 1 missing of 2 rows") {
		t.Fatalf("stdout = %q, want one verified and one missing prometheus series", stdout)
	}
	// A store with no adapter is still declared and still not missing.
	if got := source(t, second, "order-events", "kafka"); got.Verdict != registry.VerdictDeclared {
		t.Fatalf("order-events verdict = %q, want declared: the prometheus adapter says nothing about kafka", got.Verdict)
	}
}

// TestGenReadsAllFourStoresInOneRun is the card's own example: four dumps, one run,
// every store verified from the file that describes it.
func TestGenReadsAllFourStoresInOneRun(t *testing.T) {
	r, stdout, err := evidenceRun(t, estateSeed(t),
		"--evidence", "prometheus="+fixturePath(t, "estate.prom"),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"),
		"--evidence", "s3="+fixturePath(t, "manifest.s3.json"),
		"--evidence", "kafka="+fixturePath(t, "topics.kafka.json"),
	)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	want := map[string]registry.Verdict{
		"http_requests_total/prometheus":    registry.VerdictVerified,
		"webhook_failures_total/prometheus": registry.VerdictMissing,
		"public.tenants/postgres":           registry.VerdictVerified,
		"fills/s3":                          registry.VerdictVerified,
		"order-events/kafka":                registry.VerdictVerified,
		// One row, two homes, both read: the Prometheus series and its S3 replica
		// are each verified by the dump that covers them.
		"http_requests_total/s3": registry.VerdictVerified,
	}
	for key, verdict := range want {
		parts := strings.Split(key, "/")
		got := source(t, r, parts[0], parts[1])
		if got.Verdict != verdict {
			t.Fatalf("%s verdict = %q, want %q", key, got.Verdict, verdict)
		}
		if got.VerdictAsOf != "2026-12-14T00:00:00Z" {
			t.Fatalf("%s verdict_as_of = %q, want the moment the dumps say they were taken", key, got.VerdictAsOf)
		}
	}
	// A dataset is one home however many partitions the manifest lists, and its
	// declared columns are the ones the partitions report.
	fills := source(t, r, "fills", "s3")
	if len(fills.Columns) != 2 || fills.Columns[0].Name != "ts_ns" || fills.Columns[1].Name != "size_bytes" {
		t.Fatalf("fills columns = %+v, want the two columns the partitions carry", fills.Columns)
	}
	if !strings.HasPrefix(fills.EvidenceRunID, "sha256:") {
		t.Fatalf("evidence_run_id = %q, want the digest of the manifest", fills.EvidenceRunID)
	}
	for _, store := range []string{"prometheus", "postgres", "s3", "kafka"} {
		if !strings.Contains(stdout, "gen: evidence "+store+": ") {
			t.Fatalf("stdout = %q, want one evidence line per store, %s missing", stdout, store)
		}
		if !strings.Contains(stdout, "gen: store "+store+": 1 verified") && !strings.Contains(stdout, "gen: store "+store+": 2 verified") {
			t.Fatalf("stdout = %q, want a verified count for %s", stdout, store)
		}
	}
}

// TestGenNamesTheColumnACatalogueDoesNotHave is the card's third criterion: a
// Postgres row declaring a column the catalog does not have fails, naming it.
func TestGenNamesTheColumnACatalogueDoesNotHave(t *testing.T) {
	seed := strings.Replace(string(estateSeed(t)),
		`            {
              "name": "created_at",
              "type": "int64"
            }`,
		`            {
              "name": "created_at",
              "type": "int64"
            },
            {
              "name": "plan_v2",
              "type": "string"
            }`, 1)
	if !strings.Contains(seed, "plan_v2") {
		t.Fatal("the fixture edit did not apply: the columns moved")
	}

	_, stdout, err := evidenceRun(t, []byte(seed),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"))
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for a column the catalogue does not have\n%s", stdout)
	}
	for _, want := range []string{"plan_v2", "public.tenants", "public.tenants", "fix the row's columns", "created_at"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
}

// TestGenDatesVerdictsFromTheArtefactNotTheClock is the PM's third delta: where the
// dump says when it was taken, that moment is what the verdict carries.
func TestGenDatesVerdictsFromTheArtefactNotTheClock(t *testing.T) {
	r, stdout, err := evidenceRun(t, estateSeed(t),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"))
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	got := source(t, r, "public.tenants", "postgres")
	if got.VerdictAsOf != "2026-12-14T00:00:00Z" {
		t.Fatalf("verdict_as_of = %q, want the dump's own as_of", got.VerdictAsOf)
	}
	if !strings.Contains(stdout, "as of 2026-12-14T00:00:00Z") {
		t.Fatalf("stdout = %q, want the run to print the moment the dump was taken", stdout)
	}
}

// TestGenRefusesDumpsTakenAtDifferentMoments covers the one-moment rule: a run
// dates every verdict with one moment, so dumps from two times need the operator
// to say which moment the registry describes.
func TestGenRefusesDumpsTakenAtDifferentMoments(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "manifest.json")
	body, err := os.ReadFile(fixturePath(t, "manifest.s3.json"))
	if err != nil {
		t.Fatalf("read the manifest fixture: %v", err)
	}
	moved := bytes.Replace(body, []byte(`"as_of": "2026-12-14T00:00:00Z"`), []byte(`"as_of": "2026-12-01T00:00:00Z"`), 1)
	if bytes.Equal(moved, body) {
		t.Fatal("the fixture edit did not apply: the as_of field moved")
	}
	if err := os.WriteFile(manifest, moved, 0o644); err != nil {
		t.Fatalf("write the manifest: %v", err)
	}

	_, stdout, err := evidenceRun(t, estateSeed(t),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"),
		"--evidence", "s3="+manifest)
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for dumps taken at two moments\n%s", stdout)
	}
	for _, want := range []string{"different moments", "2026-12-01T00:00:00Z", "2026-12-14T00:00:00Z", "--verdict-as-of"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	// The operator's own answer wins: one moment, and the run goes through.
	if _, stdout, err := evidenceRun(t, estateSeed(t),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"),
		"--evidence", "s3="+manifest,
		"--verdict-as-of", "2026-12-14T00:00:00Z"); err != nil {
		t.Fatalf("gen with --verdict-as-of error = %v, want nil\n%s", err, stdout)
	}
}

// TestGenWarnsOnceAboutTheDeprecatedExpositionFlag keeps the shipped flag working
// for one release: it is read as exactly one prometheus evidence entry, it says so
// once, and it produces the same bytes as the flag that replaces it.
func TestGenWarnsOnceAboutTheDeprecatedExpositionFlag(t *testing.T) {
	// Both runs pin the same instant: the comparison is bytes, and a run that
	// takes its verdict clock from the wall would differ whenever the two runs
	// straddle a second - which is exactly what CI caught and a fast laptop hides.
	old, deprecatedOut, err := evidenceRun(t, estateSeed(t),
		"--exposition", fixturePath(t, "estate.prom"),
		"--verdict-as-of", "2026-12-14T00:00:00Z")
	if err != nil {
		t.Fatalf("gen with --exposition error = %v, want nil\n%s", err, deprecatedOut)
	}
	if got := strings.Count(deprecatedOut, "--exposition is deprecated"); got != 1 {
		t.Fatalf("warning count = %d in %q, want exactly one", got, deprecatedOut)
	}
	modern, modernOut, err := evidenceRun(t, estateSeed(t),
		"--evidence", "prometheus="+fixturePath(t, "estate.prom"),
		"--verdict-as-of", "2026-12-14T00:00:00Z")
	if err != nil {
		t.Fatalf("gen with --evidence error = %v, want nil\n%s", err, modernOut)
	}
	if strings.Contains(modernOut, "deprecated") {
		t.Fatalf("stdout = %q, want no deprecation warning when the modern flag is used", modernOut)
	}
	// credibility of the comparison: both runs did read the exposition.
	if got := source(t, modern, "http_requests_total", "prometheus"); got.Verdict != registry.VerdictVerified {
		t.Fatalf("verdict = %q, want verified so the two runs are comparable", got.Verdict)
	}
	oldBytes, err := old.Marshal()
	if err != nil {
		t.Fatalf("marshal the deprecated run: %v", err)
	}
	modernBytes, err := modern.Marshal()
	if err != nil {
		t.Fatalf("marshal the modern run: %v", err)
	}
	if !bytes.Equal(oldBytes, modernBytes) {
		t.Fatalf("--exposition and --evidence prometheus= produced different registries:\n--- old ---\n%s\n--- new ---\n%s", oldBytes, modernBytes)
	}
}

// TestGenRefusesTwoDumpsForOneStore stops the run when a store is given twice: the
// second dump would silently decide the verdicts the first one found.
func TestGenRefusesTwoDumpsForOneStore(t *testing.T) {
	// The realistic mistake: the same PostgreSQL dump passed under the store's name
	// and under the adapter's.
	_, _, err := evidenceRun(t, estateSeed(t),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"),
		"--evidence", "catalog="+fixturePath(t, "catalog.postgres.json"))
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for two dumps of one store")
	}
	if !strings.Contains(err.Error(), "two dumps for the postgres store") {
		t.Fatalf("error = %q, want it to name the store and both dumps", err)
	}
}

// TestGenRefusesAnEvidenceKeyThatIsNoStore is the typo an operator actually makes:
// the message lists the keys paul accepts.
func TestGenRefusesAnEvidenceKeyThatIsNoStore(t *testing.T) {
	_, _, err := evidenceRun(t, estateSeed(t),
		"--evidence", "elasticsearch="+fixturePath(t, "catalog.postgres.json"))
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for an unknown evidence key")
	}
	for _, want := range []string{"elasticsearch", "postgres", "catalog"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
}

// TestGenReportsObjectsNoRowClaims keeps the run honest about what its dump
// checked: a table in the catalogue that no row names is printed, and it does not
// become a row with invented coordinates.
func TestGenReportsObjectsNoRowClaims(t *testing.T) {
	r, stdout, err := evidenceRun(t, estateSeed(t),
		"--evidence", "postgres="+fixturePath(t, "catalog.postgres.json"))
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "public.invoices") || !strings.Contains(stdout, "belong to no row") {
		t.Fatalf("stdout = %q, want the unclaimed table reported", stdout)
	}
	if _, ok := r.Rows["public.invoices"]; ok {
		t.Fatal("gen invented a row from an unclaimed table: a table's locator is authored material")
	}
	if _, ok := r.Rows["public.tenants"]; !ok {
		t.Fatal("gen lost the row the catalogue did claim")
	}
}

// TestGenWithoutEvidenceNamesBothFlags keeps the first-run message actionable: the
// new flag, the deprecated alias, and why a source scan is not evidence.
func TestGenWithoutEvidenceNamesBothFlags(t *testing.T) {
	_, err := run(t, "gen", "--registry", filepath.Join(t.TempDir(), "registry.json"))
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for a run with no evidence")
	}
	for _, want := range []string{"--evidence", "--exposition", "R4"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
}
