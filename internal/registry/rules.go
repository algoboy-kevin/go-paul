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
	// written and never prefixes it.
	Family string `yaml:"family"`

	// Why is the one-line justification: why this name cannot be read statically.
	// Without it the exemption is a comment nobody can review.
	Why string `yaml:"why"`
}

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
		DynamicNames       []DynamicName `yaml:"dynamic_names"`
		CounterSuffix      yaml.Node     `yaml:"counter_suffix"`
		UnitSuffixes       yaml.Node     `yaml:"unit_suffixes"`
		AllowDimensionless yaml.Node     `yaml:"allow_dimensionless"`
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
			return fmt.Errorf("registry: %s: %s: family is empty: write the metric name paul could not read, as the exposition shows it (mm_exposure_usd)", path, where)
		}
		if !metricName.MatchString(entry.Family) {
			return fmt.Errorf("registry: %s: %s: family %q is not a metric name: use letters, digits, underscores and colons (mm_exposure_usd)", path, where, entry.Family)
		}
		if strings.TrimSpace(entry.Why) == "" {
			return fmt.Errorf("registry: %s: %s: why is empty: one line saying why this name cannot be read statically, or the exemption is a comment nobody can review", path, where)
		}

		key := filepath.ToSlash(filepath.Clean(entry.File)) + fmt.Sprintf(":%d %s", entry.Line, entry.Family)
		if first, duplicate := seen[key]; duplicate {
			return fmt.Errorf("registry: %s: %s: naming.dynamic_names[%d] already lists this family at this position: one family needs one entry", path, where, first)
		}
		seen[key] = i
	}
	return nil
}
