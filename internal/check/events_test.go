package check

import (
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// evFactRow returns the base estate with the fact row carrying a declared ev enum
// and one home carrying the given ev counts.
//
// observed == nil leaves ev_observed absent, which is exactly what gen writes for a
// home whose evidence carried no row summary, so the case reads as the registry a
// real run leaves behind rather than as a map somebody emptied by hand.
func evFactRow(declared []string, observed map[string]int) registry.Registry {
	reg := baseRegistry()
	row := reg.Rows["job_runs"]
	row.Schema = "svc.job_runs.v1"
	row.Ev = declared
	if observed != nil {
		count := 0
		for _, n := range observed {
			count += n
		}
		source := &row.Sources[0]
		source.RowsObserved = intp(count)
		source.SeqGapCount = intp(0)
		source.EvObserved = observed
		source.Verdict = registry.VerdictVerified
		source.VerdictAsOf = testAsOf
		source.EvidenceRunID = "sha256:rows"
	}
	reg.Rows["job_runs"] = row
	return reg
}

// TestCheckComparesTheDeclaredEvEnumWithTheObservedCounts is R12.4, R12.5 and R12.7
// as one table (S5, "check: declared enum vs observed counts"): a declared value a
// home counted no rows for fails, an observed value the row does not declare fails,
// and a row whose home recorded no ev counts is not judged at all — silence is not
// evidence (R5.4).
func TestCheckComparesTheDeclaredEvEnumWithTheObservedCounts(t *testing.T) {
	cases := []struct {
		name  string
		setup func() registry.Registry
		want  []finding
	}{
		{
			name:  "R12.4: a declared value no home observed fails and names the value",
			setup: func() registry.Registry { return evFactRow([]string{"a", "b"}, map[string]int{"a": 5}) },
			want:  []finding{{CodeEvUnobserved, "job_runs", "b"}},
		},
		{
			name:  "R12.4: a declared value counted 0 rows is unobserved, not zero evidence",
			setup: func() registry.Registry { return evFactRow([]string{"a", "b"}, map[string]int{"a": 5, "b": 0}) },
			want:  []finding{{CodeEvUnobserved, "job_runs", "b"}},
		},
		{
			name:  "R12.5: an observed value the row does not declare fails and names the value",
			setup: func() registry.Registry { return evFactRow([]string{"a", "b"}, map[string]int{"a": 5, "c": 1}) },
			want: []finding{
				{CodeEvUnobserved, "job_runs", "b"},
				{CodeEvUndeclared, "job_runs", "c"},
			},
		},
		{
			name:  "R12.5: an observed value outside the enum fails even when the enum is fully observed",
			setup: func() registry.Registry { return evFactRow([]string{"a", "b"}, map[string]int{"a": 5, "b": 2, "c": 1}) },
			want:  []finding{{CodeEvUndeclared, "job_runs", "c"}},
		},
		{
			name:  "R12.7: a row whose home recorded no ev counts raises no ev finding",
			setup: func() registry.Registry { return evFactRow([]string{"a", "b"}, nil) },
		},
		{
			name:  "S5: declared and observed values that agree raise nothing",
			setup: func() registry.Registry { return evFactRow([]string{"a", "b"}, map[string]int{"a": 5, "b": 2}) },
		},
		{
			name:  "S5: a row that declares no ev enum is not compared",
			setup: func() registry.Registry { return evFactRow(nil, map[string]int{"a": 5, "c": 2}) },
		},
		{
			name: "S5: a row whose shape is not fact is not judged",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Ev = []string{"a", "b"}
				row.Sources[0].EvObserved = map[string]int{"a": 5, "c": 1}
				reg.Rows["orders_total"] = row
				return reg
			},
		},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			report := runFixture(t, test.setup(), baseRules(t), nil)
			got := findingsOf(report)
			want := wantFindings(test.want)
			if len(got) != len(want) {
				t.Fatalf("findings = %v, want %v", got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("findings = %v, want %v", got, want)
				}
			}
		})
	}
}

// TestCheckJudgesEachHomeThatCountedRowsOnItsOwn is the S5 rule read off the
// registry, not a summary: ev_observed lives on the home, so a home that recorded no
// count is not judged while a sibling that did is, and the finding names the store it
// came from.
func TestCheckJudgesEachHomeThatCountedRowsOnItsOwn(t *testing.T) {
	reg := evFactRow([]string{"a", "b"}, map[string]int{"a": 5, "b": 1})
	row := reg.Rows["job_runs"]
	// A replica in another store: same envelope, its own row summary, and the same
	// declared enum — but this home never counted a row carrying "b".
	replica := row.Sources[0]
	replica.Store = "postgres"
	replica.Locator = "jobs.job_runs"
	replica.RowsObserved = intp(3)
	replica.SeqGapCount = nil
	replica.EvObserved = map[string]int{"a": 3}
	row.Sources = append(row.Sources, replica)
	reg.Rows["job_runs"] = row

	report := runFixture(t, reg, baseRules(t), nil)
	var ev []Violation
	for _, v := range report.Failing() {
		if v.Code == CodeEvUnobserved || v.Code == CodeEvUndeclared {
			ev = append(ev, v)
		}
	}
	if len(ev) != 1 {
		t.Fatalf("ev findings = %v, want exactly one", ev)
	}
	if ev[0].Code != CodeEvUnobserved || ev[0].Subject != "b" {
		t.Fatalf("finding = %s, want %s naming b", ev[0].String(), CodeEvUnobserved)
	}
	if !strings.Contains(ev[0].Detail, "postgres") {
		t.Fatalf("detail = %q, want it to name the home that counted no b rows", ev[0].Detail)
	}
}
