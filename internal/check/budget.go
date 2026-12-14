package check

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// checkBudget enforces the rule set's vocabulary and its cardinality budget.
//
// The budget is checked twice on purpose. The authored bound is checked before a
// run: it is what says a new symbol set will fit. The observed count is checked
// after one: it is what says a label took on more values than anybody declared.
// One number cannot do both jobs, which is why the registry carries two fields.
func (c *checker) checkBudget() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]

		if len(row.Labels) > c.in.Rules.Budget.MaxLabelsPerFamily {
			c.add(Violation{
				Code:    CodeBudgetLabels,
				Rule:    "rules.budget.max_labels_per_family",
				Row:     name,
				Subject: strings.Join(row.Labels, ","),
				Detail: fmt.Sprintf("the family carries %d labels, over the budget of %d",
					len(row.Labels), c.in.Rules.Budget.MaxLabelsPerFamily),
				Fix: "drop a label, or raise budget.max_labels_per_family in .paul/rules.yaml if the label is really a dimension of this family",
			})
		}

		for _, label := range row.Labels {
			if !c.in.Rules.UnboundedLabel(label) {
				continue
			}
			c.add(Violation{
				Code:    CodeBudgetUnbounded,
				Rule:    "rules.budget.forbid_unbounded_labels",
				Row:     name,
				Subject: label,
				Detail:  fmt.Sprintf("label %s has an unbounded value set, so it multiplies the family without limit", label),
				Fix:     fmt.Sprintf("remove %s from the labels of %s: an unbounded value belongs in an event, not in a Prometheus label", label, name),
			})
		}

		if row.Store != "" && !c.in.Rules.StoreAllowed(row.Store) {
			c.add(Violation{
				Code:    CodeStoreUnknown,
				Rule:    "rules.stores.allowed",
				Row:     name,
				Subject: row.Store,
				Detail:  fmt.Sprintf("store %q is not one of %v", row.Store, c.in.Rules.Stores.Allowed),
				Fix:     fmt.Sprintf("set rows[%q].store to %s", name, strings.Join(c.in.Rules.Stores.Allowed, " or ")),
			})
		}

		if row.Status != "" && !c.in.Rules.StatusAllowed(string(row.Status)) {
			c.add(Violation{
				Code:    CodeStatusUnknown,
				Rule:    "rules.status.allowed",
				Row:     name,
				Subject: string(row.Status),
				Detail:  fmt.Sprintf("status %q is not one of %v", row.Status, c.in.Rules.Status.Allowed),
				Fix:     fmt.Sprintf("set rows[%q].status to %s", name, strings.Join(c.in.Rules.Status.Allowed, ", ")),
			})
		}

		if !row.IsEvent() {
			c.checkSeriesBudget(name, row)
		}
	}
}

// checkSeriesBudget checks one family's authored bound and observed count against
// max_series_per_family.
func (c *checker) checkSeriesBudget(name string, row registry.Row) {
	observed := c.observedSeries(name, row)
	budget := c.in.Rules.Budget.MaxSeriesPerFamily

	if row.CardinalityBound == "" {
		if len(row.Labels) > 0 {
			c.notice("%s has labels %s and no cardinality_bound: the pre-run budget cannot be checked, only the observed count", name, listQuoted(row.Labels))
		}
	} else if bound, ok := boundTotal(row.CardinalityBound); !ok {
		c.add(Violation{
			Code:    CodeBudgetBound,
			Rule:    "S1 cardinality_bound / rules.budget.max_series_per_family",
			Row:     name,
			Subject: row.CardinalityBound,
			Detail:  fmt.Sprintf("the authored bound %q does not end in a number paul can check", row.CardinalityBound),
			Fix:     `write it as an expression over the label domains ending in its total, such as "symbols(30) * sides(2) = 60"`,
		})
	} else {
		if bound > budget {
			c.add(Violation{
				Code:    CodeBudgetBound,
				Rule:    "rules.budget.max_series_per_family",
				Row:     name,
				Subject: row.CardinalityBound,
				Detail:  fmt.Sprintf("the authored bound allows %d series, over the budget of %d", bound, budget),
				Fix:     "narrow the label domains, or raise budget.max_series_per_family in .paul/rules.yaml with a reason",
			})
		}
		if observed > bound {
			c.add(Violation{
				Code:    CodeBudgetObserved,
				Rule:    "S1 cardinality_bound / rules.budget.max_series_per_family",
				Row:     name,
				Subject: row.CardinalityBound,
				Detail:  fmt.Sprintf("the exposition showed %d series, over the authored bound of %d", observed, bound),
				Fix:     "find which label took on more values than the bound declares, then fix the label set or widen the bound with a reason",
			})
		}
	}

	if observed > budget {
		c.add(Violation{
			Code:    CodeBudgetObserved,
			Rule:    "rules.budget.max_series_per_family",
			Row:     name,
			Subject: strconv.Itoa(observed),
			Detail:  fmt.Sprintf("the exposition showed %d series, over the budget of %d", observed, budget),
			Fix:     "narrow the label domains, or raise budget.max_series_per_family in .paul/rules.yaml with a reason",
		})
	}
}

// boundTotal reads the total out of an authored cardinality bound.
//
// The bound is an expression over label domains that ends in its total
// ("symbols(30) * sides(2) = 60"), because that is what a reviewer can check
// against a dashboards query. A bound paul cannot reduce to a number cannot be
// checked against the budget, and a budget nobody checks is the failure this
// field exists to prevent.
func boundTotal(bound string) (int, bool) {
	total := strings.TrimSpace(bound)
	if i := strings.LastIndex(total, "="); i >= 0 {
		total = strings.TrimSpace(total[i+1:])
	}
	n, err := strconv.Atoi(total)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
