package check

import (
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// noEnvelope is the base rule set with events.required_envelope carrying the example
// paul ships, commented out: a project that copied .paul/rules.yaml and chose
// nothing is exactly this (S3, R10).
func noEnvelope(t *testing.T) Rules {
	t.Helper()
	rules, err := loadRulesText(t, strings.Replace(rulesFixture(t),
		"  required_envelope: [ts_ns, mono_ns, seq, run_id, type, payload]",
		"  # required_envelope: [schema, run_id, seq, wall_ns, mono_ns]", 1))
	if err != nil {
		t.Fatalf("load the rule set with no envelope: %v (S3: the key is accepted unset)", err)
	}
	if len(rules.Events.RequiredEnvelope) != 0 {
		t.Fatalf("required_envelope = %v, want none: the fixture must state no envelope", rules.Events.RequiredEnvelope)
	}
	return rules
}

// envelopeFindings returns just the envelope findings of a report, so a case that is
// about the envelope is not disturbed by whatever else the estate breaks.
func envelopeFindings(report Report) []Violation {
	var out []Violation
	for _, v := range report.Failing() {
		if v.Code == CodeEnvelopeUnset || v.Code == CodeEnvelopeField {
			out = append(out, v)
		}
	}
	return out
}

// TestCheckRefusesAFactHomeWithNoEnvelope is R10.1: an estate with a fact row and no
// envelope fails with exactly one event.envelope-unset, addressed to the key, naming
// the shipped example and both fixes. One finding whatever the number of fact homes,
// because the fix is one edit of one file (S3).
func TestCheckRefusesAFactHomeWithNoEnvelope(t *testing.T) {
	cases := []struct {
		name string
		reg  func() registry.Registry
	}{
		{name: "one fact row", reg: baseRegistry},
		{
			name: "three fact rows in two stores",
			reg: func() registry.Registry {
				reg := baseRegistry()
				second := reg.Rows["job_runs"]
				second.Sources = append([]registry.Source(nil), second.Sources...)
				second.Sources[0].Store = "postgres"
				second.Sources[0].Locator = "jobs.job_runs"
				reg.Rows["job_retries"] = second
				reg.Rows["job_failures"] = reg.Rows["job_runs"]
				return reg
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := runFixture(t, tc.reg(), noEnvelope(t), nil)
			found := envelopeFindings(report)
			if len(found) != 1 {
				t.Fatalf("envelope findings = %v, want exactly one %s", found, CodeEnvelopeUnset)
			}
			v := found[0]
			if v.Code != CodeEnvelopeUnset {
				t.Fatalf("finding = %s, want %s", v.Code, CodeEnvelopeUnset)
			}
			if v.Row != "" {
				t.Fatalf("row = %q, want none: the missing envelope is the rule set's, not a row's", v.Row)
			}
			if v.Subject != "events.required_envelope" {
				t.Fatalf("subject = %q, want events.required_envelope", v.Subject)
			}
			if !strings.Contains(v.Rule, "rules.events.required_envelope") {
				t.Fatalf("rule = %q, want it to name the rule-set key", v.Rule)
			}
			for _, want := range []string{"events.required_envelope", "[schema, run_id, seq, wall_ns, mono_ns]", "commented example", "does not impose", "recorder writes", "paul gen"} {
				if !strings.Contains(v.Detail, want) {
					t.Fatalf("detail = %q, want it to contain %q", v.Detail, want)
				}
			}
			for _, want := range []string{"recorder writes", "paul gen --evidence", "--envelope k1,k2"} {
				if !strings.Contains(v.Fix, want) {
					t.Fatalf("fix = %q, want it to contain %q", v.Fix, want)
				}
			}
		})
	}
}

// TestCheckRaisesNoEnvelopeFindingWithoutAFactHome is R10.5's check half: an estate
// that declares no fact keeps the shipped rule set and gets no envelope finding, so
// go-paul's own zero-fact registry stays green.
func TestCheckRaisesNoEnvelopeFindingWithoutAFactHome(t *testing.T) {
	reg := baseRegistry()
	delete(reg.Rows, "job_runs")

	report := runFixture(t, reg, noEnvelope(t), nil)
	for _, v := range report.Violations {
		if v.Code == CodeEnvelopeUnset {
			t.Fatalf("finding = %s on an estate with no fact home: the shipped file is exactly right here", v.String())
		}
	}
	if !report.OK() {
		t.Fatalf("report = %v, want a pass: the base series row conforms", report.Failing())
	}
}

// TestCheckNamesTheProjectsOwnEnvelopeInAnEnvelopeFieldFinding is R10.6: with a list
// the project stated, a fact home missing one of its columns fails as
// event.envelope-field, and the detail names that list and the missing column — never
// a built-in envelope, which is the shape R10 exists to stop paul imposing.
func TestCheckNamesTheProjectsOwnEnvelopeInAnEnvelopeFieldFinding(t *testing.T) {
	rules := rulesEdited(t,
		"required_envelope: [ts_ns, mono_ns, seq, run_id, type, payload]",
		"required_envelope: [ts_ns, seq, wall_ns]")

	report := runFixture(t, baseRegistry(), rules, nil)
	found := envelopeFindings(report)
	if len(found) != 1 {
		t.Fatalf("envelope findings = %v, want exactly one %s", found, CodeEnvelopeField)
	}
	v := found[0]
	if v.Code != CodeEnvelopeField {
		t.Fatalf("finding = %s, want %s: a stated envelope is judged per column", v.Code, CodeEnvelopeField)
	}
	if v.Row != "job_runs" || v.Subject != "wall_ns" {
		t.Fatalf("finding = %s, want row job_runs and subject wall_ns", v.String())
	}
	if !strings.Contains(v.Detail, "[ts_ns, seq, wall_ns]") {
		t.Fatalf("detail = %q, want the project's declared list", v.Detail)
	}
	for _, builtin := range []string{"payload", "mono_ns", "run_id"} {
		if strings.Contains(v.Detail, builtin) {
			t.Fatalf("detail = %q names %q, a column the project's envelope does not: a built-in list is what R10 forbids", v.Detail, builtin)
		}
	}
	if !strings.Contains(v.Detail, "wall_ns") {
		t.Fatalf("detail = %q, want the missing column", v.Detail)
	}
}

// TestCheckAcceptsAFactHomeThatCarriesTheProjectsEnvelope is the other half of the
// rule: a project that states its own list and whose homes carry it passes, whatever
// the shipped example said (R10, S3).
func TestCheckAcceptsAFactHomeThatCarriesTheProjectsEnvelope(t *testing.T) {
	rules := rulesEdited(t,
		"required_envelope: [ts_ns, mono_ns, seq, run_id, type, payload]",
		"required_envelope: [ts_ns, seq, outcome]")

	report := runFixture(t, baseRegistry(), rules, nil)
	if found := envelopeFindings(report); len(found) != 0 {
		t.Fatalf("envelope findings = %v, want none: the home carries every column of the project's envelope", found)
	}
}
