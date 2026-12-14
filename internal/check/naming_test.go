package check

import (
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// namingEstate is the estate every naming case starts from: one Prometheus counter,
// one Parquet fact, one Postgres snapshot and one Kafka fact, so a convention can be
// stated for a store and proved not to fire on the others.
func namingEstate() registry.Registry {
	reg := baseRegistry()
	reg.Rows["tenants"] = postgresSnapshot("public.tenants", []registry.Column{
		{Name: "id", Type: "string"},
		{Name: "plan", Type: "string"},
		{Name: "created_at", Type: "int64"},
	})
	reg.Rows["order_events"] = kafkaFact("topic: order_events")
	return reg
}

// postgresSnapshot is a table-shaped home: a schema-qualified locator and typed
// columns, which is the shape a table store names and the one a series store has no
// equivalent of.
func postgresSnapshot(locator string, columns []registry.Column) registry.Row {
	return registry.Row{
		Producer:      "svc/db.go:40",
		ProducerGroup: "svc",
		Shape:         registry.ShapeSnapshot,
		Stability:     registry.StabilityInternal,
		Definition:    "one row per tenant",
		Owner:         "svc",
		Status:        registry.StatusActive,
		Sources: []registry.Source{{
			Store:       "postgres",
			Locator:     locator,
			Role:        registry.RolePrimary,
			Columns:     columns,
			Verdict:     registry.VerdictDeclared,
			VerdictAsOf: testAsOf,
		}},
	}
}

// kafkaFact is the fact fixture moved to a topic: the envelope travels with the
// shape, so only the store and the locator change.
func kafkaFact(locator string) registry.Row {
	row := declaredFact("jobs")
	row.Sources[0].Store = "kafka"
	row.Sources[0].Locator = locator
	return row
}

// withSource replaces one row's first source, so a case changes only the field it is
// about.
func withSource(reg registry.Registry, name string, edit func(*registry.Source)) registry.Registry {
	row := reg.Rows[name]
	edit(&row.Sources[0])
	reg.Rows[name] = row
	return reg
}

// TestNamingRules is the acceptance table for PD-10: one case per rule, each with a
// failing fixture and a passing one, plus the anti-conflation case that a convention
// stated for one store never fires on another.
func TestNamingRules(t *testing.T) {
	cases := []struct {
		name string
		// setup edits the naming estate; nil means the estate as it stands.
		setup func() registry.Registry
		// rules states the convention under test, as a replacement of one line of
		// the fixture rule set.
		old  string
		new  string
		want []finding
		// notices are substrings one notice must contain.
		notices []string
		// noNotice are substrings no notice may contain.
		noNotice []string
	}{
		{
			name: "case: a prometheus family in camelCase fails",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["httpRequests_total"] = reg.Rows["orders_total"]
				delete(reg.Rows, "orders_total")
				return reg
			},
			old:  `  case: ""`,
			new:  "  case: snake_case",
			want: []finding{{CodeNamingCase, "httpRequests_total", "httpRequests_total"}},
		},
		{
			name: "case: every identifier in the estate is snake_case and nothing fails",
			old:  `  case: ""`,
			new:  "  case: snake_case",
		},
		{
			name: "case: a postgres table in PascalCase fails under the postgres block",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["tenants"] = postgresSnapshot("public.Tenants", reg.Rows["tenants"].Sources[0].Columns)
				return reg
			},
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {case: snake_case}",
			want: []finding{{CodeNamingCase, "tenants", "Tenants"}},
		},
		{
			name: "case: a camelCase prometheus family is not a postgres violation (anti-conflation)",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["httpRequests_total"] = reg.Rows["orders_total"]
				delete(reg.Rows, "orders_total")
				return reg
			},
			old: "  stores: {}",
			new: "  stores:\n    postgres: {case: snake_case, column_case: snake_case}",
		},
		{
			name: "case: a PascalCase postgres table is not a prometheus violation (anti-conflation)",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["tenants"] = postgresSnapshot("public.Tenants", reg.Rows["tenants"].Sources[0].Columns)
				return reg
			},
			old: "  stores: {}",
			new: "  stores:\n    prometheus: {case: snake_case}",
		},
		{
			name: "required_prefix: a family outside the namespace fails",
			old:  `  required_prefix: ""`,
			new:  "  required_prefix: svc_",
			want: []finding{
				{CodeNamingPrefix, "order_events", "order_events"},
				{CodeNamingPrefix, "orders_total", "orders_total"},
				{CodeNamingPrefix, "tenants", "tenants"},
			},
		},
		{
			name: "required_prefix: a family inside the namespace passes",
			old:  `  required_prefix: ""`,
			new:  "  required_prefix: ord",
			want: []finding{{CodeNamingPrefix, "tenants", "tenants"}},
		},
		{
			name: "column_case: a camelCase column of a snapshot fails",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["tenants"] = postgresSnapshot("public.tenants", []registry.Column{
					{Name: "id", Type: "string"},
					{Name: "planType", Type: "string"},
					{Name: "created_at", Type: "int64"},
				})
				return reg
			},
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {column_case: snake_case}",
			want: []finding{{CodeNamingColumn, "tenants", "planType"}},
		},
		{
			name: "column_case: a snake_case column is not camelCase",
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {column_case: camelCase}",
			want: []finding{{CodeNamingColumn, "tenants", "created_at"}},
		},
		{
			name: "column_case: every column of the estate is snake_case and nothing fails",
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {column_case: snake_case}\n    parquet: {column_case: snake_case}\n    kafka: {column_case: snake_case}",
		},
		{
			name: "require_created_at: a snapshot nobody can date fails",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["tenants"] = postgresSnapshot("public.tenants", []registry.Column{
					{Name: "id", Type: "string"},
					{Name: "plan", Type: "string"},
				})
				return reg
			},
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {require_created_at: true}",
			want: []finding{{CodeNamingCreatedAt, "tenants", "created_at"}},
		},
		{
			name: "require_created_at: a snapshot with created_at passes",
			old:  "  stores: {}",
			new:  "  stores:\n    postgres: {require_created_at: true}",
		},
		{
			name: "require_partition_key: a dataset read as one prefix fails",
			setup: func() registry.Registry {
				return withSource(namingEstate(), "job_runs", func(source *registry.Source) {
					source.Locator = "s3://lake/job_runs/"
				})
			},
			old:  "  stores: {}",
			new:  "  stores:\n    parquet: {require_partition_key: true}",
			want: []finding{{CodeNamingPartition, "job_runs", "s3://lake/job_runs/"}},
		},
		{
			name: "require_partition_key: a partitioned dataset passes",
			old:  "  stores: {}",
			new:  "  stores:\n    parquet: {require_partition_key: true}",
		},
		{
			name: "topic_pattern: a topic that breaks the pattern fails",
			old:  "  stores: {}",
			new:  "  stores:\n    kafka: {topic_pattern: '^[a-z]+-[a-z]+$'}",
			want: []finding{{CodeNamingTopic, "order_events", "order_events"}},
		},
		{
			name: "topic_pattern: a topic that matches the pattern passes",
			old:  "  stores: {}",
			new:  "  stores:\n    kafka: {topic_pattern: '^order_[a-z]+$'}",
		},
		{
			name: "a kafka topic is not held to the prometheus case convention",
			old:  "  stores: {}",
			new:  "  stores:\n    prometheus: {case: snake_case}\n    kafka: {topic_pattern: '^order_events$'}",
		},
		{
			name: "notices: allow_dimensionless prints that the unit rule does not run",
			setup: func() registry.Registry {
				return withSource(namingEstate(), "orders_total", func(source *registry.Source) {
					source.Type = "gauge"
				})
			},
			notices: []string{"allow_dimensionless", "naming.unit does not run"},
		},
		{
			name: "notices: a unit rule that does run prints no notice",
			old:  "  allow_dimensionless: true",
			new:  "  allow_dimensionless: false",
			noNotice: []string{
				"naming.unit does not run",
			},
		},
		{
			name: "notices: a column convention stated for a series store is inert",
			old:  "  stores: {}",
			new:  "  stores:\n    prometheus: {column_case: snake_case}",
			notices: []string{
				"rules.naming.stores.prometheus.column_case is not enforced",
				"no columns",
			},
		},
		{
			name: "notices: a store block with no row is inert",
			old:  "  stores: {}",
			new:  "  stores:\n    clickhouse: {case: snake_case}",
			notices: []string{
				"rules.naming.stores.clickhouse is set",
				"no row has a clickhouse source",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := namingEstate()
			if tc.setup != nil {
				reg = tc.setup()
			}
			rules := baseRules(t)
			if tc.old != "" {
				rules = rulesEdited(t, tc.old, tc.new)
			}
			report := runFixture(t, reg, rules, nil)

			if got, want := findingsOf(report), wantFindings(tc.want); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("findings:\n got: %v\nwant: %v", got, want)
			}
			for _, notice := range tc.notices {
				if !containsNotice(report, notice) {
					t.Fatalf("notices %q do not mention %q", report.Notices, notice)
				}
			}
			for _, notice := range tc.noNotice {
				if containsNotice(report, notice) {
					t.Fatalf("notices %q mention %q, want them not to", report.Notices, notice)
				}
			}
		})
	}
}

// TestNamingViolationNamesTheStoreRowAndField is the addressing rule: every naming
// finding says which home, which row and which field, so a reader can open the file
// and fix the line instead of guessing which of the estate's homes broke a
// convention.
func TestNamingViolationNamesTheStoreRowAndField(t *testing.T) {
	reg := namingEstate()
	// One broken field in each of the four stores, so every accepted shape is
	// covered by one run.
	reg.Rows["httpRequests_total"] = reg.Rows["orders_total"]
	delete(reg.Rows, "orders_total")
	reg.Rows["tenants"] = postgresSnapshot("public.Tenants", []registry.Column{
		{Name: "id", Type: "string"},
		{Name: "planType", Type: "string"},
	})
	reg = withSource(reg, "job_runs", func(source *registry.Source) {
		source.Locator = "s3://lake/job_runs/"
	})
	reg.Rows["order-events"] = kafkaFact("topic: order-events")
	delete(reg.Rows, "order_events")

	rules := rulesEdited(t, "  stores: {}\n", ""+
		"  stores:\n"+
		"    prometheus: {case: snake_case}\n"+
		"    postgres: {case: snake_case, column_case: snake_case}\n"+
		"    parquet: {require_partition_key: true}\n"+
		"    kafka: {topic_pattern: '^[a-z][a-z0-9_]*$'}\n")
	report := runFixture(t, reg, rules, nil)

	// Each convention fires from the store it was stated for, and the detail has
	// to name that store: the row and the field are on the finding already, but a
	// reader fixing one home of a data point needs to know which home.
	want := map[string]string{
		CodeNamingCase + "|httpRequests_total|httpRequests_total": "prometheus",
		CodeNamingCase + "|tenants|Tenants":                       "postgres",
		CodeNamingColumn + "|tenants|planType":                    "postgres",
		CodeNamingPartition + "|job_runs|s3://lake/job_runs/":     "parquet",
		CodeNamingTopic + "|order-events|order-events":            "kafka",
	}
	seen := map[string]bool{}
	for _, v := range report.Violations {
		key := v.Code + "|" + v.Row + "|" + v.Subject
		store, ok := want[key]
		if !ok {
			t.Fatalf("unexpected finding %s on %q (subject %q): this run should report exactly the five conventions", v.Code, v.Row, v.Subject)
		}
		seen[key] = true
		if !strings.Contains(v.Detail, "sources[0] "+store) {
			t.Fatalf("finding %s detail %q does not name the store %q", v.Code, v.Detail, store)
		}
	}
	if len(seen) != len(want) {
		t.Fatalf("findings %v do not cover every convention in %v", findingsOf(report), want)
	}
}

// TestNamingRegressionKeepsTheFiveRules is the regression half of the card: the five
// rules that existed before per-store conventions still fire, and the two that moved
// into a store block are read from there.
//
// They fire on the fixture estate, which passes with no convention stated, so each
// case changes one thing and the finding it expects is the whole difference.
func TestNamingRegressionKeepsTheFiveRules(t *testing.T) {
	cases := []struct {
		name  string
		setup func() registry.Registry
		old   string
		new   string
		want  []finding
	}{
		{
			name: "counter_suffix fires from a store block",
			old:  "  stores: {}",
			new:  "  stores:\n    prometheus: {counter_suffix: _count}",
			want: []finding{{CodeNamingCounter, "orders_total", "_count"}},
		},
		{
			name: "unit_suffixes fires from a store block",
			setup: func() registry.Registry {
				reg := namingEstate()
				reg.Rows["orders_latency"] = reg.Rows["orders_total"]
				delete(reg.Rows, "orders_total")
				row := reg.Rows["orders_latency"]
				row.Unit = ""
				reg.Rows["orders_latency"] = row
				return withSource(reg, "orders_latency", func(source *registry.Source) {
					source.Type = "gauge"
				})
			},
			old:  "  stores: {}",
			new:  "  stores:\n    prometheus: {unit_suffixes: [_bytes], allow_dimensionless: false}",
			want: []finding{{CodeNamingUnit, "orders_latency", "orders_latency"}},
		},
		{
			name: "max_labels_per_family still fails a label set over the budget",
			setup: func() registry.Registry {
				return withSource(namingEstate(), "orders_total", func(source *registry.Source) {
					source.Labels = []string{"plan", "region", "tier", "channel", "device", "tenant"}
				})
			},
			want: []finding{{CodeBudgetLabels, "orders_total", "sources[0].labels"}},
		},
		{
			name: "forbid_unbounded_labels still fails an identifier kept as a label",
			setup: func() registry.Registry {
				return withSource(namingEstate(), "orders_total", func(source *registry.Source) {
					source.Labels = []string{"plan", "user_id"}
				})
			},
			want: []finding{{CodeBudgetUnbounded, "orders_total", "user_id"}},
		},
		{
			name: "enforce_bound still fails a bound over the series budget",
			setup: func() registry.Registry {
				return withSource(namingEstate(), "orders_total", func(source *registry.Source) {
					source.CardinalityBound = intp(200)
				})
			},
			want: []finding{{CodeBudgetBound, "orders_total", "sources[0].cardinality_bound"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := namingEstate()
			if tc.setup != nil {
				reg = tc.setup()
			}
			rules := baseRules(t)
			if tc.old != "" {
				rules = rulesEdited(t, tc.old, tc.new)
			}
			report := runFixture(t, reg, rules, nil)
			if got, want := findingsOf(report), wantFindings(tc.want); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Fatalf("findings:\n got: %v\nwant: %v", got, want)
			}
		})
	}
}
