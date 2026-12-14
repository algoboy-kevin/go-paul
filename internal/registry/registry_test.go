package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// validRowJSON is one row that breaks no rule: a series with one declared home.
// Tests vary one field of it, so an assertion is about that field.
const validRowJSON = `{"shape": "series", "unit": "count", "stability": "internal", "status": "active",
  "sources": [{"store": "prometheus", "role": "primary", "verdict": "declared", "verdict_as_of": "2026-11-30T09:00:00Z"}]}`

// loadRow writes one row into a registry file and loads it back, so the assertion
// is about what a reader of the committed file gets, not about a Go literal.
func loadRow(t *testing.T, row string) (Registry, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "registry.json")
	body := `{"schema_version": 2, "view": "complete", "rows": {"mm_x_usd": ` + row + `}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return Load(path)
}

func TestMarshalIsSortedIndentedAndNewlineTerminated(t *testing.T) {
	r := New()
	r.Rows = map[string]Row{
		"mm_z": {Unit: "count", Status: StatusProposed, Sources: []Source{{Store: StorePrometheus, Role: RolePrimary, Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"}}},
		"mm_a": {Unit: "count", Status: StatusActive, Sources: []Source{{Store: StorePrometheus, Role: RolePrimary, Verdict: VerdictDeclared, VerdictAsOf: "2026-11-30T09:00:00Z"}}},
	}
	data, err := r.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}
	text := string(data)
	if !strings.HasSuffix(text, "\n") {
		t.Fatal("the file does not end with a newline")
	}
	if strings.Index(text, `"mm_a"`) > strings.Index(text, `"mm_z"`) {
		t.Fatalf("row order is not stable:\n%s", text)
	}
	if !strings.Contains(text, "\n  \"rows\": {\n") {
		t.Fatalf("the file is not two-space indented:\n%s", text)
	}
	if strings.Contains(text, "null") {
		t.Fatalf("the file contains a null, which a reader has to special-case:\n%s", text)
	}
}

// TestLoadRejectsAnUnknownField guards the authored half against a silent erase: a
// single `store` on the row (the field moved into the source in schema 2), or a
// typo in an authored field, must fail here instead of disappearing in the next
// gen run.
func TestLoadRejectsAnUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	body := `{
  "schema_version": 2,
  "view": "complete",
  "rows": {
    "mm_x_usd": {
      "shape": "series",
      "unit": "count",
      "store": "prometheus",
      "emitted": "absent",
      "status": "proposed",
      "sources": []
    }
  }
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want a refusal for the unknown field store")
	}
	if !strings.Contains(err.Error(), "store") || !strings.Contains(err.Error(), path) {
		t.Fatalf("Load() error = %v, want it to name the file and the field", err)
	}
}

func TestLoadRejectsAnOlderSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	body := `{"schema_version": 1, "view": "complete", "rows": {}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want a refusal for schema_version 1")
	}
	if !strings.Contains(err.Error(), "schema_version") {
		t.Fatalf("Load() error = %v, want it to name schema_version and the fix", err)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "registry.json")
	r := New()
	r.Rows["mm_x_usd"] = Row{
		Shape: ShapeSeries, Unit: "major_currency_units", Stability: StabilityInternal, Status: StatusActive,
		Producer: "internal/metrics.go:19", ProducerGroup: "internal/obs",
		Sources: []Source{{
			Store: StorePrometheus, Role: RolePrimary,
			CardinalityBound: intPtr(2), CardinalityNote: "venues(2) = 2",
			Type: "gauge", Labels: []string{"venue"}, SeriesObserved: intPtr(2),
			Verdict: VerdictVerified, VerdictAsOf: "2026-12-14T00:00:00Z", EvidenceRunID: "sha256:new",
		}},
	}
	written, err := Save(path, r)
	if err != nil {
		t.Fatalf("Save() error = %v, want nil", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v, want nil", err)
	}
	again, err := loaded.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v, want nil", err)
	}
	if string(again) != string(written) {
		t.Fatalf("round trip changed the bytes:\n%s\nwant:\n%s", again, written)
	}
}

func TestStampPathPutsTheStampNextToTheRegistry(t *testing.T) {
	tests := []struct {
		registry string
		want     string
	}{
		{registry: ".paul/registry.json", want: ".paul/registry.stamp.json"},
		{registry: "/tmp/x/r.json", want: "/tmp/x/r.stamp.json"},
	}
	for _, tc := range tests {
		if got := StampPath(tc.registry); got != tc.want {
			t.Fatalf("StampPath(%q) = %q, want %q", tc.registry, got, tc.want)
		}
	}
}

func TestNewStampRecordsBothDigestsBothCommitsAndTheTime(t *testing.T) {
	at := time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC)
	stamp := NewStamp("deadbeef", "cafebabe", []byte("registry"), []byte("exposition"), at)
	if stamp.GitSHA != "deadbeef" {
		t.Fatalf("GitSHA = %q, want deadbeef", stamp.GitSHA)
	}
	if stamp.RegistryCommit != "cafebabe" {
		t.Fatalf("RegistryCommit = %q, want the commit the registry belongs to", stamp.RegistryCommit)
	}
	if stamp.RegistrySHA256 != SHA256([]byte("registry")) {
		t.Fatalf("RegistrySHA256 = %q, want the registry's digest", stamp.RegistrySHA256)
	}
	if stamp.ExpositionSHA256 != SHA256([]byte("exposition")) {
		t.Fatalf("ExpositionSHA256 = %q, want the exposition's digest", stamp.ExpositionSHA256)
	}
	if stamp.GeneratedAt != "2026-12-14T05:00:00Z" {
		t.Fatalf("GeneratedAt = %q, want an RFC3339 UTC timestamp", stamp.GeneratedAt)
	}
}

func TestWriteStampWritesFiveFieldsAndNoRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.stamp.json")
	stamp := NewStamp("deadbeef", "cafebabe", []byte("registry"), []byte("exposition"), time.Unix(0, 0))
	if err := WriteStamp(path, stamp); err != nil {
		t.Fatalf("WriteStamp() error = %v, want nil", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read stamp: %v", err)
	}
	for _, field := range []string{"git_sha", "registry_sha256", "registry_commit", "exposition_sha256", "generated_at"} {
		if !strings.Contains(string(data), `"`+field+`"`) {
			t.Fatalf("stamp %s is missing %q:\n%s", path, field, data)
		}
	}
	if strings.Contains(string(data), `"rows"`) {
		t.Fatalf("stamp contains registry rows:\n%s", data)
	}
}

// TestEvidenceRunIDIsADigestOfTheArtefact keeps a verdict's identity a property of
// the bytes, not of the clock: two runs over the same evidence must name the same
// run, or a registry is never reproducible.
func TestEvidenceRunIDIsADigestOfTheArtefact(t *testing.T) {
	first := EvidenceRunID([]byte("# TYPE x counter\n"))
	again := EvidenceRunID([]byte("# TYPE x counter\n"))
	if first != again {
		t.Fatalf("EvidenceRunID is not deterministic: %q then %q", first, again)
	}
	if !strings.HasPrefix(first, "sha256:") || len(first) != len("sha256:")+64 {
		t.Fatalf("EvidenceRunID = %q, want sha256:<64 hex>", first)
	}
	if other := EvidenceRunID([]byte("# TYPE x gauge\n")); other == first {
		t.Fatal("two different artefacts produced the same run identity")
	}
}
