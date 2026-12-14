// Package registry is paul's registry model: one row per data point, the three
// groups of fields a row carries, the merge rule that keeps them apart, the
// snapshot stamp and the schema check.
//
// It knows nothing about source languages. An extractor hands it descriptors
// (what a source declares) and observations (what an exposition shows), and the
// merge rule decides what a row is allowed to say. There is no branch on a
// language anywhere in this package, which is what makes "adding a language
// changes no check" (R5.1) a property of the code rather than a promise.
package registry

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SchemaVersion is the version of the on-disk registry format. It changes when a
// reader that understands the old file can no longer understand the new one.
const SchemaVersion = 1

// View says how much of the estate one gen run could see.
type View string

const (
	// ViewComplete is source plus exposition: every family the source declares
	// is in front of the run, so a family missing from the exposition is absent.
	ViewComplete View = "complete"

	// ViewPartial is an exposition-only run. Silence proves nothing: an
	// unobserved vector writes nothing to /metrics, so such a run may never mark
	// a row absent or dead (R5.4).
	ViewPartial View = "partial"
)

// Emitted is the exposition's verdict about one family. It is generated, never
// authored: what a scraper saw, not what somebody meant (R4).
type Emitted string

const (
	// EmittedExists means the exposition contained at least one series of the
	// family. Only the exposition may grant it.
	EmittedExists Emitted = "exists"

	// EmittedAbsent means the exposition contained no series of the family.
	EmittedAbsent Emitted = "absent"
)

// Status is authored intent, and gen never overwrites it (R1.4).
type Status string

const (
	StatusActive     Status = "active"
	StatusIdle       Status = "idle"
	StatusDeprecated Status = "deprecated"
	StatusProposed   Status = "proposed"
)

// Stability says what paul promises a consumer. It is authored: a human decides
// how firm a promise a row carries, and gen never writes it.
//
// It is the only axis the seven unrelated domains in DOC2 share — trading, CRM,
// social feed, games, payments, IoT, batch — which is why it is named after a
// promise rather than after a book, a team or a datastore.
const (
	// StabilityPublic is promised outside the team: a status page, an SLO, a
	// published report.
	StabilityPublic = "public"

	// StabilityInternal is used to operate the service and may change with the
	// runbook.
	StabilityInternal = "internal"

	// StabilityExperimental is a flag, a model or a rollout, expected to change
	// or disappear.
	StabilityExperimental = "experimental"
)

// StabilityLevels returns the levels paul knows, most promised first, in the
// order a report sorts them. It returns a fresh slice so no caller can reorder
// the list for everybody else.
func StabilityLevels() []string {
	return []string{StabilityPublic, StabilityInternal, StabilityExperimental}
}

// IsKnownStability reports whether level is a level paul knows. The empty string
// is not one: a row that carries no stability is a row nobody has authored yet,
// which ValidateStability allows on purpose.
func IsKnownStability(level string) bool {
	for _, known := range StabilityLevels() {
		if level == known {
			return true
		}
	}
	return false
}

// Store names where a data point lives. It is orthogonal to stability (R3).
const (
	StorePrometheus = "prometheus"
	StoreParquet    = "parquet"
)

// PromotedColumn is one payload field promoted to a Parquet column, with its
// type: a name is not enough to read a tape back (R7.3).
type PromotedColumn struct {
	Name        string `json:"name"`
	ParquetType string `json:"parquet_type"`
}

// Row is one data point. Field order is the order the file is written in, and it
// is grouped the way S1 groups it: generated, then authored, then event-only.
type Row struct {
	// Generated: paul gen rewrites these on every run.
	Type           string   `json:"type"`
	Unit           string   `json:"unit,omitempty"`
	Labels         []string `json:"labels"`
	SeriesObserved int      `json:"series_observed"`
	Producer       string   `json:"producer,omitempty"`
	ProducerGroup  string   `json:"producer_group,omitempty"`
	Emitted        Emitted  `json:"emitted"`

	// Authored: a human writes these and gen never overwrites them. The one
	// exception is status = proposed on a row that carries no status at all,
	// which is what makes a freshly discovered row valid without inventing
	// intent on a row that already has some.
	Stability        string `json:"stability,omitempty"`
	Store            string `json:"store,omitempty"`
	Definition       string `json:"definition,omitempty"`
	Consumer         string `json:"consumer,omitempty"`
	Owner            string `json:"owner,omitempty"`
	Status           Status `json:"status"`
	Aggregation      string `json:"aggregation,omitempty"`
	Window           string `json:"window,omitempty"`
	CardinalityBound string `json:"cardinality_bound,omitempty"`

	// Event only: the promoted Parquet columns of an event row.
	PromotedColumns []PromotedColumn `json:"promoted_columns,omitempty"`
}

// IsEvent reports whether the row describes an event rather than a series. The
// Prometheus exposition cannot speak about an event, so gen preserves such a row
// whole instead of classifying it by what a scraper saw.
func (r Row) IsEvent() bool {
	return r.Store == StoreParquet || len(r.PromotedColumns) > 0
}

// Registry is the committed contract: one row per data point, keyed by name.
type Registry struct {
	SchemaVersion int            `json:"schema_version"`
	View          View           `json:"view"`
	Rows          map[string]Row `json:"rows"`
}

// New returns an empty registry in the current format.
func New() Registry {
	return Registry{SchemaVersion: SchemaVersion, View: ViewComplete, Rows: map[string]Row{}}
}

// Names returns the row names in a stable order.
func (r Registry) Names() []string {
	names := make([]string, 0, len(r.Rows))
	for name := range r.Rows {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Marshal encodes the registry the one way paul writes it: two-space indent, map
// keys in name order (encoding/json sorts them), no HTML escaping so a
// definition stays readable in review, and a trailing newline.
func (r Registry) Marshal() ([]byte, error) {
	if r.Rows == nil {
		r.Rows = map[string]Row{}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r); err != nil {
		return nil, fmt.Errorf("registry: encode: %w", err)
	}
	return buf.Bytes(), nil
}

// Load reads a committed registry.
//
// An unknown key is an error rather than a silently dropped field: a typo in the
// authored half, or a file from an older schema (a single `cardinality`, say),
// must fail loudly here instead of being erased by the next gen run. An authored
// stability paul does not know fails here for the same reason: gen would carry it
// into the next registry untouched and every reader would have to guess what it
// means.
func Load(path string) (Registry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Registry{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Registry
	if err := dec.Decode(&r); err != nil {
		return Registry{}, fmt.Errorf("%s: %w (a key the schema does not name is a typo or an older format; see .paul/schema/registry.schema.json)", path, err)
	}
	if r.Rows == nil {
		r.Rows = map[string]Row{}
	}
	if r.SchemaVersion != SchemaVersion {
		return Registry{}, fmt.Errorf("%s: schema_version is %d, this paul writes %d: regenerate the file with paul gen", path, r.SchemaVersion, SchemaVersion)
	}
	if err := ValidateStability(r); err != nil {
		return Registry{}, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

// ValidateStability refuses an authored stability value paul does not know. The
// error names the row and the value, because a reviewer has to be able to open
// the file and fix the row it is about.
//
// A row with no stability is valid: gen writes such a row with status proposed
// and a human fills the promise in. Only a value paul cannot interpret is an
// error, and it is one rather than a warning because the alternative is a
// registry that says a row is "beta" and a report that silently drops it.
func ValidateStability(r Registry) error {
	for _, name := range r.Names() {
		level := r.Rows[name].Stability
		if level == "" || IsKnownStability(level) {
			continue
		}
		return fmt.Errorf("rows[%q].stability is %q, want one of %s (leave the field out until a human decides the promise)",
			name, level, strings.Join(StabilityLevels(), ", "))
	}
	return nil
}

// saveFile writes data through a temporary file and a rename, so an interrupted
// run leaves the committed contract intact rather than half written.
func saveFile(path string, data []byte) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("registry: create %s: %w", dir, err)
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("registry: write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("registry: replace %s: %w (the file is still the previous one)", path, err)
	}
	return nil
}

// Save writes the registry and returns the exact bytes written, which are the
// bytes the stamp's registry_sha256 covers.
func Save(path string, r Registry) ([]byte, error) {
	data, err := r.Marshal()
	if err != nil {
		return nil, err
	}
	if err := SaveBytes(path, data); err != nil {
		return nil, err
	}
	return data, nil
}

// SaveBytes writes already-encoded registry bytes.
func SaveBytes(path string, data []byte) error {
	if err := saveFile(path, data); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("%w: is the file open in an editor that holds a lock?", err)
		}
		return err
	}
	return nil
}
