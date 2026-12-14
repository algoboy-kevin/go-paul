package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

// testAsOf is the moment the fixtures' evidence was read. Timestamp, commit and
// as-of are pinned so the only variable in a golden comparison is the code under
// test.
const testAsOf = "2026-12-14T00:00:00Z"

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

// run executes the command tree the way a shell would and returns stdout and the
// error, so a test asserts what an operator sees.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := newRootCommand()
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// genArgs is one gen invocation against the estate fixture, with the paths the
// repository really has.
func genArgs(t *testing.T, root, registryPath string, extra ...string) []string {
	t.Helper()
	args := []string{
		"gen",
		"--root", filepath.Join(root, "testdata", "source"),
		"--exposition", filepath.Join(root, "testdata", "exposition", "estate.prom"),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	}
	return append(args, extra...)
}

// TestGenReproducesTheGoldenRegistryByteForByte is the verification S1 names: gen
// over the golden input reproduces the golden registry exactly, so a review of the
// registry is a review of the generator.
func TestGenReproducesTheGoldenRegistryByteForByte(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	authored, err := os.ReadFile(filepath.Join(root, "testdata", "registry", "estate.authored.json"))
	if err != nil {
		t.Fatalf("read the authored fixture: %v", err)
	}
	if err := os.WriteFile(registryPath, authored, 0o644); err != nil {
		t.Fatalf("seed the registry: %v", err)
	}

	stdout, err := run(t, genArgs(t, root, registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}

	got, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry: %v", err)
	}
	want, err := os.ReadFile(filepath.Join(root, "testdata", "golden", "registry.go.json"))
	if err != nil {
		t.Fatalf("read the golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("gen did not reproduce the golden registry byte for byte:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if !strings.Contains(stdout, "7 rows") {
		t.Fatalf("stdout = %q, want the row count", stdout)
	}
}

// TestGenScrapeGoldenIsAPartialView asserts R5.4 through the command: an
// evidence-only run says so, and not one source in its output is missing.
func TestGenScrapeGoldenIsAPartialView(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")

	stdout, err := run(t, genArgs(t, root, registryPath, "--lang", "scrape")...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}

	got, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry: %v", err)
	}
	want, err := os.ReadFile(filepath.Join(root, "testdata", "golden", "registry.scrape.json"))
	if err != nil {
		t.Fatalf("read the golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("scrape gen did not reproduce the golden registry byte for byte:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	doc := map[string]any{}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatalf("decode registry: %v", err)
	}
	if doc["view"] != "partial" {
		t.Fatalf("view = %v, want partial", doc["view"])
	}
	for name, raw := range doc["rows"].(map[string]any) {
		for _, rawSource := range raw.(map[string]any)["sources"].([]any) {
			if rawSource.(map[string]any)["verdict"] == "missing" {
				t.Fatalf("%s is missing in a scrape-only registry: silence is not proof of absence", name)
			}
		}
	}
	if !strings.Contains(stdout, "partial view") {
		t.Fatalf("stdout = %q, want the run to declare itself a partial view", stdout)
	}
}

// TestGenNeverFlipsARecordedVerdictInAPartialView covers the source a previous
// complete run verified and this scrape did not see: it keeps its verdict and the
// date it was observed.
func TestGenNeverFlipsARecordedVerdictInAPartialView(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	previous := `{
  "schema_version": 2,
  "view": "complete",
  "rows": {
    "mm_order_latency_seconds": {
      "shape": "series", "stability": "internal", "unit": "seconds",
      "producer": "metrics.go:40", "producer_group": "estate",
      "status": "active", "aggregation": "rolling", "window": "5m",
      "sources": [
        {"store": "prometheus", "role": "primary", "type": "histogram", "labels": ["venue"],
         "series_observed": 2, "verdict": "verified", "verdict_as_of": "2026-12-01T00:00:00Z",
         "evidence_run_id": "sha256:earlier"}
      ]
    }
  }
}`
	if err := os.WriteFile(registryPath, []byte(previous), 0o644); err != nil {
		t.Fatalf("seed the registry: %v", err)
	}

	stdout, err := run(t, genArgs(t, root, registryPath, "--lang", "scrape")...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	got, err := registry.Load(registryPath)
	if err != nil {
		t.Fatalf("load the registry: %v", err)
	}
	source := got.Rows["mm_order_latency_seconds"].Sources[0]
	if source.Verdict != registry.VerdictVerified || source.VerdictAsOf != "2026-12-01T00:00:00Z" {
		t.Fatalf("verdict = %q as of %q, want the recorded verified verdict untouched: a partial view may not re-decide it",
			source.Verdict, source.VerdictAsOf)
	}
	if got.Rows["mm_order_latency_seconds"].Status != registry.StatusActive {
		t.Fatalf("status = %q, want the authored active untouched", got.Rows["mm_order_latency_seconds"].Status)
	}
}

// TestEveryDoc4ContractRoundTripsThroughGenByteForByte is the card's acceptance:
// all seven use-case contracts in DOC4 §1 live under testdata/contracts/ and gen
// reproduces each one exactly, so the schema can express each domain without a
// special case.
func TestEveryDoc4ContractRoundTripsThroughGenByteForByte(t *testing.T) {
	root := repoRoot(t)
	contracts, err := filepath.Glob(filepath.Join(root, "testdata", "contracts", "*", "registry.json"))
	if err != nil {
		t.Fatalf("glob contracts: %v", err)
	}
	if len(contracts) != 7 {
		t.Fatalf("found %d contracts, want the seven in DOC4 §1", len(contracts))
	}
	for _, path := range contracts {
		domain := filepath.Base(filepath.Dir(path))
		t.Run(domain, func(t *testing.T) {
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read the contract: %v", err)
			}
			working := filepath.Join(t.TempDir(), "registry.json")
			if err := os.WriteFile(working, want, 0o644); err != nil {
				t.Fatalf("seed the registry: %v", err)
			}

			args := []string{
				"gen",
				"--root", filepath.Join(filepath.Dir(path), "tree"),
				"--exposition", filepath.Join(filepath.Dir(path), "exposition.prom"),
				"--registry", working,
				"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
				"--rules", filepath.Join(root, ".paul", "rules.yaml"),
				"--git-sha", testCommit,
				"--verdict-as-of", testAsOf,
			}
			stdout, err := run(t, args...)
			if err != nil {
				t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
			}
			got, err := os.ReadFile(working)
			if err != nil {
				t.Fatalf("read the regenerated registry: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("gen did not reproduce %s/%s byte for byte:\n--- got ---\n%s\n--- want ---\n%s",
					domain, "registry.json", got, want)
			}

			// And it is a fixpoint: a second run over the frozen contract changes
			// nothing, which is what makes a regenerated registry a reviewable diff
			// rather than churn.
			if stdout, err := run(t, args...); err != nil {
				t.Fatalf("second gen error = %v, want nil\n%s", err, stdout)
			}
			again, err := os.ReadFile(working)
			if err != nil {
				t.Fatalf("read the registry after the second run: %v", err)
			}
			if !bytes.Equal(again, want) {
				t.Fatalf("the second gen run changed %s:\n%s", domain, again)
			}
		})
	}
}

// TestGenWritesTheStampBesideTheRegistry keeps the timestamp and the digests out of
// the rows: the registry stays one row per data point.
func TestGenWritesTheStampBesideTheRegistry(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")

	if _, err := run(t, genArgs(t, root, registryPath, "--lang", "scrape")...); err != nil {
		t.Fatalf("gen error = %v, want nil", err)
	}

	registryBytes, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry: %v", err)
	}
	for _, forbidden := range []string{"git_sha", "registry_sha256", "registry_commit", "exposition_sha256", "generated_at"} {
		if bytes.Contains(registryBytes, []byte(`"`+forbidden+`"`)) {
			t.Fatalf("the registry contains the stamp field %q: the stamp lives in its own file", forbidden)
		}
	}

	stampPath := registry.StampPath(registryPath)
	stampBytes, err := os.ReadFile(stampPath)
	if err != nil {
		t.Fatalf("read %s: %v", stampPath, err)
	}
	var stamp registry.Stamp
	if err := json.Unmarshal(stampBytes, &stamp); err != nil {
		t.Fatalf("decode stamp: %v", err)
	}
	if stamp.GitSHA != testCommit {
		t.Fatalf("git_sha = %q, want %q", stamp.GitSHA, testCommit)
	}
	if stamp.RegistryCommit != testCommit {
		t.Fatalf("registry_commit = %q, want the commit the registry belongs to", stamp.RegistryCommit)
	}
	if stamp.RegistrySHA256 != registry.SHA256(registryBytes) {
		t.Fatalf("registry_sha256 = %q, want the digest of the registry that was written", stamp.RegistrySHA256)
	}
	exposition, err := os.ReadFile(filepath.Join(root, "testdata", "exposition", "estate.prom"))
	if err != nil {
		t.Fatalf("read the exposition: %v", err)
	}
	if stamp.ExpositionSHA256 != registry.SHA256(exposition) {
		t.Fatalf("exposition_sha256 = %q, want the digest of the exposition that was read", stamp.ExpositionSHA256)
	}
	if _, err := time.Parse(time.RFC3339, stamp.GeneratedAt); err != nil {
		t.Fatalf("generated_at = %q, want RFC3339: %v", stamp.GeneratedAt, err)
	}
}

// TestGenStampsTheRepositoryHead proves the default --git-sha reads the checkout
// rather than requiring an operator to pass one.
func TestGenStampsTheRepositoryHead(t *testing.T) {
	root := repoRoot(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed; the default --git-sha needs a checkout")
	}
	head, err := exec.Command("git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Skipf("git rev-parse failed: %v", err)
	}

	registryPath := filepath.Join(t.TempDir(), "registry.json")
	if _, err := run(t, "gen",
		"--lang", "scrape",
		"--exposition", filepath.Join(root, "testdata", "exposition", "estate.prom"),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--root", root,
		"--verdict-as-of", testAsOf,
	); err != nil {
		t.Fatalf("gen error = %v, want nil", err)
	}

	stampBytes, err := os.ReadFile(registry.StampPath(registryPath))
	if err != nil {
		t.Fatalf("read the stamp: %v", err)
	}
	var stamp registry.Stamp
	if err := json.Unmarshal(stampBytes, &stamp); err != nil {
		t.Fatalf("decode stamp: %v", err)
	}
	if want := strings.TrimSpace(string(head)); stamp.GitSHA != want {
		t.Fatalf("git_sha = %q, want HEAD %q", stamp.GitSHA, want)
	}
}

// TestGenPrintsHowManyRowsPerStoreWereLeftUnverified asserts R4.5: a store with no
// adapter is reported as declared, per store, in the run's own output.
func TestGenPrintsHowManyRowsPerStoreWereLeftUnverified(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	authored, err := os.ReadFile(filepath.Join(root, "testdata", "registry", "estate.authored.json"))
	if err != nil {
		t.Fatalf("read the authored fixture: %v", err)
	}
	if err := os.WriteFile(registryPath, authored, 0o644); err != nil {
		t.Fatalf("seed the registry: %v", err)
	}
	stdout, err := run(t, genArgs(t, root, registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	// The estate has one Parquet home and no Parquet adapter, so it is declared
	// and counted; Prometheus was looked at and its two dead families are missing,
	// not declared.
	for _, want := range []string{
		"gen: store parquet: 0 verified, 0 missing, 1 declared",
		"gen: store prometheus: 4 verified, 2 missing of 6 rows",
		"declared is not missing",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
}

// TestGenRefusesAnUnknownStoreNamingTheValueAndTheList asserts R9.1 at the
// command's edge: the store list is configuration, and the error names the value
// and the file to edit.
func TestGenRefusesAnUnknownStoreNamingTheValueAndTheList(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	rulesPath := filepath.Join(dir, "rules.yaml")
	rules, err := os.ReadFile(filepath.Join(root, ".paul", "rules.yaml"))
	if err != nil {
		t.Fatalf("read the rule set: %v", err)
	}
	// A rule set that does not list prometheus.
	withoutPrometheus := strings.Replace(string(rules),
		"allowed: [prometheus, parquet, postgres, clickhouse, kafka, s3, bigquery, redis]",
		"allowed: [parquet, postgres]", 1)
	if withoutPrometheus == string(rules) {
		t.Fatal("the rule set fixture did not change: the store list moved")
	}
	if err := os.WriteFile(rulesPath, []byte(withoutPrometheus), 0o644); err != nil {
		t.Fatalf("write the rule set: %v", err)
	}

	_, err = run(t, genArgs(t, root, registryPath, "--rules", rulesPath)...)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for a store the rule set does not list")
	}
	for _, want := range []string{`"prometheus"`, "parquet, postgres", ".paul/rules.yaml"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Stat(registryPath); statErr == nil {
		t.Fatal("gen wrote a registry it refused to validate")
	}
}

// TestGenRefusesARegistryWithTwoPrimaries proves the model rule reaches the
// command: a committed file with two primaries is refused before it is overwritten,
// and the error names the row.
func TestGenRefusesARegistryWithTwoPrimaries(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	previous := `{
  "schema_version": 2,
  "view": "complete",
  "rows": {
    "mm_fills_total": {
      "shape": "series", "unit": "count", "status": "active",
      "sources": [
        {"store": "prometheus", "role": "primary", "verdict": "declared", "verdict_as_of": "2026-11-30T09:00:00Z"},
        {"store": "parquet", "locator": "s3://lake/fills/", "role": "primary", "verdict": "declared", "verdict_as_of": "2026-11-30T09:00:00Z"}
      ]
    }
  }
}`
	if err := os.WriteFile(registryPath, []byte(previous), 0o644); err != nil {
		t.Fatalf("seed the registry: %v", err)
	}
	_, err := run(t, genArgs(t, root, registryPath)...)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for two primaries")
	}
	if !strings.Contains(err.Error(), "mm_fills_total") || !strings.Contains(err.Error(), "2 primary sources") {
		t.Fatalf("error = %q, want it to name the row and the count", err)
	}
}

// TestGenRefusesAnUnresolvedNameAndWritesNothing is the rule from the extractor at
// the command's edge: a name paul cannot read stops the run instead of quietly
// dropping a row.
func TestGenRefusesAnUnresolvedNameAndWritesNothing(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")

	_, err := run(t, "gen",
		"--root", filepath.Join(root, "testdata", "unresolved"),
		"--exposition", filepath.Join(root, "testdata", "exposition", "empty.prom"),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for the two unresolved declarations")
	}
	text := err.Error()
	for _, want := range []string{"metrics.go:17", "metrics.go:27", "will not guess", "naming.dynamic_names"} {
		if !strings.Contains(text, want) {
			t.Fatalf("error = %q, want it to contain %q", text, want)
		}
	}
	if _, statErr := os.Stat(registryPath); statErr == nil {
		t.Fatal("gen wrote a registry for a tree it could not read completely")
	}
}

// TestGenRefusesToOverwriteARegistryItCannotRead protects the authored half: a
// corrupt or older file is a finding, never something to replace.
func TestGenRefusesToOverwriteARegistryItCannotRead(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	corrupt := []byte(`{"schema_version": 1, "view": "complete", "rows": {"mm_x": {"cardinality": 60}}}`)
	if err := os.WriteFile(registryPath, corrupt, 0o644); err != nil {
		t.Fatalf("seed the registry: %v", err)
	}

	if _, err := run(t, genArgs(t, root, registryPath)...); err == nil {
		t.Fatal("gen error = nil, want a refusal for a registry it cannot read")
	}
	after, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry: %v", err)
	}
	if !bytes.Equal(after, corrupt) {
		t.Fatalf("gen rewrote a registry it could not read:\n%s", after)
	}
}

// TestGenFromASavedFileMatchesALiveScrape asserts R4.3: the exposition is the only
// witness, so a saved file and a served body produce exactly the same registry.
func TestGenFromASavedFileMatchesALiveScrape(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()

	filePath := filepath.Join(dir, "from_file.json")
	if _, err := run(t, genArgs(t, root, filePath, "--lang", "scrape")...); err != nil {
		t.Fatalf("gen from a file error = %v, want nil", err)
	}

	body, err := os.ReadFile(filepath.Join(root, "testdata", "exposition", "estate.prom"))
	if err != nil {
		t.Fatalf("read the exposition: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	urlPath := filepath.Join(dir, "from_url.json")
	if _, err := run(t, "gen",
		"--lang", "scrape",
		"--exposition", server.URL+"/metrics",
		"--registry", urlPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	); err != nil {
		t.Fatalf("gen from a URL error = %v, want nil", err)
	}

	fromFile, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read the file-based registry: %v", err)
	}
	fromURL, err := os.ReadFile(urlPath)
	if err != nil {
		t.Fatalf("read the URL-based registry: %v", err)
	}
	if !bytes.Equal(fromFile, fromURL) {
		t.Fatalf("a saved exposition and a live one produced different rows:\n--- file ---\n%s\n--- url ---\n%s", fromFile, fromURL)
	}
}

// TestGenNeedsAnExpositionAKnownLanguageAndAnAsOf covers the CLI surface: the
// inputs with no sensible default are named, an unknown language lists what exists,
// and an as-of that is not a timestamp is refused.
func TestGenNeedsAnExpositionAKnownLanguageAndAnAsOf(t *testing.T) {
	root := repoRoot(t)
	_, err := run(t, "gen", "--registry", filepath.Join(t.TempDir(), "r.json"))
	if err == nil || !strings.Contains(err.Error(), "--exposition") {
		t.Fatalf("gen error = %v, want one naming --exposition", err)
	}

	_, err = run(t, "gen", "--lang", "rust", "--exposition", filepath.Join(root, "testdata", "exposition", "estate.prom"), "--registry", filepath.Join(t.TempDir(), "r.json"))
	if err == nil || !strings.Contains(err.Error(), "go, scrape") {
		t.Fatalf("gen error = %v, want one listing the available extractors", err)
	}

	_, err = run(t, "gen", "--exposition", filepath.Join(root, "testdata", "exposition", "estate.prom"),
		"--registry", filepath.Join(t.TempDir(), "r.json"), "--verdict-as-of", "yesterday")
	if err == nil || !strings.Contains(err.Error(), "RFC3339") {
		t.Fatalf("gen error = %v, want one naming the timestamp format", err)
	}
}

// dynamicEntries is the allowlist a human writes for testdata/dynamic: one entry per
// family at the two constructions paul cannot read. Two families share the first
// position, because one loop builds both.
const dynamicEntries = `  dynamic_names:
    - {file: metrics.go, line: 34, family: dyn_queued, why: "the name comes from the helps table"}
    - {file: metrics.go, line: 34, family: dyn_dropped, why: "the name comes from the helps table"}
    - {file: metrics.go, line: 43, family: dyn_exposure_usd, why: "the suffix is chosen at run time"}
`

// rulesWithDynamicNames copies the shipped rule set and adds the allowlist under
// its real naming block, so the test runs against the file an operator would write
// rather than a private minimal one.
func rulesWithDynamicNames(t *testing.T, entries string) string {
	t.Helper()
	root := repoRoot(t)
	base, err := os.ReadFile(filepath.Join(root, ".paul", "rules.yaml"))
	if err != nil {
		t.Fatalf("read the rule set: %v", err)
	}
	body := strings.Replace(string(base), "naming:\n", "naming:\n"+entries, 1)
	if body == string(base) {
		t.Fatal("the rule set has no naming block: the fixture moved")
	}
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write the rule set: %v", err)
	}
	return path
}

// genDynamicArgs is one gen invocation over the dynamic fixture, with the allowlist
// and the pinned commit and as-of, so its output can be compared byte for byte.
func genDynamicArgs(t *testing.T, rulesPath, registryPath string) []string {
	t.Helper()
	root := repoRoot(t)
	return []string{
		"gen",
		"--root", filepath.Join(root, "testdata", "dynamic"),
		"--evidence", "prometheus=" + filepath.Join(root, "testdata", "exposition", "empty.prom"),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", rulesPath,
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	}
}

// TestGenCataloguesACodebaseWithDynamicNames is the feature end to end: without the
// allowlist the run refuses; with it the run writes a registry whose hand-declared
// rows validate against the schema, prints how many names it resolved by hand, and
// a report keeps the hand: prefix visible.
func TestGenCataloguesACodebaseWithDynamicNames(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	rulesPath := rulesWithDynamicNames(t, dynamicEntries)

	stdout, err := run(t, genDynamicArgs(t, rulesPath, registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want the run to catalogue a tree whose names a human declared\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "3 names resolved by hand") {
		t.Fatalf("stdout = %q, want the exemption count printed", stdout)
	}

	// The registry the run wrote validated against the schema before it was saved:
	// gen refuses to write a document with a defect, so a file here is a proof.
	got, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry: %v", err)
	}
	want, err := os.ReadFile(filepath.Join(root, "testdata", "golden", "registry.dynamic.json"))
	if err != nil {
		t.Fatalf("read the golden: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("gen did not reproduce the golden registry byte for byte:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}

	reg, err := registry.Load(registryPath)
	if err != nil {
		t.Fatalf("load the registry: %v", err)
	}
	wantProducers := map[string]string{
		// Declared by hand: the prefix says a human vouched for the name.
		"dyn_queued":       "hand:metrics.go:34",
		"dyn_dropped":      "hand:metrics.go:34",
		"dyn_exposure_usd": "hand:metrics.go:41",
		// Read from source: an allowlist changes only what paul could not read.
		"dyn_requests_total": "metrics.go:15",
	}
	for name, producer := range wantProducers {
		row, ok := reg.Rows[name]
		if !ok {
			t.Fatalf("registry has no row for %q (rows: %d)", name, len(reg.Rows))
		}
		if row.Producer != producer {
			t.Fatalf("%s producer = %q, want %q", name, row.Producer, producer)
		}
	}

	// The report shows the prefix as written: a report that reformatted hand:X back
	// to a plain file:line would hide exactly the fact the exemption exists to
	// expose (S1).
	docsDir := filepath.Join(dir, "docs")
	if _, err := run(t, "report",
		"--registry", registryPath,
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--docs", docsDir,
	); err != nil {
		t.Fatalf("report error = %v", err)
	}
	inventory, err := os.ReadFile(filepath.Join(docsDir, "INVENTORY.md"))
	if err != nil {
		t.Fatalf("read INVENTORY.md: %v", err)
	}
	for _, want := range []string{
		"producer: hand:metrics.go:34",
		"producer: hand:metrics.go:41",
		"producer: metrics.go:15",
	} {
		if !strings.Contains(string(inventory), want) {
			t.Fatalf("INVENTORY.md does not contain %q:\n%s", want, inventory)
		}
	}
}

// TestGenRefusesADynamicNameWithoutAnAllowlistEntry pins the unchanged half: the
// refusal names the exact file:line, and the fixture it refuses is the one the
// allowlist above makes runnable.
func TestGenRefusesADynamicNameWithoutAnAllowlistEntry(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")

	stdout, err := run(t, genDynamicArgs(t, filepath.Join(root, ".paul", "rules.yaml"), registryPath)...)
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for two names no allowlist lists\n%s", stdout)
	}
	for _, want := range []string{"metrics.go:34", "metrics.go:43", "naming.dynamic_names"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Stat(registryPath); statErr == nil {
		t.Fatal("gen wrote a registry for a run it refused")
	}
}

// TestGenRefusesAStaleDynamicNameEntry is the anti-rot rule at the command's edge:
// an entry whose line no longer holds an unresolvable name fails the run instead of
// passing silently, and nothing is written.
func TestGenRefusesAStaleDynamicNameEntry(t *testing.T) {
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	stale := dynamicEntries + `    - {file: metrics.go, line: 99, family: dyn_gone_usd, why: "the code moved and this entry did not"}
`
	rulesPath := rulesWithDynamicNames(t, stale)

	_, err := run(t, genDynamicArgs(t, rulesPath, registryPath)...)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for an allowlist entry the source no longer has")
	}
	for _, want := range []string{"metrics.go:99", "dyn_gone_usd", "naming.dynamic_names", "remove the entry"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Stat(registryPath); statErr == nil {
		t.Fatal("gen wrote a registry while its allowlist pointed at code that is gone")
	}
}

// TestGenPrintsTheExemptionCountOnEveryRun keeps the number visible even when it is
// zero, like check's idle_count: a count that appears only when it is interesting
// cannot show a list that grew.
func TestGenPrintsTheExemptionCountOnEveryRun(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")

	stdout, err := run(t, genArgs(t, root, registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "0 names resolved by hand") {
		t.Fatalf("stdout = %q, want the zero exemption count printed", stdout)
	}
}

// TestGenSaysWhenALanguageBlindRunCannotUseTheAllowlist keeps the exemption from
// being silently ignored: --lang scrape reads no source, so an entry cannot be
// matched against a declaration, and the run says so instead of looking like a
// successful exemption.
func TestGenSaysWhenALanguageBlindRunCannotUseTheAllowlist(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	rulesPath := rulesWithDynamicNames(t, dynamicEntries)

	args := append(genDynamicArgs(t, rulesPath, registryPath), "--lang", "scrape")
	stdout, err := run(t, args...)
	if err != nil {
		t.Fatalf("gen error = %v, want a partial-view run\n%s", err, stdout)
	}
	for _, want := range []string{"reads no source", "3 naming.dynamic_names entries", "0 names resolved by hand"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
}

// dynamicLabelsEntries is the allowlist an operator writes for
// testdata/dynamic-labels: one family whose set a human vouched for, one whose set
// the profile supplies (so the evidence states it), and one nobody has written down
// yet.
const dynamicLabelsEntries = `  dynamic_names:
    - {file: metrics.go, line: 26, family: dynl_spread_bps, labels: [symbol, venue], why: "the profile supplies the name at run time"}
    - {file: metrics.go, line: 26, family: dynl_edge_bps, labels: dynamic, why: "the profile appends its own label names"}
    - {file: metrics.go, line: 26, family: dynl_orphan_bps, labels: dynamic, why: "the profile appends its own label names"}
`

// TestGenDefersALabelSetToTheEvidence is the feature end to end on a declaration
// whose name AND label list are built at run time: the run proceeds, the count line
// says how many families are waiting for evidence to state their labels, a family
// the evidence shows carries the labels the store reported, and a family it does not
// show keeps none — which check then reports by name instead of letting a reader
// mistake it for a family with no labels.
func TestGenDefersALabelSetToTheEvidence(t *testing.T) {
	root := repoRoot(t)
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	rulesPath := rulesWithDynamicNames(t, dynamicLabelsEntries)

	stdout, err := run(t, "gen",
		"--root", filepath.Join(root, "testdata", "dynamic-labels"),
		"--evidence", "prometheus="+filepath.Join(root, "testdata", "exposition", "dynamic-labels.prom"),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", rulesPath,
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	)
	if err != nil {
		t.Fatalf("gen error = %v, want the run to catalogue a tree whose names and label lists are both run-time\n%s", err, stdout)
	}
	for _, want := range []string{
		"3 names resolved by hand",
		"2 families with evidence-decided labels",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}

	reg, err := registry.Load(registryPath)
	if err != nil {
		t.Fatalf("load the registry: %v", err)
	}
	cases := []struct {
		name    string
		labels  []string
		verdict registry.Verdict
	}{
		// The authored list, and the evidence agrees with it: the row carries the
		// set a human vouched for.
		{name: "dynl_spread_bps", labels: []string{"symbol", "venue"}, verdict: registry.VerdictVerified},
		// Deferred, and the evidence stated it — in the order the store reported,
		// canonicalised the way every generated label set is.
		{name: "dynl_edge_bps", labels: []string{"side", "venue"}, verdict: registry.VerdictVerified},
		// Deferred with nothing to state it: no labels, and the verdict says
		// nobody saw the family.
		{name: "dynl_orphan_bps", labels: nil, verdict: registry.VerdictMissing},
	}
	for _, tc := range cases {
		row, ok := reg.Rows[tc.name]
		if !ok {
			t.Fatalf("registry has no row for %q (rows: %d)", tc.name, len(reg.Rows))
		}
		if row.Producer != "hand:metrics.go:26" {
			t.Fatalf("%s producer = %q, want hand:metrics.go:26", tc.name, row.Producer)
		}
		if len(row.Sources) != 1 {
			t.Fatalf("%s sources = %+v, want one", tc.name, row.Sources)
		}
		source := row.Sources[0]
		if strings.Join(source.Labels, ",") != strings.Join(tc.labels, ",") {
			t.Fatalf("%s labels = %v, want %v", tc.name, source.Labels, tc.labels)
		}
		if source.Verdict != tc.verdict {
			t.Fatalf("%s verdict = %q, want %q", tc.name, source.Verdict, tc.verdict)
		}
	}

	// check reports the family nobody could state, and only that one: a label set
	// the evidence established is not a gap, whatever the entry deferred.
	checked, checkErr := run(t, "check",
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", rulesPath,
		"--root", filepath.Join(root, "testdata", "dynamic-labels"),
	)
	if checkErr == nil {
		t.Fatalf("check error = nil, want a failure for the family whose labels nobody established\n%s", checked)
	}
	for _, want := range []string{
		"naming.unknown-labels  row dynl_orphan_bps",
		"nobody could establish what this family's labels are",
	} {
		if !strings.Contains(checkErr.Error()+checked, want) {
			t.Fatalf("check output = %q (err %v), want it to contain %q", checked, checkErr, want)
		}
	}
	for _, unwanted := range []string{"row dynl_spread_bps", "row dynl_edge_bps"} {
		if strings.Contains(checkErr.Error()+checked, "naming.unknown-labels  "+unwanted) {
			t.Fatalf("check output = %q, want %q reported as established", checked, unwanted)
		}
	}
}

// familyDynamicEntries is the allowlist an operator writes for
// testdata/family-dynamic: one site that defers its family names to the evidence,
// because the profile supplies them at run time and nobody can state them.
const familyDynamicEntries = `  dynamic_names:
    - {file: metrics.go, line: 31, family: dynamic, why: "the profile supplies the family name at run time"}
`

// familyAmbiguousEntries is the same rule for two deferred sites in one package:
// the evidence can never say which construction built a family.
const familyAmbiguousEntries = `  dynamic_names:
    - {file: metrics.go, line: 18, family: dynamic, why: "the profile supplies the family name at run time"}
    - {file: metrics.go, line: 28, family: dynamic, why: "the offset profile supplies the family name too"}
`

// genFamilyDynamicArgs is one gen invocation over a family-dynamic fixture, with the
// evidence, allowlist, pinned commit and as-of, so only the fixture varies.
func genFamilyDynamicArgs(t *testing.T, fixture, exposition string, rulesPath, registryPath string) []string {
	t.Helper()
	root := repoRoot(t)
	return []string{
		"gen",
		"--root", filepath.Join(root, "testdata", fixture),
		"--evidence", "prometheus=" + filepath.Join(root, "testdata", "exposition", exposition),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", rulesPath,
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	}
}

// TestGenAttributesEvidenceFamiliesToADynamicSite is `family: dynamic` end to end:
// the site names nothing, so the two families only the evidence reports become rows
// under it, with the site as their provenance and the labels the store stated — and
// the count line says how many families arrived that way.
func TestGenAttributesEvidenceFamiliesToADynamicSite(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	rulesPath := rulesWithDynamicNames(t, familyDynamicEntries)

	stdout, err := run(t, genFamilyDynamicArgs(t, "family-dynamic", "family-dynamic.prom", rulesPath, registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want the run to attribute the evidence to the deferred site\n%s", err, stdout)
	}
	for _, want := range []string{
		"2 families attributed to dynamic sites",
		// The site named no family, so nothing was resolved by hand: the two counts
		// answer different questions, and an attributed family is the evidence's.
		"0 names resolved by hand",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}

	reg, err := registry.Load(registryPath)
	if err != nil {
		t.Fatalf("load the registry: %v", err)
	}
	want := map[string]struct {
		producer string
		labels   []string
	}{
		// The control: a name paul read keeps the producer it always had.
		"fdyn_latched_total": {producer: "metrics.go:12"},
		// The two families no declaration claims: each row says a human pointed
		// paul at the site, so a reader can tell it from a name paul parsed.
		"fdyn_edge_bps":   {producer: "hand:metrics.go:31", labels: []string{"side", "venue"}},
		"fdyn_spread_bps": {producer: "hand:metrics.go:31", labels: []string{"venue"}},
	}
	if len(reg.Rows) != len(want) {
		t.Fatalf("rows = %v, want exactly the three families the source and the evidence name", reg.Names())
	}
	for name, expected := range want {
		row, ok := reg.Rows[name]
		if !ok {
			t.Fatalf("registry has no row for %q", name)
		}
		if row.Producer != expected.producer {
			t.Fatalf("%s producer = %q, want %q", name, row.Producer, expected.producer)
		}
		src := source(t, reg, name, registry.StorePrometheus)
		if strings.Join(src.Labels, ",") != strings.Join(expected.labels, ",") {
			t.Fatalf("%s labels = %v, want %v (the set the exposition reported)", name, src.Labels, expected.labels)
		}
		if src.Verdict != registry.VerdictVerified {
			t.Fatalf("%s verdict = %q, want verified: the evidence showed it", name, src.Verdict)
		}
	}
}

// TestGenRefusesTwoDeferredSitesInOnePackage keeps paul from picking a site: with
// two constructions of the same shape in one package, the evidence says a family
// exists and never which one built it, so the run refuses and names both.
func TestGenRefusesTwoDeferredSitesInOnePackage(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	rulesPath := rulesWithDynamicNames(t, familyAmbiguousEntries)

	_, err := run(t, genFamilyDynamicArgs(t, "family-dynamic-ambiguous", "family-dynamic.prom", rulesPath, registryPath)...)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for two deferred sites in one package")
	}
	for _, want := range []string{
		"2 naming.dynamic_names entries",
		"metrics.go:18",
		"metrics.go:28",
		"attributes none",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Stat(registryPath); statErr == nil {
		t.Fatal("gen wrote a registry for a run it refused")
	}
}

// TestGenReportsADynamicSiteTheEvidenceNeverReached is the coverage half of the
// anti-rot rule: an entry that defers its families and gets none is stale only when
// the artefact demonstrably reaches the site. Against a capture that never reached
// it, the run records the site as deferred-unexercised and exits 0, because
// treating "my evidence is small" as "nothing is there" is the false inference this
// rule has to avoid.
func TestGenReportsADynamicSiteTheEvidenceNeverReached(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	rulesPath := rulesWithDynamicNames(t, familyDynamicEntries)

	stdout, err := run(t, genFamilyDynamicArgs(t, "family-dynamic", "empty.prom", rulesPath, registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want the run to record the unexercised deferral instead of failing\n%s", err, stdout)
	}
	for _, want := range []string{
		"naming.dynamic_names: metrics.go:31 deferred its families to the evidence",
		"so nothing was attributed; the deferral is unexercised, not stale",
		"1 naming.dynamic_names site(s) deferred-unexercised",
		"0 families attributed to dynamic sites",
		// The store line carries the coverage the notice quoted.
		"this artefact covered 0 (0%)",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}
	reg, err := registry.Load(registryPath)
	if err != nil {
		t.Fatalf("load the registry: %v", err)
	}
	// Nothing was invented: the site contributed no row, and the one declared
	// family is still recorded as missing rather than removed.
	if len(reg.Rows) != 1 {
		t.Fatalf("rows = %v, want only the declared family", reg.Names())
	}
	if got := source(t, reg, "fdyn_latched_total", registry.StorePrometheus); got.Verdict != registry.VerdictMissing {
		t.Fatalf("fdyn_latched_total verdict = %q, want missing: the empty capture was read", got.Verdict)
	}
}

// TestGenDistinguishesAnUnexercisedDeferralFromAStaleOne runs the same fixture and
// the same site against two evidence shapes. A capture that never reaches
// strategy.go leaves the deferral unexercised; a capture that reaches it and still
// names no unclaimed family proves the entry stale.
func TestGenDistinguishesAnUnexercisedDeferralFromAStaleOne(t *testing.T) {
	rulesPath := rulesWithDynamicNames(t, `  dynamic_names:
    - {file: strategy.go, line: 26, family: dynamic, why: "the profile supplies the family name at run time"}
`)

	// Partial coverage: portfolio.go is in the capture, strategy.go is not.
	narrowPath := filepath.Join(t.TempDir(), "registry.json")
	stdout, err := run(t, genFamilyDynamicArgs(t, "family-dynamic-narrow", "family-dynamic-narrow.prom", rulesPath, narrowPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want the partial capture to record the deferral and exit 0\n%s", err, stdout)
	}
	for _, want := range []string{
		"naming.dynamic_names: strategy.go:26 deferred its families to the evidence, and this artefact covered 1 of 2 rows (50%), so nothing was attributed; the deferral is unexercised, not stale",
		"this artefact covered 1 (50%)",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
		}
	}

	// Full coverage over the site's declaration: the same entry is stale.
	stalePath := filepath.Join(t.TempDir(), "registry.json")
	_, err = run(t, genFamilyDynamicArgs(t, "family-dynamic-narrow", "family-dynamic-narrow-wide.prom", rulesPath, stalePath)...)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for a deferred site the artefact reached and gave nothing")
	}
	for _, want := range []string{
		"naming.dynamic_names entry at strategy.go:26",
		"no family in this run's prometheus evidence is unclaimed",
		"remove the entry",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Stat(stalePath); statErr == nil {
		t.Fatal("gen wrote a registry for a run it refused")
	}
}

// coverageArgs is one gen invocation over a coverage fixture, with the evidence,
// pinned commit and as-of, so only the fixture varies.
func coverageArgs(t *testing.T, fixture, exposition, registryPath string) []string {
	t.Helper()
	root := repoRoot(t)
	return []string{
		"gen",
		"--root", filepath.Join(root, "testdata", fixture),
		"--evidence", "prometheus=" + filepath.Join(root, "testdata", "exposition", exposition),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	}
}

// TestGenLabelsMissingRowsAsArtefactScopedWhenCoverageIsPartial is the card's
// arithmetic at the command's edge: the evidence covers two of five declared rows,
// so the store line says so, and the three absent rows are labelled a fact about
// the capture rather than a dead estate.
func TestGenLabelsMissingRowsAsArtefactScopedWhenCoverageIsPartial(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	stdout, err := run(t, coverageArgs(t, "coverage-partial", "coverage-partial.prom", registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	want := "gen: store prometheus: 2 verified, 3 missing of 5 rows - this artefact covered 2 (40%): the rest are missing because the evidence is narrow, not because they stopped emitting"
	if !strings.Contains(stdout, want) {
		t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
	}

	// `inventory --json --by-store` reads the same arithmetic off the registry.
	stdout, err = run(t, "inventory", "--json", "--by-store", "--registry", registryPath)
	if err != nil {
		t.Fatalf("inventory error = %v, want nil\n%s", err, stdout)
	}
	var doc struct {
		Stores []registry.StoreCount `json:"stores"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode the catalog: %v\n%s", err, stdout)
	}
	if len(doc.Stores) != 1 {
		t.Fatalf("stores = %+v, want the one prometheus store", doc.Stores)
	}
	store := doc.Stores[0]
	if store.Verified != 2 || store.Missing != 3 || store.Covered != 2 || store.NotCovered != 3 {
		t.Fatalf("store = %+v, want 2 verified, 3 missing, covered 2, not_covered 3", store)
	}
	if store.CoveragePercent() != 40 {
		t.Fatalf("coverage = %d%%, want 40%%", store.CoveragePercent())
	}
}

// TestGenPrintsNoCoverageCaveatWhenTheArtefactReachesEveryRow is the other half:
// a capture that shows every declared family needs no excuse, so the line carries
// no caveat.
func TestGenPrintsNoCoverageCaveatWhenTheArtefactReachesEveryRow(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	stdout, err := run(t, coverageArgs(t, "coverage-full", "coverage-full.prom", registryPath)...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	if want := "gen: store prometheus: 5 verified, 0 missing of 5 rows"; !strings.Contains(stdout, want) {
		t.Fatalf("stdout = %q, want it to contain %q", stdout, want)
	}
	if strings.Contains(stdout, "artefact covered") {
		t.Fatalf("stdout = %q, want no coverage caveat for a full artefact", stdout)
	}
}

// TestGenRefusesADynamicSiteWhoseFamiliesAreAllDeclared is the other shape of the
// same rot: the evidence shows families, but every one of them is a parsed
// declaration, so the deferred site receives nothing and the run refuses instead of
// passing as if the entry did something.
func TestGenRefusesADynamicSiteWhoseFamiliesAreAllDeclared(t *testing.T) {
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	rulesPath := rulesWithDynamicNames(t, familyDynamicEntries)

	_, err := run(t, genFamilyDynamicArgs(t, "family-dynamic", "family-dynamic-claimed.prom", rulesPath, registryPath)...)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for a deferred site whose families are all declared")
	}
	for _, want := range []string{
		"naming.dynamic_names entry at metrics.go:31",
		"already declared elsewhere",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to contain %q", err, want)
		}
	}
	if _, statErr := os.Stat(registryPath); statErr == nil {
		t.Fatal("gen wrote a registry for a run it refused")
	}
}
