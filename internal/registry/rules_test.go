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
