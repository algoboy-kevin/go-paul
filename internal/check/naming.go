package check

import (
	"fmt"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// checkNaming enforces the naming section of the rule set.
//
// Two rules and no third. A counter ends in the counter suffix, so a reader knows
// it only grows. A measure names its unit, either in a unit suffix or in the row's
// canonical unit, and a name that does neither is a dimensionless measure only
// when the rules say dimensionless names are allowed (a score, a share, a rate,
// a factor).
//
// The type is read from the source, not the row, because a type is a fact about
// one store's home: a table on the other side of the same data point has no
// counter or gauge to be.
//
// There is deliberately no rule about units inside a label value: it was cut in
// v0.1.0 because it fired on legitimate labels such as window="5m", and a rule
// that noisy is turned off rather than fixed.
func (c *checker) checkNaming() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		for i, source := range row.Sources {
			if source.Type == "" {
				// A home paul has generated no type for has nothing to name against.
				continue
			}
			if source.Type == "counter" {
				suffix := c.in.Rules.Naming.CounterSuffix
				if !strings.HasSuffix(name, suffix) {
					c.add(Violation{
						Code:    CodeNamingCounter,
						Rule:    "rules.naming.counter_suffix",
						Row:     name,
						Subject: suffix,
						Detail:  fmt.Sprintf("sources[%d] says %q is a counter, and a counter ends in %s", i, name, suffix),
						Fix:     fmt.Sprintf("rename the family to %s%s, or make it a gauge if it can fall", name, suffix),
						Source:  row.Producer,
					})
				}
				continue
			}

			if row.Unit != "" {
				// The row named the canonical unit; an explicit unit beats a suffix.
				continue
			}
			if _, ok := c.in.Rules.UnitSuffix(name); ok {
				continue
			}
			if c.in.Rules.Naming.AllowDimensionless {
				continue
			}
			c.add(Violation{
				Code:    CodeNamingUnit,
				Rule:    "rules.naming.unit_suffixes / rules.naming.allow_dimensionless",
				Row:     name,
				Subject: name,
				Detail: fmt.Sprintf("the name ends in no unit suffix (%s) and the row declares no unit, so a reader cannot tell what it measures",
					strings.Join(c.in.Rules.Naming.UnitSuffixes, ", ")),
				Fix:    "name the row's canonical unit, rename it to end in that unit, or set naming.allow_dimensionless in .paul/rules.yaml if it is a score or a rate",
				Source: row.Producer,
			})
		}
	}
}

// checkStrict makes --strict mean something: with the rule set's agreement, a
// public row whose primary home nobody ever verified is a failure.
//
// This is the one check that reads nothing new. Every row it reports is one the
// registry already carries, with a verdict that says nobody looked; strict mode is
// the project saying that a promise nobody checked is not a promise (S2).
func (c *checker) checkStrict() {
	if !c.in.Strict {
		return
	}
	if !c.in.Rules.Stores.StrictFailsDeclaredPublic {
		c.notice("strict mode was requested, but stores.strict_fails_declared_public is false in the rule set: no extra rule was applied")
		return
	}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.Stability != registry.StabilityPublic {
			continue
		}
		primary, count := row.Primary()
		if count != 1 || proven(primary) {
			continue
		}
		c.add(Violation{
			Code:    CodeStrictDeclared,
			Rule:    "rules.stores.strict_fails_declared_public / R4",
			Row:     name,
			Subject: string(primary.Verdict),
			Detail: fmt.Sprintf("the %s row %q promises a consumer, and its primary %s home is %s: nobody has verified it",
				row.Stability, name, primary.Store, primary.Verdict),
			Fix: fmt.Sprintf("run the %s adapter for this row (paul gen with that store's evidence), or move the row to a level that does not promise it", primary.Store),
		})
	}
}
