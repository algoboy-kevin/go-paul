package check

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Naming case styles. They are the three an identifier is conventionally written in
// across the stores DOC3 lists, and nothing more: a style paul cannot decide is a rule
// nobody can check, so an unknown one is refused at load rather than quietly doing
// nothing (S2).
const (
	CaseSnake  = "snake_case"
	CaseCamel  = "camelCase"
	CasePascal = "PascalCase"
)

// CaseStyles returns the conventions `case` and `column_case` accept, in the order an
// error lists them.
func CaseStyles() []string { return []string{CaseSnake, CaseCamel, CasePascal} }

// casePatterns are the three conventions written as what they accept. snake_case
// allows a leading underscore because a Prometheus family may start with one and ICU
// recording rules are written that way; it allows digits inside a segment because
// `http_2xx_total` is snake_case however odd it looks.
var casePatterns = map[string]*regexp.Regexp{
	CaseSnake:  regexp.MustCompile(`^_?[a-z][a-z0-9]*(_[a-z0-9]+)*$`),
	CaseCamel:  regexp.MustCompile(`^[a-z][a-z0-9]*([A-Z][a-z0-9]*)*$`),
	CasePascal: regexp.MustCompile(`^[A-Z][a-z0-9]*([A-Z][a-z0-9]*)*$`),
}

// MatchesCase reports whether ident is written in style. An empty style states no
// convention, so everything matches it; an unknown style cannot reach here because the
// loader refuses one, and treating it as "matches" keeps a hand-built Rules from
// failing every name in the estate.
func MatchesCase(ident, style string) bool {
	pattern, ok := casePatterns[style]
	if !ok {
		return true
	}
	return pattern.MatchString(ident)
}

// namingRuleKeys is the order a store block's keys are read, resolved and reported in:
// the same order the shared default states them, so a finding and a notice list them
// the way the file does.
var namingRuleKeys = []string{
	"counter_suffix",
	"unit_suffixes",
	"allow_dimensionless",
	"case",
	"required_prefix",
	"column_case",
	"require_created_at",
	"require_partition_key",
	"topic_pattern",
}

// NamingOverride is one store's block under `naming.stores`: the keys that store's
// homes override. Every field is a pointer because "not stated" and "stated as the
// zero value" are different answers — a store that does not mention
// allow_dimensionless inherits the shared default, and one that writes it takes
// responsibility for the notice it prints.
type NamingOverride struct {
	CounterSuffix       *string   `yaml:"counter_suffix"`
	UnitSuffixes        *[]string `yaml:"unit_suffixes"`
	AllowDimensionless  *bool     `yaml:"allow_dimensionless"`
	Case                *string   `yaml:"case"`
	RequiredPrefix      *string   `yaml:"required_prefix"`
	ColumnCase          *string   `yaml:"column_case"`
	RequireCreatedAt    *bool     `yaml:"require_created_at"`
	RequirePartitionKey *bool     `yaml:"require_partition_key"`
	TopicPattern        *string   `yaml:"topic_pattern"`
}

// Keys returns the rule keys this block states, in the order the shared default lists
// them.
func (o NamingOverride) Keys() []string {
	keys := make([]string, 0, len(namingRuleKeys))
	for _, key := range namingRuleKeys {
		if o.states(key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// states reports whether the block states one rule key.
func (o NamingOverride) states(key string) bool {
	switch key {
	case "counter_suffix":
		return o.CounterSuffix != nil
	case "unit_suffixes":
		return o.UnitSuffixes != nil
	case "allow_dimensionless":
		return o.AllowDimensionless != nil
	case "case":
		return o.Case != nil
	case "required_prefix":
		return o.RequiredPrefix != nil
	case "column_case":
		return o.ColumnCase != nil
	case "require_created_at":
		return o.RequireCreatedAt != nil
	case "require_partition_key":
		return o.RequirePartitionKey != nil
	case "topic_pattern":
		return o.TopicPattern != nil
	}
	return false
}

// EffectiveNaming is one store's naming contract: the shared default with that store's
// block applied, plus the keys the block itself stated.
//
// It is resolved per store and never per call site, because the whole point of the
// per-store half is that two homes of one data point are held to two conventions — a
// Postgres table and a Prometheus family are not the same kind of name.
type EffectiveNaming struct {
	// Store is the store this contract was resolved for.
	Store string

	CounterSuffix       string
	UnitSuffixes        []string
	AllowDimensionless  bool
	Case                string
	RequiredPrefix      string
	ColumnCase          string
	RequireCreatedAt    bool
	RequirePartitionKey bool
	TopicPattern        string

	// overridden are the keys the store's own block stated, and topicPattern is
	// TopicPattern compiled once per resolution.
	overridden   map[string]bool
	topicPattern *regexp.Regexp
}

// NamingFor resolves one store's naming contract.
func (r Rules) NamingFor(store string) EffectiveNaming {
	eff := EffectiveNaming{
		Store:               store,
		CounterSuffix:       r.Naming.CounterSuffix,
		UnitSuffixes:        r.Naming.UnitSuffixes,
		AllowDimensionless:  r.Naming.AllowDimensionless,
		Case:                r.Naming.Case,
		RequiredPrefix:      r.Naming.RequiredPrefix,
		ColumnCase:          r.Naming.ColumnCase,
		RequireCreatedAt:    r.Naming.RequireCreatedAt,
		RequirePartitionKey: r.Naming.RequirePartitionKey,
		TopicPattern:        r.Naming.TopicPattern,
		overridden:          map[string]bool{},
	}
	if override, stated := r.Naming.Stores[store]; stated {
		for _, key := range override.Keys() {
			eff.overridden[key] = true
		}
		if override.CounterSuffix != nil {
			eff.CounterSuffix = *override.CounterSuffix
		}
		if override.UnitSuffixes != nil {
			eff.UnitSuffixes = *override.UnitSuffixes
		}
		if override.AllowDimensionless != nil {
			eff.AllowDimensionless = *override.AllowDimensionless
		}
		if override.Case != nil {
			eff.Case = *override.Case
		}
		if override.RequiredPrefix != nil {
			eff.RequiredPrefix = *override.RequiredPrefix
		}
		if override.ColumnCase != nil {
			eff.ColumnCase = *override.ColumnCase
		}
		if override.RequireCreatedAt != nil {
			eff.RequireCreatedAt = *override.RequireCreatedAt
		}
		if override.RequirePartitionKey != nil {
			eff.RequirePartitionKey = *override.RequirePartitionKey
		}
		if override.TopicPattern != nil {
			eff.TopicPattern = *override.TopicPattern
		}
	}
	if eff.TopicPattern != "" {
		// The loader refused an expression that does not compile, so this is only
		// ever nil for a Rules built by hand; a pattern that cannot compile checks
		// nothing rather than failing every topic.
		if re, err := regexp.Compile(eff.TopicPattern); err == nil {
			eff.topicPattern = re
		}
	}
	return eff
}

// Path is where this value lives in the rule set, so a finding or a notice names the
// path a reader would edit rather than the key alone.
func (e EffectiveNaming) Path(key string) string {
	if e.overridden[key] {
		return "rules.naming.stores." + e.Store + "." + key
	}
	return "rules.naming." + key
}

// Stated reports whether the store's own block states this key. A key the shared
// default states is inherited, and an inherited rule that a store's shape cannot carry
// is not a mistake the store made.
func (e EffectiveNaming) Stated(key string) bool { return e.overridden[key] }

// UnitSuffix returns the unit suffix a name ends in, if any.
func (e EffectiveNaming) UnitSuffix(name string) (string, bool) {
	for _, suffix := range e.UnitSuffixes {
		if suffix != "" && strings.HasSuffix(name, suffix) {
			return suffix, true
		}
	}
	return "", false
}

// TopicMatches reports whether a topic name satisfies the stated pattern. A store that
// states none accepts every name, and a pattern that did not compile accepts every name
// too: the loader refuses those, so this is the hand-built case only.
func (e EffectiveNaming) TopicMatches(topic string) bool {
	if e.TopicPattern == "" || e.topicPattern == nil {
		return true
	}
	return e.topicPattern.MatchString(topic)
}

// validateNaming refuses a naming block the checker could not act on.
//
// Two things are refused here rather than reported later: a convention paul cannot
// decide (an unknown case style, an expression that does not compile), and an override
// that would switch a rule off silently. The second is the failure this whole section
// exists to prevent, so an empty override is an error: a key that must be removed to
// inherit, and cannot be set to "off", cannot be mistaken for a rule that runs.
func (r Rules) validateNaming() error {
	if err := validateCaseStyle("naming.case", r.Naming.Case); err != nil {
		return err
	}
	if err := validateCaseStyle("naming.column_case", r.Naming.ColumnCase); err != nil {
		return err
	}
	if err := validateTopicPattern("naming.topic_pattern", r.Naming.TopicPattern); err != nil {
		return err
	}
	for _, store := range sortedStores(r.Naming.Stores) {
		if !containsString(r.Stores.Allowed, store) {
			return fmt.Errorf("naming.stores.%s is not a store this project lists: add %q to stores.allowed, or fix the spelling — a convention for a store no row may name is a rule that can never run",
				store, store)
		}
		override := r.Naming.Stores[store]
		where := "naming.stores." + store
		if override.CounterSuffix != nil && strings.TrimSpace(*override.CounterSuffix) == "" {
			return fmt.Errorf("%s.counter_suffix is empty: a counter ends in a suffix a reader can trust — remove the key to inherit naming.counter_suffix, because a rule written as an empty value is a rule that silently does nothing", where)
		}
		if override.UnitSuffixes != nil && len(*override.UnitSuffixes) == 0 {
			return fmt.Errorf("%s.unit_suffixes is empty: remove the key to inherit naming.unit_suffixes, because an empty list would switch the unit rule off without saying so", where)
		}
		if override.Case != nil {
			if strings.TrimSpace(*override.Case) == "" {
				return fmt.Errorf("%s.case is empty: remove the key to inherit naming.case, because a convention written as an empty value is a rule that silently does nothing", where)
			}
			if err := validateCaseStyle(where+".case", *override.Case); err != nil {
				return err
			}
		}
		if override.ColumnCase != nil {
			if strings.TrimSpace(*override.ColumnCase) == "" {
				return fmt.Errorf("%s.column_case is empty: remove the key to inherit naming.column_case, because a convention written as an empty value is a rule that silently does nothing", where)
			}
			if err := validateCaseStyle(where+".column_case", *override.ColumnCase); err != nil {
				return err
			}
		}
		if override.RequiredPrefix != nil && strings.TrimSpace(*override.RequiredPrefix) == "" {
			return fmt.Errorf("%s.required_prefix is empty: remove the key to inherit naming.required_prefix, because a prefix nobody states is not a prefix every name satisfies", where)
		}
		if override.TopicPattern != nil {
			if strings.TrimSpace(*override.TopicPattern) == "" {
				return fmt.Errorf("%s.topic_pattern is empty: remove the key to inherit naming.topic_pattern, because a pattern written as an empty value accepts every topic without saying so", where)
			}
			if err := validateTopicPattern(where+".topic_pattern", *override.TopicPattern); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateCaseStyle refuses a convention paul cannot decide.
func validateCaseStyle(key, style string) error {
	if style == "" {
		return nil
	}
	if _, ok := casePatterns[style]; ok {
		return nil
	}
	return fmt.Errorf("%s is %q, want one of %s (or no value, for no convention): a style paul cannot decide is a rule nobody can check",
		key, style, strings.Join(CaseStyles(), ", "))
}

// validateTopicPattern refuses an expression that does not compile, naming the key and
// the expression: a pattern that never matches fails every topic, and one that does not
// parse fails nothing at all.
func validateTopicPattern(key, pattern string) error {
	if pattern == "" {
		return nil
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("%s is %q, which is not a regular expression: %w — write the shape a topic name has, such as ^[a-z][a-z0-9-]*$", key, pattern, err)
	}
	return nil
}

// sortedStores returns the keys of a store block map in a stable order, so a message
// does not depend on map iteration.
func sortedStores[T any](blocks map[string]T) []string {
	stores := make([]string, 0, len(blocks))
	for store := range blocks {
		stores = append(stores, store)
	}
	sort.Strings(stores)
	return stores
}

// namingRuleShapes says which dialects each naming rule can reach: a rule stated for a
// store whose homes have no such field is inert, and check prints a notice for it
// instead of dropping it.
//
// `counter_suffix` and `unit_suffixes` reach every dialect because they are gated by
// the source's `type`, which any home may carry; `case` and `required_prefix` reach the
// dialects whose locator is a name; the column rules reach the dialects whose homes
// declare columns; and the two locator rules reach one dialect each.
var namingRuleShapes = map[string][]registry.Dialect{
	"counter_suffix":        {registry.DialectSeries, registry.DialectTable, registry.DialectObject, registry.DialectTopic, registry.DialectOpaque},
	"unit_suffixes":         {registry.DialectSeries, registry.DialectTable, registry.DialectObject, registry.DialectTopic, registry.DialectOpaque},
	"allow_dimensionless":   {registry.DialectSeries, registry.DialectTable, registry.DialectObject, registry.DialectTopic, registry.DialectOpaque},
	"case":                  {registry.DialectSeries, registry.DialectTable, registry.DialectTopic},
	"required_prefix":       {registry.DialectSeries, registry.DialectTable, registry.DialectTopic},
	"column_case":           {registry.DialectTable, registry.DialectObject, registry.DialectTopic},
	"require_created_at":    {registry.DialectTable, registry.DialectObject, registry.DialectTopic},
	"require_partition_key": {registry.DialectObject},
	"topic_pattern":         {registry.DialectTopic},
}

// ruleReaches reports whether one naming rule can fire on one store's dialect.
func ruleReaches(key string, dialect registry.Dialect) bool {
	for _, reachable := range namingRuleShapes[key] {
		if reachable == dialect {
			return true
		}
	}
	return false
}

// shapeWord is what a dialect's homes are made of, for a notice that says why a rule
// cannot run.
func shapeWord(dialect registry.Dialect) string {
	switch dialect {
	case registry.DialectSeries:
		return "a family name and a label set, and no columns"
	case registry.DialectTable:
		return "a table name and columns, and no object path"
	case registry.DialectObject:
		return "an object path and columns, and no single name to check"
	case registry.DialectTopic:
		return "a topic name and columns, and no object path"
	}
	return "no shape paul reads a naming rule for"
}
