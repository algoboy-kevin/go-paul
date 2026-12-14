package check

import (
	"fmt"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// checkNaming enforces the naming section of the rule set, store by store.
//
// A convention belongs to a store, not to a data point, because the two homes of one
// data point are not the same kind of name: a Prometheus family is an identifier in
// one namespace, a Postgres table is a name beside a schema, a Kafka topic carries
// its own dot-and-dash convention, and a Parquet dataset is a path with no name at
// all. So every source is resolved against its own store's contract
// (Rules.NamingFor) and checked against the shape that store's homes actually have
// (registry.Dialect), and a convention stated for one store can never fire on
// another.
//
// One consequence is deliberate: a source with no generated `type` is no longer
// skipped before any rule runs. A table's name and columns and a topic's name are
// checkable shapes even though no evidence adapter has typed them, which is what
// made Postgres, Parquet and Kafka sources unreachable by a naming rule before.
//
// Every violation names the store, the row and the field it is about. A convention
// nobody can locate is a convention a reader argues with instead of fixing.
func (c *checker) checkNaming() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		for i, source := range row.Sources {
			eff := c.in.Rules.NamingFor(source.Store)
			c.checkCounterName(name, row, i, source, eff)
			c.checkUnitName(name, row, i, source, eff)
			c.checkIdentifierShape(name, row, i, source, eff)
			c.checkColumnShape(name, row, i, source, eff)
			c.checkLocatorShape(name, row, i, source, eff)
		}
	}
	c.checkNamingInert()
}

// checkCounterName holds a counter to the suffix its store's contract states.
//
// The type is read from the source, not the row, because a type is a fact about one
// store's home: a table on the other side of the same data point has no counter or
// gauge to be.
func (c *checker) checkCounterName(name string, row registry.Row, i int, source registry.Source, eff EffectiveNaming) {
	if source.Type != "counter" {
		return
	}
	suffix := eff.CounterSuffix
	if suffix == "" || strings.HasSuffix(name, suffix) {
		return
	}
	c.add(Violation{
		Code:    CodeNamingCounter,
		Rule:    eff.Path("counter_suffix"),
		Row:     name,
		Subject: suffix,
		Detail: fmt.Sprintf("sources[%d] %s says %q is a counter, and a counter ends in %s",
			i, source.Store, name, suffix),
		Fix:    fmt.Sprintf("rename the family to %s%s, or make it a gauge if it can fall", name, suffix),
		Source: row.Producer,
	})
}

// checkUnitName holds a measure to the unit suffixes its store's contract states.
//
// A measure names its unit, either in a unit suffix or in the row's canonical unit.
// A name that does neither is a dimensionless measure only when the contract says
// dimensionless names are allowed — and because that switch means this rule does not
// run, check prints a notice for it on every run (checkNamingInert).
//
// There is deliberately no rule about units inside a label value: it was cut in
// v0.1.0 because it fired on legitimate labels such as window="5m".
func (c *checker) checkUnitName(name string, row registry.Row, i int, source registry.Source, eff EffectiveNaming) {
	if source.Type == "" || source.Type == "counter" {
		return
	}
	if row.Unit != "" {
		// The row named the canonical unit; an explicit unit beats a suffix.
		return
	}
	if _, ok := eff.UnitSuffix(name); ok {
		return
	}
	if eff.AllowDimensionless {
		return
	}
	c.add(Violation{
		Code:    CodeNamingUnit,
		Rule:    eff.Path("unit_suffixes") + " / " + eff.Path("allow_dimensionless"),
		Row:     name,
		Subject: name,
		Detail: fmt.Sprintf("sources[%d] %s: the name ends in no unit suffix (%s) and the row declares no unit, so a reader cannot tell what it measures",
			i, source.Store, strings.Join(eff.UnitSuffixes, ", ")),
		Fix:    "name the row's canonical unit, rename it to end in that unit, or set naming.allow_dimensionless in .paul/rules.yaml if it is a score or a rate",
		Source: row.Producer,
	})
}

// checkIdentifierShape holds the name a store knows a data point by to the
// identifier conventions: the case and the prefix.
//
// It checks the identifier the store uses, not the registry's row name: a row may be
// named after the dashboard while the store knows the family by another name, and
// the convention is about what the store holds.
func (c *checker) checkIdentifierShape(name string, row registry.Row, i int, source registry.Source, eff EffectiveNaming) {
	ident := source.Identifier(name)
	if ident == "" {
		// A path-shaped or opaque locator names no identifier, so there is no
		// identifier to hold to a convention. A rule stated for such a store is
		// reported inert rather than silently skipped.
		return
	}
	if eff.Case != "" && !MatchesCase(ident, eff.Case) {
		c.add(Violation{
			Code:    CodeNamingCase,
			Rule:    eff.Path("case"),
			Row:     name,
			Subject: ident,
			Detail: fmt.Sprintf("sources[%d] %s: an identifier is %s, and %q is not",
				i, source.Store, eff.Case, ident),
			Fix: fmt.Sprintf("rename it to %s in the %s store, or record the convention that store really uses as naming.stores.%s.case in .paul/rules.yaml",
				describeCase(ident, eff.Case), source.Store, source.Store),
			Source: row.Producer,
		})
	}
	if eff.RequiredPrefix != "" && !strings.HasPrefix(ident, eff.RequiredPrefix) {
		c.add(Violation{
			Code:    CodeNamingPrefix,
			Rule:    eff.Path("required_prefix"),
			Row:     name,
			Subject: ident,
			Detail: fmt.Sprintf("sources[%d] %s: an identifier starts with %q, and %q does not",
				i, source.Store, eff.RequiredPrefix, ident),
			Fix: fmt.Sprintf("rename it to %s… in the %s store, or drop naming.stores.%s.required_prefix if this home is not part of that namespace",
				eff.RequiredPrefix, source.Store, source.Store),
			Source: row.Producer,
		})
	}
}

// checkColumnShape holds a row-shaped home's columns to the column conventions.
//
// A column is a different namespace from the table it sits in, named by whoever wrote
// the schema, so it has its own case rule; and a snapshot nobody can date cannot be
// told from a stale one, which is what require_created_at is about. Both are off
// unless the project states them, because a domain with no created_at has a timestamp
// of its own.
//
// column_case: snake_case restates what the registry schema already refuses (S1 pins a
// column name to ^[a-z][a-z0-9_]*$), so on a schema-valid file the two gates name the
// same column and the schema reports it first. The rule is still what makes any OTHER
// convention expressible, and it is the store that a reader has to fix: an estate whose
// columns are snake_case but whose table names are not shows why the two rules are
// separate keys.
func (c *checker) checkColumnShape(name string, row registry.Row, i int, source registry.Source, eff EffectiveNaming) {
	if !ruleReaches("column_case", source.Dialect()) && !ruleReaches("require_created_at", source.Dialect()) {
		return
	}
	if eff.ColumnCase != "" {
		for _, column := range source.Columns {
			if MatchesCase(column.Name, eff.ColumnCase) {
				continue
			}
			c.add(Violation{
				Code:    CodeNamingColumn,
				Rule:    eff.Path("column_case"),
				Row:     name,
				Subject: column.Name,
				Detail: fmt.Sprintf("sources[%d] %s: a column is %s, and %q is not",
					i, source.Store, eff.ColumnCase, column.Name),
				Fix: fmt.Sprintf("rename the column to %s in the %s store, or record the convention it really uses as naming.stores.%s.column_case in .paul/rules.yaml",
					describeCase(column.Name, eff.ColumnCase), source.Store, source.Store),
				Source: row.Producer,
			})
		}
	}
	if eff.RequireCreatedAt && !hasColumn(source.Columns, "created_at") {
		c.add(Violation{
			Code:    CodeNamingCreatedAt,
			Rule:    eff.Path("require_created_at"),
			Row:     name,
			Subject: "created_at",
			Detail: fmt.Sprintf("sources[%d] %s: the home declares no created_at column (%s), so nothing says when a row of it was written",
				i, source.Store, columnList(source.Columns)),
			Fix:    fmt.Sprintf("add {\"name\": \"created_at\", \"type\": \"int64\"} to rows[%q].sources[%d].columns, or clear naming.stores.%s.require_created_at if this store dates its rows some other way", name, i, source.Store),
			Source: row.Producer,
		})
	}
}

// checkLocatorShape holds the two conventions about coordinates rather than names:
// the partition key a dataset is split by, and the pattern a topic name matches.
func (c *checker) checkLocatorShape(name string, row registry.Row, i int, source registry.Source, eff EffectiveNaming) {
	if eff.RequirePartitionKey && source.Dialect() == registry.DialectObject {
		if keys := registry.PartitionKeys(source.Locator); len(keys) == 0 {
			c.add(Violation{
				Code:    CodeNamingPartition,
				Rule:    eff.Path("require_partition_key"),
				Row:     name,
				Subject: source.Locator,
				Detail: fmt.Sprintf("sources[%d] %s: the locator %q carries no key=value partition segment, so the dataset can only be read as one prefix",
					i, source.Store, source.Locator),
				Fix:    fmt.Sprintf("write the locator as a partitioned dataset (s3://bucket/name/dt=*/), or clear naming.stores.%s.require_partition_key if the dataset really is one object", source.Store),
				Source: row.Producer,
			})
		}
	}
	if eff.TopicPattern != "" && source.Dialect() == registry.DialectTopic {
		topic := source.Identifier(name)
		if topic == "" || eff.TopicMatches(topic) {
			return
		}
		c.add(Violation{
			Code:    CodeNamingTopic,
			Rule:    eff.Path("topic_pattern"),
			Row:     name,
			Subject: topic,
			Detail: fmt.Sprintf("sources[%d] %s: a topic matches %s, and %q does not",
				i, source.Store, eff.TopicPattern, topic),
			Fix:    fmt.Sprintf("rename the topic to match %s, or record the pattern kafka really uses as naming.stores.kafka.topic_pattern in .paul/rules.yaml", eff.TopicPattern),
			Source: row.Producer,
		})
	}
}

// checkNamingInert prints a notice for every naming rule that will not or cannot run,
// so a rule a reader believes is enforced is never a rule nobody applies.
//
// Three shapes are reported:
//
//   - a rule stated for a store whose homes have no such field: a column convention
//     for a series store, a partition convention for a table store;
//   - a store block with no row to apply it to, so nothing it states was checked;
//   - allow_dimensionless: true, which is what stops the unit rule from firing.
//
// The third is the one this mechanism exists for. Before PD-10 the switch silently
// disabled the unit rule, so a project with dimensionless names believed it enforced
// units and did not; the notice says so on every run, the same way the rule set's
// unimplemented events key does.
func (c *checker) checkNamingInert() {
	stores := c.namingStores()

	for _, store := range sortedStores(c.in.Rules.Naming.Stores) {
		keys := c.in.Rules.Naming.Stores[store].Keys()
		if len(keys) == 0 {
			continue
		}
		count, hasSources := stores.Sources[store]
		if !hasSources {
			c.notice("rules.naming.stores.%s is set (%s) and no row has a %s source, so none of it was applied",
				store, strings.Join(keys, ", "), store)
			continue
		}
		dialect := registry.DialectOf(store)
		for _, key := range keys {
			if ruleReaches(key, dialect) {
				continue
			}
			c.notice("rules.naming.stores.%s.%s is not enforced: a %s source has %s, and the rule was not applied to its %d row(s)",
				store, key, store, shapeWord(dialect), count)
		}
	}

	for _, store := range stores.Order {
		eff := c.in.Rules.NamingFor(store)
		measures := stores.Measures[store]
		if !eff.AllowDimensionless || measures == 0 {
			continue
		}
		c.notice("%s is true: naming.unit does not run for the %d %s measure(s) whose type is set and is not a counter, so a name that ends in no unit suffix and declares no unit is accepted without a word",
			eff.Path("allow_dimensionless"), measures, store)
	}
}

// namingStores is what one registry has where: the stores with a source, how many
// sources each holds, and how many of those are typed measures the unit rule would
// otherwise look at.
type namingStores struct {
	Order    []string
	Sources  map[string]int
	Measures map[string]int
}

// namingStores counts the sources by store, in a stable order.
func (c *checker) namingStores() namingStores {
	counts := namingStores{Sources: map[string]int{}, Measures: map[string]int{}}
	for _, name := range c.in.Registry.Names() {
		for _, source := range c.in.Registry.Rows[name].Sources {
			if source.Store == "" {
				continue
			}
			counts.Sources[source.Store]++
			if source.Type != "" && source.Type != "counter" {
				counts.Measures[source.Store]++
			}
		}
	}
	counts.Order = make([]string, 0, len(counts.Sources))
	for store := range counts.Sources {
		counts.Order = append(counts.Order, store)
	}
	sort.Strings(counts.Order)
	return counts
}

// hasColumn reports whether a declared column set names one column.
func hasColumn(columns []registry.Column, name string) bool {
	for _, column := range columns {
		if column.Name == name {
			return true
		}
	}
	return false
}

// columnList renders what a home does declare, so a finding about a missing column
// says what is there instead.
func columnList(columns []registry.Column) string {
	if len(columns) == 0 {
		return "it declares none"
	}
	names := make([]string, 0, len(columns))
	for _, column := range columns {
		names = append(names, column.Name)
	}
	return "it has " + strings.Join(names, ", ")
}

// describeCase renders the name a reader would write by hand when a name is in the
// wrong case: the identifier rewritten in the convention that was asked for. It is a
// suggestion and labelled as one — reordering words is not something paul should do
// silently.
func describeCase(ident, style string) string {
	words := splitWords(ident)
	switch style {
	case CaseSnake:
		return strings.Join(words, "_")
	case CaseCamel:
		for i := 1; i < len(words); i++ {
			words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
		}
		return strings.Join(words, "")
	case CasePascal:
		for i := range words {
			words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
		}
		return strings.Join(words, "")
	}
	return ident
}

// splitWords breaks an identifier into lowercase words, so the three case styles can
// all be rendered from one split: they differ only in how the boundaries are written.
func splitWords(ident string) []string {
	var words []string
	var current []rune
	flush := func() {
		if len(current) > 0 {
			words = append(words, strings.ToLower(string(current)))
			current = nil
		}
	}
	runes := []rune(ident)
	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == '.' || r == ':':
			flush()
		case r >= 'A' && r <= 'Z':
			// A boundary is where a lowercase letter or a digit precedes the
			// capital: an acronym such as HTTPStatus is one word.
			if i > 0 && ((runes[i-1] >= 'a' && runes[i-1] <= 'z') || (runes[i-1] >= '0' && runes[i-1] <= '9')) {
				flush()
			}
			current = append(current, r)
		default:
			current = append(current, r)
		}
	}
	flush()
	return words
}

// checkDynamicLabels reports a row whose label set nobody could establish.
//
// naming.dynamic_names may say `labels: dynamic` for a family whose label names
// come from the profile that supplies the name. That is an honest deferral, not an
// empty set: the evidence is supposed to state the labels, and a row that carries
// none because nothing ever looked is a gap a reader would misread as "this family
// has no labels" — the opposite claim.
//
// The row is reported when the store's evidence established no label set for it:
// either this run's evidence has no observation of the family, or the registry
// records a source nobody verified. A family the evidence saw, with no variable
// labels at all, is established and is not reported.
func (c *checker) checkDynamicLabels() {
	for _, entry := range c.in.Rules.Naming.DynamicNames {
		if !entry.Labels.Deferred() {
			continue
		}
		name, source, ok := c.sourceForFamily(registry.StorePrometheus, entry.Family)
		if !ok {
			// No row claims the family: the drift check reports a declaration
			// with no row, and there is no label set to report on yet.
			continue
		}
		if c.labelsEstablished(name, source) {
			continue
		}
		c.add(Violation{
			Code:    CodeNamingUnknownLabels,
			Rule:    "rules.naming.dynamic_names (labels: dynamic) / R4",
			Row:     name,
			Subject: source.Family(name),
			Detail: fmt.Sprintf("naming.dynamic_names[%s] says the label set of %q is decided by evidence, and no evidence established it: the row carries no labels, so nobody could establish what this family's labels are, and a reader would misread the gap as a family with none",
				entry.Position(), source.Family(name)),
			Fix: fmt.Sprintf("run the %s adapter over an artefact that shows this family, so the evidence states its labels, or write the exact set in naming.dynamic_names (labels: [symbol, venue])", source.Store),
		})
	}
}

// sourceForFamily finds the row that claims one family in one store, and the source
// that claims it. A row may be named after the dashboard rather than the family, so
// the claim is read through the sources, the way gen routes them.
func (c *checker) sourceForFamily(store, family string) (string, registry.Source, bool) {
	for _, name := range c.in.Registry.Names() {
		for _, source := range c.in.Registry.Rows[name].Sources {
			if source.Store == store && source.Family(name) == family {
				return name, source, true
			}
		}
	}
	return "", registry.Source{}, false
}

// labelsEstablished reports whether anything states one source's label set: this
// run's evidence when drift was supplied, and the registry's own record otherwise.
func (c *checker) labelsEstablished(name string, source registry.Source) bool {
	if c.in.Drift {
		observation, seen := c.seen[familyKey(source.Store, source.Family(name))]
		return seen && len(observation.Labels) > 0
	}
	// A verified source whose label set is empty is evidence that the family has
	// no variable labels: the store showed it and named none. That is a statement,
	// and it is not the gap this check is about.
	return len(source.Labels) > 0 || source.Verdict == registry.VerdictVerified
}

// checkStrict makes --strict mean something: with the rule set's agreement, a
// public row whose primary home nobody ever verified is a failure.
//
// This is the one check that reads nothing new. Every row it reports is one the
// registry already carries, with a verdict that says nobody looked; strict mode is
// the project saying that a promise nobody checked is not a promise (S2).
func (c *checker) checkStrict() {
	if !c.in.Strict {
		return
	}
	if !c.in.Rules.Stores.StrictFailsDeclaredPublic {
		c.notice("strict mode was requested, but stores.strict_fails_declared_public is false in the rule set: no extra rule was applied")
		return
	}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.Stability != registry.StabilityPublic {
			continue
		}
		primary, count := row.Primary()
		if count != 1 || proven(primary) {
			continue
		}
		c.add(Violation{
			Code:    CodeStrictDeclared,
			Rule:    "rules.stores.strict_fails_declared_public / R4",
			Row:     name,
			Subject: string(primary.Verdict),
			Detail: fmt.Sprintf("the %s row %q promises a consumer, and its primary %s home is %s: nobody has verified it",
				row.Stability, name, primary.Store, primary.Verdict),
			Fix: fmt.Sprintf("run the %s adapter for this row (paul gen with that store's evidence), or move the row to a level that does not promise it", primary.Store),
		})
	}
}
