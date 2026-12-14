package registry

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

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
	Version   yaml.Node `yaml:"version"`
	Naming    yaml.Node `yaml:"naming"`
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
	return policy, nil
}
