package evidence

import (
	"fmt"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// manifestAdapter reads a file listing of an object store with the Parquet schema
// of each object: what an operator gets from `aws s3 ls` plus `parquet-tools
// schema`, or from a table format's own manifest export.
//
// One object of the listing is one file — `s3://bucket/fills/dt=2026-01-01/
// part-0.parquet` — and the row it proves is the dataset the file belongs to, so
// a listing that spans partitions unions their columns into one answer. That is
// why the adapter reports the file path and not a dataset name: only the row's
// authored locator knows where the dataset starts.
type manifestAdapter struct{}

// manifestStores are the stores this shape covers: a file listing with schemas is
// a Parquet lake whether the rows are read through the object store's own locator
// or the format's.
var manifestStores = []string{"s3", "parquet"}

func (manifestAdapter) Name() string     { return "manifest" }
func (manifestAdapter) Stores() []string { return manifestStores }

// manifestDump is the documented input shape (.paul/schema/evidence.manifest.schema.json).
type manifestDump struct {
	Store   string           `json:"store"`
	AsOf    string           `json:"as_of"`
	Objects []manifestObject `json:"objects"`
}

type manifestObject struct {
	Path    string            `json:"path"`
	Columns map[string]string `json:"columns"`
}

// Read parses one manifest. store is the store the operator named, or empty when
// they named the adapter; an object-store listing is the default because a
// dataset on S3 is what a manifest usually means.
func (manifestAdapter) Read(path, store string) (Reading, error) {
	var dump manifestDump
	data, err := readJSON(path, ".paul/schema/evidence.manifest.schema.json", &dump)
	if err != nil {
		return Reading{}, err
	}
	store, err = dumpStore(path, store, dump.Store, "s3", manifestStores)
	if err != nil {
		return Reading{}, err
	}
	if len(dump.Objects) == 0 {
		return Reading{}, fmt.Errorf("%s: the manifest lists no objects: an empty listing proves nothing, so export the dataset's files with their schemas, or do not pass this store's evidence", path)
	}

	objects := make([]Object, 0, len(dump.Objects))
	seen := map[string]int{}
	for i, object := range dump.Objects {
		key := strings.TrimSpace(object.Path)
		if key == "" {
			return Reading{}, fmt.Errorf("%s: objects[%d] has no path: write every object as {\"path\":\"s3://bucket/fills/dt=2026-01-01/part-0.parquet\",\"columns\":{\"ts_ns\":\"int64\"}}, because the path is what the dataset's locator matches", path, i)
		}
		if first, ok := seen[key]; ok {
			return Reading{}, fmt.Errorf("%s: objects[%d] repeats %s from objects[%d]: list each file once", path, i, key, first)
		}
		seen[key] = i
		columns, err := objectColumns(path, i, key, object.Columns)
		if err != nil {
			return Reading{}, err
		}
		objects = append(objects, Object{Key: key, Columns: columns})
	}
	return Reading{Store: store, Path: path, Artefact: data, AsOf: dump.AsOf, Objects: objects}, nil
}

// objectColumns turns one object's column map into a stable typed list. The map
// is a map because a Parquet schema is a set, and it is sorted here so two
// manifests of the same dataset produce the same reading.
func objectColumns(path string, i int, key string, columns map[string]string) ([]registry.Column, error) {
	if len(columns) == 0 {
		return nil, fmt.Errorf("%s: objects[%d] (%s) has no columns: export the Parquet schema too, because a file the manifest lists without a schema cannot prove a column a row declares", path, i, key)
	}
	names := make([]string, 0, len(columns))
	for name := range columns {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]registry.Column, 0, len(names))
	for _, name := range names {
		typ := strings.TrimSpace(columns[name])
		if typ == "" {
			return nil, fmt.Errorf("%s: objects[%d] (%s) gives column %q no type: write the Parquet type, because a name is not enough to read a tape back (R7.3)", path, i, key, name)
		}
		out = append(out, registry.Column{Name: name, Type: typ})
	}
	return out, nil
}

func init() { Register(manifestAdapter{}) }
