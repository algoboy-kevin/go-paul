package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rulesFixture reads the valid rule set every case starts from. A case edits one
// line of it and asserts the loader refuses the result naming the key, so a case
// that stops failing shows up as a one-line diff rather than a mystery.
func rulesFixture(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "check", "rules", "valid.yaml"))
	if err != nil {
		t.Fatalf("read the rules fixture: %v", err)
	}
	return string(data)
}

// loadRulesText writes body to a temporary file and loads it.
func loadRulesText(t *testing.T, body string) (Rules, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write rules: %v", err)
	}
	return LoadRules(path)
}

// TestLoadRulesRefusesWhatItCannotActOn is S2's verification: one fixture per
// violation, and every one of them names the key so a reader can fix it.
func TestLoadRulesRefusesWhatItCannotActOn(t *testing.T) {
	valid := rulesFixture(t)
	cases := []struct {
		name   string
		old    string
		new    string
		suffix string
		want   string
	}{
		{
			name: "an unknown key inside a block",
			old:  "  counter_suffix: _total",
			new:  "  counter_suffix: _total\n  counter_sufix: _total",
			want: "counter_sufix",
		},
		{
			name: "an unknown block",
			old:  "ratchet:",
			new:  "tiers:\n  levels: {0: core}\n\nratchet:",
			want: "tiers",
		},
		{
			name: "a level the model does not know",
			old:  "levels: [public, internal, experimental]",
			new:  "levels: [public, internal, experimental, secret]",
			want: `secret`,
		},
		{
			name: "a level the model knows left out",
			old:  "levels: [public, internal, experimental]",
			new:  "levels: [public, internal]",
			want: `does not name "experimental"`,
		},
		{
			name: "a forbidden dependency on a level that does not exist",
			old:  "{ from: public, on: experimental }",
			new:  "{ from: public, on: secret }",
			want: "secret",
		},
		{
			name: "a ratchet mode nobody implements",
			old:  "mode: new_only",
			new:  "mode: lax",
			want: "ratchet.mode",
		},
		{
			name: "no counter suffix",
			old:  "  counter_suffix: _total",
			new:  `  counter_suffix: ""`,
			want: "counter_suffix is empty",
		},
		{
			name: "no label budget",
			old:  "max_labels_per_family: 5",
			new:  "max_labels_per_family: 0",
			want: "budget.max_labels_per_family",
		},
		{
			name: "no series budget",
			old:  "max_series_per_family: 90",
			new:  "max_series_per_family: 0",
			want: "budget.max_series_per_family",
		},
		{
			name: "no envelope",
			old:  "required_envelope: [ts_ns, mono_ns, seq, run_id, type, payload]",
			new:  "required_envelope: []",
			want: "events.required_envelope is empty",
		},
		{
			name: "no status vocabulary",
			old:  "allowed: [active, idle, deprecated, proposed]",
			new:  "allowed: []",
			want: "status.allowed is empty",
		},
		{
			name: "a naming case style paul cannot decide",
			old:  `  case: ""`,
			new:  "  case: kebab_case",
			want: "naming.case",
		},
		{
			name: "a column case style paul cannot decide",
			old:  `  column_case: ""`,
			new:  "  column_case: SHOUTY",
			want: "naming.column_case",
		},
		{
			name: "a topic pattern that does not compile",
			old:  `  topic_pattern: ""`,
			new:  `  topic_pattern: "[a-z"`,
			want: "naming.topic_pattern",
		},
		{
			name: "a convention for a store the project does not list",
			old:  "  stores: {}",
			new:  "  stores:\n    dynamodb: {case: snake_case}",
			want: "naming.stores.dynamodb",
		},
		{
			name: "a store override that switches a rule off",
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {case: \"\"}",
			want: "naming.stores.postgres.case is empty",
		},
		{
			name: "a store override with no suffixes",
			old:  "  stores: {}",
			new:  "  stores:\n    prometheus: {unit_suffixes: []}",
			want: "naming.stores.prometheus.unit_suffixes is empty",
		},
		{
			name: "an empty counter suffix in a store block",
			old:  "  stores: {}\n",
			new:  "  stores:\n    prometheus: {counter_suffix: \"\"}\n",
			want: "naming.stores.prometheus.counter_suffix is empty",
		},
		{
			name: "no stores",
			old:  "allowed: [prometheus, parquet, postgres, clickhouse, kafka]",
			new:  "allowed: []",
			want: "stores.allowed is empty",
		},
		{
			name: "a verdict the code cannot produce",
			old:  "allowed: [verified, declared, missing]",
			new:  "allowed: [verified, declared]",
			want: "verdict.allowed",
		},
		{
			name: "an undated verdict allowed",
			old:  "require_as_of: true",
			new:  "require_as_of: false",
			want: "require_as_of",
		},
		{
			name:   "two documents",
			old:    "ratchet:",
			new:    "ratchet:",
			suffix: "\n---\nversion: 1\n",
			want:   "more than one YAML document",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(valid, tc.old, tc.new, 1) + tc.suffix
			if body == valid {
				t.Fatalf("the case did not change the fixture: %q is not in it", tc.old)
			}
			_, err := loadRulesText(t, body)
			if err == nil {
				t.Fatalf("LoadRules accepted a rule set it cannot act on; want an error naming %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("LoadRules error = %q, want it to name %q", err, tc.want)
			}
		})
	}
}

// TestLoadRulesAcceptsTheProductsOwnRuleSet is the other half of S2 in this
// repository: the checker must accept .paul/rules.yaml as committed, so a key the
// product ships without naming here is a bug in this loader rather than a policy
// nobody can load.
func TestLoadRulesAcceptsTheProductsOwnRuleSet(t *testing.T) {
	rules, err := LoadRules(filepath.Join("..", "..", ".paul", "rules.yaml"))
	if err != nil {
		t.Fatalf("LoadRules(.paul/rules.yaml) error = %v, want the product's own rule set to load", err)
	}
	if got, want := len(rules.Stability.Levels), len(rulesFixtureLevels(t)); got != want {
		t.Fatalf("stability.levels has %d entries, want %d", got, want)
	}
}

// rulesFixtureLevels is the level list the fixture names, read through the
// loader, so the assertion above cannot hard-code a domain into this file.
func rulesFixtureLevels(t *testing.T) []string {
	t.Helper()
	rules, err := loadRulesText(t, rulesFixture(t))
	if err != nil {
		t.Fatalf("load the fixture: %v", err)
	}
	return rules.Stability.Levels
}

// TestLoadRulesShipsNoForbiddenWordOfItsOwn is the DOC2 rule stated as a test: the
// defaults carry an empty list, so with no project configuration no name carries a
// forbidden word — and a name built out of three domains is not flagged.
func TestLoadRulesShipsNoForbiddenWordOfItsOwn(t *testing.T) {
	rules, err := loadRulesText(t, rulesFixture(t))
	if err != nil {
		t.Fatalf("load the fixture: %v", err)
	}
	if len(rules.Stability.ForbiddenWordsInPublicNames) != 0 {
		t.Fatalf("forbidden_words_in_public_names = %v, want it empty: paul ships no word of its own", rules.Stability.ForbiddenWordsInPublicNames)
	}
	for _, name := range []string{"tenant_symbol_device_ratio", "gms_shadow_picks_total"} {
		if words := rules.ForbiddenWordsIn(name); len(words) != 0 {
			t.Fatalf("ForbiddenWordsIn(%q) = %v, want none: an empty list forbids nothing", name, words)
		}
	}
}
