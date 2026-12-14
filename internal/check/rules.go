// Package check is paul's conformance checker: the read-only gate that compares
// the committed registry against the source tree, the exposition, the rule set
// and the event schema, and turns the comparison into a verdict.
//
// It writes nothing and fixes nothing. Every finding names the row (or the
// schema field) it is about, the rule that failed and the fix a reader would
// make, because a gate that prints only a count is a gate somebody disables.
//
// The policy it enforces is data: every threshold comes from .paul/rules.yaml,
// and a rule key paul does not know is an error rather than a rule that silently
// does nothing (S2).
package check

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// RulesVersion is the only rules-file version this checker reads. It changes when
// a rules file that was valid under the old reader would be misread under the new
// one, not when a key is added.
const RulesVersion = 1

// Ratchet modes. new_only is what makes an existing estate adoptable: a
// violation that predates the change does not fail the gate. strict fails every
// violation, so --diff has nothing left to grandfather.
const (
	RatchetStrict  = "strict"
	RatchetNewOnly = "new_only"
)

// Rules is .paul/rules.yaml: the policy half of the contract.
type Rules struct {
	Version int          `yaml:"version"`
	Naming  NamingRules  `yaml:"naming"`
	Tiers   TierRules    `yaml:"tiers"`
	Stores  StoreRules   `yaml:"stores"`
	Budget  BudgetRules  `yaml:"budget"`
	Events  EventRules   `yaml:"events"`
	Status  StatusRules  `yaml:"status"`
	Ratchet RatchetRules `yaml:"ratchet"`
}

// NamingRules is how a name says what it is. It deliberately carries no rule
// about units inside a label value: that rule was cut in v0.1.0 because it fired
// on legitimate labels such as window="5m".
type NamingRules struct {
	// CounterSuffix is what a counter's name ends in.
	CounterSuffix string `yaml:"counter_suffix"`

	// UnitSuffixes are the endings that name a unit. A metric that ends in one of
	// these has said what it measures without repeating it in a unit label.
	UnitSuffixes []string `yaml:"unit_suffixes"`

	// AllowDimensionless lets a name with no unit suffix and no declared unit be
	// read as a dimensionless measure (kappa, beta, sharpe) instead of an error.
	AllowDimensionless bool `yaml:"allow_dimensionless"`
}

// TierRules is the core-versus-strategy boundary.
type TierRules struct {
	// Levels names the tiers. There is no tier 3: the event store is a place, not
	// a layer.
	Levels map[int]string `yaml:"levels"`

	// ForbiddenDependencies are the tier relationships that may not exist. A row
	// in From may not depend on a row in On.
	ForbiddenDependencies []Dependency `yaml:"forbidden_dependencies"`

	// CoreForbiddenWords are the words a tier-0 name must never carry.
	CoreForbiddenWords []string `yaml:"core_forbidden_words"`
}

// Dependency is one forbidden tier direction.
type Dependency struct {
	From int `yaml:"from"`
	On   int `yaml:"on"`
}

// StoreRules is where a data point is allowed to live.
type StoreRules struct {
	Allowed []string `yaml:"allowed"`
}

// BudgetRules keeps cardinality bounded before a new symbol set runs, not after a
// dashboard falls over.
type BudgetRules struct {
	// MaxLabelsPerFamily bounds the label set of one family.
	MaxLabelsPerFamily int `yaml:"max_labels_per_family"`

	// MaxSeriesPerFamily bounds the series of one family. It is checked against
	// the authored cardinality bound (before a run) and against the observed count
	// (after one).
	MaxSeriesPerFamily int `yaml:"max_series_per_family"`

	// ForbidUnboundedLabels are label names whose value set is unbounded: never a
	// Prometheus label.
	ForbidUnboundedLabels []string `yaml:"forbid_unbounded_labels"`
}

// EventRules is the one envelope every event carries.
type EventRules struct {
	RequiredEnvelope []string `yaml:"required_envelope"`

	// RequireDeclaredType makes a type the event schema uses but the registry does
	// not declare a failure (R7.2).
	RequireDeclaredType bool `yaml:"require_declared_type"`

	// RequireTypedPromotedColumns makes a promoted column without a Parquet type a
	// failure: a name alone cannot make a tape self-verifying (R7.3).
	RequireTypedPromotedColumns bool `yaml:"require_typed_promoted_columns"`
}

// StatusRules is the authored vocabulary of intent.
type StatusRules struct {
	Allowed []string `yaml:"allowed"`
}

// RatchetRules is how much a change is allowed to be judged by.
type RatchetRules struct {
	// Mode is strict or new_only.
	Mode string `yaml:"mode"`

	// FailOnDeadDelta makes the dead count a one-way ratchet: it may fall, never
	// grow, even in new_only mode where the rows themselves are grandfathered.
	FailOnDeadDelta bool `yaml:"fail_on_dead_delta"`
}

// LoadRules reads the rule set.
//
// An unknown key is an error, not a warning: a rule that silently does nothing is
// worse than no rule, because it is a policy a reader believes is enforced. The
// decoder refuses unknown fields, and validate refuses values the checker could
// not act on.
func LoadRules(path string) (Rules, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Rules{}, fmt.Errorf("rules: %w (pass --rules with the path of .paul/rules.yaml)", err)
	}
	var r Rules
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&r); err != nil {
		return Rules{}, fmt.Errorf("rules: %s: %w (a key the schema does not name is an error, not a warning -- S2)", path, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return Rules{}, fmt.Errorf("rules: %s: more than one YAML document: paul reads exactly one rule set", path)
	}
	if err := r.validate(); err != nil {
		return Rules{}, fmt.Errorf("rules: %s: %w", path, err)
	}
	return r, nil
}

// validate refuses a rule set the checker could not act on. Every message names
// the key and the fix, the same standard the findings are held to.
func (r Rules) validate() error {
	if r.Version != RulesVersion {
		return fmt.Errorf("version is %d, this paul reads %d", r.Version, RulesVersion)
	}
	if r.Ratchet.Mode != RatchetStrict && r.Ratchet.Mode != RatchetNewOnly {
		return fmt.Errorf("ratchet.mode is %q, want %q (fail every violation) or %q (fail only what a change introduces)",
			r.Ratchet.Mode, RatchetStrict, RatchetNewOnly)
	}
	for _, level := range []int{0, 1, 2} {
		if strings.TrimSpace(r.Tiers.Levels[level]) == "" {
			return fmt.Errorf("tiers.levels has no name for level %d: a tier is 0 core, 1 portfolio or 2 strategy", level)
		}
	}
	for _, dep := range r.Tiers.ForbiddenDependencies {
		if _, ok := r.Tiers.Levels[dep.From]; !ok {
			return fmt.Errorf("tiers.forbidden_dependencies names from: %d, which is not a level in tiers.levels", dep.From)
		}
		if _, ok := r.Tiers.Levels[dep.On]; !ok {
			return fmt.Errorf("tiers.forbidden_dependencies names on: %d, which is not a level in tiers.levels", dep.On)
		}
	}
	if r.Naming.CounterSuffix == "" {
		return errors.New("naming.counter_suffix is empty: a counter ends in _total so a reader knows it only grows")
	}
	if len(r.Stores.Allowed) == 0 {
		return errors.New("stores.allowed is empty: name at least prometheus")
	}
	if len(r.Status.Allowed) == 0 {
		return errors.New("status.allowed is empty: name the values a row may carry, such as active and idle")
	}
	if len(r.Events.RequiredEnvelope) == 0 {
		return errors.New("events.required_envelope is empty: an event nobody can join has no timestamp, type or payload")
	}
	if r.Budget.MaxLabelsPerFamily <= 0 {
		return fmt.Errorf("budget.max_labels_per_family is %d: a budget of zero would fail every family, and a missing budget cannot be told from a zero one", r.Budget.MaxLabelsPerFamily)
	}
	if r.Budget.MaxSeriesPerFamily <= 0 {
		return fmt.Errorf("budget.max_series_per_family is %d: a budget of zero would fail every family, and a missing budget cannot be told from a zero one", r.Budget.MaxSeriesPerFamily)
	}
	return nil
}

// StoreAllowed reports whether a row may live in store.
func (r Rules) StoreAllowed(store string) bool {
	for _, allowed := range r.Stores.Allowed {
		if allowed == store {
			return true
		}
	}
	return false
}

// StatusAllowed reports whether status is in the authored vocabulary.
func (r Rules) StatusAllowed(status string) bool {
	for _, allowed := range r.Status.Allowed {
		if allowed == status {
			return true
		}
	}
	return false
}

// UnitSuffix returns the unit suffix a name ends in, if any.
func (r Rules) UnitSuffix(name string) (string, bool) {
	for _, suffix := range r.Naming.UnitSuffixes {
		if suffix != "" && strings.HasSuffix(name, suffix) {
			return suffix, true
		}
	}
	return "", false
}

// ForbiddenWordsIn returns the core-forbidden words a name contains, in rule
// order. Contains, not a word-boundary match: mm_gms_shadow_picks_total carries
// the strategy in the middle of the name, where a boundary match would miss it.
func (r Rules) ForbiddenWordsIn(name string) []string {
	var found []string
	for _, word := range r.Tiers.CoreForbiddenWords {
		if word != "" && strings.Contains(name, word) {
			found = append(found, word)
		}
	}
	return found
}

// ForbidsDependency reports whether a row in tier from may not depend on a row in
// tier on.
func (r Rules) ForbidsDependency(from, on int) bool {
	for _, dep := range r.Tiers.ForbiddenDependencies {
		if dep.From == from && dep.On == on {
			return true
		}
	}
	return false
}

// UnboundedLabel reports whether a label name has an unbounded value set.
func (r Rules) UnboundedLabel(label string) bool {
	for _, forbidden := range r.Budget.ForbidUnboundedLabels {
		if forbidden == label {
			return true
		}
	}
	return false
}
