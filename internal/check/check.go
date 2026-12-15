package check

import (
	"fmt"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Finding codes. They are stable identifiers for a kind of violation, so a
// reviewer, a dashboard or a report can count one kind without parsing prose. The
// rule each code enforces is carried separately, in Violation.Rule.
const (
	CodeRegistrySchema          = "registry.schema"
	CodeAuthoredMissing         = "authored.missing"
	CodeDriftNoRow              = "drift.no-row"
	CodeDriftAbsent             = "drift.absent"
	CodeDeadGrowth              = "ratchet.dead-growth"
	CodeStabilityWord           = "stability.forbidden-word"
	CodeStabilityGroup          = "stability.shared-producer-group"
	CodeStrictDeclared          = "strict.declared-public"
	CodeNamingCounter           = "naming.counter-suffix"
	CodeNamingUnit              = "naming.unit"
	CodeNamingCase              = "naming.case"
	CodeNamingPrefix            = "naming.required-prefix"
	CodeNamingColumn            = "naming.column-case"
	CodeNamingCreatedAt         = "naming.require-created-at"
	CodeNamingPartition         = "naming.require-partition-key"
	CodeNamingTopic             = "naming.topic-pattern"
	CodeNamingUnknownLabels     = "naming.unknown-labels"
	CodeBudgetLabels            = "budget.labels"
	CodeBudgetBound             = "budget.bound"
	CodeBudgetObserved          = "budget.observed"
	CodeBudgetUnbounded         = "budget.unbounded-label"
	CodeStoreUnknown            = "store.not-allowed"
	CodeStoreLocator            = "store.locator-missing"
	CodeStatusUnknown           = "status.not-allowed"
	CodeEnvelopeField           = "event.envelope-field"
	CodeEnvelopeUnset           = "event.envelope-unset"
	CodeEnvelopeOverrideInvalid = "event.envelope-override-invalid"
	CodeColumnType              = "event.column-type"
	CodeEvUnobserved            = "event.ev-unobserved"
	CodeEvUndeclared            = "event.ev-undeclared"
	CodeSchemaMissing           = "event.schema-missing"
	CodeUndeclaredType          = "event.undeclared-type"
	CodeColumnUndeclared        = "event.column-undeclared"
	CodeEvMismatch              = "event.ev-mismatch"
)

// Violation is one finding, addressed the way a reader can act on it: what is
// wrong, which row or field it is about, which rule it breaks, and the fix.
type Violation struct {
	// Code is the stable identifier of this kind of finding.
	Code string

	// Rule is the requirement or rules-file key the code enforces.
	Rule string

	// Row is the registry row the finding is about, empty when the finding is
	// about something that has no row yet (a descriptor).
	Row string

	// Subject is the narrower thing at fault: a field name, a word, a label, a
	// producer group, a column, a store.
	Subject string

	// Detail says what is wrong, in one sentence.
	Detail string

	// Fix says what a reader would change, in one sentence.
	Fix string

	// Source is the file the finding points at (a producer file:line, or the
	// registry file), used to decide whether a --diff ratchet grandfathers it.
	Source string

	// Grandfathered is true when the same violation stood at the revision --diff
	// named, so this change did not introduce it.
	Grandfathered bool
}

// String renders one finding on one line.
func (v Violation) String() string {
	parts := []string{v.Code}
	if v.Row != "" {
		parts = append(parts, "row "+v.Row)
	}
	if v.Subject != "" && v.Subject != v.Row {
		parts = append(parts, "subject "+v.Subject)
	}
	parts = append(parts, "("+v.Rule+")")
	return strings.Join(parts, "  ")
}

// Report is one check run: the verdict, its evidence and the counts the ratchet
// is judged by.
type Report struct {
	// Rows is how many rows the registry carries.
	Rows int

	// View is how much of the estate the registry recorded it could see.
	View string

	// Partial is true when this run cannot judge absence: either the registry was
	// written by an evidence-only run, or this run reads only an exposition
	// (R5.4).
	Partial bool

	// DriftChecked is true when descriptors and observations were supplied.
	DriftChecked bool

	// Ratchet is true when a base revision was loaded.
	Ratchet bool

	// Violations are every finding, grandfathered and failing.
	Violations []Violation

	// DeadCount is the number of rows whose primary source is absent while their
	// authored status says active.
	DeadCount int

	// IdleCount is the number of rows whose primary source is absent while their
	// authored status says idle. Idle is the exemption, so the count is printed on
	// every run instead of being silently skipped.
	IdleCount int

	// IdleRows names the exempt rows, so an exemption cannot grow quietly.
	IdleRows []string

	// UnknownCount is the number of rows whose absence could not be judged at all:
	// nobody looked at their store, so the verdict is declared.
	UnknownCount int

	// ScopedCount is the number of rows the evidence does not show that are
	// outside what the artefact could speak to: their declaration sits in a file
	// no observed family comes from, so the artefact never reached them. Their
	// absence is artefact-scoped, not a death, and they are not counted in
	// DeadCount.
	ScopedCount int

	// ScopedRows names those rows, so the caveat is checkable rather than a
	// number nobody can trace.
	ScopedRows []string

	// DeferredUnexercised names the `family: dynamic` sites this run's evidence
	// attributed nothing to: either the artefact never reached the site (the
	// deferral is unexercised, not stale) or it did and the entry is stale.
	DeferredUnexercised []string

	// DeadBaseline and DeadDelta are the ratchet: the dead count at the base
	// revision and the change since it. They are zero when no base was loaded.
	DeadBaseline int
	DeadDelta    int

	// Notices are things a reader must know that are not violations: a check that
	// could not run, or a registry that is stale rather than wrong.
	Notices []string
}

// Failing returns the violations this run fails on.
func (r Report) Failing() []Violation {
	out := make([]Violation, 0, len(r.Violations))
	for _, v := range r.Violations {
		if !v.Grandfathered {
			out = append(out, v)
		}
	}
	return out
}

// Grandfathered returns the violations the base revision already had.
func (r Report) Grandfathered() []Violation {
	out := make([]Violation, 0, len(r.Violations))
	for _, v := range r.Violations {
		if v.Grandfathered {
			out = append(out, v)
		}
	}
	return out
}

// OK is the verdict: no failing violation.
func (r Report) OK() bool { return len(r.Failing()) == 0 }

// Input is everything one check run reads. It is a value, not a set of files, so
// the whole checker is testable without a repository.
type Input struct {
	// Registry is the committed contract, and RegistryDoc the exact bytes it was
	// read from (checked against SchemaDoc).
	Registry    registry.Registry
	RegistryDoc []byte
	SchemaDoc   []byte

	// RegistryPath is where those bytes came from, for messages and for the
	// ratchet.
	RegistryPath string

	// Rules is the policy half of the contract.
	Rules Rules

	// TypeRegistry is the declared type registry --type-registry supplied, nil
	// when the flag was absent. With a registry supplied and
	// rules.events.require_declared_type true, every fact row is judged against
	// it and the 0.1.0 notice is retired (R11, S4); without one, the notice
	// stands and no type-registry finding is raised (R11.6).
	TypeRegistry *TypeRegistry

	// Descriptors and Observations are what an extractor found this run. They are
	// empty when Drift is false.
	Descriptors  []registry.Descriptor
	Observations []registry.Observation

	// Drift is true when declarations and evidence were supplied, so R2.1 and
	// R2.2 can be judged at all.
	Drift bool

	// Partial is true when absence cannot be judged: an evidence-only run, or a
	// registry written by one.
	Partial bool

	// Strict is true when --strict asked for every promise to be proven, and the
	// rule set agrees that an unverified public row is a failure.
	Strict bool

	// Root is the source tree the descriptors came from, for the ratchet.
	Root string

	// Base is the revision --diff named, nil when the ratchet is off.
	Base *Base
}

// Run checks one estate and returns the verdict.
//
// It reads in, writes nothing, and returns an error only when the contract itself
// cannot be read (a schema that does not parse). A violation is not an error: it
// is the answer.
func Run(in Input) (Report, error) {
	c := &checker{in: in, report: Report{
		Rows:         len(in.Registry.Rows),
		View:         string(in.Registry.View),
		Partial:      in.Partial || in.Registry.View == registry.ViewPartial,
		DriftChecked: in.Drift,
		Ratchet:      in.Base != nil,
	}, seen: map[string]registry.Observation{}}
	for _, o := range in.Observations {
		c.seen[familyKey(o.Store, o.Family)] = o
	}
	c.span, c.reached = c.evidenceSpan()

	if !in.Drift {
		c.notice("drift not checked: no declarations and no evidence were supplied, so a descriptor with no row (R2.1) and a row with no evidence (R2.2) are not judged")
	}
	if c.report.Partial && in.Drift {
		c.notice("absence not judged: an evidence-only view cannot see a data point that has not observed yet, so no row is called dead or idle (R5.4)")
	}

	if err := c.checkRegistrySchema(); err != nil {
		return Report{}, err
	}
	c.checkAuthored()
	c.checkDrift()
	c.checkStability()
	// Before the per-fact checks: an estate with a fact home and no envelope has
	// nothing for them to compare against, and saying so once is the finding
	// (R10.1, S3).
	c.checkEnvelopeUnset()
	// Before the per-fact checks for the same reason: an override is verified
	// against the registry once, and the per-field judgement below applies only
	// the ones that resolved (R13.2, R13.3 / S3).
	c.checkEnvelopeOverrides()
	c.checkEvents()
	c.checkRules()
	c.checkNaming()
	c.checkDynamicLabels()
	c.checkStrict()
	c.applyRatchet()
	c.sortViolations()
	return c.report, nil
}

// checker carries the input and the report through one run.
type checker struct {
	in     Input
	report Report
	// seen is the evidence's observations by store and family.
	seen map[string]registry.Observation
	// span is the rows this run's evidence could speak to, by store, and reached
	// is the declaration files it demonstrated, by store. Both are computed once,
	// because they are one pass over the same two facts.
	span    map[string]map[string]bool
	reached map[string]map[string]bool

	// envelopeOverrides is the subset of rules.events.envelope_overrides this run
	// verified against the registry, by row and envelope field (R13.2, R13.3 /
	// S3). A mapping that did not resolve is absent: its finding is already in the
	// report, and applying it would pass a field nothing satisfies.
	envelopeOverrides map[string]map[string]Override
}

func (c *checker) add(v Violation) { c.report.Violations = append(c.report.Violations, v) }

func (c *checker) notice(format string, args ...any) {
	c.report.Notices = append(c.report.Notices, fmt.Sprintf(format, args...))
}

// sortViolations makes the report deterministic: the file order of a map is not a
// report.
func (c *checker) sortViolations() {
	sort.SliceStable(c.report.Violations, func(i, j int) bool {
		a, b := c.report.Violations[i], c.report.Violations[j]
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		if a.Row != b.Row {
			return a.Row < b.Row
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Detail < b.Detail
	})
	sort.Strings(c.report.IdleRows)
}

// familyKey is how a store and a family name one home. The separator cannot
// appear in either, so two homes cannot collide into one key.
func familyKey(store, family string) string { return store + "\x00" + family }

// checkRegistrySchema validates the committed bytes against the committed schema.
//
// gen validates the file it writes; this validates the file as committed, which is
// the one a reader trusts. A row paul can read but the schema forbids is still a
// broken contract: a required field that went missing is exactly the kind of quiet
// loss the schema exists to stop.
func (c *checker) checkRegistrySchema() error {
	if len(c.in.SchemaDoc) == 0 || len(c.in.RegistryDoc) == 0 {
		c.notice("registry schema not checked: no schema was supplied")
		return nil
	}
	defects, err := registry.ValidateDocument(c.in.SchemaDoc, c.in.RegistryDoc)
	if err != nil {
		return fmt.Errorf("registry schema: %w", err)
	}
	for _, d := range defects {
		v := Violation{
			Code:    CodeRegistrySchema,
			Rule:    "S1 / .paul/schema/registry.schema.json",
			Subject: d.Path,
			Detail:  fmt.Sprintf("%s: %s", d.Path, d.Problem),
			Fix:     "fix the row in .paul/registry.json, or run paul gen to rewrite the generated half",
		}
		if row, ok := c.rowOfPath(d.Path); ok {
			v.Row = row
		} else {
			v.Source = c.in.RegistryPath
		}
		c.add(v)
	}
	return nil
}

// rowOfPath returns the row name a schema defect path is under, if any. Row names
// are matched against the registry rather than split on a separator, so a name
// that contains one is still found.
func (c *checker) rowOfPath(path string) (string, bool) {
	const prefix = "rows."
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	rest := path[len(prefix):]
	best := ""
	for _, name := range c.in.Registry.Names() {
		if rest == name || strings.HasPrefix(rest, name+".") || strings.HasPrefix(rest, `["`+name+`"]`) {
			if len(name) > len(best) {
				best = name
			}
		}
	}
	return best, best != ""
}

// presence reports what this run knows about one prometheus source: whether the
// family is there, and whether anybody looked at all.
//
// A verdict of declared says no adapter for that store ran, so the registry is
// silent rather than absent and the second return is false. Conflating the two is
// the failure this product exists to prevent (R4).
func (c *checker) presence(name string, source registry.Source) (present, known bool) {
	if c.in.Drift {
		_, seen := c.seen[familyKey(source.Store, source.Family(name))]
		return seen, true
	}
	switch source.Verdict {
	case registry.VerdictVerified:
		return true, true
	case registry.VerdictMissing:
		return false, true
	default:
		return false, false
	}
}

// proven reports whether the registry itself records evidence for a source, which
// is what --strict asks about.
func proven(source registry.Source) bool {
	return source.Verdict == registry.VerdictVerified
}

// listQuoted renders names for a message, deterministically.
func listQuoted(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, fmt.Sprintf("%q", name))
	}
	return strings.Join(quoted, ", ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// sortedByName returns names in ascending order. Findings and notices are appended
// while a map is walked, so fixing the order here keeps two runs over the same
// registry writing the same report, and keeps a review diff of two reports a diff
// of the facts rather than of Go's map order.
func sortedByName(names []string) []string {
	out := make([]string, len(names))
	copy(out, names)
	sort.Strings(out)
	return out
}

// sortedKeys returns a count map's keys in ascending order. A finding is appended
// while a map is walked, so fixing the order here keeps two runs over the same
// registry writing the same report, and keeps a review diff of two reports a diff of
// the facts rather than of Go's map order.
func sortedKeys(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
