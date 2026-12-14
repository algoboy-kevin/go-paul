package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// evArgs is one check invocation against an ev-ruled fact registry fixture: the
// registry, the committed schema and the rule fixture, and never an exposition —
// these cases are about the registry's own row summary, not about absence.
func evArgs(t *testing.T, fixture string, extra ...string) []string {
	t.Helper()
	root := repoRoot(t)
	args := []string{
		"check",
		"--root", filepath.Join(root, "testdata", "check", "estate", "tree"),
		"--registry", filepath.Join(root, "testdata", "check", "ev", fixture),
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, "testdata", "check", "rules", "valid.yaml"),
	}
	return append(args, extra...)
}

// TestCheckFailsAnEvEnumTheRowSummaryDisagreesWith is R12.4 and R12.5 through the
// command: a declared value the home counted no rows for and an observed value the
// row does not declare both fail the verdict, and the printed --json carries both
// codes, rows and subjects rather than a hand-written projection losing them.
func TestCheckFailsAnEvEnumTheRowSummaryDisagreesWith(t *testing.T) {
	stdout, err := run(t, evArgs(t, "registry-ev-observed.json", "--json")...)
	if err != errNotConformant {
		t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
	}
	// The document itself, not a selected field: a code the report carries but the
	// projection drops would be invisible to a CI step reading this output.
	for _, want := range []string{`"code": "event.ev-unobserved"`, `"code": "event.ev-undeclared"`} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("json report does not contain %s:\n%s", want, stdout)
		}
	}
	var doc struct {
		OK         bool `json:"ok"`
		Violations []struct {
			Code    string `json:"code"`
			Row     string `json:"row"`
			Subject string `json:"subject"`
		} `json:"violations"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, stdout)
	}
	if doc.OK {
		t.Fatalf("report says ok with an undeclared and an unobserved ev value:\n%s", stdout)
	}
	var got []string
	for _, v := range doc.Violations {
		got = append(got, v.Code+"|"+v.Row+"|"+v.Subject)
	}
	want := []string{"event.ev-unobserved|job_runs|result", "event.ev-undeclared|job_runs|dropped"}
	for _, w := range want {
		found := false
		for _, g := range got {
			if g == w {
				found = true
			}
		}
		if !found {
			t.Fatalf("violations = %v, want %s among them", got, w)
		}
	}
}

// TestCheckRaisesNoEvFindingWithoutARowCount is R12.7 through the command: the row
// declares the same enum, but no home recorded ev_observed, so no ev finding is
// raised — a home nobody counted proves nothing (R5.4).
func TestCheckRaisesNoEvFindingWithoutARowCount(t *testing.T) {
	stdout, err := run(t, evArgs(t, "registry-ev-uncounted.json")...)
	if err != nil {
		t.Fatalf("check error = %v, want nil\n%s", err, stdout)
	}
	if strings.Contains(stdout, "event.ev-") {
		t.Fatalf("output raises an ev finding where nobody counted rows:\n%s", stdout)
	}
	if !strings.Contains(stdout, "check: pass") {
		t.Fatalf("output is not a pass:\n%s", stdout)
	}
}
