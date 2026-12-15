package check

import (
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// envelopeOverrideFixture runs check over one of the envelope-override fixtures:
// the facts an external connector writes, judged against a rule set that maps the
// envelope fields it does not carry (R13, S3).
func envelopeOverrideFixture(t *testing.T, registryName, rulesName string) Report {
	t.Helper()
	dir := filepath.Join("..", "..", "testdata", "check", "envelope-overrides")
	reg, err := registry.Load(filepath.Join(dir, registryName))
	if err != nil {
		t.Fatalf("load the registry fixture %s: %v", registryName, err)
	}
	rules, err := LoadRules(filepath.Join(dir, rulesName))
	if err != nil {
		t.Fatalf("load the rule set fixture %s: %v", rulesName, err)
	}
	return runFixture(t, reg, rules, nil)
}

// overrideFindings returns just the override findings of a report, so a case that
// is about a mapping is not disturbed by whatever else the estate breaks.
func overrideFindings(report Report) []Violation {
	var out []Violation
	for _, v := range report.Failing() {
		if v.Code == CodeEnvelopeOverrideInvalid {
			out = append(out, v)
		}
	}
	return out
}

// TestExternalFactSatisfiesTheEnvelopeThroughItsMapping is R13.4 and R13.5: an
// external fact row whose five missing envelope fields are all mapped passes the
// envelope judgement, and every applied mapping is a notice naming the row, the
// field and what satisfied it — never a silent pass.
func TestExternalFactSatisfiesTheEnvelopeThroughItsMapping(t *testing.T) {
	report := envelopeOverrideFixture(t, "registry-external.json", "rules.yaml")

	for _, v := range report.Failing() {
		if v.Code == CodeEnvelopeField || v.Code == CodeEnvelopeOverrideInvalid {
			t.Fatalf("finding = %s, want none: every missing field of an external row is mapped\n", v.String())
		}
	}
	if !report.OK() {
		t.Fatalf("report = %v, want a pass: the mapping resolves every field", report.Failing())
	}
	for _, want := range []string{
		"rec1_fills: wall_ns <- ts_ns",
		`rec1_fills: schema = "rec1.fills.v1"`,
		"rec1_fills: mono_ns waived: the venue stamps no monotonic clock",
		"rec1_fills: seq <- decision_seq",
		"rec1_fills: run_id <- session_id",
	} {
		if !containsNotice(report, want) {
			t.Fatalf("notices %q do not mention %q: an applied override is never silent (R13.5)", report.Notices, want)
		}
	}
}

// TestExternalFactOverrideStopsResolvingWhenItsColumnGoes is R13.6, the deliberate
// break: the same fixture with decision_seq dropped from the row's declared
// columns stops resolving the seq substitution, so the field re-fails instead of
// being skipped.
func TestExternalFactOverrideStopsResolvingWhenItsColumnGoes(t *testing.T) {
	report := envelopeOverrideFixture(t, "registry-break.json", "rules.yaml")

	found := overrideFindings(report)
	if len(found) != 1 {
		t.Fatalf("override findings = %v, want exactly one: the seq mapping no longer resolves", found)
	}
	v := found[0]
	if v.Row != "rec1_fills" || v.Subject != "seq" {
		t.Fatalf("finding = %s row %q subject %q, want row rec1_fills subject seq", v.Code, v.Row, v.Subject)
	}
	if !strings.Contains(v.Detail, `"decision_seq"`) || !strings.Contains(v.Detail, "no source of the row declares") {
		t.Fatalf("detail = %q, want it to name the column and say no source declares it", v.Detail)
	}
	if !strings.Contains(v.Rule, "rules.events.envelope_overrides") {
		t.Fatalf("rule = %q, want it to name the rule-set key", v.Rule)
	}
	for _, v := range report.Failing() {
		if v.Code == CodeEnvelopeField {
			t.Fatalf("finding = %s: a broken mapping leaves its own finding, not the field's", v.String())
		}
	}
	if containsNotice(report, "rec1_fills: seq <- decision_seq") {
		t.Fatalf("notices %q claim the seq mapping applied, and it did not resolve", report.Notices)
	}
}

// TestEnvelopeOverrideRefusesWhatItCannotVerify is R13.2 and R13.3: every mapping
// that cannot be verified is event.envelope-override-invalid, naming row, field
// and reason, and none of them quietly passes a field.
func TestEnvelopeOverrideRefusesWhatItCannotVerify(t *testing.T) {
	tests := []struct {
		name     string
		rules    string
		registry string
		// want maps the row to the fields that must be named.
		want map[string][]string
		// reason is a substring the detail of every finding must carry.
		reason string
	}{
		{
			name: "a row the registry does not declare", rules: "rules-unknown-row.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fillz": {"wall_ns"}},
			reason: "which this registry does not declare",
		},
		{
			name: "a row that is not external", rules: "rules.yaml", registry: "registry-non-external.json",
			want: map[string][]string{"rec1_fills": {
				"mono_ns", "run_id", "schema", "seq", "wall_ns",
			}},
			reason: "not an external fact row",
		},
		{
			name: "a field outside the envelope", rules: "rules-unknown-field.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fills": {"payload"}},
			reason: "not in this project's events.required_envelope",
		},
		{
			name: "a column no source declares", rules: "rules-unknown-column.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fills": {"wall_ns"}},
			reason: "no source of the row declares that column",
		},
		{
			name: "one column mapped twice", rules: "rules-duplicate-column.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fills": {"wall_ns"}},
			reason: "one column cannot satisfy two envelope fields",
		},
		{
			name: "a waiver with no reason", rules: "rules-empty-waiver.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fills": {"mono_ns"}},
			reason: "carries a non-empty string",
		},
		{
			name: "a value of another shape", rules: "rules-other-shape.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fills": {"schema"}},
			reason: "is not a scalar or a one-key mapping",
		},
		{
			name: "a key with no value", rules: "rules-empty-mapping.yaml", registry: "registry-external.json",
			want:   map[string][]string{"rec1_fills": {"wall_ns"}},
			reason: "is empty, and a mapping is",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := envelopeOverrideFixture(t, test.registry, test.rules)
			found := overrideFindings(report)
			got := map[string][]string{}
			for _, v := range found {
				got[v.Row] = append(got[v.Row], v.Subject)
				if !strings.Contains(v.Detail, test.reason) {
					t.Fatalf("detail = %q, want it to contain %q", v.Detail, test.reason)
				}
				if !strings.Contains(v.Rule, "R13.") || !strings.Contains(v.Rule, "rules.events.envelope_overrides") {
					t.Fatalf("rule = %q, want it to name the requirement and the rule-set key", v.Rule)
				}
				if v.Fix == "" {
					t.Fatalf("finding = %s carries no fix: every finding names the fix a reader would make", v.String())
				}
			}
			if len(got) != len(test.want) {
				t.Fatalf("override findings = %v, want rows %v", found, test.want)
			}
			for row, fields := range test.want {
				if len(got[row]) != len(fields) {
					t.Fatalf("rows[%q] findings = %v, want fields %v", row, got[row], fields)
				}
				for i, field := range fields {
					if got[row][i] != field {
						t.Fatalf("rows[%q] findings = %v, want fields %v", row, got[row], fields)
					}
				}
			}
			if report.OK() {
				t.Fatalf("report says pass with an unverifiable mapping: %v", found)
			}
		})
	}
}

// TestEnvelopeOverrideOnANonExternalRowKeepsTheEnvelopeFinding pins R13.4's other
// half: a row that is not external is judged exactly as R7.1 judges it, so the
// five missing fields still fail while the five refused overrides are reported
// beside them. The exemption is a declaration, never a hole in the envelope.
func TestEnvelopeOverrideOnANonExternalRowKeepsTheEnvelopeFinding(t *testing.T) {
	report := envelopeOverrideFixture(t, "registry-non-external.json", "rules.yaml")

	missing := map[string]bool{}
	for _, v := range report.Failing() {
		if v.Code == CodeEnvelopeField && v.Row == "rec1_fills" {
			missing[v.Subject] = true
		}
	}
	for _, field := range []string{"mono_ns", "run_id", "schema", "seq", "wall_ns"} {
		if !missing[field] {
			t.Fatalf("envelope findings = %v, want one for %q: R7.1 is untouched for a row that is not external", missing, field)
		}
	}
	if len(overrideFindings(report)) != 5 {
		t.Fatalf("override findings = %v, want one per mapped field", overrideFindings(report))
	}
}

// TestEnvelopeOverrideDecodesStrictly is R13.2 at the decoder: a mapping is
// exactly a column name, {constant: "…"} or {waived: "…"}, and a value of any
// other shape is recorded as a problem the checker reports rather than decoded
// into a zero value that would pass a field.
func TestEnvelopeOverrideDecodesStrictly(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		column   string
		constant string
		waived   string
		problem  string
		// bare is true when the value decodes to nothing at all: a key with no
		// value never reaches UnmarshalYAML, so it carries no form and no problem
		// and the checker is what refuses it.
		bare bool
	}{
		{name: "a bare column", value: "ts_ns", column: "ts_ns"},
		{name: "a constant", value: `{constant: "rec1.fills.v1"}`, constant: "rec1.fills.v1"},
		{name: "a waiver", value: `{waived: "the venue stamps no monotonic clock"}`, waived: "the venue stamps no monotonic clock"},
		{name: "two forms at once", value: `{constant: "a", waived: "b"}`, problem: "states both constant and waived"},
		{name: "an unknown key", value: `{value: "a"}`, problem: `states the key "value"`},
		{name: "an empty key set", value: `{}`, problem: "is an empty mapping"},
		{name: "a non-string constant", value: `{constant: 5}`, problem: "states constant as"},
		{name: "an empty waiver", value: `{waived: ""}`, problem: "states waived as"},
		{name: "a list", value: `[ts_ns]`, problem: "is not a scalar or a one-key mapping"},
		{name: "a number", value: `12`, problem: `is the value "12"`},
		{name: "an empty scalar", value: `""`, problem: "is empty"},
		{name: "a null", value: ``, bare: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var mappings map[string]Override
			body := "wall_ns: " + test.value
			if err := yaml.Unmarshal([]byte(body), &mappings); err != nil {
				t.Fatalf("decode %q: %v", body, err)
			}
			got := mappings["wall_ns"]
			if test.bare {
				if got.stated() {
					t.Fatalf("override = %+v, want a value that states nothing", got)
				}
				return
			}
			if test.problem != "" {
				if !strings.Contains(got.Problem, test.problem) {
					t.Fatalf("problem = %q, want it to contain %q", got.Problem, test.problem)
				}
				if got.Column != "" || got.Constant != "" || got.Waived != "" {
					t.Fatalf("override = %+v, want an unusable mapping to carry no form", got)
				}
				return
			}
			if got.Problem != "" {
				t.Fatalf("problem = %q, want the mapping to decode", got.Problem)
			}
			if got.Column != test.column || got.Constant != test.constant || got.Waived != test.waived {
				t.Fatalf("override = %+v, want column %q constant %q waived %q", got, test.column, test.constant, test.waived)
			}
		})
	}
}

// TestRulesWithoutOverridesStateNone is the absent half of R13.2: the key is
// optional, so a rule set that does not name it loads with no overrides and judges
// every fact row exactly as R7.1 does.
func TestRulesWithoutOverridesStateNone(t *testing.T) {
	rules := baseRules(t)
	if len(rules.Events.EnvelopeOverrides) != 0 {
		t.Fatalf("envelope_overrides = %v, want none: the fixture states no overrides", rules.Events.EnvelopeOverrides)
	}

	reg := baseRegistry()
	row := reg.Rows["job_runs"]
	row.Sources[0].Columns = columnsExcept("seq")
	reg.Rows["job_runs"] = row

	report := runFixture(t, reg, rules, nil)
	if got := envelopeFindings(report); len(got) != 1 || got[0].Subject != "seq" {
		t.Fatalf("envelope findings = %v, want exactly one for seq", got)
	}
}
