// Package evidence is paul's read of the dumps an operator produces: one
// adapter per store, one registry so a run can be handed several at once, and
// the rules that decide which row a store's object belongs to.
//
// An adapter is never a connection. paul is a static, offline binary by design,
// so evidence is always a file someone saved: a captured /metrics body, an
// information_schema dump, a Parquet manifest, a topic listing. That is the whole
// reason a verdict can be three-valued: an adapter that ran and found nothing
// says `missing`, and a store no adapter covers stays `declared` — nobody looked,
// which is not the same answer and must never be written as one (R4.5).
//
// The split of responsibility is the one internal/extract already uses, for the
// same reason: this package knows the stores, registry knows the row model. An
// adapter returns Objects; Observations turns them into the observations
// registry.Merge accepts, routes each one to the row that claims that home, and
// refuses a declared column the store does not report. Adding a store is one file
// here that calls Register from init() — no other file changes, which is what
// makes "adding an adapter touches nothing else" a property of the code rather
// than a promise.
package evidence

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Object is one data point as one store's dump shows it.
//
// Key is the name the store itself uses: a PostgreSQL table as `public.orders`, a
// Kafka topic as `order-events`, a Prometheus family as `http_requests` (not
// `metrics: http_requests` — the dialect prefix belongs to the locator paul
// writes, not to the name the store knows).
//
// Shape is what this artefact implies about the object, and is empty when it
// implies nothing: an exposition is a set of series, so prometheus says series,
// but a table can hold facts or current state and only a human authors which.
// An empty Shape never satisfies or contradicts a row's authored shape — it is
// the honest "this evidence cannot tell", not a vote.
type Object struct {
	Key     string
	Shape   registry.Shape
	Type    string
	Unit    string
	Labels  []string
	Series  int
	Columns []registry.Column

	// Rows is the row summary the artefact reported for this object, and nil
	// when it reported none. A manifest may count the rows of each file it
	// lists, which is the only evidence paul has that a fact type wrote
	// anything at all: columns prove a schema, never a row (S5).
	Rows *registry.RowSummary
}

// Reading is one adapter's read of one artefact. Everything a run needs about
// the evidence comes from here: which store was looked at, the exact bytes the
// verdicts are tied to, the moment the artefact says it was taken, and what it
// showed.
type Reading struct {
	// Store is the store this artefact came from, one of the adapter's Stores().
	Store string

	// Path is where the artefact came from, for the messages an operator acts on.
	Path string

	// Artefact is the exact content that was read. Its digest is the run
	// identity every verdict from this store names, so a tape can re-check the
	// verdict years later against the bytes that produced it (R4.6).
	Artefact []byte

	// AsOf is the moment the artefact says it was taken, RFC3339, and empty when
	// the artefact does not say. A dump read today may be a snapshot of last
	// month: dating the verdict by the wall clock would claim an observation
	// nobody made, so gen prefers this over its own clock.
	AsOf string

	Objects []Object
}

// RunID names the bytes this reading covers, in the one form every verdict writes.
func (r Reading) RunID() string { return registry.EvidenceRunID(r.Artefact) }

// Adapter reads one kind of operator-produced dump.
//
// The interface is deliberately three methods wide, so a store whose dump shares
// a shape with another store's inherits it instead of forking paul: the catalogue
// adapter serves postgres, mysql, bigquery and clickhouse because one
// information_schema dump is one shape, and the manifest adapter serves s3 and
// parquet because one file listing with schemas is one shape.
type Adapter interface {
	// Name is the --evidence key that selects this adapter: prometheus,
	// catalog, manifest, topics.
	Name() string

	// Stores are the store names (as .paul/rules.yaml spells them) this adapter
	// can testify about. They are what makes `--evidence postgres=<path>` work
	// without the operator naming the adapter at all.
	Stores() []string

	// Read parses one artefact for one store. store is the store the operator
	// named and is always one of Stores(); the empty string means the operator
	// named the adapter instead, and the adapter picks the store its own dialect
	// implies (a catalogue dump is a PostgreSQL one by default, a manifest is an
	// object-store one).
	Read(path, store string) (Reading, error)
}

var (
	mu         sync.RWMutex
	registered = map[string]Adapter{}
)

// Register installs an adapter under its own Name. Each adapter calls it from
// init(), so this file never names a store: the absence of a list here is why a
// new adapter is one new file in this package and nothing else.
func Register(a Adapter) {
	if a == nil {
		panic("evidence: Register(nil)")
	}
	name := a.Name()
	if name == "" {
		panic("evidence: an adapter must name itself")
	}
	if len(a.Stores()) == 0 {
		panic(fmt.Sprintf("evidence: %q testifies about no store, so no registry source could ever be verified by it", name))
	}
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registered[name]; exists {
		panic(fmt.Sprintf("evidence: %q is registered twice", name))
	}
	registered[name] = a
}

// Names returns the registered adapter names in a stable order, for the message
// that tells an operator what --evidence accepts.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	names := make([]string, 0, len(registered))
	for name := range registered {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Stores returns every store some adapter can testify about, in a stable order.
// It is the list gen prints when an evidence key matches nothing.
func Stores() []string {
	mu.RLock()
	defer mu.RUnlock()
	seen := map[string]bool{}
	stores := make([]string, 0, len(registered))
	for _, a := range registered {
		for _, store := range a.Stores() {
			if seen[store] {
				continue
			}
			seen[store] = true
			stores = append(stores, store)
		}
	}
	sort.Strings(stores)
	return stores
}

// Lookup returns the adapter that serves a store and whether one exists.
func Lookup(store string) (Adapter, bool) {
	mu.RLock()
	defer mu.RUnlock()
	for _, a := range registered {
		for _, served := range a.Stores() {
			if served == store {
				return a, true
			}
		}
	}
	return nil, false
}

// Adapter returns the adapter registered under name.
func AdapterNamed(name string) (Adapter, bool) {
	mu.RLock()
	defer mu.RUnlock()
	a, ok := registered[name]
	return a, ok
}

// Open reads one evidence artefact. key is what the operator wrote left of the
// `=`: a store name (`--evidence postgres=…`) or an adapter name
// (`--evidence catalog=…`), because both are what a person naturally types and
// forcing one of them would be a trick rather than a rule.
//
// Open is also where the contract every adapter has to meet is enforced, so a
// fifth adapter cannot ship a Reading gen would mishandle: the store has to be
// one the adapter serves, the bytes have to exist (a verdict with no artefact can
// never be re-checked), the as-of has to be a timestamp, and every object needs
// a key and a well-formed column list.
func Open(key, path string) (Reading, error) {
	adapter, store, ok := resolve(key)
	if !ok {
		return Reading{}, unknownKey(key)
	}
	reading, err := adapter.Read(path, store)
	if err != nil {
		return Reading{}, err
	}
	if err := checkReading(adapter, reading); err != nil {
		return Reading{}, err
	}
	return reading, nil
}

// resolve maps an evidence key to the adapter and the store it should read for.
func resolve(key string) (Adapter, string, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, "", false
	}
	if adapter, ok := Lookup(key); ok {
		// A store name wins over an adapter name, and only one adapter may serve
		// a store: two would make the verdict depend on map order.
		return adapter, key, true
	}
	if adapter, ok := AdapterNamed(key); ok {
		return adapter, "", true
	}
	return nil, "", false
}

// unknownKey is the error for an evidence key that names neither a store nor an
// adapter: it lists both, because the operator wrote one of them and the fix is
// to spell it the way paul does.
func unknownKey(key string) error {
	names := Names()
	stores := Stores()
	return fmt.Errorf("--evidence %q is not a store paul has an adapter for and not an adapter: pass <store>=<path> for one of %s, or <adapter>=<path> for one of %s",
		key, strings.Join(stores, ", "), strings.Join(names, ", "))
}

// sortedValues returns a map's keys in a stable order, so an error about one of
// them names the same key on every run.
func sortedValues(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// checkReading enforces the invariants of the adapter contract in one place.
func checkReading(adapter Adapter, r Reading) error {
	served := adapter.Stores()
	ok := false
	for _, store := range served {
		if r.Store == store {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("%s read %s as store %q, want one of %s: an adapter testifies only about the stores it declares",
			adapter.Name(), r.Path, r.Store, strings.Join(served, ", "))
	}
	if len(r.Artefact) == 0 {
		// An empty artefact digests to the digest of nothing, so every such run
		// would share one run identity and no verdict could be traced back.
		return fmt.Errorf("%s read no bytes from %s: a verdict names the artefact it came from, and an empty one names nothing", adapter.Name(), r.Path)
	}
	if r.AsOf != "" {
		if _, err := time.Parse(time.RFC3339, r.AsOf); err != nil {
			return fmt.Errorf("%s: %s: as_of %q is not an RFC3339 timestamp (2026-12-14T00:00:00Z): %w", adapter.Name(), r.Path, r.AsOf, err)
		}
	}
	seen := map[string]bool{}
	for i, object := range r.Objects {
		if strings.TrimSpace(object.Key) == "" {
			return fmt.Errorf("%s: %s: object %d has no key: an adapter must name what the store calls it", adapter.Name(), r.Path, i)
		}
		if seen[object.Key] {
			return fmt.Errorf("%s: %s: %s appears twice: dumps one entry per object (a partitioned dataset merges its partitions in one entry, or lists them and paul unions their columns)", adapter.Name(), r.Path, object.Key)
		}
		seen[object.Key] = true
		if object.Series < 0 {
			return fmt.Errorf("%s: %s: %s reports %d series, want the observed count", adapter.Name(), r.Path, object.Key, object.Series)
		}
		if object.Rows != nil {
			// A row summary is a count, so a negative one is a broken
			// artefact rather than a reading: gen would write it into the
			// registry and the verdict would rest on a number nobody took.
			if object.Rows.RowCount < 0 {
				return fmt.Errorf("%s: %s: %s reports %d rows, want the rows the artefact counted (0 or more)", adapter.Name(), r.Path, object.Key, object.Rows.RowCount)
			}
			for _, value := range sortedValues(object.Rows.Ev) {
				if count := object.Rows.Ev[value]; count < 0 {
					return fmt.Errorf("%s: %s: %s reports ev %q with %d rows, want the rows that carried it (0 or more)", adapter.Name(), r.Path, object.Key, value, count)
				}
			}
			if object.Rows.SeqGapCount != nil && *object.Rows.SeqGapCount < 0 {
				return fmt.Errorf("%s: %s: %s reports %d sequence gaps, want a count of 0 or more", adapter.Name(), r.Path, object.Key, *object.Rows.SeqGapCount)
			}
		}
		for j, column := range object.Columns {
			if column.Name == "" {
				return fmt.Errorf("%s: %s: %s column %d has no name", adapter.Name(), r.Path, object.Key, j)
			}
			if column.Type == "" {
				return fmt.Errorf("%s: %s: %s column %q has no type: a name is not enough to read a tape back (R7.3)", adapter.Name(), r.Path, object.Key, column.Name)
			}
		}
	}
	return nil
}
