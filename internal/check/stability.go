package check

import (
	"fmt"
	"sort"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// checkStability enforces stability as a dependency rule, not a label (R3).
//
// Two shapes, and the second is what makes the first worth having:
//
//   - R3.1 — a row that promises something to a consumer may not carry a word the
//     project listed in stability.forbidden_words_in_public_names. The list is the
//     project's: paul ships it empty, because a word that matters to one domain
//     means nothing to the other six (DOC2).
//   - R3.2 — a row at one level may not share its producer group with a row at a
//     level the rule set forbids it to depend on. A promise kept in the same
//     module as an experiment is one refactor away from being dropped, and the
//     module is a string both rows carry, so no call graph is needed.
//
// Neither rule looks at the shape of a row: stability describes the promise, not
// the store, so an event row is bound exactly as a series row is (R3.3).
func (c *checker) checkStability() {
	c.checkForbiddenWords()
	c.checkSharedProducerGroups()
}

// checkForbiddenWords reports a promised row whose name carries a word this
// project forbids in a public name (R3.1, R3.3).
func (c *checker) checkForbiddenWords() {
	if len(c.in.Rules.Stability.ForbiddenWordsInPublicNames) == 0 {
		// paul ships no words of its own: with an empty list there is nothing to
		// enforce, and inventing a default here is precisely what DOC2 forbids.
		return
	}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.Stability != registry.StabilityPublic {
			continue
		}
		for _, word := range c.in.Rules.ForbiddenWordsIn(name) {
			c.add(Violation{
				Code:    CodeStabilityWord,
				Rule:    "R3.1 / rules.stability.forbidden_words_in_public_names",
				Row:     name,
				Subject: word,
				Detail: fmt.Sprintf("the %s row %q carries the word %q, which this project forbids in a public name",
					row.Stability, name, word),
				Fix: fmt.Sprintf("rename rows[%q] without %q, or move it to a level that does not promise the name", name, word),
			})
		}
	}
}

// checkSharedProducerGroups reports a row at one level sharing its producer group
// with a row at a level it may not depend on (R3.2, R3.3).
//
// The rule is read entirely from the rule set: which directions are forbidden
// (stability.forbidden_dependencies), whether the group comparison applies at all
// (stability.forbid_shared_producer_group) and which groups the project accepted
// (stability.allow_shared_producer_group).
func (c *checker) checkSharedProducerGroups() {
	rules := c.in.Rules.Stability
	if !rules.ForbidSharedProducerGroup || len(rules.ForbiddenDependencies) == 0 {
		return
	}

	// group -> level -> rows, over the rows that name a module at all. A row with
	// no producer group carries no evidence of what keeps it alive, so it cannot be
	// judged by this rule.
	groups := map[string]map[string][]string{}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.ProducerGroup == "" || row.Stability == "" {
			continue
		}
		if groups[row.ProducerGroup] == nil {
			groups[row.ProducerGroup] = map[string][]string{}
		}
		groups[row.ProducerGroup][row.Stability] = append(groups[row.ProducerGroup][row.Stability], name)
	}

	names := make([]string, 0, len(groups))
	for group := range groups {
		names = append(names, group)
	}
	sort.Strings(names)

	for _, group := range names {
		if c.in.Rules.SharedGroupAllowed(group) {
			continue
		}
		for _, dep := range rules.ForbiddenDependencies {
			for _, promised := range groups[group][dep.From] {
				experiments := groups[group][dep.On]
				if len(experiments) == 0 {
					continue
				}
				sort.Strings(experiments)
				c.add(Violation{
					Code:    CodeStabilityGroup,
					Rule:    "R3.2 / rules.stability.forbidden_dependencies + forbid_shared_producer_group",
					Row:     promised,
					Subject: group,
					Detail: fmt.Sprintf("the %s row %q shares producer group %q with the %s row%s %s, so the promise is kept in the same module as what it may not rest on",
						dep.From, promised, group, dep.On, plural(len(experiments)), listQuoted(experiments)),
					Fix:    fmt.Sprintf("move one of them to its own module, or list %q in stability.allow_shared_producer_group with a reason a reviewer accepted", group),
					Source: c.in.Registry.Rows[promised].Producer,
				})
			}
		}
	}
}
