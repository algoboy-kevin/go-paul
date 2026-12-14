package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// envelopeArgs is one check invocation against the envelope fixture estate: the
// registry copied from paul's own shipped rule set (envelope commented out), the
// committed schema, and never an exposition — these cases are about the rule set's
// envelope, not about absence.
func envelopeArgs(t *testing.T, registryFixture string, extra ...string) []string {
	t.Helper()
	root := repoRoot(t)
	args := []string{
		"check",
		"--root", filepath.Join(root, "testdata", "check", "estate", "tree"),
		"--registry", filepath.Join(root, "testdata", "check", "envelope", registryFixture),
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, "testdata", "check", "envelope", "rules-no-envelope.yaml"),
	}
	return append(args, extra...)
}

// TestCheckRefusesAnUnsetEnvelopeWhenTheEstateHasAFactHome is R10.1 through the
// command: a rule set copied from paul's shipped .paul/rules.yaml (envelope
// commented out) against an estate with a fact home fails with event.envelope-unset,
// naming the key, the example paul does not impose and both fixes, and the command
// returns the non-conformance error main turns into exit 1.
func TestCheckRefusesAnUnsetEnvelopeWhenTheEstateHasAFactHome(t *testing.T) {
	stdout, err := run(t, envelopeArgs(t, "registry-fact.json", "--json")...)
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
		t.Fatalf("report says ok with a fact home and no envelope:\n%s", stdout)
	}
	found := 0
	for _, v := range doc.Violations {
		if v.Code != "event.envelope-unset" {
			continue
		}
		found++
		// One finding for the estate, addressed to the key rather than to a row.
		if v.Row != "" {
			t.Fatalf("event.envelope-unset names row %q, want no row: the missing envelope is the rule set's", v.Row)
		}
		if v.Subject != "events.required_envelope" {
			t.Fatalf("event.envelope-unset subject = %q, want events.required_envelope", v.Subject)
		}
		if !strings.Contains(v.Rule, "rules.events.required_envelope") {
			t.Fatalf("rule = %q, want it to name the rule-set key", v.Rule)
		}
		// The detail names the key, the example the shipped file carries and says
		// paul does not impose it; the fix gives both ways to get the project's list.
		for _, want := range []string{"events.required_envelope", "[schema, run_id, seq, wall_ns, mono_ns]", "commented example", "fact row", "paul gen"} {
			if !strings.Contains(v.Detail, want) {
				t.Fatalf("detail = %q, want it to contain %q", v.Detail, want)
			}
		}
		for _, want := range []string{"recorder writes", "paul gen --evidence", "--envelope k1,k2"} {
			if !strings.Contains(v.Fix, want) {
				t.Fatalf("fix = %q, want it to contain %q", v.Fix, want)
			}
		}
	}
	if found != 1 {
		t.Fatalf("the report carries event.envelope-unset %d times, want exactly once:\n%s", found, stdout)
	}
}

// TestCheckPassesAnEstateWithNoFactHomeAndNoEnvelope is R10.5's check half, and the
// state go-paul's own repository is in: the rule set states no envelope, the estate
// declares no fact, so there is nothing to refuse and the command exits 0.
func TestCheckPassesAnEstateWithNoFactHomeAndNoEnvelope(t *testing.T) {
	stdout, err := run(t, envelopeArgs(t, "registry-series-only.json")...)
	if err != nil {
		t.Fatalf("check error = %v, want nil: an estate with no fact home keeps the shipped rule set\n%s", err, stdout)
	}
	if strings.Contains(stdout, "event.envelope") {
		t.Fatalf("output raises an envelope finding on an estate with no fact home:\n%s", stdout)
	}
	if !strings.Contains(stdout, "check: pass") {
		t.Fatalf("output is not a pass:\n%s", stdout)
	}
}
