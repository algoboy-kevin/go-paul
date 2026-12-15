package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// overrideArgs is one check invocation against the envelope-override fixtures: an
// external fact row whose wire shape carries none of the envelope's five columns,
// and the rule set that maps them (R13, S3).
func overrideArgs(t *testing.T, registryFixture string, extra ...string) []string {
	t.Helper()
	root := repoRoot(t)
	args := []string{
		"check",
		"--root", filepath.Join(root, "testdata", "check", "estate", "tree"),
		"--registry", filepath.Join(root, "testdata", "check", "envelope-overrides", registryFixture),
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, "testdata", "check", "envelope-overrides", "rules.yaml"),
	}
	return append(args, extra...)
}

// TestCheckPrintsEveryAppliedOverride is R13.5 through the command: an external
// fact whose mapping resolves every field passes, and each applied mapping is a
// note naming the row, the field and what satisfied it — in the text report and
// under `notices` in --json, never a silent pass.
func TestCheckPrintsEveryAppliedOverride(t *testing.T) {
	want := []string{
		"rec1_fills: wall_ns <- ts_ns",
		`rec1_fills: schema = "rec1.fills.v1"`,
		"rec1_fills: mono_ns waived: the venue stamps no monotonic clock",
	}

	stdout, err := run(t, overrideArgs(t, "registry-external.json")...)
	if err != nil {
		t.Fatalf("check error = %v, want nil: the mapping resolves every envelope field\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "check: pass") {
		t.Fatalf("output is not a pass:\n%s", stdout)
	}
	if strings.Contains(stdout, "event.envelope-field") || strings.Contains(stdout, "event.envelope-override-invalid") {
		t.Fatalf("output raises an envelope finding on a fully mapped external fact:\n%s", stdout)
	}
	for _, w := range want {
		if !strings.Contains(stdout, "note  "+w) && !strings.Contains(stdout, w) {
			t.Fatalf("output does not carry the note %q:\n%s", w, stdout)
		}
	}

	stdout, err = run(t, overrideArgs(t, "registry-external.json", "--json")...)
	if err != nil {
		t.Fatalf("check --json error = %v, want nil\n%s", err, stdout)
	}
	var doc struct {
		OK         bool     `json:"ok"`
		Notices    []string `json:"notices"`
		Violations []struct {
			Code string `json:"code"`
		} `json:"violations"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, stdout)
	}
	if !doc.OK {
		t.Fatalf("report says not ok on a fully mapped external fact:\n%s", stdout)
	}
	for _, w := range want {
		found := false
		for _, notice := range doc.Notices {
			if strings.Contains(notice, w) {
				found = true
			}
		}
		if !found {
			t.Fatalf("notices = %v, want one containing %q", doc.Notices, w)
		}
	}
}

// TestCheckFailsWhenAnOverrideStopsResolving is R13.6 through the command: the same
// estate with decision_seq dropped from the row's declared columns stops resolving
// the seq substitution, so check returns the non-conformance error and names the
// row, the field and the column in event.envelope-override-invalid.
func TestCheckFailsWhenAnOverrideStopsResolving(t *testing.T) {
	stdout, err := run(t, overrideArgs(t, "registry-break.json", "--json")...)
	if err != errNotConformant {
		t.Fatalf("check error = %v, want errNotConformant (exit 1)\n%s", err, stdout)
	}
	var doc struct {
		OK         bool `json:"ok"`
		Violations []struct {
			Code    string `json:"code"`
			Rule    string `json:"rule"`
			Row     string `json:"row"`
			Subject string `json:"subject"`
			Detail  string `json:"detail"`
			Fix     string `json:"fix"`
		} `json:"violations"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, stdout)
	}
	if doc.OK {
		t.Fatalf("report says ok with a mapping that does not resolve:\n%s", stdout)
	}
	found := 0
	for _, v := range doc.Violations {
		if v.Code != "event.envelope-override-invalid" {
			t.Fatalf("finding = %s, want the broken mapping to be the reason it fails", v.Code)
		}
		found++
		if v.Row != "rec1_fills" || v.Subject != "seq" {
			t.Fatalf("finding names row %q subject %q, want rec1_fills / seq", v.Row, v.Subject)
		}
		for _, w := range []string{"decision_seq", "no source of the row declares"} {
			if !strings.Contains(v.Detail, w) {
				t.Fatalf("detail = %q, want it to contain %q", v.Detail, w)
			}
		}
		if !strings.Contains(v.Fix, "rows[\"rec1_fills\"].envelope_overrides.seq") {
			t.Fatalf("fix = %q, want it to name the mapping to fix", v.Fix)
		}
	}
	if found != 1 {
		t.Fatalf("the report carries event.envelope-override-invalid %d times, want exactly once:\n%s", found, stdout)
	}
}
