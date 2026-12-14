package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// metricName is what a Prometheus metric family name may be: a letter, an
// underscore or a colon to start, then letters, digits, underscores and colons.
// It is the schema the exposition itself accepts, so an allowlist entry cannot
// name a family no store could ever hold.
var metricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)

// Policy is the half of the contract that lives in .paul/rules.yaml: the open
// store list, which stores are their own locator, and the budget switches. Code
// lives in Go; policy lives in the file, so strictness is tuned without a build.
type Policy struct {
	// AllowedStores is stores.allowed: the open list a source's store is drawn
	// from. It is not a Go enum — a new store is a rules.yaml edit.
	AllowedStores []string

	// NameIsLocator is stores.name_is_locator: stores whose name is already the
	// coordinates, so a locator may be omitted.
	NameIsLocator []string

	// StrictFailsDeclaredPublic is stores.strict_fails_declared_public: check
	// --strict fails a public row whose primary source is only declared.
	StrictFailsDeclaredPublic bool

	// RequireVerdictAsOf is verdict.require_as_of: every verdict carries the
	// moment it was observed.
	RequireVerdictAsOf bool

	// Verdicts is verdict.allowed, checked against the values paul implements so
	// the file cannot promise a verdict the code does not know.
	Verdicts []string

	// EnforceBound is budget.enforce_bound: a source's observed series count is
	// compared against its own authored bound.
	EnforceBound bool

	// MaxSeriesPerFamily is budget.max_series_per_family: the ceiling a human can
	// reason about, checked by the conformance checker.
	MaxSeriesPerFamily int

	// MaxLabelsPerFamily is budget.max_labels_per_family.
	MaxLabelsPerFamily int

	// ForbidUnboundedLabels is budget.forbid_unbounded_labels: identifiers that
	// belong in an event payload, never in a label.
	ForbidUnboundedLabels []string

	// DynamicNames is naming.dynamic_names: the authored exemptions for metric
	// names paul cannot resolve statically. Each entry vouches for one
	// construction and names the family it builds.
	DynamicNames []DynamicName
}

// DynamicName is one `naming.dynamic_names` entry: a human's declaration of a
// metric name paul could not read, and the reason it could not.
//
// It is an escape hatch, not a solver: paul still refuses to guess a name. An
// entry says "this exact construction builds this exact family, and I, a human,
// vouch for it", and the row it produces carries `producer: hand:file:line` so a
// reader of the committed registry can tell it from a name paul parsed.
//
// One position may hold more than one entry. A loop over a table of names builds
// several families at one construction (`for name := range map[string]string{...}
// { NewDesc(name, ...) }`), and each name is one row; writing one entry per family
// is how a human states them without paul evaluating the table.
type DynamicName struct {
	// File is the declaration's path relative to the tree paul reads, in the same
	// forward-slash form a producer is written in.
	File string `yaml:"file"`

	// Line is the 1-based line of the expression that builds the name.
	Line int `yaml:"line"`

	// Family is the full metric family name, exactly as it appears in the
	// exposition (namespace and subsystem already joined): paul uses it as
	// written and never prefixes it. The one other value it may take is the
	// literal word `dynamic` (FamilyDynamic), which hands the family names to the
	// evidence: paul emits no row for that site and attributes the families the
	// exposition reports to it instead of inventing one a human would have to
	// unlearn later.
	Family string `yaml:"family"`

	// Labels is the label set this family carries, when the author knows it.
	// Without it the labels are the ones the declaration states, and a
	// declaration whose list paul cannot read still refuses — an entry that
	// vouches for a name vouches for nothing else.
	//
	// Two values are accepted: the exact list, in order, when a human can state
	// the set and wants the row to carry it; and the literal word `dynamic`,
	// when the set varies by the profile that supplies the name at run time. A
	// deferred set is never an empty set: gen counts it and the evidence states
	// it, or check reports that nobody could.
	Labels DynamicLabels `yaml:"labels"`

	// Why is the one-line justification: why this name cannot be read statically.
	// Without it the exemption is a comment nobody can review.
	Why string `yaml:"why"`
}

// LabelSetDynamic is the one word a `labels:` value may be when the author cannot
// state the set: `labels: dynamic` says the label names come from the profile that
// supplies the family name, so only an evidence observation can report them.
const LabelSetDynamic = "dynamic"

// FamilyDynamic is the one word a `family:` value may be when nobody can state the
// family names either: `family: dynamic` says the construction builds a family set
// only the evidence can name, so paul emits no row for the site and attributes the
// families the store reports to it.
//
// It is the same word `labels:` uses, on purpose: both say "the runtime profile
// decides this, the artefact states it". An entry that writes a family name paul
// cannot prove is worse than no entry — the registry then carries a name nobody can
// check, and a reader has no way to tell it from a name paul read.
const FamilyDynamic = "dynamic"

// DefersFamily reports whether this entry hands the family names to the evidence.
// A deferred entry names no family, so nothing it produces can be a row paul
// invented: the row is written only when an artefact reports the family, and it
// carries the site as its provenance.
func (d DynamicName) DefersFamily() bool { return d.Family == FamilyDynamic }

// DynamicLabels is one entry's `labels:` value: the label set the construction
// uses, or the word `dynamic` saying that only evidence can state it.
//
// It is not a []string with a special value, because `dynamic` silently read as an
// empty set is exactly the failure this field exists to prevent: a family whose
// labels nobody established would look like a family that has none.
type DynamicLabels struct {
	// Names is the exact label set, in the order the construction uses it. It is
	// empty when the author states none.
	Names []string

	// Dynamic is true for the literal word `dynamic`: the set varies at run time.
	Dynamic bool

	// Set is true when the entry carries a labels key at all. False means the
	// labels are the ones the declaration states, which is the PD-11 rule.
	Set bool
}

// UnmarshalYAML reads either a sequence of label names or the word `dynamic`.
// Everything else is an error: a typo here would otherwise become a silently
// empty label set.
func (l *DynamicLabels) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!null" {
			// `labels:` with nothing after it states nothing, and stating
			// nothing is what having no labels key already means.
			return nil
		}
		var word string
		if err := node.Decode(&word); err != nil {
			return fmt.Errorf("line %d: labels: %w", node.Line, err)
		}
		if strings.TrimSpace(word) != LabelSetDynamic {
			return fmt.Errorf("line %d: labels: %q is neither a label list nor %q: write the exact names, as in labels: [symbol, venue], or the word %s when the profile that supplies the name supplies the label names too",
				node.Line, word, LabelSetDynamic, LabelSetDynamic)
		}
		l.Dynamic = true
		l.Set = true
		return nil
	case yaml.SequenceNode:
		var names []string
		if err := node.Decode(&names); err != nil {
			return fmt.Errorf("line %d: labels: %w: write the label names as strings", node.Line, err)
		}
		l.Names = names
		l.Set = true
		return nil
	}
	return fmt.Errorf("line %d: labels: is neither a label list nor %q", node.Line, LabelSetDynamic)
}

// Deferred reports whether the entry hands the label set to the evidence.
func (l DynamicLabels) Deferred() bool { return l.Dynamic }

// Position renders the entry the way a producer does: `file:line`.
func (d DynamicName) Position() string {
	return fmt.Sprintf("%s:%d", d.File, d.Line)
}

// policyFile is the subset of .paul/rules.yaml this package reads. The blocks
// paul does not read here are declared so that a typo in a key paul does read
// fails loudly while the rest of the file stays the conformance checker's.
type policyFile struct {
	Stores struct {
		Allowed                   []string `yaml:"allowed"`
		NameIsLocator             []string `yaml:"name_is_locator"`
		StrictFailsDeclaredPublic bool     `yaml:"strict_fails_declared_public"`
	} `yaml:"stores"`
	Verdict struct {
		Allowed     []string `yaml:"allowed"`
		RequireAsOf bool     `yaml:"require_as_of"`
	} `yaml:"verdict"`
	Budget struct {
		MaxLabelsPerFamily    int      `yaml:"max_labels_per_family"`
		EnforceBound          bool     `yaml:"enforce_bound"`
		MaxSeriesPerFamily    int      `yaml:"max_series_per_family"`
		ForbidUnboundedLabels []string `yaml:"forbid_unbounded_labels"`
	} `yaml:"budget"`

	// Read by the conformance checker, not by gen. They are listed so the loader
	// does not treat this file's other blocks as unknown keys.
	// Naming is read here for naming.dynamic_names. The other keys are the
	// conformance checker's; they are declared as nodes so the strict decoder
	// accepts them without reading them, exactly as the blocks below are.
	Naming struct {
		DynamicNames        []DynamicName `yaml:"dynamic_names"`
		CounterSuffix       yaml.Node     `yaml:"counter_suffix"`
		UnitSuffixes        yaml.Node     `yaml:"unit_suffixes"`
		AllowDimensionless  yaml.Node     `yaml:"allow_dimensionless"`
		Case                yaml.Node     `yaml:"case"`
		RequiredPrefix      yaml.Node     `yaml:"required_prefix"`
		ColumnCase          yaml.Node     `yaml:"column_case"`
		RequireCreatedAt    yaml.Node     `yaml:"require_created_at"`
		RequirePartitionKey yaml.Node     `yaml:"require_partition_key"`
		TopicPattern        yaml.Node     `yaml:"topic_pattern"`
		// Stores is the per-store half of the naming rules: a map keyed by store,
		// read only by the conformance checker. It is a node here for the same
		// reason the keys above are.
		Stores yaml.Node `yaml:"stores"`
	} `yaml:"naming"`
	Version   yaml.Node `yaml:"version"`
	Stability yaml.Node `yaml:"stability"`
	Events    yaml.Node `yaml:"events"`
	Status    yaml.Node `yaml:"status"`
	Ratchet   yaml.Node `yaml:"ratchet"`
}

// LoadPolicy reads the rule set gen validates a registry against. A key the
// loader does not name inside a block it does read is an error: an unknown rule
// must never be a no-op.
func LoadPolicy(path string) (Policy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, fmt.Errorf("registry: read the rule set: %w (the open store list lives in .paul/rules.yaml)", err)
	}
	var file policyFile
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil {
		return Policy{}, fmt.Errorf("registry: %s: %w (an unknown rule is an error, not a no-op)", path, err)
	}

	policy := Policy{
		AllowedStores:             file.Stores.Allowed,
		NameIsLocator:             file.Stores.NameIsLocator,
		StrictFailsDeclaredPublic: file.Stores.StrictFailsDeclaredPublic,
		RequireVerdictAsOf:        file.Verdict.RequireAsOf,
		Verdicts:                  file.Verdict.Allowed,
		EnforceBound:              file.Budget.EnforceBound,
		MaxSeriesPerFamily:        file.Budget.MaxSeriesPerFamily,
		MaxLabelsPerFamily:        file.Budget.MaxLabelsPerFamily,
		ForbidUnboundedLabels:     file.Budget.ForbidUnboundedLabels,
		DynamicNames:              file.Naming.DynamicNames,
	}

	if len(policy.AllowedStores) == 0 {
		return Policy{}, fmt.Errorf("registry: %s: stores.allowed is empty, so no store can be validated: list the stores this project uses (prometheus, parquet, postgres, …)", path)
	}
	if !policy.RequireVerdictAsOf {
		return Policy{}, fmt.Errorf("registry: %s: verdict.require_as_of is false, but every verdict paul writes is dated (R4.6): an undated verdict is misread as a broken contract when the data is fine and the sensor was lost since", path)
	}
	if sorted := append([]string(nil), policy.Verdicts...); len(sorted) > 0 {
		sort.Strings(sorted)
		want := Verdicts()
		sort.Strings(want)
		if strings.Join(sorted, ",") != strings.Join(want, ",") {
			return Policy{}, fmt.Errorf("registry: %s: verdict.allowed is [%s] but paul implements [%s]: the rule set cannot promise a verdict the code does not know",
				path, strings.Join(policy.Verdicts, ", "), strings.Join(Verdicts(), ", "))
		}
	}
	if err := validateDynamicNames(path, policy.DynamicNames); err != nil {
		return Policy{}, err
	}
	// One spelling of a path, so an entry matches the producer a scan writes
	// whatever separator the author typed.
	for i := range policy.DynamicNames {
		policy.DynamicNames[i].File = filepath.ToSlash(filepath.Clean(policy.DynamicNames[i].File))
	}
	return policy, nil
}

// validateDynamicNames refuses an allowlist entry paul could not act on. Every
// message names the entry and the fix, because an exemption nobody can act on is
// one that will be left in place.
func validateDynamicNames(path string, entries []DynamicName) error {
	seen := make(map[string]int, len(entries))
	for i, entry := range entries {
		where := fmt.Sprintf("naming.dynamic_names[%d] (%s)", i, entry.Position())

		file := strings.TrimSpace(entry.File)
		switch {
		case file == "":
			return fmt.Errorf("registry: %s: %s: file is empty: write the declaration's path relative to the tree paul reads, such as metrics/operations.go", path, where)
		case filepath.IsAbs(file):
			return fmt.Errorf("registry: %s: %s: file is absolute: write it relative to the tree paul reads, the same form producer uses (metrics/operations.go)", path, where)
		case filepath.Clean(file) == ".." || strings.HasPrefix(filepath.Clean(file), ".."+string(filepath.Separator)):
			return fmt.Errorf("registry: %s: %s: file leaves the tree paul reads: write it relative to --root", path, where)
		}
		if entry.Line < 1 {
			return fmt.Errorf("registry: %s: %s: line is %d: write the 1-based line of the expression that builds the name", path, where, entry.Line)
		}
		if strings.TrimSpace(entry.Family) == "" {
			return fmt.Errorf("registry: %s: %s: family is empty: write the metric name paul could not read, as the exposition shows it (mm_exposure_usd), or the word %s when the evidence names it and nobody can", path, where, FamilyDynamic)
		}
		if !entry.DefersFamily() && !metricName.MatchString(entry.Family) {
			return fmt.Errorf("registry: %s: %s: family %q is not a metric name: use letters, digits, underscores and colons (mm_exposure_usd), or the word %s when the evidence names the family", path, where, entry.Family, FamilyDynamic)
		}
		if strings.TrimSpace(entry.Why) == "" {
			return fmt.Errorf("registry: %s: %s: why is empty: one line saying why this name cannot be read statically, or the exemption is a comment nobody can review", path, where)
		}
		if entry.Labels.Set && !entry.Labels.Dynamic {
			if err := validateAuthoredLabels(path, where, entry.Labels.Names); err != nil {
				return err
			}
		}

		key := filepath.ToSlash(filepath.Clean(entry.File)) + fmt.Sprintf(":%d %s", entry.Line, entry.Family)
		if first, duplicate := seen[key]; duplicate {
			return fmt.Errorf("registry: %s: %s: naming.dynamic_names[%d] already lists this family at this position: one family needs one entry", path, where, first)
		}
		seen[key] = i
	}
	return nil
}

// labelName is what a Prometheus label name may be, so an authored label list
// cannot name a label no scrape could ever show.
var labelName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

// validateAuthoredLabels holds an authored label list to the rule a resolved
// literal list is held to: Prometheus rejects a descriptor whose variable labels
// repeat, so a list that names one twice describes a family no scrape can show,
// and the error names the label because the fix is the list's content.
func validateAuthoredLabels(path, where string, labels []string) error {
	seen := make(map[string]bool, len(labels))
	for _, label := range labels {
		name := strings.TrimSpace(label)
		if name == "" {
			return fmt.Errorf("registry: %s: %s: labels names an empty label: write the label names the construction uses, in order (symbol, venue)", path, where)
		}
		if !labelName.MatchString(name) {
			return fmt.Errorf("registry: %s: %s: labels names %q, which is not a label name: use letters, digits and underscores, starting with a letter or an underscore (symbol, venue)", path, where, name)
		}
		if seen[name] {
			return fmt.Errorf("registry: %s: %s: labels names the label %q twice, so Prometheus cannot register the descriptor: state the set once, in order", path, where, name)
		}
		seen[name] = true
	}
	return nil
}
