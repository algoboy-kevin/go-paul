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
			// The envelope is the project's own list and the shipped file carries it
			// as a commented example, so an unset key loads: the refusal is check's
			// (event.envelope-unset), and only a registry can raise it. See
			// TestLoadRulesAcceptsAnUnsetEnvelope below.
			name: "a status vocabulary nobody can assign",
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

// TestLoadRulesAcceptsAnUnsetEnvelope is R10's load-time half (S3): the envelope is
// the project's own list, so an unset key is readable — the shipped file carries it
// commented out and a repository with no fact home keeps that file as shipped. The
// state that cannot be checked is refused by the run that sees a registry
// (event.envelope-unset), never here, because only the registry says whether a fact
// home exists. Commenting the key out must not switch the rest of the block off.
func TestLoadRulesAcceptsAnUnsetEnvelope(t *testing.T) {
	cases := []struct {
		name string
		old  string
		new  string
	}{
		{
			name: "an explicitly empty list",
			old:  "required_envelope: [ts_ns, mono_ns, seq, run_id, type, payload]",
			new:  "required_envelope: []",
		},
		{
			name: "the key commented out as the shipped file carries it",
			old:  "  required_envelope: [ts_ns, mono_ns, seq, run_id, type, payload]",
			new:  "  # required_envelope: [schema, run_id, seq, wall_ns, mono_ns]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.Replace(rulesFixture(t), tc.old, tc.new, 1)
			if body == rulesFixture(t) {
				t.Fatalf("the case did not change the fixture: %q is not in it", tc.old)
			}
			rules, err := loadRulesText(t, body)
			if err != nil {
				t.Fatalf("LoadRules refused an unset events.required_envelope: %v (S3: the key is accepted unset and check refuses a fact home without one)", err)
			}
			if len(rules.Events.RequiredEnvelope) != 0 {
				t.Fatalf("required_envelope = %v, want none: nothing stated an envelope", rules.Events.RequiredEnvelope)
			}
			if !rules.Events.RequireDeclaredType || !rules.Events.RequireTypedPromotedColumns {
				t.Fatalf("the other events keys were switched off with the envelope: %+v", rules.Events)
			}
		})
	}
}

// TestLoadRulesReadsTheShippedEnvelopeAsUnset is the file this repository ships: its
// events.required_envelope is an illustration, so the loader must report no envelope
// rather than the example's columns. An example that parsed would be paul imposing
// exactly the default envelope R10 says it must not, and go-paul's own estate would
// carry a list no recorder of its ever wrote (R10, S3).
func TestLoadRulesReadsTheShippedEnvelopeAsUnset(t *testing.T) {
	path := filepath.Join("..", "..", ".paul", "rules.yaml")
	rules, err := LoadRules(path)
	if err != nil {
		t.Fatalf("LoadRules(%s) error = %v, want the shipped rule set to load", path, err)
	}
	if len(rules.Events.RequiredEnvelope) != 0 {
		t.Fatalf("the shipped rule set states required_envelope = %v, want it unset: the example is commented out and paul imposes no envelope", rules.Events.RequiredEnvelope)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !strings.Contains(string(data), "#   required_envelope: [schema, run_id, seq, wall_ns, mono_ns]") {
		t.Fatalf("%s carries no commented example line: the file must show what a project's own envelope looks like", path)
	}
}
