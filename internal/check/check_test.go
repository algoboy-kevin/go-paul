package check

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// testAsOf is the moment the fixtures' evidence was read, pinned so a failure is
// about the rule under test and never about the clock.
const testAsOf = "2026-12-14T00:00:00Z"

func intp(n int) *int { return &n }

// baseRegistry is a conformant estate: one promised series the evidence shows and
// one internal fact in a warehouse nobody has looked at. Every case below breaks
// exactly one thing in it.
func baseRegistry() registry.Registry {
	return registry.Registry{
		SchemaVersion: registry.SchemaVersion,
		View:          registry.ViewComplete,
		Rows: map[string]registry.Row{
			"job_runs":     declaredFact("svc"),
			"orders_total": verifiedSeries("svc", "public"),
		},
	}
}

// verifiedSeries is a series row whose one home the evidence found: a counter with
// one label, an authored bound and a recorded run.
func verifiedSeries(group, stability string) registry.Row {
	return registry.Row{
		Producer:      "svc/metrics.go:12",
		ProducerGroup: group,
		Shape:         registry.ShapeSeries,
		Stability:     stability,
		Unit:          "count",
		Definition:    "a count of things that happened",
		Owner:         "svc",
		Status:        registry.StatusActive,
		Aggregation:   "cumulative",
		Sources: []registry.Source{{
			Store:            registry.StorePrometheus,
			Role:             registry.RolePrimary,
			Type:             "counter",
			Labels:           []string{"plan"},
			SeriesObserved:   intp(3),
			CardinalityBound: intp(4),
			Verdict:          registry.VerdictVerified,
			VerdictAsOf:      testAsOf,
			EvidenceRunID:    "sha256:base",
		}},
	}
}

// declaredFact is a fact row in a warehouse: the rule set's envelope plus one
// promoted column, and a verdict that says nobody has looked at it.
func declaredFact(group string) registry.Row {
	return registry.Row{
		Producer:      "svc/jobs.go:30",
		ProducerGroup: group,
		Shape:         registry.ShapeFact,
		Stability:     registry.StabilityInternal,
		Unit:          "count",
		Definition:    "one row per job run",
		Owner:         "svc",
		Status:        registry.StatusActive,
		Sources: []registry.Source{{
			Store:   "parquet",
			Locator: "s3://lake/job_runs/dt=*/",
			Role:    registry.RolePrimary,
			Columns: []registry.Column{
				{Name: "ts_ns", Type: "int64"},
				{Name: "mono_ns", Type: "int64"},
				{Name: "seq", Type: "int64"},
				{Name: "run_id", Type: "string"},
				{Name: "type", Type: "string"},
				{Name: "payload", Type: "string"},
				{Name: "outcome", Type: "string"},
			},
			Verdict:     registry.VerdictDeclared,
			VerdictAsOf: testAsOf,
		}},
	}
}

// baseRules loads the fixture rule set: every key named, no project word in it.
func baseRules(t *testing.T) Rules {
	t.Helper()
	rules, err := LoadRules(filepath.Join("..", "..", "testdata", "check", "rules", "valid.yaml"))
	if err != nil {
		t.Fatalf("load the rules fixture: %v", err)
	}
	return rules
}

// rulesEdited loads the fixture with one line replaced, so a case that changes
// policy says which line it changed.
func rulesEdited(t *testing.T, old, new string) Rules {
	t.Helper()
	body := strings.Replace(rulesFixture(t), old, new, 1)
	rules, err := loadRulesText(t, body)
	if err != nil {
		t.Fatalf("load the edited rules (%q -> %q): %v", old, new, err)
	}
	return rules
}

// finding is one expected finding, compared as code | row | subject.
type finding struct{ code, row, subject string }

func (f finding) String() string { return f.code + "|" + f.row + "|" + f.subject }

// runFixture runs one case's input and returns the report.
func runFixture(t *testing.T, reg registry.Registry, rules Rules, mutate func(*Input)) Report {
	t.Helper()
	in := Input{
		Registry:     reg,
		RegistryPath: ".paul/registry.json",
		Rules:        rules,
		Root:         ".",
		Partial:      reg.View == registry.ViewPartial,
	}
	if mutate != nil {
		mutate(&in)
	}
	report, err := Run(in)
	if err != nil {
		t.Fatalf("Run error = %v, want a verdict", err)
	}
	return report
}

// findingsOf renders a report's failing findings for comparison.
func findingsOf(report Report) []string {
	out := make([]string, 0, len(report.Violations))
	for _, v := range report.Failing() {
		out = append(out, finding{v.Code, v.Row, v.Subject}.String())
	}
	sort.Strings(out)
	return out
}

func wantFindings(want []finding) []string {
	out := make([]string, 0, len(want))
	for _, f := range want {
		out = append(out, f.String())
	}
	sort.Strings(out)
	return out
}

// TestRun is the conformance table: one case per violation, each asserting the
// exact finding a reader would be given, the row it names and the counts the
// ratchet is judged by.
func TestRun(t *testing.T) {
	cases := []struct {
		name string
		// setup returns the registry this case checks; nil means the base estate.
		setup   func() registry.Registry
		rules   func(t *testing.T) Rules
		mutate  func(*Input)
		want    []finding
		dead    int
		idle    int
		unknown int
		notices []string
	}{
		{
			name: "a conformant estate passes",
		},
		{
			name: "R2.1: a declaration with no row fails and names the descriptor",
			mutate: func(in *Input) {
				in.Drift = true
				in.Descriptors = []registry.Descriptor{{Store: registry.StorePrometheus, Name: "checkout_total", Type: "counter", Producer: "svc/checkout.go:5"}}
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "orders_total", Series: 2}}
			},
			want: []finding{{CodeDriftNoRow, "", "checkout_total"}},
		},
		{
			name: "R2.1: a declaration is routed through the source that claims the family",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Locator = "metrics: orders_accepted"
				reg.Rows["orders_total"] = row
				return reg
			},
			mutate: func(in *Input) {
				in.Drift = true
				in.Descriptors = []registry.Descriptor{{Store: registry.StorePrometheus, Name: "orders_accepted", Producer: "svc/metrics.go:12"}}
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "orders_accepted", Series: 2}}
			},
		},
		{
			name: "R2.2: a row absent from the evidence fails and names the row",
			mutate: func(in *Input) {
				in.Drift = true
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "other_total", Series: 1}}
			},
			want: []finding{{CodeDriftAbsent, "orders_total", "orders_total"}},
			dead: 1,
		},
		{
			name: "R2.2: an idle row is absent by intent and is counted, not failed",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Status = registry.StatusIdle
				reg.Rows["orders_total"] = row
				return reg
			},
			mutate: func(in *Input) {
				in.Drift = true
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "other_total", Series: 1}}
			},
			idle: 1,
		},
		{
			name: "R2.2: a deprecated row that is absent is what deprecation looks like",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Status = registry.StatusDeprecated
				reg.Rows["orders_total"] = row
				return reg
			},
			mutate: func(in *Input) {
				in.Drift = true
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "other_total", Series: 1}}
			},
		},
		{
			name: "R4: a declared verdict is nobody looked, not absence",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Verdict = registry.VerdictDeclared
				row.Sources[0].EvidenceRunID = ""
				reg.Rows["orders_total"] = row
				return reg
			},
			unknown: 1,
		},
		{
			name: "R5.4: a partial view never calls a row dead",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.View = registry.ViewPartial
				return reg
			},
			mutate: func(in *Input) {
				in.Drift = true
			},
			notices: []string{"absence not judged"},
		},
		{
			name: "R1.3: a row missing its authored half names the row, the field and the fix",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Stability = ""
				row.Definition = ""
				row.Owner = ""
				reg.Rows["orders_total"] = row
				return reg
			},
			want: []finding{
				{CodeAuthoredMissing, "orders_total", "definition"},
				{CodeAuthoredMissing, "orders_total", "owner"},
				{CodeAuthoredMissing, "orders_total", "stability"},
			},
		},
		{
			name: "R3.1: a public row carrying a word the project forbids fails",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["svc_shadow_total"] = verifiedSeries("svc2", registry.StabilityPublic)
				return reg
			},
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "forbidden_words_in_public_names: []", "forbidden_words_in_public_names: [shadow]")
			},
			want: []finding{{CodeStabilityWord, "svc_shadow_total", "shadow"}},
		},
		{
			name: "R3.1: with the project's list empty paul forbids nothing",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["svc_shadow_total"] = verifiedSeries("svc2", registry.StabilityPublic)
				return reg
			},
		},
		{
			name: "R3.2: a public row sharing a producer group with an experimental row fails",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["svc_trial_total"] = verifiedSeries("svc", registry.StabilityExperimental)
				return reg
			},
			want: []finding{{CodeStabilityGroup, "orders_total", "svc"}},
		},
		{
			name: "R3.2: a group the project allowlisted is accepted",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["svc_trial_total"] = verifiedSeries("svc", registry.StabilityExperimental)
				return reg
			},
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "allow_shared_producer_group: []", "allow_shared_producer_group: [svc]")
			},
		},
		{
			name: "R3.2: the shared-group rule obeys its own switch",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["svc_trial_total"] = verifiedSeries("svc", registry.StabilityExperimental)
				return reg
			},
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "forbid_shared_producer_group: true", "forbid_shared_producer_group: false")
			},
		},
		{
			name: "R3.3: the same rules bind a fact row",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["svc_shadow_fact"] = declaredFactWith("svc3", registry.StabilityPublic)
				reg.Rows["svc_trial_total"] = verifiedSeries("svc3", registry.StabilityExperimental)
				return reg
			},
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "forbidden_words_in_public_names: []", "forbidden_words_in_public_names: [shadow]")
			},
			want: []finding{
				{CodeStabilityWord, "svc_shadow_fact", "shadow"},
				{CodeStabilityGroup, "svc_shadow_fact", "svc3"},
			},
		},
		{
			name: "R7.1: a fact missing one envelope field names the field",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["job_runs"]
				row.Sources[0].Columns = columnsExcept("seq")
				reg.Rows["job_runs"] = row
				return reg
			},
			want: []finding{{CodeEnvelopeField, "job_runs", "seq"}},
		},
		{
			name: "R7.1: the envelope is the rule set's list, so a project column is not required",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["job_runs"]
				row.Sources[0].Columns = columnsExcept("outcome")
				reg.Rows["job_runs"] = row
				return reg
			},
		},
		{
			name: "R7.3: a column whose type a tape cannot decode fails",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["job_runs"]
				for i := range row.Sources[0].Columns {
					if row.Sources[0].Columns[i].Name == "payload" {
						row.Sources[0].Columns[i].Type = "object"
					}
				}
				reg.Rows["job_runs"] = row
				return reg
			},
			want: []finding{{CodeColumnType, "job_runs", "payload"}},
		},
		{
			name: "R7.3: a snapshot's columns are typed too",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["device_state"] = registry.Row{
					Producer:      "svc/state.go:9",
					ProducerGroup: "fleet",
					Shape:         registry.ShapeSnapshot,
					Stability:     registry.StabilityInternal,
					Unit:          "count",
					Definition:    "the current row per device",
					Owner:         "fleet",
					Status:        registry.StatusActive,
					Sources: []registry.Source{{
						Store:   "postgres",
						Locator: "public.device_state",
						Role:    registry.RolePrimary,
						Columns: []registry.Column{{Name: "device", Type: "int64"}, {Name: "updated", Type: "timestamp"}},
						Verdict: registry.VerdictDeclared, VerdictAsOf: testAsOf,
					}},
				}
				return reg
			},
			want: []finding{{CodeColumnType, "device_state", "updated"}},
		},
		{
			name: "budget: more labels than the rule set allows",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Labels = []string{"a", "b", "c", "d", "e", "f"}
				reg.Rows["orders_total"] = row
				return reg
			},
			want: []finding{{CodeBudgetLabels, "orders_total", "sources[0].labels"}},
		},
		{
			name: "budget: a label whose value set is unbounded",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Labels = []string{"plan", "user_id"}
				reg.Rows["orders_total"] = row
				return reg
			},
			want: []finding{{CodeBudgetUnbounded, "orders_total", "user_id"}},
		},
		{
			name: "budget: an authored bound over the ceiling",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].CardinalityBound = intp(200)
				reg.Rows["orders_total"] = row
				return reg
			},
			want: []finding{{CodeBudgetBound, "orders_total", "sources[0].cardinality_bound"}},
		},
		{
			name: "budget: the observed count over the authored bound",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].SeriesObserved = intp(9)
				reg.Rows["orders_total"] = row
				return reg
			},
			want: []finding{{CodeBudgetObserved, "orders_total", "series_observed"}},
		},
		{
			name: "budget: the observed count over the ceiling with no authored bound",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].SeriesObserved = intp(200)
				row.Sources[0].CardinalityBound = nil
				reg.Rows["orders_total"] = row
				return reg
			},
			want:    []finding{{CodeBudgetObserved, "orders_total", "sources[0].max_series_per_family"}},
			notices: []string{"no cardinality_bound"},
		},
		{
			name: "store: a store the project does not list",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["job_runs"]
				row.Sources[0].Store = "dynamodb"
				row.Sources[0].Locator = "jobs"
				reg.Rows["job_runs"] = row
				return reg
			},
			want: []finding{{CodeStoreUnknown, "job_runs", "store"}},
		},
		{
			name: "store: a store whose name is not its locator needs one",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["job_runs"]
				row.Sources[0].Locator = ""
				reg.Rows["job_runs"] = row
				return reg
			},
			want: []finding{{CodeStoreLocator, "job_runs", "locator"}},
		},
		{
			name: "status: a value the rule set does not allow",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Status = registry.StatusDeprecated
				reg.Rows["orders_total"] = row
				return reg
			},
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "allowed: [active, idle, deprecated, proposed]", "allowed: [active, idle]")
			},
			want: []finding{{CodeStatusUnknown, "orders_total", "deprecated"}},
		},
		{
			name: "naming: a counter that does not end in the counter suffix",
			setup: func() registry.Registry {
				reg := baseRegistry()
				reg.Rows["orders"] = reg.Rows["orders_total"]
				delete(reg.Rows, "orders_total")
				return reg
			},
			want: []finding{{CodeNamingCounter, "orders", "_total"}},
		},
		{
			name: "naming: a measure with no unit, no unit suffix and no dimensionless allowance",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := verifiedSeries("svc4", registry.StabilityInternal)
				row.Status = registry.StatusProposed
				row.Unit = ""
				row.Sources[0].Type = "gauge"
				row.Sources[0].Labels = nil
				reg.Rows["orders_score"] = row
				return reg
			},
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "  allow_dimensionless: true", "  allow_dimensionless: false")
			},
			want: []finding{{CodeNamingUnit, "orders_score", "orders_score"}},
		},
		{
			name: "strict: a public row whose primary home nobody verified fails",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Verdict = registry.VerdictDeclared
				row.Sources[0].EvidenceRunID = ""
				reg.Rows["orders_total"] = row
				return reg
			},
			mutate:  func(in *Input) { in.Strict = true },
			want:    []finding{{CodeStrictDeclared, "orders_total", "declared"}},
			unknown: 1,
		},
		{
			name: "strict: the rule set can switch the extra rule off",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Verdict = registry.VerdictDeclared
				row.Sources[0].EvidenceRunID = ""
				reg.Rows["orders_total"] = row
				return reg
			},
			mutate: func(in *Input) { in.Strict = true },
			rules: func(t *testing.T) Rules {
				return rulesEdited(t, "strict_fails_declared_public: true", "strict_fails_declared_public: false")
			},
			unknown: 1,
			notices: []string{"strict mode was requested"},
		},
		{
			name: "S1: a registry that breaks the schema is a finding, not a crash",
			mutate: func(in *Input) {
				reg := baseRegistry()
				doc, err := reg.Marshal()
				if err != nil {
					t.Fatalf("marshal the registry: %v", err)
				}
				in.RegistryDoc = []byte(strings.Replace(string(doc), `"stability": "public"`, `"stability": "tier0"`, 1))
				in.SchemaDoc = schemaFixture(t)
			},
			want: []finding{{CodeRegistrySchema, "orders_total", "rows.orders_total.stability"}},
		},
		{
			name: "drift: evidence that contradicts the recorded verdict is a stale registry, not a dead row",
			setup: func() registry.Registry {
				reg := baseRegistry()
				row := reg.Rows["orders_total"]
				row.Sources[0].Verdict = registry.VerdictMissing
				reg.Rows["orders_total"] = row
				return reg
			},
			mutate: func(in *Input) {
				in.Drift = true
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "orders_total", Series: 2}}
			},
			notices: []string{"stale"},
		},
		{
			name: "naming: a label set the author deferred to the evidence is reported when nothing established it",
			setup: func() registry.Registry {
				return withDeferredRow(baseRegistry(), nil, registry.VerdictMissing)
			},
			rules: rulesWithDeferredLabels,
			want:  []finding{{CodeNamingUnknownLabels, "dyn_strategy_bps", "dyn_strategy_bps"}},
		},
		{
			name: "naming: a label set the evidence stated satisfies the deferral",
			setup: func() registry.Registry {
				return withDeferredRow(baseRegistry(), []string{"side", "venue"}, registry.VerdictVerified)
			},
			rules: rulesWithDeferredLabels,
		},
		{
			name: "naming: a family the evidence showed with no variable labels is established, not missing",
			setup: func() registry.Registry {
				return withDeferredRow(baseRegistry(), nil, registry.VerdictVerified)
			},
			rules: rulesWithDeferredLabels,
		},
		{
			name: "naming: this run's evidence decides the deferral, not the registry's record",
			setup: func() registry.Registry {
				reg := withDeferredRow(baseRegistry(), nil, registry.VerdictVerified)
				// proposed: the row's absence from this run's evidence is a
				// label question here, not a dead data point.
				row := reg.Rows["dyn_strategy_bps"]
				row.Status = registry.StatusProposed
				reg.Rows["dyn_strategy_bps"] = row
				return reg
			},
			rules: rulesWithDeferredLabels,
			mutate: func(in *Input) {
				in.Drift = true
				in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "orders_total", Series: 2}}
			},
			want: []finding{{CodeNamingUnknownLabels, "dyn_strategy_bps", "dyn_strategy_bps"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := baseRegistry()
			if tc.setup != nil {
				reg = tc.setup()
			}
			rules := baseRules(t)
			if tc.rules != nil {
				rules = tc.rules(t)
			}
			report := runFixture(t, reg, rules, tc.mutate)

			if got, want := findingsOf(report), wantFindings(tc.want); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("findings:\n got: %v\nwant: %v", got, want)
			}
			if report.DeadCount != tc.dead {
				t.Fatalf("dead_count = %d, want %d", report.DeadCount, tc.dead)
			}
			if report.IdleCount != tc.idle {
				t.Fatalf("idle_count = %d, want %d", report.IdleCount, tc.idle)
			}
			if report.UnknownCount != tc.unknown {
				t.Fatalf("unknown_count = %d, want %d", report.UnknownCount, tc.unknown)
			}
			if len(report.Failing()) > 0 && report.OK() {
				t.Fatal("OK() = true with failing findings")
			}
			for _, want := range tc.notices {
				if !containsNotice(report, want) {
					t.Fatalf("notices %q do not mention %q", report.Notices, want)
				}
			}
		})
	}
}

// rulesWithDeferredLabels is the fixture rule set plus one naming.dynamic_names
// entry whose label set the author handed to the evidence: the shape this check is
// about.
func rulesWithDeferredLabels(t *testing.T) Rules {
	t.Helper()
	return rulesEdited(t, "  allow_dimensionless: true\n",
		"  allow_dimensionless: true\n"+
			"  dynamic_names:\n"+
			"    - {file: metrics/strategy.go, line: 106, family: dyn_strategy_bps, labels: dynamic, why: \"the profile supplies the label names\"}\n")
}

// withDeferredRow adds the row those rules speak about: a series whose label set is
// whatever the case says, and the verdict the case says, so the finding turns on the
// labels rather than on anything else.
func withDeferredRow(reg registry.Registry, labels []string, verdict registry.Verdict) registry.Registry {
	row := verifiedSeries("strategy", "experimental")
	row.Producer = "hand:metrics/strategy.go:106"
	row.Unit = "ratio"
	source := row.Sources[0]
	// A gauge, so the finding is about the labels and not about the counter
	// suffix the fixture name does not carry.
	source.Type = "gauge"
	source.Labels = labels
	source.Verdict = verdict
	if verdict != registry.VerdictVerified {
		// proposed: a row nobody has adopted yet is reported by R1.3, not as a
		// dead data point, so the label set is the only thing this case tests.
		row.Status = registry.StatusProposed
		source.EvidenceRunID = ""
		source.VerdictAsOf = ""
		source.SeriesObserved = intp(0)
	}
	row.Sources = []registry.Source{source}
	reg.Rows["dyn_strategy_bps"] = row
	return reg
}

// declaredFactWith is declaredFact with the level and the module set by the case.
func declaredFactWith(group, stability string) registry.Row {
	row := declaredFact(group)
	row.Stability = stability
	return row
}

// columnsExcept is the fixture fact's column list without one field.
func columnsExcept(name string) []registry.Column {
	out := make([]registry.Column, 0, 6)
	for _, column := range declaredFact("svc").Sources[0].Columns {
		if column.Name == name {
			continue
		}
		out = append(out, column)
	}
	return out
}

func containsNotice(report Report, want string) bool {
	for _, notice := range report.Notices {
		if strings.Contains(notice, want) {
			return true
		}
	}
	return false
}

// schemaFixture reads the product's own committed schema, so the schema check is
// proved against the contract rather than against a test-only copy of it.
func schemaFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".paul", "schema", "registry.schema.json"))
	if err != nil {
		t.Fatalf("read the registry schema: %v", err)
	}
	return data
}

// TestAuthoredGapNamesTheRowTheFieldAndTheFix is R1.3 read literally: the finding
// is actionable without the reader opening S1, so it carries the row it is about,
// the field that is missing and the value the author should write.
func TestAuthoredGapNamesTheRowTheFieldAndTheFix(t *testing.T) {
	reg := baseRegistry()
	row := reg.Rows["job_runs"]
	row.Stability = ""
	reg.Rows["job_runs"] = row

	report := runFixture(t, reg, baseRules(t), nil)
	failing := report.Failing()
	if len(failing) != 1 {
		t.Fatalf("failing = %v, want exactly the authored gap", findingsOf(report))
	}
	v := failing[0]
	if v.Code != CodeAuthoredMissing || v.Row != "job_runs" || v.Subject != "stability" {
		t.Fatalf("finding = %s, want authored.missing on job_runs.stability", v)
	}
	if !strings.Contains(v.Detail, "stability") {
		t.Fatalf("detail = %q, want it to name the field", v.Detail)
	}
	for _, want := range []string{`rows["job_runs"]`, "stability", "public"} {
		if !strings.Contains(v.Fix, want) {
			t.Fatalf("fix = %q, want it to name %q", v.Fix, want)
		}
	}
}

// TestScopedRowsDoNotMoveTheDeadCount is PD-14's ratchet sentence: a row whose
// declaration no observed family shares is absent from the capture, not from the
// estate, so it is counted as scoped and the dead count keeps the rows the
// artefact could see.
func TestScopedRowsDoNotMoveTheDeadCount(t *testing.T) {
	reg := baseRegistry()
	// One verified family in svc/metrics.go is what keeps that file inside the
	// artefact's span.
	reg.Rows["metrics_sibling_total"] = verifiedSeries("svc2", registry.StabilityInternal)

	coveredDead := deadRow("svc3", registry.StabilityInternal)
	coveredDead.Producer = "svc/metrics.go:40"
	reg.Rows["covered_dead_total"] = coveredDead

	scoped := deadRow("svc4", registry.StabilityInternal)
	scoped.Producer = "svc/other.go:10"
	reg.Rows["scoped_total"] = scoped

	// The base revision holds the same estate, so a partial capture that already
	// stood may not look like growth.
	report := runFixture(t, reg, baseRules(t), func(in *Input) { in.Base = baseOf(reg) })

	if report.DeadCount != 1 {
		t.Fatalf("dead_count = %d, want 1: only the row inside the artefact's span is dead", report.DeadCount)
	}
	if report.ScopedCount != 1 {
		t.Fatalf("scoped_count = %d, want 1: scoped_total is outside the span", report.ScopedCount)
	}
	if report.DeadBaseline != 1 || report.DeadDelta != 0 {
		t.Fatalf("dead_baseline/dead_delta = %d/%+d, want 1/0: coverage may not move the ratchet", report.DeadBaseline, report.DeadDelta)
	}
	if !report.OK() {
		t.Fatalf("failing = %v, want none: the covered death stood at the base revision", findingsOf(report))
	}
	found := false
	for _, notice := range report.Notices {
		if strings.Contains(notice, "outside what this artefact reached (it covered 3 of 4 rows, 75%)") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %v, want the coverage caveat naming 3 of 4 rows", report.Notices)
	}
}

// deferredEstate is one declared family the artefact reached and one absent family
// declared beside a `family: dynamic` site in a file the artefact may or may not
// have reached.
func deferredEstate() registry.Registry {
	row := func(producer string, verdict registry.Verdict) registry.Row {
		r := verifiedSeries("svc", registry.StabilityInternal)
		r.Producer = producer
		r.Sources[0].Verdict = verdict
		return r
	}
	return registry.Registry{SchemaVersion: registry.SchemaVersion, View: registry.ViewComplete, Rows: map[string]registry.Row{
		"fdn_value": row("portfolio.go:9", registry.VerdictVerified),
		"fdn_holds": row("strategy.go:7", registry.VerdictMissing),
	}}
}

// TestCheckReportsAnUnexercisedDeferral is PD-14's second sentence: a deferred site
// the artefact never reached is unexercised, not stale, and the state is carried in
// the report's notices and its --json field.
func TestCheckReportsAnUnexercisedDeferral(t *testing.T) {
	report := runFixture(t, deferredEstate(), baseRules(t), func(in *Input) {
		in.Drift = true
		in.Descriptors = []registry.Descriptor{
			{Store: registry.StorePrometheus, Producer: "strategy.go:26", Deferred: true},
			{Store: registry.StorePrometheus, Name: "fdn_value", Producer: "portfolio.go:9"},
		}
		in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "fdn_value", Series: 1}}
	})

	if len(report.DeferredUnexercised) != 1 || report.DeferredUnexercised[0] != "strategy.go:26" {
		t.Fatalf("deferred_unexercised = %v, want strategy.go:26", report.DeferredUnexercised)
	}
	found := false
	for _, notice := range report.Notices {
		if strings.Contains(notice, "strategy.go:26 deferred its families to the evidence") &&
			strings.Contains(notice, "the deferral is unexercised, not stale") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %v, want the unexercised-deferral notice", report.Notices)
	}
	// The absent family in strategy.go is outside the span, so it is scoped, not
	// dead: a narrow capture may not fail the gate.
	if report.ScopedCount != 1 || report.DeadCount != 0 {
		t.Fatalf("scoped_count/dead_count = %d/%d, want 1/0", report.ScopedCount, report.DeadCount)
	}
	var buf bytes.Buffer
	if err := report.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var doc struct {
		DeferredUnexercised []string `json:"deferred_unexercised"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, buf.String())
	}
	if len(doc.DeferredUnexercised) != 1 || doc.DeferredUnexercised[0] != "strategy.go:26" {
		t.Fatalf("json deferred_unexercised = %v, want strategy.go:26", doc.DeferredUnexercised)
	}
}

// TestCheckCallsADeferralStaleWhenTheArtefactReachedIt keeps the anti-rot half: an
// artefact that shows a family from the site's own file has demonstrably reached
// it, so the entry naming nothing is stale and gen refuses it.
func TestCheckCallsADeferralStaleWhenTheArtefactReachedIt(t *testing.T) {
	reg := deferredEstate()
	row := reg.Rows["fdn_holds"]
	row.Sources[0].Verdict = registry.VerdictVerified
	reg.Rows["fdn_holds"] = row

	report := runFixture(t, reg, baseRules(t), func(in *Input) {
		in.Drift = true
		in.Descriptors = []registry.Descriptor{
			{Store: registry.StorePrometheus, Producer: "strategy.go:26", Deferred: true},
			{Store: registry.StorePrometheus, Name: "fdn_holds", Producer: "strategy.go:7"},
		}
		in.Observations = []registry.Observation{{Store: registry.StorePrometheus, Family: "fdn_holds", Series: 1}}
	})

	found := false
	for _, notice := range report.Notices {
		if strings.Contains(notice, "strategy.go:26 deferred its families to the evidence") &&
			strings.Contains(notice, "the deferral is stale") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %v, want the stale-deferral notice", report.Notices)
	}
}
