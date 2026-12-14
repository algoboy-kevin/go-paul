package check

import (
	"fmt"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// checkRules enforces the parts of the rule set that describe a source: the label
// budget, the cardinality budget, the open store list and the authored status
// vocabulary.
//
// Every threshold is read from .paul/rules.yaml. Nothing here judges a live count:
// the registry is the committed contract, so the generated series_observed it
// carries is what the budget is compared against, and a run whose evidence has
// moved on says so through drift and a stale notice rather than through a second
// budget arithmetic on a number the file does not contain.
func (c *checker) checkRules() {
	c.checkRegistryAgainstPolicy()

	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]

		if row.Status != "" && !c.in.Rules.StatusAllowed(string(row.Status)) {
			c.add(Violation{
				Code:    CodeStatusUnknown,
				Rule:    "rules.status.allowed",
				Row:     name,
				Subject: string(row.Status),
				Detail:  fmt.Sprintf("status %q is not one of %v", row.Status, c.in.Rules.Status.Allowed),
				Fix:     fmt.Sprintf("set rows[%q].status to one of %s", name, strings.Join(c.in.Rules.Status.Allowed, ", ")),
			})
		}

		for i, source := range row.Sources {
			c.checkLabelBudget(name, i, source)
			c.checkSeriesBudget(name, i, source)
		}
	}
}

// checkRegistryAgainstPolicy reports what the registry package already knows how
// to check against the rule set — an unknown store, a missing locator, an observed
// count above its own authored bound — so one rule is not implemented twice with
// two different messages.
func (c *checker) checkRegistryAgainstPolicy() {
	violations := registry.Sorted(registry.ValidateAgainst(c.in.Registry, c.in.Rules.Policy()))
	for _, v := range violations {
		finding := Violation{
			Code:    CodeStoreUnknown,
			Rule:    "rules.stores.allowed",
			Row:     v.Row,
			Subject: v.Field,
			Detail:  strings.TrimPrefix(v.String(), fmt.Sprintf("rows[%q].", v.Row)),
			Source:  c.in.Registry.Rows[v.Row].Producer,
		}
		switch v.Field {
		case "store":
			finding.Fix = fmt.Sprintf("add the value to stores.allowed in .paul/rules.yaml, or set rows[%q].sources[%d].store to a store this project lists", v.Row, v.Source)
		case "locator":
			finding.Code = CodeStoreLocator
			finding.Rule = "rules.stores.name_is_locator"
			finding.Fix = fmt.Sprintf("give rows[%q].sources[%d] a locator in the store's own dialect, or list the store in stores.name_is_locator if its name is already the coordinates", v.Row, v.Source)
		case "series_observed":
			finding.Code = CodeBudgetObserved
			finding.Rule = "rules.budget.enforce_bound"
			finding.Fix = fmt.Sprintf("narrow the label domain of rows[%q].sources[%d], or raise its cardinality_bound in the same change with a reason", v.Row, v.Source)
		default:
			finding.Rule = "S1 / rules.yaml"
			finding.Fix = "fix the field the rule set names"
		}
		if v.Source >= 0 {
			finding.Subject = v.Field
		}
		c.add(finding)
	}
}

// checkLabelBudget keeps a label set inside the budget and out of the identifiers
// whose value set is unbounded.
func (c *checker) checkLabelBudget(name string, i int, source registry.Source) {
	budget := c.in.Rules.Budget.MaxLabelsPerFamily
	if len(source.Labels) > budget {
		c.add(Violation{
			Code:    CodeBudgetLabels,
			Rule:    "rules.budget.max_labels_per_family",
			Row:     name,
			Subject: fmt.Sprintf("sources[%d].labels", i),
			Detail: fmt.Sprintf("the %s home of %q carries %d labels (%s), over the budget of %d",
				source.Store, name, len(source.Labels), strings.Join(source.Labels, ", "), budget),
			Fix:    "drop a label, or raise budget.max_labels_per_family in .paul/rules.yaml if the label really is a dimension of this data point",
			Source: c.in.Registry.Rows[name].Producer,
		})
	}
	for _, label := range source.Labels {
		if !c.in.Rules.UnboundedLabel(label) {
			continue
		}
		c.add(Violation{
			Code:    CodeBudgetUnbounded,
			Rule:    "rules.budget.forbid_unbounded_labels",
			Row:     name,
			Subject: label,
			Detail:  fmt.Sprintf("label %q has an unbounded value set, so it multiplies the family without limit", label),
			Fix:     fmt.Sprintf("remove %q from the labels of rows[%q]: an identifier belongs in a fact payload, not in a label", label, name),
			Source:  c.in.Registry.Rows[name].Producer,
		})
	}
}

// checkSeriesBudget compares one source's authored bound and generated count with
// the rule set's ceiling.
//
// Two numbers answer two questions: the authored bound says a new symbol set will
// fit before it runs, and the observed count says a label took on more values than
// anybody declared. One cannot do both, which is why the model carries both.
func (c *checker) checkSeriesBudget(name string, i int, source registry.Source) {
	budget := c.in.Rules.Budget.MaxSeriesPerFamily

	if source.CardinalityBound == nil {
		if len(source.Labels) > 0 {
			c.notice("%s sources[%d] has labels %s and no cardinality_bound: the pre-run budget cannot be checked for it", name, i, listQuoted(source.Labels))
		}
	} else {
		bound := *source.CardinalityBound
		if bound > budget {
			c.add(Violation{
				Code:    CodeBudgetBound,
				Rule:    "rules.budget.max_series_per_family",
				Row:     name,
				Subject: fmt.Sprintf("sources[%d].cardinality_bound", i),
				Detail:  fmt.Sprintf("the authored bound allows %d series, over the budget of %d", bound, budget),
				Fix:     "narrow the label domains, or raise budget.max_series_per_family in .paul/rules.yaml with a reason",
				Source:  c.in.Registry.Rows[name].Producer,
			})
		}
	}

	if source.SeriesObserved != nil && *source.SeriesObserved > budget {
		c.add(Violation{
			Code:    CodeBudgetObserved,
			Rule:    "rules.budget.max_series_per_family",
			Row:     name,
			Subject: fmt.Sprintf("sources[%d].max_series_per_family", i),
			Detail: fmt.Sprintf("the observed %d series is over the budget of %d",
				*source.SeriesObserved, budget),
			Fix:    "narrow the label domains, or raise budget.max_series_per_family in .paul/rules.yaml with a reason",
			Source: c.in.Registry.Rows[name].Producer,
		})
	}
}
