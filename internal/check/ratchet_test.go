package check

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// deadRow is a series row the registry records as missing: the shape a row takes
// after one evidence run looked and did not find it.
func deadRow(group, stability string) registry.Row {
	row := verifiedSeries(group, stability)
	row.Sources[0].Verdict = registry.VerdictMissing
	row.Sources[0].SeriesObserved = intp(0)
	return row
}

func baseOf(reg registry.Registry) *Base {
	return &Base{Version: "origin/wave/1-v0.1.0", Registry: reg, Touched: map[string]bool{}}
}

// TestRatchetGrandfathersWhatTheBaseRevisionAlreadyHad is R2.3: an existing
// violation this change does not touch passes and is reported as grandfathered.
func TestRatchetGrandfathersWhatTheBaseRevisionAlreadyHad(t *testing.T) {
	reg := baseRegistry()
	reg.Rows["svc_shadow_total"] = verifiedSeries("svc2", registry.StabilityPublic)
	rules := rulesEdited(t, "forbidden_words_in_public_names: []", "forbidden_words_in_public_names: [shadow]")

	report := runFixture(t, reg, rules, func(in *Input) { in.Base = baseOf(reg) })

	if !report.OK() {
		t.Fatalf("OK() = false, want the pre-existing violation to pass; failing: %v", findingsOf(report))
	}
	if got, want := len(report.Grandfathered()), 1; got != want {
		t.Fatalf("grandfathered = %d, want %d", got, want)
	}
	if got := report.Grandfathered()[0].Code; got != CodeStabilityWord {
		t.Fatalf("grandfathered code = %q, want %q", got, CodeStabilityWord)
	}
}

// TestDeadCountGrowthFailsTheGate is the dead ratchet: a violation the base
// revision already had is grandfathered, but a dead count that grew is not.
func TestDeadCountGrowthFailsTheGate(t *testing.T) {
	base := baseRegistry()
	reg := baseRegistry()
	row := reg.Rows["orders_total"]
	row.Sources[0].Verdict = registry.VerdictMissing
	row.Sources[0].SeriesObserved = intp(0)
	reg.Rows["orders_total"] = row

	report := runFixture(t, reg, baseRules(t), func(in *Input) { in.Base = baseOf(base) })

	if report.DeadCount != 1 {
		t.Fatalf("dead_count = %d, want 1", report.DeadCount)
	}
	if report.DeadBaseline != 0 || report.DeadDelta != 1 {
		t.Fatalf("dead_baseline/dead_delta = %d/%d, want 0/1", report.DeadBaseline, report.DeadDelta)
	}
	codes := failingCodes(report)
	if !containsString(codes, CodeDeadGrowth) {
		t.Fatalf("failing codes = %v, want %q: a dead count that grew is never grandfathered", codes, CodeDeadGrowth)
	}
	if !containsString(codes, CodeDriftAbsent) {
		t.Fatalf("failing codes = %v, want %q: the new death is a finding of its own", codes, CodeDriftAbsent)
	}
}

// TestDeadCountThatFallsPasses is the other direction of the ratchet: paying a
// backlog down is what it is for.
func TestDeadCountThatFallsPasses(t *testing.T) {
	base := baseRegistry()
	base.Rows["alpha_total"] = deadRow("svc5", registry.StabilityInternal)
	base.Rows["beta_total"] = deadRow("svc5", registry.StabilityInternal)

	reg := baseRegistry()
	reg.Rows["alpha_total"] = deadRow("svc5", registry.StabilityInternal)

	report := runFixture(t, reg, baseRules(t), func(in *Input) { in.Base = baseOf(base) })

	if report.DeadDelta != -1 {
		t.Fatalf("dead_delta = %d, want -1", report.DeadDelta)
	}
	if containsString(failingCodes(report), CodeDeadGrowth) {
		t.Fatalf("failing codes = %v, want no %q: dead_count fell", failingCodes(report), CodeDeadGrowth)
	}
	if !report.OK() {
		t.Fatalf("OK() = false, want the remaining pre-existing death to be grandfathered; failing: %v", findingsOf(report))
	}
}

// TestRatchetDoesNotGrandfatherANewRow keeps the exemption from becoming a
// blanket: a row this change added is judged on its own.
func TestRatchetDoesNotGrandfatherANewRow(t *testing.T) {
	base := baseRegistry()
	reg := baseRegistry()
	row := verifiedSeries("svc2", registry.StabilityPublic)
	row.Definition = ""
	reg.Rows["svc_new_total"] = row

	report := runFixture(t, reg, baseRules(t), func(in *Input) { in.Base = baseOf(base) })

	if report.OK() {
		t.Fatal("OK() = true, want the authored gap on a new row to fail")
	}
	if got, want := len(report.Failing()), 1; got != want {
		t.Fatalf("failing = %d, want %d: %v", got, want, findingsOf(report))
	}
}

// TestLoadBaseReadsTheCommittedRegistry proves the ratchet reads a real revision
// of this repository, not a fabricated one.
func TestLoadBaseReadsTheCommittedRegistry(t *testing.T) {
	base, err := LoadBase(filepath.Join("..", ".."), "HEAD", filepath.Join("..", "..", ".paul", "registry.json"))
	if err != nil {
		t.Fatalf("LoadBase(HEAD) error = %v, want the committed registry", err)
	}
	if base.Version != "HEAD" {
		t.Fatalf("Version = %q, want HEAD", base.Version)
	}
	if base.Touched == nil {
		t.Fatal("Touched = nil, want the changed-file set")
	}
}

// TestLoadBaseRefusesARevisionThatDoesNotExist keeps the ratchet honest: an
// unknown revision is an error naming --diff, never a silent pass.
func TestLoadBaseRefusesARevisionThatDoesNotExist(t *testing.T) {
	_, err := LoadBase(filepath.Join("..", ".."), "no-such-rev", filepath.Join("..", "..", ".paul", "registry.json"))
	if err == nil {
		t.Fatal("LoadBase accepted a revision that does not exist")
	}
	if !strings.Contains(err.Error(), "--diff") {
		t.Fatalf("error = %q, want it to name --diff", err)
	}
}

// failingCodes lists the codes of a report's failing findings.
func failingCodes(report Report) []string {
	out := make([]string, 0, len(report.Violations))
	for _, v := range report.Failing() {
		out = append(out, v.Code)
	}
	return out
}
