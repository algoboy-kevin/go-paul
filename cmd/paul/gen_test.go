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
// repository really has. Timestamp and commit are pinned so the only variable is
// the code under test.
func genArgs(t *testing.T, root, registryPath string, extra ...string) []string {
	t.Helper()
	args := []string{
		"gen",
		"--root", filepath.Join(root, "testdata", "source"),
		"--exposition", filepath.Join(root, "testdata", "exposition", "estate.prom"),
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--git-sha", testCommit,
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
// exposition-only run says so, and not one row in its output is absent.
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
		if raw.(map[string]any)["emitted"] == "absent" {
			t.Fatalf("%s is absent in a scrape-only registry: silence is not proof of absence", name)
		}
	}
	if !strings.Contains(stdout, "partial view") {
		t.Fatalf("stdout = %q, want the run to declare itself a partial view", stdout)
	}
}

// TestGenNeverFlipsARowToAbsentInAPartialView covers the row a previous complete
// run recorded as exists and this scrape did not see: it keeps its verdict.
func TestGenNeverFlipsARowToAbsentInAPartialView(t *testing.T) {
	root := repoRoot(t)
	registryPath := filepath.Join(t.TempDir(), "registry.json")
	previous := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_order_latency_seconds": {
      "type": "histogram",
      "labels": ["venue"],
      "series_observed": 2,
      "producer": "internal/metrics.go:40",
      "emitted": "exists",
      "stability": "internal",
      "store": "prometheus",
      "status": "active",
      "aggregation": "rolling",
      "window": "5m"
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
	row := got.Rows["mm_order_latency_seconds"]
	if row.Emitted != registry.EmittedExists {
		t.Fatalf("emitted = %q, want %q: a partial view may not call a row absent", row.Emitted, registry.EmittedExists)
	}
	if row.Status != registry.StatusActive {
		t.Fatalf("status = %q, want the authored active untouched", row.Status)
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
	for _, forbidden := range []string{"git_sha", "registry_sha256", "exposition_sha256", "generated_at"} {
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
		"--root", root,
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
		"--git-sha", testCommit,
	)
	if err == nil {
		t.Fatal("gen error = nil, want a refusal for the two unresolved declarations")
	}
	text := err.Error()
	for _, want := range []string{"metrics.go:17", "metrics.go:27", "will not guess"} {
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
		"--git-sha", testCommit,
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

// TestGenNeedsAnExpositionAndAKnownLanguage covers the CLI surface: the two inputs
// with no sensible default are named, and an unknown language lists what exists.
func TestGenNeedsAnExpositionAndAKnownLanguage(t *testing.T) {
	root := repoRoot(t)
	_, err := run(t, "gen", "--registry", filepath.Join(t.TempDir(), "r.json"))
	if err == nil || !strings.Contains(err.Error(), "--exposition") {
		t.Fatalf("gen error = %v, want one naming --exposition", err)
	}

	_, err = run(t, "gen", "--lang", "rust", "--exposition", filepath.Join(root, "testdata", "exposition", "estate.prom"), "--registry", filepath.Join(t.TempDir(), "r.json"))
	if err == nil || !strings.Contains(err.Error(), "go, scrape") {
		t.Fatalf("gen error = %v, want one listing the available extractors", err)
	}
}
