package check

import (
	"fmt"
	"strings"
)

// checkNaming enforces the naming section of the rule set.
//
// Two rules and no third. A counter ends in the counter suffix, so a reader knows
// it only grows. A metric names its unit, either in a unit suffix or in the
// generated unit field, and a name that does neither is a dimensionless measure
// only when the rules say dimensionless names are allowed (kappa, beta, sharpe).
//
// There is deliberately no rule about units inside a label value: it was cut in
// v0.1.0 because it fired on legitimate labels such as window="5m", and a rule
// that noisy is turned off rather than fixed.
func (c *checker) checkNaming() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.IsEvent() || row.Type == "" {
			// An event is not a Prometheus name, and a row paul has not generated a
			// type for yet has nothing to name against.
			continue
		}

		if row.Type == "counter" {
			suffix := c.in.Rules.Naming.CounterSuffix
			if !strings.HasSuffix(name, suffix) {
				c.add(Violation{
					Code:    CodeNamingCounter,
					Rule:    "rules.naming.counter_suffix",
					Row:     name,
					Subject: suffix,
					Detail:  fmt.Sprintf("a counter ends in %s, and this one does not", suffix),
					Fix:     fmt.Sprintf("rename the family to %s%s, or make it a gauge if it can fall", name, suffix),
					Source:  row.Producer,
				})
			}
			continue
		}

		if row.Unit != "" {
			// The source named the unit explicitly; an explicit unit beats a suffix.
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
			Detail: fmt.Sprintf("the name ends in no unit suffix (%s) and the source declares no unit, so a reader cannot tell what it measures",
				strings.Join(c.in.Rules.Naming.UnitSuffixes, ", ")),
			Fix:    "rename it to end in its unit, declare the unit in the metric options, or set naming.allow_dimensionless in .paul/rules.yaml if it is a dimensionless measure",
			Source: row.Producer,
		})
	}
}
