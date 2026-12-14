package registry

import "strings"

// Dialect is what a store's locator is written in, and therefore which naming
// shape a convention can reach: a series family name, a table name, a topic name,
// or an object path.
//
// It is deliberately not the row's Shape. A shape says what kind of thing a data
// point is (S1); a dialect says what its home calls it. The two are independent:
// the same fact lives in Postgres and in S3, and the two homes name it differently,
// so a convention stated for one store must never be applied to the other.
type Dialect string

const (
	// DialectSeries is a store whose objects are series addressed by a family
	// name.
	DialectSeries Dialect = "series"

	// DialectTable is a store whose objects are tables addressed as
	// `schema.table`.
	DialectTable Dialect = "table"

	// DialectObject is a store whose objects are files under a path: a dataset
	// whose partitions are path segments.
	DialectObject Dialect = "object"

	// DialectTopic is a store whose objects are topics addressed by a name.
	DialectTopic Dialect = "topic"

	// DialectOpaque is a store paul reads no dialect for, so its locator is
	// coordinates paul does not interpret. That is a legal answer, not an error:
	// stores.allowed is an open list (DOC3).
	DialectOpaque Dialect = "opaque"
)

// DialectOf returns the dialect a store writes its locators in.
//
// The list is the one DOC3 documents and nothing more: adding a store stays a
// rules.yaml edit, and a store paul has no dialect for is opaque rather than an
// error. A store that is opaque is one whose naming no convention can check, and
// check says so in a notice instead of pretending the rule ran.
func DialectOf(store string) Dialect {
	switch store {
	case StorePrometheus:
		return DialectSeries
	case "postgres", "clickhouse":
		return DialectTable
	case "parquet", "s3":
		return DialectObject
	case "kafka":
		return DialectTopic
	}
	return DialectOpaque
}

// Identifier returns the name this home knows the data point by, for a store whose
// locator is a name rather than a path: the family for a series store, the table
// segment of a `schema.table` locator, the topic of a topic locator.
//
// A path-shaped locator names no identifier — `s3://lake/fills/dt=*/` is a dataset,
// not a name — and neither does an opaque one, so both return "".
func (s Source) Identifier(rowName string) string {
	switch s.Dialect() {
	case DialectSeries:
		return s.Family(rowName)
	case DialectTable:
		name := locatorName(s.Locator)
		if name == "" {
			return ""
		}
		if cut := strings.LastIndex(name, "."); cut >= 0 {
			return name[cut+1:]
		}
		return name
	case DialectTopic:
		return locatorName(s.Locator)
	}
	return ""
}

// Dialect returns the dialect this source's store writes in.
func (s Source) Dialect() Dialect { return DialectOf(s.Store) }

// PartitionKeys returns the Hive-style partition keys an object-store locator
// carries, in path order: `s3://lake/fills/dt=*/` carries one, `dt`.
//
// A dataset states the dimensions it is split by as `key=value` path segments, and
// that is the only thing paul reads out of a path: everything else is coordinates.
func PartitionKeys(locator string) []string {
	var keys []string
	for _, segment := range strings.Split(locatorName(locator), "/") {
		key, _, ok := strings.Cut(segment, "=")
		if !ok || key == "" {
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

// locatorPrefixes are the dialect prefixes DOC3 gives a store's locator: a
// Prometheus locator may say `metrics: http_requests`, a Kafka one `topic:
// order-events`, and a Redis one `keys: session:*`.
var locatorPrefixes = []string{"metrics:", "topic:", "keys:"}

// locatorName is a locator without the dialect prefix it may carry.
func locatorName(locator string) string {
	name := strings.TrimSpace(locator)
	for _, prefix := range locatorPrefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			return strings.TrimSpace(rest)
		}
	}
	return name
}
