package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// committedRules is the rule set the repository ships.
func committedRules(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", ".paul", "rules.yaml")
}

// TestLoadPolicyReadsTheCommittedRuleSet proves gen validates against the file the
// product ships, not a copy of it: the store list, the store whose name is its
// locator, the budget switch and the verdict list all come from there.
func TestLoadPolicyReadsTheCommittedRuleSet(t *testing.T) {
	policy, err := LoadPolicy(committedRules(t))
	if err != nil {
		t.Fatalf("LoadPolicy() error = %v, want nil", err)
	}
	wantStores := []string{"prometheus", "parquet", "postgres", "clickhouse", "kafka", "s3", "bigquery", "redis"}
	if strings.Join(policy.AllowedStores, ",") != strings.Join(wantStores, ",") {
		t.Fatalf("AllowedStores = %v, want %v", policy.AllowedStores, wantStores)
	}
	if strings.Join(policy.NameIsLocator, ",") != "prometheus" {
		t.Fatalf("NameIsLocator = %v, want [prometheus]", policy.NameIsLocator)
	}
	if !policy.EnforceBound {
		t.Fatal("EnforceBound = false, want budget.enforce_bound true")
	}
	if !policy.RequireVerdictAsOf {
		t.Fatal("RequireVerdictAsOf = false, want verdict.require_as_of true")
	}
	if strings.Join(policy.Verdicts, ",") != strings.Join(Verdicts(), ",") {
		t.Fatalf("Verdicts = %v, want the verdicts paul implements", policy.Verdicts)
	}
}

// writeRules puts a rule set in a temp file and loads it.
func writeRules(t *testing.T, body string) (Policy, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write rule set: %v", err)
	}
	return LoadPolicy(path)
}

const minimalRules = `version: 1
stores:
  allowed: [prometheus, postgres]
  name_is_locator: [prometheus]
verdict:
  allowed: [verified, declared, missing]
  require_as_of: true
budget:
  enforce_bound: true
`

// TestLoadPolicyRejectsAnUnknownKeyInsideABlockItReads keeps a typo from becoming a
// no-op: a misspelled rule must fail to load, not silently stop applying.
func TestLoadPolicyRejectsAnUnknownKeyInsideABlockItReads(t *testing.T) {
	body := `version: 1
stores:
  allowed: [prometheus]
  name_is_lokator: [prometheus]
verdict:
  allowed: [verified, declared, missing]
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for the misspelled key")
	}
	if !strings.Contains(err.Error(), "name_is_lokator") {
		t.Fatalf("error = %q, want it to name the key", err)
	}
}

// TestLoadPolicyReadsDynamicNames is the allowlist half: gen needs the entries the
// file declares, with the path in the producer's own forward-slash form.
func TestLoadPolicyReadsDynamicNames(t *testing.T) {
	body := minimalRules + `naming:
  dynamic_names:
    - {file: metrics/operations.go, line: 45, family: mm_exposure_usd, why: "built from a table of names"}
    - {file: ./signals/metrics.go, line: 22, family: mm_sym_mid_px, why: "prefix plus a run-time suffix"}
`
	policy, err := writeRules(t, body)
	if err != nil {
		t.Fatalf("LoadPolicy() error = %v, want nil", err)
	}
	if len(policy.DynamicNames) != 2 {
		t.Fatalf("DynamicNames = %+v, want the two entries", policy.DynamicNames)
	}
	if got := policy.DynamicNames[0].Position(); got != "metrics/operations.go:45" {
		t.Fatalf("position = %q, want metrics/operations.go:45", got)
	}
	// One spelling of a path: a leading ./ must not make the entry unmatchable.
	if got := policy.DynamicNames[1].File; got != "signals/metrics.go" {
		t.Fatalf("file = %q, want signals/metrics.go", got)
	}
	if policy.DynamicNames[0].Why == "" {
		t.Fatal("why was dropped: the exemption must carry its justification")
	}
}

// TestLoadPolicyRefusesADynamicNameItCannotActOn covers the four ways an entry is
// unusable, each with the fix in the message: an entry paul cannot act on is one an
// operator will leave in the file forever.
func TestLoadPolicyRefusesADynamicNameItCannotActOn(t *testing.T) {
	tests := []struct {
		name  string
		entry string
		want  []string
	}{
		{
			name:  "no file",
			entry: `{line: 45, family: mm_exposure_usd, why: "table of names"}`,
			want:  []string{"naming.dynamic_names[0]", "file is empty", "relative to the tree"},
		},
		{
			name:  "absolute file",
			entry: `{file: /Users/kevin/metrics.go, line: 45, family: mm_exposure_usd, why: "table"}`,
			want:  []string{"file is absolute", "relative to the tree paul reads"},
		},
		{
			name:  "file outside the tree",
			entry: `{file: ../other/metrics.go, line: 45, family: mm_exposure_usd, why: "table"}`,
			want:  []string{"leaves the tree"},
		},
		{
			name:  "no line",
			entry: `{file: metrics.go, family: mm_exposure_usd, why: "table"}`,
			want:  []string{"line is 0", "1-based line"},
		},
		{
			name:  "no family",
			entry: `{file: metrics.go, line: 45, why: "table"}`,
			want:  []string{"family is empty", "mm_exposure_usd"},
		},
		{
			name:  "not a metric name",
			entry: `{file: metrics.go, line: 45, family: "mm exposure usd", why: "table"}`,
			want:  []string{`"mm exposure usd" is not a metric name`},
		},
		{
			name:  "no why",
			entry: `{file: metrics.go, line: 45, family: mm_exposure_usd}`,
			want:  []string{"why is empty", "nobody can review"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := minimalRules + "naming:\n  dynamic_names:\n    - " + test.entry + "\n"
			_, err := writeRules(t, body)
			if err == nil {
				t.Fatal("LoadPolicy() error = nil, want a refusal")
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

// TestLoadPolicyRefusesTheSameFamilyTwiceAtOnePosition keeps one exemption from
// being read as two rows: the same family twice at one line is a copy-paste, and two
// rows for one family is a registry nobody can key.
func TestLoadPolicyRefusesTheSameFamilyTwiceAtOnePosition(t *testing.T) {
	body := minimalRules + `naming:
  dynamic_names:
    - {file: metrics.go, line: 45, family: mm_exposure_usd, why: "table"}
    - {file: ./metrics.go, line: 45, family: mm_exposure_usd, why: "table again"}
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for the duplicated family")
	}
	if !strings.Contains(err.Error(), "already lists this family at this position") {
		t.Fatalf("error = %q, want it to name the duplicate", err)
	}
}

// TestLoadPolicyRefusesAnUnknownKeyInsideDynamicNames applies the rule-set rule to
// the new block: a misspelled entry key must fail, not silently drop the entry.
func TestLoadPolicyRefusesAnUnknownKeyInsideDynamicNames(t *testing.T) {
	body := minimalRules + `naming:
  dynamic_names:
    - {file: metrics.go, line: 45, famly: mm_exposure_usd, why: "table"}
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for the misspelled entry key")
	}
	if !strings.Contains(err.Error(), "famly") {
		t.Fatalf("error = %q, want it to name the key", err)
	}
}

// TestLoadPolicyRejectsAnUnknownTopLevelBlock keeps a rule set that grew a block
// by typo from being half-applied. The blocks the conformance checker owns are
// read opaquely here, so a typo inside one of those is that checker's refusal, not
// gen's; a block nobody named is refused here.
func TestLoadPolicyRejectsAnUnknownTopLevelBlock(t *testing.T) {
	body := minimalRules + `frobnicate:
  levels: [public]
`
	if _, err := writeRules(t, body); err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for the unknown block")
	} else if !strings.Contains(err.Error(), "frobnicate") {
		t.Fatalf("error = %q, want it to name the block", err)
	}
}

// TestLoadPolicyRejectsAnEmptyStoreList refuses a rule set that would validate no
// store at all, because then every source is silently acceptable.
func TestLoadPolicyRejectsAnEmptyStoreList(t *testing.T) {
	body := `version: 1
stores:
  allowed: []
verdict:
  allowed: [verified, declared, missing]
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for an empty store list")
	}
	if !strings.Contains(err.Error(), "stores.allowed") {
		t.Fatalf("error = %q, want it to name the key", err)
	}
}

// TestLoadPolicyRejectsAVerdictTheCodeDoesNotKnow keeps the file from promising a
// verdict paul cannot produce or read.
func TestLoadPolicyRejectsAVerdictTheCodeDoesNotKnow(t *testing.T) {
	body := `version: 1
stores:
  allowed: [prometheus]
verdict:
  allowed: [verified, absent]
  require_as_of: true
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for the unknown verdict")
	}
	for _, want := range []string{"verified, absent", "declared"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to mention %q", err, want)
		}
	}
}

// TestLoadPolicyRejectsAnUndatedVerdictRule keeps the file from promising less than
// the code delivers: paul always dates a verdict, so a rule set that switches the
// requirement off would be a file that lies about the model.
func TestLoadPolicyRejectsAnUndatedVerdictRule(t *testing.T) {
	body := `version: 1
stores:
  allowed: [prometheus]
verdict:
  allowed: [verified, declared, missing]
  require_as_of: false
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for verdict.require_as_of false")
	}
	if !strings.Contains(err.Error(), "require_as_of") {
		t.Fatalf("error = %q, want it to name the key", err)
	}
}

// TestLoadPolicyNamesTheFileAndTheKeyWhenItIsMissing keeps the first-run failure
// actionable.
func TestLoadPolicyNamesTheFileAndTheKeyWhenItIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.yaml")
	_, err := LoadPolicy(path)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil, want a refusal for a missing file")
	}
	if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "rules.yaml") {
		t.Fatalf("error = %q, want it to name the file", err)
	}
}

// TestLoadPolicyReadsDynamicLabelSets covers the two shapes a `labels:` value may
// take, and the third case that matters just as much: no labels key at all, which
// leaves the declaration's own list as the only statement of the set.
func TestLoadPolicyReadsDynamicLabelSets(t *testing.T) {
	body := minimalRules + `naming:
  dynamic_names:
    - {file: metrics/strategy.go, line: 106, family: mm_gms_spread_bps, labels: [symbol, venue], why: "the profile supplies the name at run time"}
    - {file: metrics/strategy.go, line: 106, family: mm_gms_edge_bps, labels: dynamic, why: "the profile appends its own label names"}
    - {file: metrics/operations.go, line: 45, family: mm_exposure_usd, why: "built from a table of names"}
`
	policy, err := writeRules(t, body)
	if err != nil {
		t.Fatalf("LoadPolicy() error = %v, want nil", err)
	}
	if len(policy.DynamicNames) != 3 {
		t.Fatalf("DynamicNames = %+v, want the three entries", policy.DynamicNames)
	}

	explicit := policy.DynamicNames[0].Labels
	if !explicit.Set || explicit.Dynamic {
		t.Fatalf("labels = %+v, want an explicit set", explicit)
	}
	// In order, not sorted: the author's order is the construction's order, and a
	// loader that reordered it would hide a set that disagrees with the code.
	if strings.Join(explicit.Names, ",") != "symbol,venue" {
		t.Fatalf("labels = %v, want [symbol venue] in that order", explicit.Names)
	}

	deferred := policy.DynamicNames[1].Labels
	if !deferred.Set || !deferred.Deferred() {
		t.Fatalf("labels = %+v, want the deferred set", deferred)
	}
	if len(deferred.Names) != 0 {
		t.Fatalf("labels = %v, want no names beside the word dynamic: an entry that states both is ambiguous", deferred.Names)
	}

	absent := policy.DynamicNames[2].Labels
	if absent.Set || absent.Deferred() || len(absent.Names) != 0 {
		t.Fatalf("labels = %+v, want no statement at all", absent)
	}
}

// TestLoadPolicyRefusesAnAuthoredLabelListItCannotActOn holds an authored list to the
// rule a resolved literal list is held to: a repeated label is a family Prometheus
// cannot register, and the error names the label because that is what gets fixed.
func TestLoadPolicyRefusesAnAuthoredLabelListItCannotActOn(t *testing.T) {
	tests := []struct {
		name   string
		labels string
		want   []string
	}{
		{
			name:   "duplicate label",
			labels: `[venue, symbol, venue]`,
			want:   []string{`names the label "venue" twice`, "cannot register the descriptor"},
		},
		{
			name:   "empty label name",
			labels: `[symbol, ""]`,
			want:   []string{"empty label", "in order"},
		},
		{
			name:   "not a label name",
			labels: `[symbol, "venue side"]`,
			want:   []string{`"venue side"`, "which is not a label name"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			body := minimalRules + `naming:
  dynamic_names:
    - {file: metrics.go, line: 45, family: mm_exposure_usd, labels: ` + test.labels + `, why: "table"}
`
			_, err := writeRules(t, body)
			if err == nil {
				t.Fatalf("LoadPolicy() error = nil, want a refusal for labels: %s", test.labels)
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}

// TestLoadPolicyRefusesALabelsValueThatIsNeitherAListNorTheWord pins the guard that
// keeps a deferred set from being read as an empty one: a scalar that is not the
// word `dynamic` is a typo, not a statement.
func TestLoadPolicyRefusesALabelsValueThatIsNeitherAListNorTheWord(t *testing.T) {
	scalars := []string{`"dynamik"`, `123`, `true`}
	for _, value := range scalars {
		body := minimalRules + `naming:
  dynamic_names:
    - {file: metrics.go, line: 45, family: mm_exposure_usd, labels: ` + value + `, why: "table"}
`
		_, err := writeRules(t, body)
		if err == nil {
			t.Fatalf("LoadPolicy() error = nil for labels: %s, want a refusal", value)
		}
		if !strings.Contains(err.Error(), "labels:") {
			t.Fatalf("error = %q, want it to name the key for labels: %s", err, value)
		}
	}

	// A mapping is the third shape a YAML reader could accept by accident:
	// labels: {names: [...]} is not a statement this file makes.
	body := minimalRules + `naming:
  dynamic_names:
    - file: metrics.go
      line: 45
      family: mm_exposure_usd
      labels:
        names: [symbol]
      why: "table"
`
	_, err := writeRules(t, body)
	if err == nil {
		t.Fatal("LoadPolicy() error = nil for a labels mapping, want a refusal")
	}
	if !strings.Contains(err.Error(), "labels:") {
		t.Fatalf("error = %q, want it to name the key", err)
	}
}
