package registry

import (
	"sort"
	"strings"
)

// StoreCount is one store's verdict tally: how many of the data points that name
// it as a home were verified, how many nobody looked at, and how many an adapter
// looked for and did not find.
//
// It answers the question the inventory exists for — "which of my stores is
// unverified?" — instead of leaving a reader to assume all of them are watched
// (R9.3).
//
// Covered and NotCovered answer the second question a tally of verdicts cannot:
// how much of the store the artefact that produced those verdicts could even
// speak to. A narrow capture that shows one package of a service leaves every
// other package's families `missing`, and a reader who sees only `18 missing`
// concludes the estate is dead when the truth is that the evidence was small.
type StoreCount struct {
	Store    string `json:"store"`
	Verified int    `json:"verified"`
	Declared int    `json:"declared"`
	Missing  int    `json:"missing"`

	// Covered is how many of this store's data points are inside the span the
	// evidence demonstrated: the data point itself was observed, or another
	// family declared at the same producer position was, which shows the
	// artefact reaches into that declaration.
	Covered int `json:"covered"`

	// NotCovered is the rest: data points whose declaration no observed family
	// shares, so the artefact never said anything about that file. Their
	// `missing` verdict is artefact-scoped, not a death.
	NotCovered int `json:"not_covered"`
}

// Total is the number of data points that name this store.
func (c StoreCount) Total() int { return c.Verified + c.Declared + c.Missing }

// CoveragePercent is how much of the store the artefact could speak to, rounded
// down, and 100 for a store with no data point at all (nothing is outside a span
// that has nothing to miss).
func (c StoreCount) CoveragePercent() int {
	total := c.Total()
	if total == 0 {
		return 100
	}
	return c.Covered * 100 / total
}

// Inventory counts one source per home, grouped by store, in store order. It is
// the model behind `inventory --by-store` and gen's per-store line; it reads the
// registry and decides nothing.
func Inventory(r Registry) []StoreCount {
	spans := Spans(r)
	counts := map[string]*StoreCount{}
	for _, name := range r.Names() {
		for _, source := range r.Rows[name].Sources {
			if source.Store == "" {
				continue
			}
			count := counts[source.Store]
			if count == nil {
				count = &StoreCount{Store: source.Store}
				counts[source.Store] = count
			}
			switch source.Verdict {
			case VerdictVerified:
				count.Verified++
			case VerdictMissing:
				count.Missing++
			default:
				// declared, and anything paul cannot classify: the honest bucket
				// is "nobody proved it", which is what declared means.
				count.Declared++
			}
			if spans[source.Store][name] {
				count.Covered++
			} else {
				count.NotCovered++
			}
		}
	}
	out := make([]StoreCount, 0, len(counts))
	for _, count := range counts {
		out = append(out, *count)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Store < out[j].Store })
	return out
}

// Spans reports, per store, which rows the evidence could speak to.
//
// A data point is inside a store's span when the store showed that data point
// (its verdict is verified), when it carries no producer position at all (nothing
// claims which file the evidence should have reached, so the store's own answer
// stands), or when the store showed another family declared at the same producer
// position: an artefact that reports one family from metrics/portfolio.go has
// demonstrated it reaches into that file, so a family declared there and absent is
// a fact about the estate. A family declared in a file no observed family comes
// from is outside the span — the artefact never reached that file, and its silence
// there is not evidence of a death.
//
// This is arithmetic on what the run already knows: the declarations' positions
// and the verdicts the evidence wrote. It is not a rule and adds no way for a
// project to widen or narrow it.
func Spans(r Registry) map[string]map[string]bool {
	demonstrated := demonstratedFiles(r)
	out := map[string]map[string]bool{}
	for _, name := range r.Names() {
		row := r.Rows[name]
		file := ProducerFile(row.Producer)
		for _, source := range row.Sources {
			if source.Store == "" {
				continue
			}
			if out[source.Store] == nil {
				out[source.Store] = map[string]bool{}
			}
			if source.Verdict == VerdictVerified || file == "" || demonstrated[source.Store][file] {
				out[source.Store][name] = true
			}
		}
	}
	return out
}

// demonstratedFiles returns, per store, the declaration files that store's
// evidence has shown itself able to speak to: the producer positions of the data
// points it verified.
func demonstratedFiles(r Registry) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, name := range r.Names() {
		row := r.Rows[name]
		file := ProducerFile(row.Producer)
		if file == "" {
			continue
		}
		for _, source := range row.Sources {
			if source.Store == "" || source.Verdict != VerdictVerified {
				continue
			}
			if out[source.Store] == nil {
				out[source.Store] = map[string]bool{}
			}
			out[source.Store][file] = true
		}
	}
	return out
}

// ProducerFile returns the file a producer position points at: `file:line` or
// `hand:file:line` without the line, and "" when the producer names no position.
//
// It is the unit of an artefact's span. A package is too coarse — a narrow
// capture can hold one file of a package — and a family is too fine: an unobserved
// vector writes nothing at all, so the only honest question is which declaration
// positions the artefact demonstrably reached.
func ProducerFile(producer string) string {
	position := ProducerPosition(producer)
	if position == "" {
		return ""
	}
	if i := strings.LastIndex(position, ":"); i > 0 {
		return position[:i]
	}
	return position
}
