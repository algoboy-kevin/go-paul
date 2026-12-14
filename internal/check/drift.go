package check

import (
	"fmt"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// authoredRequirement is one field the authored half must carry, and the fix a
// reader can apply without looking up S1.
type authoredRequirement struct {
	field string
	what  string
	hint  string
}

// authoredRequirements is the authored half, field by field. A row that gen has
// just discovered carries none of these: gen cannot invent intent, so the row
// arrives as status proposed and check reports the gap by name (R1.3).
//
// shape and unit are absent from this list on purpose: they are enforced by
// registry.Load, which refuses an adopted row without them, so a row this checker
// can see never lacks them and repeating the rule here would be a second place to
// keep in step.
var authoredRequirements = []authoredRequirement{
	{
		field: "stability",
		what:  "what paul promises a consumer",
		hint:  `one of "public", "internal" or "experimental"`,
	},
	{
		field: "definition",
		what:  "what it measures",
		hint:  "the measurement, not a code symbol",
	},
	{
		field: "owner",
		what:  "who answers for it",
		hint:  "the person a consumer asks when it breaks",
	},
}

// missing reports whether the authored half of row lacks field.
func missingAuthored(row registry.Row, field string) bool {
	switch field {
	case "stability":
		return row.Stability == ""
	case "definition":
		return strings.TrimSpace(row.Definition) == ""
	case "owner":
		return strings.TrimSpace(row.Owner) == ""
	}
	return false
}

// checkAuthored reports every row whose authored half is missing a field, naming
// the row, the field and the fix (R1.3).
func (c *checker) checkAuthored() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		for _, req := range authoredRequirements {
			if !missingAuthored(row, req.field) {
				continue
			}
			c.add(Violation{
				Code:    CodeAuthoredMissing,
				Rule:    "R1.3 / S1 authored half",
				Row:     name,
				Subject: req.field,
				Detail:  fmt.Sprintf("the authored half does not say %s: %s is missing", req.what, req.field),
				Fix:     fmt.Sprintf("add %q to rows[%q] in .paul/registry.json: %s", req.field, name, req.hint),
			})
		}
	}
}

// checkDrift reports drift in both directions and counts the rows that are absent
// with intent (R2.1, R2.2).
//
// A row is judged by its authored status, which is the whole reason intent and
// evidence are separate fields: absent + active is a dead data point, absent +
// idle is something that has not observed yet and is counted instead of failed,
// absent + deprecated is what deprecation looks like, and absent + proposed is a
// row nobody has adopted yet (reported by R1.3, not here).
func (c *checker) checkDrift() {
	if c.in.Drift {
		c.checkDescriptors()
		c.checkDeferred()
	}

	if c.report.Partial {
		// Silence from an evidence-only view proves nothing (R5.4): counting a row
		// dead here would report every unobserved data point as a failure on day
		// one.
		return
	}

	scoped := map[string]int{}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		// A row is judged through its authoritative home, and only when that home is
		// the store this evidence speaks about. A row whose primary home is a table
		// in a warehouse is neither dead nor idle here: the exposition cannot testify
		// about a store it never read (R7 follows the shape, R2 follows the store
		// that was read). A replica in the exposition is not the data point either.
		primary, count := row.Primary()
		if count != 1 || primary.Store != registry.StorePrometheus {
			continue
		}
		present, known := c.presence(name, primary)
		if !known {
			// Nobody ever looked at this home: declared is not missing.
			c.report.UnknownCount++
			continue
		}
		if present {
			if primary.Verdict == registry.VerdictMissing && c.in.Drift {
				c.notice("stale: %s is in the evidence, but the registry records verdict: missing -- run paul gen", name)
			}
			continue
		}
		// The evidence does not show the row. Whether that is a death or a fact
		// about the capture is the span's question: an artefact that never
		// reached the row's declaration has not looked, and silence is not
		// absence (R2.2, R5.4).
		if !c.span[primary.Store][name] {
			c.report.ScopedCount++
			c.report.ScopedRows = append(c.report.ScopedRows, name)
			scoped[primary.Store]++
			continue
		}
		switch row.Status {
		case registry.StatusActive:
			c.report.DeadCount++
			c.add(Violation{
				Code:    CodeDriftAbsent,
				Rule:    "R2.2",
				Row:     name,
				Subject: name,
				Detail:  c.absenceDetail(name, primary),
				Fix: fmt.Sprintf("restore the data point, or set rows[%q].status to idle (with a reason saying when it first emits) or deprecated, or delete the row",
					name),
			})
		case registry.StatusIdle:
			// The exemption is counted and printed, never silently skipped.
			c.report.IdleCount++
			c.report.IdleRows = append(c.report.IdleRows, name)
		}
	}
	c.scopedNotices(scoped)
}

// scopedNotices says out loud how much of the store the artefact covered, per
// store that has rows outside its span. Without the sentence, `dead_count 0` on a
// narrow capture reads as a healthy estate instead of an unlooked one.
func (c *checker) scopedNotices(scoped map[string]int) {
	stores := make([]string, 0, len(scoped))
	for store := range scoped {
		stores = append(stores, store)
	}
	sort.Strings(stores)
	for _, store := range stores {
		covered, total := c.spanCount(store)
		c.notice("store %s: %d row(s) the evidence does not show are outside what this artefact reached (it covered %d of %d rows, %d%%): their absence is artefact-scoped, not a death (R2.2)",
			store, scoped[store], covered, total, percent(covered, total))
	}
}

// evidenceSpan returns the rows this run's evidence could speak to, by store, and
// the declaration files it demonstrated.
//
// With drift it is this run's own declarations and observations; without it, the
// registry's verdicts and producer positions, which is what `registry.Spans`
// computes for `paul inventory`. The rule is the same either way: a row is inside
// the span when the store showed it, or when the store showed another family
// declared at the same producer position.
func (c *checker) evidenceSpan() (map[string]map[string]bool, map[string]map[string]bool) {
	if !c.in.Drift {
		return registry.Spans(c.in.Registry), nil
	}
	reached := map[string]map[string]bool{}
	declaredStore := map[string]bool{}
	for _, d := range c.in.Descriptors {
		if d.Name == "" {
			continue
		}
		declaredStore[d.Store] = true
		if _, seen := c.seen[familyKey(d.Store, d.Name)]; !seen {
			continue
		}
		file := registry.ProducerFile(d.Producer)
		if file == "" {
			continue
		}
		if reached[d.Store] == nil {
			reached[d.Store] = map[string]bool{}
		}
		reached[d.Store][file] = true
	}
	span := map[string]map[string]bool{}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		file := registry.ProducerFile(row.Producer)
		for _, source := range row.Sources {
			if source.Store == "" {
				continue
			}
			if span[source.Store] == nil {
				span[source.Store] = map[string]bool{}
			}
			if _, seen := c.seen[familyKey(source.Store, source.Family(name))]; seen {
				span[source.Store][name] = true
				continue
			}
			// No declaration for this store reached the run at all, so there is
			// no position to scope by: the store's own answer stands.
			if file == "" || !declaredStore[source.Store] || reached[source.Store][file] {
				span[source.Store][name] = true
			}
		}
	}
	return span, reached
}

// spanCount returns how many of one store's data points are inside the span and
// how many name that store at all.
func (c *checker) spanCount(store string) (covered, total int) {
	for _, name := range c.in.Registry.Names() {
		for _, source := range c.in.Registry.Rows[name].Sources {
			if source.Store != store {
				continue
			}
			total++
			if c.span[store][name] {
				covered++
			}
		}
	}
	return covered, total
}

// checkDeferred reports a `family: dynamic` site this run's evidence attributed
// nothing to.
//
// The distinction is coverage, not the entry: when the artefact demonstrably
// reached the site's declaration and still shows no unclaimed family, the entry
// is stale and `paul gen` refuses it; when the artefact never reached the site,
// the deferral is merely unexercised, and a narrow capture is not evidence that
// the code rotted.
func (c *checker) checkDeferred() {
	declared := map[string]bool{}
	for _, d := range c.in.Descriptors {
		if d.Name != "" {
			declared[familyKey(d.Store, d.Name)] = true
		}
	}
	for _, d := range c.in.Descriptors {
		if !d.Deferred {
			continue
		}
		unclaimed := 0
		for key, o := range c.seen {
			if o.Store != d.Store || declared[key] {
				continue
			}
			unclaimed++
		}
		if unclaimed > 0 {
			continue
		}
		covered, total := c.spanCount(d.Store)
		c.report.DeferredUnexercised = append(c.report.DeferredUnexercised, d.Producer)
		if c.reached[d.Store][registry.ProducerFile(d.Producer)] {
			c.notice("naming.dynamic_names: %s deferred its families to the evidence, and this artefact reaches that declaration (it covered %d of %d rows, %d%%) yet names no unclaimed family there: the deferral is stale, and paul gen refuses it",
				d.Producer, covered, total, percent(covered, total))
			continue
		}
		c.notice("naming.dynamic_names: %s deferred its families to the evidence, and this artefact covered %d of %d rows (%d%%), so nothing was attributed; the deferral is unexercised, not stale",
			d.Producer, covered, total, percent(covered, total))
	}
}

// percent is a coverage ratio as a whole percentage, and 100 when there is
// nothing to miss.
func percent(covered, total int) int {
	if total == 0 {
		return 100
	}
	return covered * 100 / total
}

// checkDescriptors reports a declaration that no row claims (R2.1).
//
// A descriptor is routed to a row the way gen routes it: through the source that
// claims that family in that store, because a row may be named after the
// dashboard while the store knows the family by another name.
func (c *checker) checkDescriptors() {
	claimed := c.homeIndex()
	for _, d := range c.in.Descriptors {
		if d.Name == "" {
			continue
		}
		if _, ok := claimed[familyKey(d.Store, d.Name)]; ok {
			continue
		}
		where := "the source tree"
		if d.Producer != "" {
			where = d.Producer
		}
		c.add(Violation{
			Code:    CodeDriftNoRow,
			Rule:    "R2.1",
			Subject: d.Name,
			Detail:  fmt.Sprintf("%q is declared in %s for the %s store and no row claims that family", d.Name, where, d.Store),
			Fix:     fmt.Sprintf("run paul gen to add rows[%q], then author its stability, definition and owner", d.Name),
			Source:  d.Producer,
		})
	}
}

// homeIndex maps every home a row claims to the row that claims it.
func (c *checker) homeIndex() map[string]string {
	claimed := make(map[string]string, len(c.in.Registry.Rows))
	for _, name := range c.in.Registry.Names() {
		for _, source := range c.in.Registry.Rows[name].Sources {
			family := source.Family(name)
			if source.Store == "" || family == "" {
				continue
			}
			claimed[familyKey(source.Store, family)] = name
		}
	}
	return claimed
}

// absenceDetail says where the absence was seen, because "absent" from live
// evidence and "absent" from the registry's own record are different evidence.
func (c *checker) absenceDetail(name string, source registry.Source) string {
	if c.in.Drift {
		return fmt.Sprintf("the %s evidence has no %q family, and %s is active", source.Store, source.Family(name), name)
	}
	return fmt.Sprintf("the registry records verdict: missing for %s %q (as of %s), and %s is active",
		source.Store, source.Family(name), source.VerdictAsOf, name)
}
