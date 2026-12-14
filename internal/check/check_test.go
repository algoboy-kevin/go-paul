package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// repoFile reads a file from the repository rather than restating it here: the
// committed rule set, the committed schemas and the fixtures under testdata are the
// contract, and a private copy in a test would pass while the real one drifted.
func repoFile(t *testing.T, parts ...string) []byte {
	t.Helper()
	path := filepath.Join(append([]string{"..", ".."}, parts...)...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func committedRules(t *testing.T) Rules {
	t.Helper()
	rules, err := LoadRules(filepath.Join("..", "..", ".paul", "rules.yaml"))
	if err != nil {
		t.Fatalf("load the committed rule set: %v", err)
	}
	return rules
}

// tierPtr is how a test says "this row is tier 0".
func tierPtr(n int) *int { return &n }

// metric is a row that is valid on every axis: schema-valid, unit-suffixed name,
// tier 1, active and emitting. A case changes the one field it is about.
func metric() registry.Row {
	return registry.Row{
		Type:           "gauge",
		Labels:         []string{},
		SeriesObserved: 1,
		Emitted:        registry.EmittedExists,
		Tier:           tierPtr(1),
		Store:          registry.StorePrometheus,
		Definition:     "the measurement, not a code symbol",
		Owner:          "kevin",
		Status:         registry.StatusActive,
	}
}

// event is a schema-valid event row. type carries a value because the registry
// schema allows one field set per row and an event row that names no type at all
// is not a row the schema accepts: untyped is what an event row says about a
// Prometheus type, namely nothing.
func event() registry.Row {
	return registry.Row{
		Type:            "untyped",
		Store:           registry.StoreParquet,
		Labels:          []string{},
		SeriesObserved:  0,
		Emitted:         registry.EmittedAbsent,
		Tier:            tierPtr(0),
		Definition:      "one thing that happened once",
		Owner:           "kevin",
		Status:          registry.StatusActive,
		PromotedColumns: []registry.PromotedColumn{{Name: "qty", ParquetType: "float64"}},
	}
}

// wantFinding is one expected finding: the code and the two names a reader acts on.
type wantFinding struct {
	code    string
	row     string
	subject string
}

func (w wantFinding) String() string { return w.code + "|" + w.row + "|" + w.subject }

// findingCase is one estate plus what check must say about it.
type findingCase struct {
	name string

	rows map[string]registry.Row
	// doc overrides the bytes marshalled from rows, for a case about the schema.
	doc []byte
	// noSchema skips the committed schema, for a row shape the schema itself
	// already forbids (the rules are checked before the schema can mask them).
	noSchema bool
	// rules is a fixture path; empty means the committed rule set.
	rules  string
	adjust func(*Rules)
	// events is a fixture path; empty means an envelope with no declared types.
	events string

	descriptors  []registry.Descriptor
	observations []registry.Observation
	drift        bool
	partial      bool
	root         string

	want       []wantFinding
	wantOK     bool
	wantDetail map[string]string // code -> substring the detail must carry
	extra      func(*testing.T, Report)
}

func runCase(t *testing.T, tc findingCase) Report {
	t.Helper()

	rules := committedRules(t)
	if tc.rules != "" {
		var err error
		rules, err = LoadRules(filepath.Join("..", "..", tc.rules))
		if err != nil {
			t.Fatalf("load rules fixture %s: %v", tc.rules, err)
		}
	}
	if tc.adjust != nil {
		tc.adjust(&rules)
	}

	reg := registry.New()
	for name, row := range tc.rows {
		reg.Rows[name] = row
	}
	doc := tc.doc
	if doc == nil {
		var err error
		doc, err = reg.Marshal()
		if err != nil {
			t.Fatalf("marshal the registry: %v", err)
		}
	}
	var schemaDoc []byte
	if !tc.noSchema {
		schemaDoc = repoFile(t, ".paul", "schema", "registry.schema.json")
	}

	eventsPath := filepath.Join("..", "..", "testdata", "check", "events", "envelope-only.json")
	if tc.events != "" {
		eventsPath = filepath.Join("..", "..", tc.events)
	}
	eventSchema, err := LoadEventSchema(eventsPath)
	if err != nil {
		t.Fatalf("load the event schema fixture %s: %v", eventsPath, err)
	}

	root := tc.root
	if root == "" {
		root = filepath.Join("..", "..", "testdata", "check", "source", "corestatic")
	} else {
		root = filepath.Join("..", "..", root)
	}

	report, err := Run(Input{
		Registry:        reg,
		RegistryDoc:     doc,
		SchemaDoc:       schemaDoc,
		RegistryPath:    "registry.json",
		Rules:           rules,
		EventSchema:     eventSchema,
		EventSchemaPath: "event-envelope.json",
		Descriptors:     tc.descriptors,
		Observations:    tc.observations,
		Drift:           tc.drift,
		Partial:         tc.partial,
		Root:            root,
	})
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	return report
}

// TestFindings is the table S2 names: one estate per violation, and what the
// checker must say about it -- the code, the row and the field.
func TestFindings(t *testing.T) {
	expositionRow := registry.Observation{Family: "mm_nav_usd", Type: "gauge", Series: 1, Labels: []string{}}

	cases := []findingCase{
		{
			name:         "a clean estate passes",
			rows:         map[string]registry.Row{"mm_nav_usd": metric()},
			descriptors:  []registry.Descriptor{{Name: "mm_nav_usd", Type: "gauge", Producer: "internal/obs/metrics.go:19"}},
			observations: []registry.Observation{expositionRow},
			drift:        true,
			wantOK:       true,
		},
		{
			name:        "R2.1 a descriptor with no row fails and names the descriptor",
			rows:        map[string]registry.Row{},
			descriptors: []registry.Descriptor{{Name: "mm_new_total", Type: "counter", Producer: "internal/obs/metrics.go:41"}},
			drift:       true,
			want:        []wantFinding{{CodeDriftNoRow, "", "mm_new_total"}},
			wantDetail:  map[string]string{CodeDriftNoRow: "internal/obs/metrics.go:41"},
		},
		{
			name:  "R2.2 a row whose series is absent fails and names the row",
			rows:  map[string]registry.Row{"mm_nav_usd": metric()},
			drift: true,
			want:  []wantFinding{{CodeDriftAbsent, "mm_nav_usd", "mm_nav_usd"}},
			extra: func(t *testing.T, r Report) {
				if r.DeadCount != 1 {
					t.Errorf("dead_count = %d, want 1", r.DeadCount)
				}
			},
		},
		{
			name: "R2.2 an absent series whose status is idle is exempt and counted",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Status = registry.StatusIdle
				row.Emitted = registry.EmittedAbsent
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			wantOK: true,
			extra: func(t *testing.T, r Report) {
				if r.DeadCount != 0 || r.IdleCount != 1 {
					t.Errorf("dead_count, idle_count = %d, %d, want 0, 1", r.DeadCount, r.IdleCount)
				}
				if len(r.IdleRows) != 1 || r.IdleRows[0] != "mm_nav_usd" {
					t.Errorf("idle_rows = %v, want [mm_nav_usd]", r.IdleRows)
				}
			},
		},
		{
			name: "an absent deprecated series is what deprecation looks like",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Status = registry.StatusDeprecated
				row.Emitted = registry.EmittedAbsent
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			wantOK: true,
			extra: func(t *testing.T, r Report) {
				if r.DeadCount != 0 || r.IdleCount != 0 {
					t.Errorf("dead_count, idle_count = %d, %d, want 0, 0", r.DeadCount, r.IdleCount)
				}
			},
		},
		{
			name:    "a partial view refuses to call a row dead",
			rows:    map[string]registry.Row{"mm_nav_usd": metric()},
			drift:   true,
			partial: true,
			wantOK:  true,
			extra: func(t *testing.T, r Report) {
				if r.DeadCount != 0 {
					t.Errorf("dead_count = %d, want 0: a partial view cannot judge absence", r.DeadCount)
				}
				if !hasNotice(r, "R5.4") {
					t.Errorf("notices = %v, want one naming R5.4", r.Notices)
				}
			},
		},
		{
			name: "R1.3 a row whose authored half is missing a field names the row, the field and the fix",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Tier = nil
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			want: []wantFinding{{CodeAuthoredMissing, "mm_nav_usd", "tier"}},
			extra: func(t *testing.T, r Report) {
				v := onlyViolation(t, r, CodeAuthoredMissing)
				// R1.3: the report names the row, the field and the fix.
				if v.Row != "mm_nav_usd" || v.Subject != "tier" || !strings.Contains(v.Fix, `add "tier"`) {
					t.Errorf("finding = %+v, want the row, the field and the fix named", v)
				}
			},
		},
		{
			name: "R3.1 a tier-0 row carrying a forbidden strategy word fails naming the word",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Tier = tierPtr(0)
				return map[string]registry.Row{"mm_gms_pick_bps": row}
			}(),
			want: []wantFinding{{CodeTierWord, "mm_gms_pick_bps", "gms"}},
		},
		{
			name: "R3.3 a strategy event inside the event store must be tier 2 even at tier 1",
			rows: func() map[string]registry.Row {
				row := event()
				row.Tier = tierPtr(1)
				return map[string]registry.Row{"fill_gms_shadow": row}
			}(),
			want: []wantFinding{{CodeEventTier, "fill_gms_shadow", "gms"}},
		},
		{
			name: "a tier-0 event row with strategy vocabulary fails both tier rules",
			rows: func() map[string]registry.Row {
				row := event()
				row.Tier = tierPtr(0)
				return map[string]registry.Row{"fill_gms_shadow": row}
			}(),
			want: []wantFinding{
				{CodeTierWord, "fill_gms_shadow", "gms"},
				{CodeEventTier, "fill_gms_shadow", "gms"},
			},
		},
		{
			name: "R3.2 a core package importing the package that declares a tier-2 row fails naming both rows and the import",
			rows: func() map[string]registry.Row {
				core := metric()
				core.Tier = tierPtr(0)
				core.Producer = "core/metrics.go:19"
				strategy := metric()
				strategy.Type = "counter"
				strategy.Tier = tierPtr(2)
				strategy.Labels = []string{"model"}
				strategy.Producer = "strategy/gms/metrics.go:13"
				return map[string]registry.Row{
					"mm_nav_usd":                core,
					"mm_gms_shadow_picks_total": strategy,
					"mm_health_ratio":           metric(),
				}
			}(),
			root: "testdata/check/source",
			want: []wantFinding{{CodeTierImport, "mm_nav_usd", "github.com/acme/svc/internal/strategy/gms"}},
			extra: func(t *testing.T, r Report) {
				v := onlyViolation(t, r, CodeTierImport)
				if !strings.Contains(v.Detail, "mm_gms_shadow_picks_total") {
					t.Errorf("detail = %q, want it to name the tier-2 row too", v.Detail)
				}
			},
		},
		{
			name: "a core package that imports nothing from strategy passes R3.2",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Tier = tierPtr(0)
				row.Producer = "corestatic/metrics.go:7"
				return map[string]registry.Row{"mm_health_ratio": row}
			}(),
			root:   "testdata/check/source",
			wantOK: true,
		},
		{
			name: "a counter that does not end in the counter suffix fails",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Type = "counter"
				return map[string]registry.Row{"mm_fills": row}
			}(),
			want: []wantFinding{{CodeNamingCounter, "mm_fills", "_total"}},
		},
		{
			name:   "a dimensionless name passes when the rules allow it",
			rows:   map[string]registry.Row{"kappa": metric()},
			wantOK: true,
		},
		{
			name:  "a dimensionless name fails when the rules do not allow it",
			rules: "testdata/check/rules/dimensionless-off.yaml",
			rows:  map[string]registry.Row{"kappa": metric()},
			want:  []wantFinding{{CodeNamingUnit, "kappa", "kappa"}},
		},
		{
			name:   "a unit suffix satisfies the naming rule",
			rules:  "testdata/check/rules/dimensionless-off.yaml",
			rows:   map[string]registry.Row{"mm_nav_usd": metric()},
			wantOK: true,
		},
		{
			name: "budget: more labels than the family may carry",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Labels = []string{"a", "b", "c", "d", "e", "f"}
				row.CardinalityBound = "= 10"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			want: []wantFinding{{CodeBudgetLabels, "mm_nav_usd", "a,b,c,d,e,f"}},
		},
		{
			name: "budget: an authored bound over max_series_per_family",
			rows: func() map[string]registry.Row {
				row := metric()
				row.CardinalityBound = "symbols(100) * sides(2) = 200"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			want: []wantFinding{{CodeBudgetBound, "mm_nav_usd", "symbols(100) * sides(2) = 200"}},
		},
		{
			name: "budget: a bound paul cannot reduce to a number",
			rows: func() map[string]registry.Row {
				row := metric()
				row.CardinalityBound = "one per venue"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			want: []wantFinding{{CodeBudgetBound, "mm_nav_usd", "one per venue"}},
		},
		{
			name: "budget: an observed count over the authored bound",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Labels = []string{"venue"}
				row.CardinalityBound = "venues(2) = 2"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			observations: []registry.Observation{{Family: "mm_nav_usd", Type: "gauge", Labels: []string{"venue"}, Series: 5}},
			drift:        true,
			want:         []wantFinding{{CodeBudgetObserved, "mm_nav_usd", "venues(2) = 2"}},
		},
		{
			name: "budget: an observed count over max_series_per_family",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Labels = []string{"venue"}
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			observations: []registry.Observation{{Family: "mm_nav_usd", Type: "gauge", Labels: []string{"venue"}, Series: 100}},
			drift:        true,
			want:         []wantFinding{{CodeBudgetObserved, "mm_nav_usd", "100"}},
		},
		{
			name: "budget: an unbounded label name",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Labels = []string{"cloid"}
				row.CardinalityBound = "= 10"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			want: []wantFinding{{CodeBudgetUnbounded, "mm_nav_usd", "cloid"}},
		},
		{
			name: "a store the rules do not allow",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Store = "kafka"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			noSchema: true,
			want:     []wantFinding{{CodeStoreUnknown, "mm_nav_usd", "kafka"}},
		},
		{
			name: "a status the rules do not allow",
			rows: func() map[string]registry.Row {
				row := metric()
				row.Status = "sleeping"
				return map[string]registry.Row{"mm_nav_usd": row}
			}(),
			noSchema: true,
			want:     []wantFinding{{CodeStatusUnknown, "mm_nav_usd", "sleeping"}},
		},
		{
			name:   "R7.1 an envelope missing a required field fails naming the field",
			rows:   map[string]registry.Row{"fill": event()},
			events: "testdata/check/events/missing-mono.json",
			want:   []wantFinding{{CodeEnvelopeField, "", "mono_ns"}},
		},
		{
			name:   "R7.2 an event type the schema uses but the registry does not declare",
			rows:   map[string]registry.Row{},
			events: "testdata/check/events/undeclared-type.json",
			want:   []wantFinding{{CodeEventType, "", "ghost"}},
		},
		{
			name:   "R7.3 a promoted column in the schema without a Parquet type",
			rows:   map[string]registry.Row{"fill": event()},
			events: "testdata/check/events/untyped-column.json",
			want:   []wantFinding{{CodeColumnType, "", "fill.fill_qty"}},
		},
		{
			name: "R7.3 a promoted column in a registry event row without a Parquet type",
			rows: func() map[string]registry.Row {
				row := event()
				row.PromotedColumns = []registry.PromotedColumn{{Name: "qty", ParquetType: "float"}}
				return map[string]registry.Row{"fill": row}
			}(),
			events:   "testdata/check/events/ok.json",
			noSchema: true,
			want:     []wantFinding{{CodeColumnType, "fill", "qty"}},
		},
		{
			name:   "a typed event row and a declared type pass the event rules",
			rows:   map[string]registry.Row{"fill": event()},
			events: "testdata/check/events/ok.json",
			wantOK: true,
		},
		{
			name:   "an event row is not judged dead by the metric exposition",
			rows:   map[string]registry.Row{"fill": event()},
			drift:  true,
			wantOK: true,
			extra: func(t *testing.T, r Report) {
				if r.DeadCount != 0 {
					t.Errorf("dead_count = %d, want 0: an event is not a Prometheus series", r.DeadCount)
				}
			},
		},
		{
			name: "the committed schema catches a missing generated field",
			doc: []byte(`{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_nav_usd": {"type": "gauge", "labels": [], "emitted": "exists", "status": "active", "tier": 1, "store": "prometheus", "definition": "d", "owner": "kevin"}
  }
}`),
			want: []wantFinding{{CodeRegistrySchema, "mm_nav_usd", "rows.mm_nav_usd.series_observed"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := runCase(t, tc)
			got := make([]string, 0, len(report.Violations))
			for _, v := range report.Violations {
				got = append(got, wantFinding{v.Code, v.Row, v.Subject}.String())
			}
			want := make([]string, 0, len(tc.want))
			for _, w := range tc.want {
				want = append(want, w.String())
			}
			sort.Strings(got)
			sort.Strings(want)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("findings:\n got %v\nwant %v\nreport:\n%s", got, want, textOf(t, report))
			}
			if report.OK() != tc.wantOK {
				t.Fatalf("OK() = %v, want %v\nreport:\n%s", report.OK(), tc.wantOK, textOf(t, report))
			}
			for code, substring := range tc.wantDetail {
				v := onlyViolation(t, report, code)
				if !strings.Contains(v.Detail, substring) {
					t.Errorf("%s detail = %q, want it to contain %q", code, v.Detail, substring)
				}
			}
			if tc.extra != nil {
				tc.extra(t, report)
			}
		})
	}
}

// TestEveryFindingNamesTheRowTheRuleAndTheFix holds the whole table to the
// standard a reader is owed: a finding that does not say what to do is a finding
// somebody mutes.
func TestEveryFindingNamesTheRowTheRuleAndTheFix(t *testing.T) {
	rows := map[string]registry.Row{
		"mm_fills":    func() registry.Row { r := metric(); r.Type = "counter"; return r }(),
		"mm_gms_pick": func() registry.Row { r := metric(); r.Tier = tierPtr(0); return r }(),
		"mm_nav_usd":  func() registry.Row { r := metric(); r.Tier = nil; return r }(),
		"fill":        func() registry.Row { r := event(); r.Tier = tierPtr(0); return r }(),
	}
	report := runCase(t, findingCase{name: "many findings", rows: rows})
	if len(report.Violations) == 0 {
		t.Fatal("no findings, want several")
	}
	for _, v := range report.Violations {
		if v.Code == "" || v.Rule == "" || v.Detail == "" || v.Fix == "" {
			t.Errorf("finding %q has an empty code, rule, detail or fix: %+v", v.Code, v)
		}
		if v.Row == "" && v.Subject == "" {
			t.Errorf("finding %q names no row and no field: %+v", v.Code, v)
		}
		if !strings.Contains(v.Rule, "R") && !strings.Contains(v.Rule, "rules.") && !strings.Contains(v.Rule, "S1") {
			t.Errorf("finding %q rule = %q, want it to name the requirement or the rule key", v.Code, v.Rule)
		}
	}
}

func onlyViolation(t *testing.T, r Report, code string) Violation {
	t.Helper()
	var found []Violation
	for _, v := range r.Violations {
		if v.Code == code {
			found = append(found, v)
		}
	}
	if len(found) != 1 {
		t.Fatalf("findings with code %s = %d, want exactly 1\n%s", code, len(found), textOf(t, r))
	}
	return found[0]
}

func hasNotice(r Report, substring string) bool {
	for _, notice := range r.Notices {
		if strings.Contains(notice, substring) {
			return true
		}
	}
	return false
}

func textOf(t *testing.T, r Report) string {
	t.Helper()
	var b strings.Builder
	if err := r.WriteText(&b); err != nil {
		t.Fatalf("WriteText() error = %v", err)
	}
	return b.String()
}

// TestReportIsDeterministic guards the report a reviewer reads: two runs over the
// same estate print the same lines in the same order.
func TestReportIsDeterministic(t *testing.T) {
	tc := findingCase{
		name: "many",
		rows: map[string]registry.Row{
			"mm_a": func() registry.Row { r := metric(); r.Tier = nil; return r }(),
			"mm_b": func() registry.Row { r := metric(); r.Owner = ""; return r }(),
			"mm_c": func() registry.Row { r := metric(); r.Definition = ""; return r }(),
		},
	}
	first := textOf(t, runCase(t, tc))
	second := textOf(t, runCase(t, tc))
	if first != second {
		t.Fatalf("two runs printed different reports:\n%s\n---\n%s", first, second)
	}
	if !strings.Contains(first, "dead_count ") || !strings.Contains(first, "idle_count ") {
		t.Fatalf("report does not print the two counts:\n%s", first)
	}
}

// TestCountsArePrintedEvenWhenTheyAreZero is the ratchet's visibility rule: a run
// that prints nothing when nothing is dead cannot be told from a run that forgot to
// count.
func TestCountsArePrintedEvenWhenTheyAreZero(t *testing.T) {
	report := runCase(t, findingCase{name: "clean", rows: map[string]registry.Row{"mm_nav_usd": metric()}})
	text := textOf(t, report)
	if !strings.Contains(text, "dead_count 0  idle_count 0") {
		t.Fatalf("report does not print both counts:\n%s", text)
	}
	if !strings.Contains(text, "check: pass") {
		t.Fatalf("report does not print the verdict:\n%s", text)
	}
}

var _ = fmt.Sprintf
