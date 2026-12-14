package check

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLoadRulesReadsTheCommittedRuleSet reads the rule set the repository ships.
// The checker is only as strict as this file, so the values a criterion depends on
// are asserted here rather than assumed.
func TestLoadRulesReadsTheCommittedRuleSet(t *testing.T) {
	rules := committedRules(t)

	if got, want := rules.Budget.MaxSeriesPerFamily, 90; got != want {
		t.Errorf("budget.max_series_per_family = %d, want %d", got, want)
	}
	if got, want := rules.Budget.MaxLabelsPerFamily, 5; got != want {
		t.Errorf("budget.max_labels_per_family = %d, want %d", got, want)
	}
	if got, want := rules.Ratchet.Mode, RatchetNewOnly; got != want {
		t.Errorf("ratchet.mode = %q, want %q", got, want)
	}
	if !rules.Ratchet.FailOnDeadDelta {
		t.Error("ratchet.fail_on_dead_delta = false, want true: dead rows are a one-way ratchet")
	}
	if !rules.Naming.AllowDimensionless {
		t.Error("naming.allow_dimensionless = false, want true: kappa and beta are legitimately dimensionless")
	}
	if got, want := rules.Tiers.Levels[0], "core"; got != want {
		t.Errorf("tiers.levels[0] = %q, want %q", got, want)
	}
	if !rules.ForbidsDependency(0, 2) {
		t.Error("tiers.forbidden_dependencies does not forbid 0 on 2, which is the core-versus-strategy rule")
	}
	if got := rules.Events.RequiredEnvelope; len(got) != 8 {
		t.Errorf("events.required_envelope = %v, want the eight envelope fields", got)
	}
	for _, field := range []string{"ts_ns", "mono_ns", "seq", "run_id", "type", "venue", "symbol", "payload"} {
		found := false
		for _, declared := range rules.Events.RequiredEnvelope {
			if declared == field {
				found = true
			}
		}
		if !found {
			t.Errorf("events.required_envelope is missing %s", field)
		}
	}
}

// TestUnknownRulesKeyFailsToLoad is S2's verification: a rule paul does not know
// is an error, not a warning, because a rule that silently does nothing is a policy
// a reader believes is enforced.
func TestUnknownRulesKeyFailsToLoad(t *testing.T) {
	_, err := LoadRules(filepath.Join("..", "..", "testdata", "check", "rules", "unknown-key.yaml"))
	if err == nil {
		t.Fatal("LoadRules() error = nil, want a refusal for the unknown key naming.unit_in_label")
	}
	if !strings.Contains(err.Error(), "unit_in_label") {
		t.Fatalf("LoadRules() error = %v, want it to name the unknown key", err)
	}
	if !strings.Contains(err.Error(), "unknown-key.yaml") {
		t.Fatalf("LoadRules() error = %v, want it to name the file", err)
	}
}

// TestRulesFixtures is the table S2 names: a rules fixture per violation, and the
// key the refusal must name.
func TestRulesFixtures(t *testing.T) {
	cases := []struct {
		name    string
		fixture string
		want    string
	}{
		{name: "a valid rule set loads", fixture: "valid.yaml", want: ""},
		{name: "an unknown key fails", fixture: "unknown-key.yaml", want: "unit_in_label"},
		{name: "a missing threshold fails", fixture: "missing-budget.yaml", want: "max_labels_per_family"},
		{name: "an unknown ratchet mode fails", fixture: "bad-mode.yaml", want: "sometimes"},
		{name: "a wrong version fails", fixture: "wrong-version.yaml", want: "version"},
		{name: "a dependency on a tier that does not exist fails", fixture: "bad-dependency.yaml", want: "on: 3"},
		{name: "a missing tier level fails", fixture: "missing-level.yaml", want: "level 2"},
		{name: "dimensionless off is allowed", fixture: "dimensionless-off.yaml", want: ""},
		{name: "strict is allowed", fixture: "strict.yaml", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := LoadRules(filepath.Join("..", "..", "testdata", "check", "rules", tc.fixture))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("LoadRules() error = %v, want nil", err)
				}
				if rules.Version != RulesVersion {
					t.Errorf("version = %d, want %d", rules.Version, RulesVersion)
				}
				return
			}
			if err == nil {
				t.Fatalf("LoadRules() error = nil, want a refusal naming %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadRules() error = %v, want it to name %q", err, tc.want)
			}
		})
	}
}

// TestRuleHelpers covers the small policy readers the checker is built from.
func TestRuleHelpers(t *testing.T) {
	rules := committedRules(t)

	if words := rules.ForbiddenWordsIn("mm_gms_shadow_picks_total"); len(words) == 0 || words[0] != "gms" {
		t.Errorf("ForbiddenWordsIn(mm_gms_shadow_picks_total) = %v, want it to find gms", words)
	}
	if words := rules.ForbiddenWordsIn("mm_nav_usd"); len(words) != 0 {
		t.Errorf("ForbiddenWordsIn(mm_nav_usd) = %v, want none", words)
	}
	if suffix, ok := rules.UnitSuffix("mm_nav_usd"); !ok || suffix != "_usd" {
		t.Errorf("UnitSuffix(mm_nav_usd) = %q, %v, want _usd", suffix, ok)
	}
	if _, ok := rules.UnitSuffix("kappa"); ok {
		t.Error("UnitSuffix(kappa) found a suffix, want none")
	}
	if !rules.UnboundedLabel("cloid") {
		t.Error("UnboundedLabel(cloid) = false, want true")
	}

	bounds := []struct {
		expr  string
		total int
		ok    bool
	}{
		{expr: "symbols(30) * sides(2) = 60", total: 60, ok: true},
		{expr: "venues(2) = 2", total: 2, ok: true},
		{expr: "60", total: 60, ok: true},
		{expr: "one per venue", ok: false},
		{expr: "", ok: false},
	}
	for _, tc := range bounds {
		total, ok := boundTotal(tc.expr)
		if ok != tc.ok || total != tc.total {
			t.Errorf("boundTotal(%q) = %d, %v, want %d, %v", tc.expr, total, ok, tc.total, tc.ok)
		}
	}
}
