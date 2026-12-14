package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMarshalIsSortedIndentedAndNewlineTerminated(t *testing.T) {
	r := New()
	r.Rows = map[string]Row{
		"mm_z": {Type: "gauge", Labels: []string{}, Emitted: EmittedAbsent, Status: StatusProposed},
		"mm_a": {Type: "counter", Labels: []string{}, Emitted: EmittedExists, Status: StatusActive},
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
}

// TestLoadRejectsAnUnknownField guards the authored half against a silent erase: a
// single `cardinality` key from the pre-split schema, or a typo in an authored
// field, must fail here instead of disappearing in the next gen run.
func TestLoadRejectsAnUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	body := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_x_usd": {
      "type": "gauge",
      "labels": [],
      "cardinality": 60,
      "emitted": "absent",
      "status": "proposed"
    }
  }
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want a refusal for the unknown field cardinality")
	}
	if !strings.Contains(err.Error(), "cardinality") || !strings.Contains(err.Error(), path) {
		t.Fatalf("Load() error = %v, want it to name the file and the field", err)
	}
}

func TestLoadRejectsAnOlderSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	body := `{"schema_version": 0, "view": "complete", "rows": {}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load() error = nil, want a refusal for schema_version 0")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "registry.json")
	r := New()
	r.Rows["mm_x_usd"] = Row{
		Type: "gauge", Labels: []string{"venue"}, SeriesObserved: 2,
		Producer: "internal/metrics.go:19", Emitted: EmittedExists,
		Status: StatusActive, CardinalityBound: "venues(2) = 2",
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

func TestNewStampHashesBothInputsAndTheCommit(t *testing.T) {
	at := time.Date(2026, 12, 14, 5, 0, 0, 0, time.UTC)
	stamp := NewStamp("deadbeef", []byte("registry"), []byte("exposition"), at)
	if stamp.GitSHA != "deadbeef" {
		t.Fatalf("GitSHA = %q, want deadbeef", stamp.GitSHA)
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

func TestWriteStampWritesFourFieldsAndNoRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.stamp.json")
	stamp := NewStamp("deadbeef", []byte("registry"), []byte("exposition"), time.Unix(0, 0))
	if err := WriteStamp(path, stamp); err != nil {
		t.Fatalf("WriteStamp() error = %v, want nil", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read stamp: %v", err)
	}
	for _, field := range []string{"git_sha", "registry_sha256", "exposition_sha256", "generated_at"} {
		if !strings.Contains(string(data), `"`+field+`"`) {
			t.Fatalf("stamp %s is missing %q:\n%s", path, field, data)
		}
	}
	if strings.Contains(string(data), `"rows"`) {
		t.Fatalf("stamp contains registry rows:\n%s", data)
	}
}
