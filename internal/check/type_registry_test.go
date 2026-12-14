package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// typeRegistryPath is one fixture of the declared type registry estate.
func typeRegistryPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "testdata", "check", "types", name)
}

// loadTypeRegistry loads one fixture registry, failing the case if the loader
// refuses it.
func loadTypeRegistry(t *testing.T, name string) *TypeRegistry {
	t.Helper()
	types, err := LoadTypeRegistry(typeRegistryPath(t, name))
	if err != nil {
		t.Fatalf("load the type registry fixture %s: %v", name, err)
	}
	return &types
}

// factWithDeclaredType is the base estate's fact row carrying the schema and ev
// enum the case declares.
func factWithDeclaredType(schema string, ev []string) registry.Registry {
	reg := baseRegistry()
	row := reg.Rows["job_runs"]
	row.Schema = schema
	row.Ev = ev
	reg.Rows["job_runs"] = row
	return reg
}

// ruleWithDeclaredType returns the fixture rule set with require_declared_type set
// the way the case states it.
func ruleWithDeclaredType(t *testing.T, on bool) Rules {
	t.Helper()
	if on {
		return baseRules(t)
	}
	return rulesEdited(t, "  require_declared_type: true", "  require_declared_type: false")
}

// TestLoadTypeRegistryReadsTheRec1Shape is the artifact R7.2 was waived for: the
// registry a real service (go-mm-driver's rec1) already writes at write time, with
// R1 naming 10 ev values and R8 naming 4. If paul cannot read this file there is
// nothing to enforce against.
func TestLoadTypeRegistryReadsTheRec1Shape(t *testing.T) {
	types := loadTypeRegistry(t, "rec1.json")

	if got := types.Schemas(); len(got) != 2 || got[0] != "rec1.orders.v1" || got[1] != "rec1.manifest.v1" {
		t.Fatalf("schemas = %v, want rec1.orders.v1 and rec1.manifest.v1", got)
	}
	orders, ok := types.Get("rec1.orders.v1")
	if !ok {
		t.Fatal("rec1.orders.v1 is not in the loaded registry")
	}
	if orders.Type != "R1" || len(orders.Ev) != 10 {
		t.Fatalf("rec1.orders.v1 = %+v, want type R1 with 10 ev values", orders)
	}
	for _, want := range []string{
		"intent_place", "intent_cancel", "dropped_no_token", "dropped_oms_full", "result",
		"stream_ack", "stream_reject", "stream_canceled", "stream_cancel_reject", "stream_expired",
	} {
		if !evSet(orders.Ev)[want] {
			t.Fatalf("rec1.orders.v1 ev = %v, want it to name %q", orders.Ev, want)
		}
	}
	manifest, ok := types.Get("rec1.manifest.v1")
	if !ok {
		t.Fatal("rec1.manifest.v1 is not in the loaded registry")
	}
	if manifest.Type != "R8" || len(manifest.Ev) != 4 {
		t.Fatalf("rec1.manifest.v1 = %+v, want type R8 with 4 ev values", manifest)
	}
	if _, ok := types.Get("rec1.orders.v2"); ok {
		t.Fatal("Get found a schema the file does not declare")
	}
}

// TestLoadTypeRegistryRefusesARegistryNoCheckCouldUse is the loader's own table: an
// unknown key, an empty types list, a duplicate schema, a column type a reader
// cannot decode, and an ev enum that is not a set are each a config error naming the
// file, the entry and the fix. A registry paul half-reads would compare rows against
// a contract the operator never wrote.
func TestLoadTypeRegistryRefusesARegistryNoCheckCouldUse(t *testing.T) {
	cases := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "an unknown key is refused",
			body: `{"types":[{"schema":"a.v1","colums":[{"name":"x","type":"int64"}]}]}`,
			want: []string{"colums", "type-registry.schema.json"},
		},
		{
			name: "an empty types list is refused",
			body: `{"types":[]}`,
			want: []string{"types is empty", "declare at least one type"},
		},
		{
			name: "an entry with no schema is refused",
			body: `{"types":[{"ev":["a"]}]}`,
			want: []string{"types[0] has no schema", "rec1.orders.v1"},
		},
		{
			name: "a duplicate schema names both entries",
			body: `{"types":[{"schema":"a.v1"},{"schema":"b.v1"},{"schema":"a.v1"}]}`,
			want: []string{`repeats schema "a.v1"`, "types[0]", "types[2]", "remove one entry"},
		},
		{
			name: "a column type a reader cannot decode is refused",
			body: `{"types":[{"schema":"a.v1","columns":[{"name":"x","type":"object"}]}]}`,
			want: []string{"types[0].columns[0]", `"object"`, "int64, float64, string, bool"},
		},
		{
			name: "a column with no name is refused",
			body: `{"types":[{"schema":"a.v1","columns":[{"type":"int64"}]}]}`,
			want: []string{"types[0].columns[0] has no name"},
		},
		{
			name: "a repeated ev value is refused",
			body: `{"types":[{"schema":"a.v1","ev":["a","b","a"]}]}`,
			want: []string{`types[0].ev[2] repeats "a" from ev[0]`, "list each value once"},
		},
		{
			name: "an empty ev value is refused",
			body: `{"types":[{"schema":"a.v1","ev":["a",""]}]}`,
			want: []string{"types[0].ev[1] is empty"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "type-registry.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write the registry: %v", err)
			}
			_, err := LoadTypeRegistry(path)
			if err == nil {
				t.Fatalf("LoadTypeRegistry accepted %s", tc.body)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

// TestTheDocumentedTypeRegistryShapeDescribesTheFixtures keeps
// .paul/schema/type-registry.schema.json and the fixtures a check run reads from
// drifting apart, and proves the shape discriminates: the documented files validate,
// and one undocumented key and one type outside the Parquet vocabulary are defects.
func TestTheDocumentedTypeRegistryShapeDescribesTheFixtures(t *testing.T) {
	schema, err := os.ReadFile(filepath.Join("..", "..", ".paul", "schema", "type-registry.schema.json"))
	if err != nil {
		t.Fatalf("read the documented shape: %v", err)
	}
	for _, name := range []string{"good.json", "rec1.json"} {
		doc, err := os.ReadFile(typeRegistryPath(t, name))
		if err != nil {
			t.Fatalf("read the fixture %s: %v", name, err)
		}
		defects, err := registry.ValidateDocument(schema, doc)
		if err != nil {
			t.Fatalf("validate %s against the documented shape: %v", name, err)
		}
		if len(defects) > 0 {
			t.Fatalf("%s does not satisfy its documented shape:\n  %s", name, registry.FormatDefects(defects))
		}
	}

	undocumented := []byte(`{"types":[{"schema":"a.v1","colums":[]}]}`)
	defects, err := registry.ValidateDocument(schema, undocumented)
	if err != nil {
		t.Fatalf("validate the undocumented key: %v", err)
	}
	if len(defects) == 0 || !strings.Contains(registry.FormatDefects(defects), "types[0].colums") {
		t.Fatalf("defects = %v, want one naming types[0].colums", defects)
	}

	wrongType := []byte(`{"types":[{"schema":"a.v1","columns":[{"name":"x","type":"object"}]}]}`)
	defects, err = registry.ValidateDocument(schema, wrongType)
	if err != nil {
		t.Fatalf("validate the column type: %v", err)
	}
	if len(defects) == 0 || !strings.Contains(registry.FormatDefects(defects), "types[0].columns[0].type") {
		t.Fatalf("defects = %v, want one naming the column type", defects)
	}
}

// TestCheckEnforcesTheDeclaredTypeRegistry is R11.1–R11.6 as one table (S4, "What
// check enforces, per fact row"): the row's schema must be present and declared, its
// columns must be among the type's, and its ev enum must equal the type's as a set;
// supplying the registry retires the 0.1.0 notice, and every finding is a failing
// violation.
func TestCheckEnforcesTheDeclaredTypeRegistry(t *testing.T) {
	good := loadTypeRegistry(t, "good.json")
	// The same entry with no column list: an entry that states no columns says
	// nothing about them, so a column it does not name is not a finding.
	noColumns := &TypeRegistry{Types: []TypeSpec{{Type: "R1", Schema: "svc.job_runs.v1", Ev: []string{"intent_place", "result"}}}}

	cases := []struct {
		name       string
		reg        registry.Registry
		rules      func(t *testing.T) Rules
		types      *TypeRegistry
		want       []finding
		wantNotice bool
	}{
		{
			name:  "R11.1: a fact whose schema, columns and ev match the type passes with no notice",
			reg:   factWithDeclaredType("svc.job_runs.v1", []string{"intent_place", "result"}),
			types: good,
		},
		{
			name:  "S4: the ev comparison is a set, so the declared order does not matter",
			reg:   factWithDeclaredType("svc.job_runs.v1", []string{"result", "intent_place"}),
			types: good,
		},
		{
			name:  "R11.5: a fact with no schema fails and names the row and the fix",
			reg:   factWithDeclaredType("", []string{"intent_place", "result"}),
			types: good,
			want:  []finding{{CodeSchemaMissing, "job_runs", ""}},
		},
		{
			name:  "R11.2: a schema the registry does not declare fails naming the schema",
			reg:   factWithDeclaredType("svc.job_runs.v0", []string{"intent_place", "result"}),
			types: good,
			want:  []finding{{CodeUndeclaredType, "job_runs", "svc.job_runs.v0"}},
		},
		{
			name: "R11.3: a column the type does not declare fails naming the column and schema",
			reg: func() registry.Registry {
				reg := factWithDeclaredType("svc.job_runs.v1", []string{"intent_place", "result"})
				row := reg.Rows["job_runs"]
				row.Sources[0].Columns = append(row.Sources[0].Columns, registry.Column{Name: "tenant", Type: "string"})
				reg.Rows["job_runs"] = row
				return reg
			}(),
			types: good,
			want:  []finding{{CodeColumnUndeclared, "job_runs", "tenant"}},
		},
		{
			name: "R11.3: an entry that states no columns does not judge them",
			reg: func() registry.Registry {
				reg := factWithDeclaredType("svc.job_runs.v1", []string{"intent_place", "result"})
				row := reg.Rows["job_runs"]
				row.Sources[0].Columns = append(row.Sources[0].Columns, registry.Column{Name: "tenant", Type: "string"})
				reg.Rows["job_runs"] = row
				return reg
			}(),
			types: noColumns,
		},
		{
			name:  "R11.4: a row ev enum shorter than the type's fails naming both sets",
			reg:   factWithDeclaredType("svc.job_runs.v1", []string{"intent_place"}),
			types: good,
			want:  []finding{{CodeEvMismatch, "job_runs", "svc.job_runs.v1"}},
		},
		{
			name:  "R11.4: a row that declares no ev enum fails against a type that has one",
			reg:   factWithDeclaredType("svc.job_runs.v1", nil),
			types: good,
			want:  []finding{{CodeEvMismatch, "job_runs", "svc.job_runs.v1"}},
		},
		{
			name: "R11.4: a type that states no ev enum fails against a row that declares one",
			reg:  factWithDeclaredType("svc.job_runs.v1", []string{"intent_place", "result"}),
			types: &TypeRegistry{Types: []TypeSpec{{
				Schema:  "svc.job_runs.v1",
				Columns: good.Types[0].Columns,
			}}},
			want: []finding{{CodeEvMismatch, "job_runs", "svc.job_runs.v1"}},
		},
		{
			name: "S4: a row whose shape is not fact is not judged by the registry",
			reg: func() registry.Registry {
				reg := factWithDeclaredType("svc.job_runs.v1", []string{"intent_place", "result"})
				series := reg.Rows["orders_total"]
				series.Schema = "svc.orders.v0"
				series.Ev = []string{"not_declared"}
				reg.Rows["orders_total"] = series
				return reg
			}(),
			types: good,
		},
		{
			name:  "R11: with the rule switched off no finding is raised and no notice is printed",
			reg:   factWithDeclaredType("svc.job_runs.v0", []string{"elsewhere"}),
			rules: func(t *testing.T) Rules { return ruleWithDeclaredType(t, false) },
			types: good,
		},
		{
			name:       "R11.6: without a registry the notice stands and no type finding is raised",
			reg:        factWithDeclaredType("svc.job_runs.v0", []string{"elsewhere"}),
			wantNotice: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules := baseRules(t)
			if tc.rules != nil {
				rules = tc.rules(t)
			}
			report := runFixture(t, tc.reg, rules, func(in *Input) { in.TypeRegistry = tc.types })

			got := findingsOf(report)
			want := wantFindings(tc.want)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("findings:\n got: %v\nwant: %v", got, want)
			}
			if got := containsNotice(report, "rules.events.require_declared_type is not enforced in v0.1.0"); got != tc.wantNotice {
				t.Fatalf("notice present = %t, want %t (notices: %v)", got, tc.wantNotice, report.Notices)
			}
		})
	}
}

// TestCheckNamesBothEvSetsWhenTheTypeDisagrees is R11.4 read literally: the finding
// carries both enums, so a reader knows which side to change without opening the
// registry or the row.
func TestCheckNamesBothEvSetsWhenTheTypeDisagrees(t *testing.T) {
	report := runFixture(t, factWithDeclaredType("svc.job_runs.v1", []string{"intent_place"}), baseRules(t), func(in *Input) {
		in.TypeRegistry = &TypeRegistry{Types: []TypeSpec{{Schema: "svc.job_runs.v1", Ev: []string{"intent_place", "result", "dropped_no_token"}}}}
	})
	failing := report.Failing()
	if len(failing) != 1 || failing[0].Code != CodeEvMismatch {
		t.Fatalf("findings = %v, want exactly one event.ev-mismatch", findingsOf(report))
	}
	for _, want := range []string{"[intent_place]", "[intent_place, result, dropped_no_token]"} {
		if !strings.Contains(failing[0].Detail, want) {
			t.Fatalf("detail = %q, want it to name %s", failing[0].Detail, want)
		}
	}
}

// TestCheckMatchesTheGoMMDriverRec1Shape is the table-driven case S4 asks for: the
// ev closed set a real service declares at write time (R1 with 10 values, R8 with 4)
// is compared with a fact row's authored enum, order-insensitive, and a row that
// declares a subset fails naming both sets.
func TestCheckMatchesTheGoMMDriverRec1Shape(t *testing.T) {
	types := loadTypeRegistry(t, "rec1.json")
	orders := []string{
		"intent_place", "intent_cancel", "dropped_no_token", "dropped_oms_full", "result",
		"stream_ack", "stream_reject", "stream_canceled", "stream_cancel_reject", "stream_expired",
	}
	manifest := []string{"start", "clock", "config_reload", "stop"}

	cases := []struct {
		name   string
		schema string
		ev     []string
		want   []finding
	}{
		{name: "R1: the 10 declared ev values match, in a different order", schema: "rec1.orders.v1", ev: []string{
			"stream_expired", "result", "intent_place", "intent_cancel", "dropped_no_token",
			"dropped_oms_full", "stream_ack", "stream_reject", "stream_canceled", "stream_cancel_reject",
		}},
		{name: "R8: the 4 declared ev values match", schema: "rec1.manifest.v1", ev: manifest},
		{
			name:   "R1: a row that drops one of the 10 declared values fails",
			schema: "rec1.orders.v1",
			ev:     orders[:len(orders)-1],
			want:   []finding{{CodeEvMismatch, "job_runs", "rec1.orders.v1"}},
		},
		{
			name:   "R8: a row that adds an undeclared value fails",
			schema: "rec1.manifest.v1",
			ev:     append(append([]string{}, manifest...), "dropped_no_token"),
			want:   []finding{{CodeEvMismatch, "job_runs", "rec1.manifest.v1"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			report := runFixture(t, factWithDeclaredType(tc.schema, tc.ev), baseRules(t), func(in *Input) { in.TypeRegistry = types })
			got, want := findingsOf(report), wantFindings(tc.want)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("findings:\n got: %v\nwant: %v", got, want)
			}
		})
	}
}
