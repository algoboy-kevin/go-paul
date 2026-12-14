package check

import (
	"fmt"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// authoredRequirement is one field the authored half must carry, and the fix a
// reader can apply without looking up S1.
type authoredRequirement struct {
	field   string
	what    string
	missing func(registry.Row) bool
	hint    string
}

// authoredRequirements is the authored half, field by field. A row that gen has
// just discovered carries none of these: gen cannot invent intent, so the row
// arrives as status proposed and check reports the gap by name (R1.3).
var authoredRequirements = []authoredRequirement{
	{
		field:   "tier",
		what:    "who may read it",
		missing: func(r registry.Row) bool { return r.Tier == nil },
		hint:    "0 core, 1 portfolio or 2 strategy",
	},
	{
		field:   "store",
		what:    "where it lives",
		missing: func(r registry.Row) bool { return r.Store == "" },
		hint:    "prometheus for a series, parquet for an event",
	},
	{
		field:   "definition",
		what:    "what it measures",
		missing: func(r registry.Row) bool { return r.Definition == "" },
		hint:    "the measurement, not a code symbol",
	},
	{
		field:   "owner",
		what:    "who answers for it",
		missing: func(r registry.Row) bool { return r.Owner == "" },
		hint:    "the person a consumer asks when it breaks",
	},
	{
		field:   "status",
		what:    "whether it is meant to exist",
		missing: func(r registry.Row) bool { return r.Status == "" },
		hint:    "active, idle, deprecated or proposed",
	},
}

// checkAuthored reports every row whose authored half is missing a field, naming
// the row, the field and the fix (R1.3).
func (c *checker) checkAuthored() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		for _, req := range authoredRequirements {
			if !req.missing(row) {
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
// A row whose series is absent is judged by its authored status, which is the
// whole reason emission and intent are separate fields: absent + active is a dead
// series, absent + idle is a vector that has not observed yet and is counted
// instead of failed, absent + deprecated is what deprecation looks like, and
// absent + proposed is a row nobody has authored yet (reported by R1.3, not
// here).
func (c *checker) checkDrift() {
	if c.in.Drift {
		for _, d := range c.in.Descriptors {
			if _, ok := c.in.Registry.Rows[d.Name]; ok {
				continue
			}
			where := "the exposition"
			if d.Producer != "" {
				where = d.Producer
			}
			c.add(Violation{
				Code:    CodeDriftNoRow,
				Rule:    "R2.1",
				Subject: d.Name,
				Detail:  fmt.Sprintf("%s is declared at %s and has no row in the registry", d.Name, where),
				Fix:     fmt.Sprintf("run paul gen to add rows[%q], then author its tier, store, definition and owner", d.Name),
				Source:  d.Producer,
			})
		}
	}

	if c.in.Partial {
		// Silence from an exposition-only view proves nothing (R5.4): counting a row
		// dead here would report every unobserved vector as a failure on day one.
		return
	}

	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.IsEvent() {
			// An event is not a Prometheus series: the exposition cannot speak about it,
			// so its row is not dead and not idle, it is simply elsewhere (R7).
			continue
		}
		if !c.absent(name, row) {
			if c.in.Drift && row.Emitted == registry.EmittedAbsent {
				c.notice("stale: %s is in the exposition with %d series, but the registry records emitted: absent -- run paul gen",
					name, c.observedSeries(name, row))
			}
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
				Detail:  c.absenceDetail(name),
				Fix:     fmt.Sprintf("restore the series, or set rows[%q].status to idle (with a why line saying when it first emits) or deprecated, or delete the row", name),
			})
		case registry.StatusIdle:
			// The exemption is counted and printed, never silently skipped.
			c.report.IdleCount++
			c.report.IdleRows = append(c.report.IdleRows, name)
		}
	}
}

// absenceDetail says where the absence was seen, because "absent" from a live
// scrape and "absent" from the registry's own record are different evidence.
func (c *checker) absenceDetail(name string) string {
	if c.in.Drift {
		return fmt.Sprintf("the exposition has no series of %s, and its status is active", name)
	}
	return fmt.Sprintf("the registry records no series of %s (emitted: absent), and its status is active", name)
}

// listQuoted renders names for a message, deterministically.
func listQuoted(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, fmt.Sprintf("%q", name))
	}
	return strings.Join(quoted, ", ")
}
