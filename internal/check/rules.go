// Package check is paul's conformance checker: the read-only gate that compares
// the committed registry against the evidence, the rule set and the registry
// schema, and turns the comparison into a verdict.
//
// It writes nothing and fixes nothing. Every finding names the row (or the
// descriptor, or the column) it is about, the rule that failed and the fix a
// reader would make, because a gate that prints only a count is a gate somebody
// disables.
//
// Nothing in this package names a domain. Every word, every level and every
// threshold it enforces comes from .paul/rules.yaml; a rule that only makes sense
// for one industry belongs in that project's copy of the file, never here (DOC2,
// S2).
package check

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// RulesVersion is the only rule-set version this checker reads. It changes when a
// file that was valid under the old reader would be misread under the new one,
// not when a key is added.
const RulesVersion = 1

// Ratchet modes. new_only is what makes an existing estate adoptable: a violation
// that predates the change does not fail the gate. strict fails every violation,
// so --diff has nothing left to grandfather.
const (
	RatchetStrict  = "strict"
	RatchetNewOnly = "new_only"
)

// Rules is .paul/rules.yaml: the policy half of the contract.
type Rules struct {
	Version   int            `yaml:"version"`
	Naming    NamingRules    `yaml:"naming"`
	Stability StabilityRules `yaml:"stability"`
	Stores    StoreRules     `yaml:"stores"`
	Verdict   VerdictRules   `yaml:"verdict"`
	Budget    BudgetRules    `yaml:"budget"`
	Events    EventRules     `yaml:"events"`
	Status    StatusRules    `yaml:"status"`
	Ratchet   RatchetRules   `yaml:"ratchet"`

	// policy is the subset of this file the registry package validates a file
	// against, read through registry.LoadPolicy so the two halves of the product
	// cannot disagree about what an unknown store or an unimplemented verdict is.
	// It is unexported because it is derived: a caller edits the YAML, not this.
	policy registry.Policy
}

// NamingRules is how a name says what it is: a shared default, and under `stores`
// one block per store that overrides what that store's homes are held to.
//
// It deliberately carries no rule about units inside a label value: that rule was
// cut in v0.1.0 because it fired on legitimate labels such as window="5m".
type NamingRules struct {
	// CounterSuffix is what a counter's name ends in.
	CounterSuffix string `yaml:"counter_suffix"`

	// UnitSuffixes are the endings that name a unit. A name that ends in one has
	// said what it measures without repeating it in a unit label.
	UnitSuffixes []string `yaml:"unit_suffixes"`

	// AllowDimensionless lets a name with no unit suffix and no declared unit be
	// read as a dimensionless measure (a score, a share, a rate) instead of an
	// error.
	//
	// It is a rule switched OFF, so check prints a notice on every run while it is
	// true: the unit rule does not run for the measures it would otherwise fail,
	// and a reader who believes it runs is the reason the notice exists.
	AllowDimensionless bool `yaml:"allow_dimensionless"`

	// Case is the identifier convention for the name a store knows a data point
	// by: a series family, a table, a topic. Empty states no convention.
	Case string `yaml:"case"`

	// RequiredPrefix is what that identifier must start with: a namespace, a
	// subsystem, the word the project wants every name to carry.
	RequiredPrefix string `yaml:"required_prefix"`

	// ColumnCase is the identifier convention for a column name of a row-shaped
	// home. It is separate from Case because a column and a table are named by
	// different people and often in different styles.
	ColumnCase string `yaml:"column_case"`

	// RequireCreatedAt makes a home whose row shape declares no created_at column
	// a failure: a snapshot nobody can date cannot be told from a stale one.
	RequireCreatedAt bool `yaml:"require_created_at"`

	// RequirePartitionKey makes an object-store locator with no Hive-style
	// `key=value` segment a failure: a dataset read without its partition
	// dimensions is read as a prefix and slowly becomes wrong.
	RequirePartitionKey bool `yaml:"require_partition_key"`

	// TopicPattern is the regular expression a topic name must match. It exists
	// because a topic convention is not a case style: `order-events.v1` is
	// neither snake_case nor camelCase, and only the project knows the shape.
	TopicPattern string `yaml:"topic_pattern"`

	// Stores is the per-store half: each block inherits every value above and
	// overrides only the keys it states (S2). A store that inherits a rule its
	// homes cannot carry is not a mistake the store made, so only a stated key can
	// produce an inert-rule notice.
	Stores map[string]NamingOverride `yaml:"stores"`

	// DynamicNames are the authored exemptions for metric names paul cannot
	// resolve statically: each vouches for one construction and names the family
	// it builds, and gen writes those rows with `producer: hand:file:line`. They
	// are declared here so the strict loader accepts the key and registry
	// validates each entry.
	//
	// The checker acts on exactly one thing in them: an entry whose label set is
	// `dynamic` hands those labels to the evidence, and whether anything ever
	// stated them is a question the committed registry (and this run's evidence)
	// can answer — that is naming.unknown-labels. Whether the entry still matches
	// its code is not answerable here: only a source read can say that, and gen
	// is the reader.
	DynamicNames []registry.DynamicName `yaml:"dynamic_names"`
}

// StabilityRules is the promise half: which levels exist, which dependencies
// between them are forbidden, and which words the project does not want in a
// public name.
type StabilityRules struct {
	// Levels names the promise levels, most promised first. It must name every
	// level the registry model knows and no other, because a rule set cannot
	// promise a level no row can carry.
	Levels []string `yaml:"levels"`

	// ForbiddenDependencies are the level relationships that may not exist: a row
	// at From may not be kept alive by a row at On.
	ForbiddenDependencies []LevelDependency `yaml:"forbidden_dependencies"`

	// ForbidSharedProducerGroup turns the dependency rule into the one thing a
	// static checker can prove without a call graph: a row at From and a row at On
	// declared by the same module.
	ForbidSharedProducerGroup bool `yaml:"forbid_shared_producer_group"`

	// AllowSharedProducerGroup is the project's escape hatch: a module that
	// genuinely holds both, with a reason a reviewer accepted.
	AllowSharedProducerGroup []string `yaml:"allow_shared_producer_group"`

	// ForbiddenWordsInPublicNames is PROJECT-SUPPLIED and empty in paul's own
	// defaults. This is where a project names the words it does not want in a
	// public name: a subsystem, a model, a deprecated spelling. paul ships no word
	// of its own, because a word that matters to one domain means nothing to the
	// other six (DOC2).
	ForbiddenWordsInPublicNames []string `yaml:"forbidden_words_in_public_names"`
}

// LevelDependency is one forbidden direction between two stability levels.
type LevelDependency struct {
	From string `yaml:"from"`
	On   string `yaml:"on"`
}

// StoreRules is where a data point may live and how strict a promise has to be
// proven.
type StoreRules struct {
	// Allowed is the open list of stores a source may name. It is not a Go enum:
	// adding a store is a rules.yaml edit, not a build (R9.1).
	Allowed []string `yaml:"allowed"`

	// NameIsLocator are stores whose name is already the coordinates, so a locator
	// may be omitted.
	NameIsLocator []string `yaml:"name_is_locator"`

	// StrictFailsDeclaredPublic makes --strict fail a public row whose primary
	// source nobody ever verified.
	StrictFailsDeclaredPublic bool `yaml:"strict_fails_declared_public"`
}

// VerdictRules is the three-valued, dated verification vocabulary.
type VerdictRules struct {
	// Allowed is checked against the values the registry implements, so the file
	// cannot promise a verdict the code does not know.
	Allowed []string `yaml:"allowed"`

	// RequireAsOf makes an undated verdict an error: a verdict is an observation
	// at a moment (R4.6).
	RequireAsOf bool `yaml:"require_as_of"`
}

// BudgetRules keeps cardinality bounded before a new symbol set runs, not after a
// dashboard falls over.
type BudgetRules struct {
	// MaxLabelsPerFamily bounds the label set of one source.
	MaxLabelsPerFamily int `yaml:"max_labels_per_family"`

	// EnforceBound compares a source's observed series count against its own
	// authored bound.
	EnforceBound bool `yaml:"enforce_bound"`

	// MaxSeriesPerFamily bounds one family's series. It is checked against the
	// authored bound (before a run) and the observed count (after one).
	MaxSeriesPerFamily int `yaml:"max_series_per_family"`

	// ForbidUnboundedLabels are label names whose value set is unbounded: an
	// identifier belongs in a fact payload, never in a label.
	ForbidUnboundedLabels []string `yaml:"forbid_unbounded_labels"`
}

// EventRules is the one envelope every fact carries, whatever store holds it.
type EventRules struct {
	// RequiredEnvelope is the column set a fact cannot be joined without. It is
	// the PROJECT's list: paul ships it commented out as an example, gen proposes
	// it from the project's own fact homes, and the key is accepted unset at load
	// (S3, R10) so a repository with no fact home can keep the shipped file.
	//
	// The judge is check, not this loader: an estate with at least one shape: fact
	// row and no envelope here fails with event.envelope-unset (R10.1), because a
	// fact home cannot be checked against an envelope this project never chose.
	RequiredEnvelope []string `yaml:"required_envelope"`

	// EnvelopeOverrides maps a row id to envelope-field -> mapping (R13.2, S3):
	// what satisfies an envelope field an external fact type does not carry. It
	// is the project's own declaration, absent or empty means no overrides, and
	// this loader only decodes it: whether a mapping can be verified depends on
	// the registry (an unknown row, a row that is not external, a column no
	// source declares), so check is what reports it (R13.3).
	EnvelopeOverrides map[string]map[string]Override `yaml:"envelope_overrides"`

	// RequireDeclaredType is read and carried but enforced nowhere in v0.1.0: the
	// event-type registry R7.2 was written against no longer exists, because a fact
	// row in the registry is itself the declared type and there is no second schema
	// to disagree with it. The key stays declared so a rule file that names it loads
	// instead of being rejected as unknown; the gap is reported, not hidden.
	RequireDeclaredType bool `yaml:"require_declared_type"`

	// RequireTypedPromotedColumns makes a column without a type a failure: a name
	// alone cannot make a tape self-verifying (R7.3).
	RequireTypedPromotedColumns bool `yaml:"require_typed_promoted_columns"`
}

// Override is one events.envelope_overrides mapping for one envelope field of one
// external fact row (R13.2, S3): exactly one of a column substitution, a constant,
// or a waiver with a written reason.
//
// It is decoded strictly here and verified later: a value that is not one of the
// three forms is recorded as a Problem rather than refused at load, because a rule
// set must still load for check to name the row, the field and the reason, and
// because whether a mapping resolves depends on the registry the loader never sees
// (R13.2, R13.3).
type Override struct {
	// Column is the source column a bare-string mapping names: the envelope field
	// is satisfied by a column the fact already carries.
	Column string

	// Constant is the value a {constant: "…"} mapping states, such as the schema
	// identifier an external fact type always writes.
	Constant string

	// Waived is the reason a {waived: "…"} mapping gives for the field's absence.
	Waived string

	// Problem says why this value is none of the three mappings, empty when it is
	// one of them. check reports it as event.envelope-override-invalid.
	Problem string
}

// stated reports whether the value states a mapping at all. A key written with no
// value decodes to the zero Override without ever reaching UnmarshalYAML, so the
// checker needs the empty case as a fact rather than as an absent problem.
func (o Override) stated() bool {
	return o.Column != "" || o.Constant != "" || o.Waived != "" || o.Problem != ""
}

// UnmarshalYAML decodes one mapping strictly: a bare non-empty string is a column,
// and a mapping carries exactly one of constant and waived. An unknown key, a
// second key, an empty or non-string constant or waiver, an empty mapping and a
// value of any other shape become a Problem, never a silent zero value.
func (o *Override) UnmarshalYAML(node *yaml.Node) error {
	const forms = `a column name, {constant: "…"} or {waived: "…"}`
	*o = Override{}
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!str" && strings.TrimSpace(node.Value) != "" {
			o.Column = node.Value
			return nil
		}
		if node.Tag == "!!null" || strings.TrimSpace(node.Value) == "" {
			o.Problem = fmt.Sprintf("is empty, and a mapping is %s", forms)
			return nil
		}
		o.Problem = fmt.Sprintf("is the value %q, and a mapping is %s", node.Value, forms)
		return nil
	case yaml.MappingNode:
		key, constant, waived := "", "", ""
		for i := 0; i+1 < len(node.Content); i += 2 {
			name, value := node.Content[i].Value, node.Content[i+1]
			if name != "constant" && name != "waived" {
				o.Problem = fmt.Sprintf("states the key %q, and a mapping is exactly one of %s", name, forms)
				return nil
			}
			if key == name {
				o.Problem = fmt.Sprintf("states %s twice, and a mapping is exactly one of %s", name, forms)
				return nil
			}
			if key != "" {
				o.Problem = fmt.Sprintf("states both %s and %s, and a mapping is exactly one of %s", key, name, forms)
				return nil
			}
			key = name
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || strings.TrimSpace(value.Value) == "" {
				o.Problem = fmt.Sprintf("states %s as %q, and %s carries a non-empty string", name, value.Value, name)
				return nil
			}
			if name == "constant" {
				constant = value.Value
			} else {
				waived = value.Value
			}
		}
		if key == "" {
			o.Problem = fmt.Sprintf("is an empty mapping, and a mapping is %s", forms)
			return nil
		}
		o.Constant, o.Waived = constant, waived
		return nil
	}
	o.Problem = fmt.Sprintf("is not a scalar or a one-key mapping, and a mapping is %s", forms)
	return nil
}

// StatusRules is the authored vocabulary of intent.
type StatusRules struct {
	Allowed []string `yaml:"allowed"`
}

// RatchetRules is how much of the estate a change is judged by.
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
		return Rules{}, fmt.Errorf("rules: %s: %w (a key no rule names is an error, not a warning -- S2)", path, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return Rules{}, fmt.Errorf("rules: %s: more than one YAML document: paul reads exactly one rule set", path)
	}
	if err := r.validate(); err != nil {
		return Rules{}, fmt.Errorf("rules: %s: %w", path, err)
	}
	// The store list, the verdict vocabulary and the as-of requirement are read by
	// the registry package too, so they are read through it rather than restated
	// here: the two halves of the product must not disagree about what a valid
	// store or verdict is.
	policy, err := registry.LoadPolicy(path)
	if err != nil {
		return Rules{}, fmt.Errorf("rules: %w", err)
	}
	r.policy = policy
	return r, nil
}

// Policy returns the registry-facing half of this rule set, so a caller can
// validate a registry against the same file the checker just read.
func (r Rules) Policy() registry.Policy { return r.policy }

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

	// The levels come from the file, but the registry model is what a row can
	// carry, so the two sets must be the same set. A file that adds a level the
	// model refuses, or omits one the model knows, would make the checker and the
	// loader disagree about whether a registry is readable.
	if len(r.Stability.Levels) == 0 {
		return fmt.Errorf("stability.levels is empty: name the promise levels paul checks, such as %s",
			strings.Join(registry.StabilityLevels(), ", "))
	}
	for _, level := range registry.StabilityLevels() {
		if !containsString(r.Stability.Levels, level) {
			return fmt.Errorf("stability.levels does not name %q, which the registry model knows: list every level (%s)",
				level, strings.Join(registry.StabilityLevels(), ", "))
		}
	}
	for _, level := range r.Stability.Levels {
		if !registry.IsKnownStability(level) {
			return fmt.Errorf("stability.levels names %q, which the registry model does not know (it knows %s): a rule set cannot promise a level no row can carry",
				level, strings.Join(registry.StabilityLevels(), ", "))
		}
	}
	for _, dep := range r.Stability.ForbiddenDependencies {
		if !containsString(r.Stability.Levels, dep.From) {
			return fmt.Errorf("stability.forbidden_dependencies names from: %q, which is not a level in stability.levels (%s)",
				dep.From, strings.Join(r.Stability.Levels, ", "))
		}
		if !containsString(r.Stability.Levels, dep.On) {
			return fmt.Errorf("stability.forbidden_dependencies names on: %q, which is not a level in stability.levels (%s)",
				dep.On, strings.Join(r.Stability.Levels, ", "))
		}
	}

	if strings.TrimSpace(r.Naming.CounterSuffix) == "" {
		return errors.New("naming.counter_suffix is empty: a counter ends in a suffix a reader can trust, such as _total")
	}
	if err := r.validateNaming(); err != nil {
		return err
	}
	if r.Budget.MaxLabelsPerFamily <= 0 {
		return fmt.Errorf("budget.max_labels_per_family is %d: a budget of zero would fail every family, and a missing budget cannot be told from a zero one", r.Budget.MaxLabelsPerFamily)
	}
	if r.Budget.MaxSeriesPerFamily <= 0 {
		return fmt.Errorf("budget.max_series_per_family is %d: a budget of zero would fail every family, and a missing budget cannot be told from a zero one", r.Budget.MaxSeriesPerFamily)
	}
	// events.required_envelope is deliberately NOT judged here: the envelope is the
	// project's own list, the shipped file carries it commented out, and an estate
	// with no fact home may keep that file as shipped (S3). The state that cannot
	// be checked - a fact home with no envelope - is a finding of the run that sees
	// the registry (event.envelope-unset, R10.1), because only the registry says
	// whether a fact home exists.
	if len(r.Status.Allowed) == 0 {
		return errors.New("status.allowed is empty: name the values a row may carry, such as active and idle")
	}
	return nil
}

// ForbiddenWordsIn returns the project-forbidden words a name contains, in rule
// order. Contains, not a word-boundary match: a word carried in the middle of a
// name is exactly the leak the rule is about, and a boundary match would miss it.
func (r Rules) ForbiddenWordsIn(name string) []string {
	var found []string
	for _, word := range r.Stability.ForbiddenWordsInPublicNames {
		if word != "" && strings.Contains(name, word) {
			found = append(found, word)
		}
	}
	return found
}

// SharedGroupAllowed reports whether the project accepted a module holding both a
// promise and an experiment.
func (r Rules) SharedGroupAllowed(group string) bool {
	return containsString(r.Stability.AllowSharedProducerGroup, group)
}

// UnboundedLabel reports whether a label name has an unbounded value set.
func (r Rules) UnboundedLabel(label string) bool {
	return containsString(r.Budget.ForbidUnboundedLabels, label)
}

// StatusAllowed reports whether status is in the authored vocabulary.
func (r Rules) StatusAllowed(status string) bool {
	return containsString(r.Status.Allowed, status)
}

func containsString(list []string, want string) bool {
	for _, have := range list {
		if have == want {
			return true
		}
	}
	return false
}
