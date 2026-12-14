package evidence

import (
	"fmt"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// catalogAdapter reads a JSON dump of a table catalogue: what an operator gets
// from `information_schema.tables`/`.columns`, from `SHOW TABLES`, or from a
// warehouse's own catalogue export. It is one shape for four stores because the
// question is the same everywhere — does this table exist, and does it have these
// columns — and only the spelling of a type differs.
//
// It proves table and column existence and nothing else: a catalogue says nothing
// about how many rows there are, so it never touches series_observed, and nothing
// about whether a row is a fact or a snapshot, so it never states a shape.
type catalogAdapter struct{}

// catalogStores are the stores whose catalogues this shape covers. They are
// literals on purpose: the open store list is .paul/rules.yaml's, and this list
// says which of those a catalogue dump can testify about.
var catalogStores = []string{"postgres", "mysql", "bigquery", "clickhouse"}

func (catalogAdapter) Name() string     { return "catalog" }
func (catalogAdapter) Stores() []string { return catalogStores }

// catalogDump is the documented input shape (.paul/schema/evidence.catalog.schema.json).
type catalogDump struct {
	Store  string         `json:"store"`
	AsOf   string         `json:"as_of"`
	Tables []catalogTable `json:"tables"`
}

type catalogTable struct {
	Schema  string          `json:"schema"`
	Name    string          `json:"name"`
	Columns []catalogColumn `json:"columns"`
}

type catalogColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Read parses one catalogue dump. store is the store the operator named on the
// command line, or empty when they named the adapter; the dump may name it too,
// and a PostgreSQL catalogue is the default because that is the one most people
// mean.
func (catalogAdapter) Read(path, store string) (Reading, error) {
	var dump catalogDump
	data, err := readJSON(path, ".paul/schema/evidence.catalog.schema.json", &dump)
	if err != nil {
		return Reading{}, err
	}
	store, err = dumpStore(path, store, dump.Store, "postgres", catalogStores)
	if err != nil {
		return Reading{}, err
	}
	if len(dump.Tables) == 0 {
		return Reading{}, fmt.Errorf("%s: the dump lists no tables: an empty catalogue proves nothing, so export information_schema.tables with at least one row, or do not pass this store's evidence", path)
	}

	objects := make([]Object, 0, len(dump.Tables))
	seen := map[string]int{}
	for i, table := range dump.Tables {
		key, err := tableKey(path, i, table)
		if err != nil {
			return Reading{}, err
		}
		if first, ok := seen[key]; ok {
			return Reading{}, fmt.Errorf("%s: tables[%d] repeats %s from tables[%d]: list each table once", path, i, key, first)
		}
		seen[key] = i
		columns, err := tableColumns(path, i, key, table.Columns)
		if err != nil {
			return Reading{}, err
		}
		objects = append(objects, Object{Key: key, Columns: columns})
	}
	return Reading{Store: store, Path: path, Artefact: data, AsOf: dump.AsOf, Objects: objects}, nil
}

// tableKey is the name the store knows the table by: `public.orders`, which is
// also the locator a row writes, so evidence and the row meet on one string.
func tableKey(path string, i int, table catalogTable) (string, error) {
	name := strings.TrimSpace(table.Name)
	if name == "" {
		return "", fmt.Errorf("%s: tables[%d] has no name: name every table as {\"schema\":\"public\",\"name\":\"orders\"}, because the name is the locator a row points at", path, i)
	}
	schema := strings.TrimSpace(table.Schema)
	if schema == "" {
		return name, nil
	}
	return schema + "." + name, nil
}

// tableColumns checks one table's columns. A table with no column list is an
// error rather than a table with no columns: the dump omitted the half that makes
// it worth reading, and accepting it would verify a table while silently
// un-verifying every column the row declares.
func tableColumns(path string, i int, key string, columns []catalogColumn) ([]registry.Column, error) {
	if len(columns) == 0 {
		return nil, fmt.Errorf("%s: tables[%d] (%s) has no columns: export information_schema.columns for it, because a table the dump lists without columns cannot prove a column a row declares", path, i, key)
	}
	out := make([]registry.Column, 0, len(columns))
	seen := map[string]bool{}
	for j, column := range columns {
		name := strings.TrimSpace(column.Name)
		if name == "" {
			return nil, fmt.Errorf("%s: tables[%d] (%s) columns[%d] has no name: name every column as {\"name\":\"id\",\"type\":\"int8\"}", path, i, key, j)
		}
		if seen[name] {
			return nil, fmt.Errorf("%s: tables[%d] (%s) lists column %q twice: a table has one column per name", path, i, key, name)
		}
		seen[name] = true
		typ := strings.TrimSpace(column.Type)
		if typ == "" {
			return nil, fmt.Errorf("%s: tables[%d] (%s) column %q has no type: a name is not enough to read a tape back (R7.3), so write the type the catalogue reports", path, i, key, name)
		}
		out = append(out, registry.Column{Name: name, Type: typ})
	}
	return out, nil
}

func init() { Register(catalogAdapter{}) }
