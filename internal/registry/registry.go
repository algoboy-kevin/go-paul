// Package registry is paul's registry model: one row per data point, a row half
// (what the data point is) and a source half (where it physically lives, once per
// home), the merge rule that keeps generated and authored fields apart, the
// snapshot stamp, the policy that lives in .paul/rules.yaml and the checks that
// read a committed file.
//
// It knows nothing about source languages. An extractor hands it descriptors
// (what a source declares) and observations (what evidence shows), and the merge
// rule decides what a row is allowed to say. There is no branch on a language
// anywhere in this package, which is what makes "adding a language changes no
// check" (R5.1) a property of the code rather than a promise.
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
// reader that understands the old file can no longer understand the new one: 2
// replaced a single (store, locator, emitted) triple on the row with a row half
// plus a list of sources, moved type/labels/series_observed down into the source,
// and replaced emitted with a dated three-valued verdict.
const SchemaVersion = 2

// View says how much of the estate one gen run could see.
type View string

const (
	// ViewComplete is source plus evidence: every family the source declares is in
	// front of the run, so a data point the evidence did not show is missing.
	ViewComplete View = "complete"

	// ViewPartial is an evidence-only run. Silence proves nothing: an unobserved
	// vector writes nothing to an exposition, so such a run may never call a
	// source missing (R5.4).
	ViewPartial View = "partial"
)

// Shape is what kind of thing a data point is: a number at a time, something that
// happened once, or a table of current rows.
//
// It is authored and never derived from the store. Deriving it — store parquet
// means event — was the defect that made an event outside Parquet unrepresentable
// and a metric inside Postgres unrepresentable.
type Shape string

const (
	// ShapeSeries is a number sampled at a time: a counter, a gauge, a histogram.
	ShapeSeries Shape = "series"

	// ShapeFact is something that happened once, read as rows.
	ShapeFact Shape = "fact"

	// ShapeSnapshot is a table of current state, one row per entity.
	ShapeSnapshot Shape = "snapshot"
)

// Shapes returns the shapes paul knows, in the order a report lists them.
func Shapes() []string {
	return []string{string(ShapeSeries), string(ShapeFact), string(ShapeSnapshot)}
}

// IsKnownShape reports whether shape is one paul knows. The empty string is not:
// a row that carries no shape is a row nobody has authored yet, which the model
// allows on a proposed row on purpose.
func IsKnownShape(shape Shape) bool {
	for _, known := range Shapes() {
		if string(shape) == known {
			return true
		}
	}
	return false
}

// Role says what part a source plays in a row.
type Role string

const (
	// RolePrimary is the authoritative home. A row has exactly one.
	RolePrimary Role = "primary"

	// RoleReplica is a copy of the data point in another home: a lake export of a
	// scraped metric, a Parquet copy of a Postgres table. Any number, including
	// none.
	RoleReplica Role = "replica"
)

// Roles returns the roles a source may play.
func Roles() []string { return []string{string(RolePrimary), string(RoleReplica)} }

// IsKnownRole reports whether role is one paul knows.
func IsKnownRole(role Role) bool {
	return role == RolePrimary || role == RoleReplica
}

// Verdict is what evidence said about one source.
//
// Three values, not two, because "nobody looked" and "somebody looked and it was
// gone" are different answers and conflating them is the failure this product
// exists to prevent.
type Verdict string

const (
	// VerdictVerified means an evidence adapter looked at that store and found the
	// data point.
	VerdictVerified Verdict = "verified"

	// VerdictDeclared means no adapter for that store ran: the source is
	// documented and unproven. gen never writes it — only a human does — so it
	// can never be produced for a store that was looked at.
	VerdictDeclared Verdict = "declared"

	// VerdictMissing means an adapter looked at that store and did not find it.
	VerdictMissing Verdict = "missing"
)

// Verdicts returns the verdicts paul knows.
func Verdicts() []string {
	return []string{string(VerdictVerified), string(VerdictDeclared), string(VerdictMissing)}
}

// IsKnownVerdict reports whether verdict is one paul knows.
func IsKnownVerdict(verdict Verdict) bool {
	for _, known := range Verdicts() {
		if string(verdict) == known {
			return true
		}
	}
	return false
}

// Status is authored intent, and gen never overwrites it (R1.4).
type Status string

const (
	StatusActive     Status = "active"
	StatusIdle       Status = "idle"
	StatusDeprecated Status = "deprecated"
	StatusProposed   Status = "proposed"
)

// Statuses returns the statuses paul knows.
func Statuses() []string {
	return []string{
		string(StatusActive), string(StatusIdle), string(StatusDeprecated), string(StatusProposed),
	}
}

// IsKnownStatus reports whether status is one paul knows.
func IsKnownStatus(status Status) bool {
	for _, known := range Statuses() {
		if string(status) == known {
			return true
		}
	}
	return false
}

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
// which the model allows on purpose.
func IsKnownStability(level string) bool {
	for _, known := range StabilityLevels() {
		if level == known {
			return true
		}
	}
	return false
}

// StorePrometheus names the one store paul can testify about today, and the one
// paul has an evidence adapter for: a saved /metrics exposition. It is not an
// enum — the open list of stores lives in .paul/rules.yaml, so adding a store is
// configuration, not a change here (R9).
const StorePrometheus = "prometheus"

// Column is one typed column of a fact or a snapshot source. A name is not enough
// to read a tape back (R7.3), and "promoted payload column" and "table column"
// were the same idea written twice: one field serves both shapes (DOC4 §2.5).
type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// Source is one physical home of a data point: where it lives, how to find it,
// what the store knows about it, and what evidence said about it.
//
// The generated/authored split is per source, not per row: a Postgres table has
// no label set and a Prometheus series has no columns, so the fields that
// describe a home live on the home.
type Source struct {
	// Authored: a human writes these, gen never overwrites them.
	Store   string `json:"store"`
	Locator string `json:"locator,omitempty"`
	Role    Role   `json:"role"`
	Shape   Shape  `json:"shape,omitempty"`
	// UnitScale is the multiplier from the row's canonical unit to what this home
	// physically stores: a replica keeping minor currency units under a row whose
	// unit is major declares 100. Absent means 1, so it costs nothing when the
	// homes agree.
	UnitScale        *float64 `json:"unit_scale,omitempty"`
	CardinalityBound *int     `json:"cardinality_bound,omitempty"`
	CardinalityNote  string   `json:"cardinality_note,omitempty"`
	Why              string   `json:"why,omitempty"`

	// Generated: gen rewrites these from this run's evidence.
	Type           string   `json:"type,omitempty"`
	Labels         []string `json:"labels,omitempty"`
	SeriesObserved *int     `json:"series_observed,omitempty"`
	Columns        []Column `json:"columns,omitempty"`
	Verdict        Verdict  `json:"verdict"`
	VerdictAsOf    string   `json:"verdict_as_of"`
	EvidenceRunID  string   `json:"evidence_run_id,omitempty"`
	// RowsObserved, EvObserved and SeqGapCount are the row-level reading of a
	// fact home (S5, 0.2.0): the rows the evidence artefact counted, the rows
	// per observed `ev` value, and the sequence gaps it reported. They are
	// absent — never zero — when the run's evidence had no row summary, which is
	// why each is a pointer (or a nil map) rather than a plain number: a home
	// nobody counted must not read as a home that counted nothing.
	RowsObserved *int           `json:"rows_observed,omitempty"`
	EvObserved   map[string]int `json:"ev_observed,omitempty"`
	SeqGapCount  *int           `json:"seq_gap_count,omitempty"`
}

// Family returns the name this source addresses inside its store. A row may be
// named after the dashboard while the store knows the family by another name —
// `webhook_delivery_failures_total` scraped as `webhook_failures` — so the
// locator, not the row name, is what evidence matches (DOC4 §1.2).
//
// For Prometheus the dialect is `metrics: <family>`, and the locator may be left
// out because the row name is already the family. A locator in a dialect paul
// does not read is opaque coordinates and returns "".
func (s Source) Family(rowName string) string {
	switch s.Store {
	case StorePrometheus:
		if s.Locator == "" {
			return rowName
		}
		return strings.TrimSpace(strings.TrimPrefix(s.Locator, "metrics:"))
	}
	return ""
}

// Primary returns the row's authoritative home and how many primaries the row
// has, which is 1 in a valid row and 0 or 2 in a row a human has to fix.
func (r Row) Primary() (Source, int) {
	var primary Source
	found := 0
	for _, source := range r.Sources {
		if source.Role == RolePrimary {
			found++
			primary = source
		}
	}
	return primary, found
}

// SourceIndex returns the index of the source a run's evidence about store speaks
// for: the primary first, then any other source in that store, and -1 when the
// row has no home there.
func (r Row) SourceIndex(store string) int {
	fallback := -1
	for i, source := range r.Sources {
		if source.Store != store {
			continue
		}
		if source.Role == RolePrimary {
			return i
		}
		if fallback < 0 {
			fallback = i
		}
	}
	return fallback
}

// Row is one data point: the row half (what it is) and the source half (where it
// lives). Field order is the order the file is written in, and it is grouped the
// way S1 groups it: generated, then authored, then the sources.
type Row struct {
	// Generated: paul gen rewrites these on every run.
	Producer      string `json:"producer,omitempty"`
	ProducerGroup string `json:"producer_group,omitempty"`

	// Authored: a human writes these and gen never overwrites them. The one
	// exception is status = proposed on a row that carries no status at all,
	// which is what makes a freshly discovered row valid without inventing
	// intent on a row that already has some.
	Shape        Shape    `json:"shape,omitempty"`
	Stability    string   `json:"stability,omitempty"`
	Unit         string   `json:"unit,omitempty"`
	Definition   string   `json:"definition,omitempty"`
	Consumer     string   `json:"consumer,omitempty"`
	Owner        string   `json:"owner,omitempty"`
	Status       Status   `json:"status"`
	Aggregation  string   `json:"aggregation,omitempty"`
	Window       string   `json:"window,omitempty"`
	Retention    string   `json:"retention,omitempty"`
	SampleRate   *float64 `json:"sample_rate,omitempty"`
	RowEstimated *int     `json:"row_estimated,omitempty"`
	// Schema and Ev are the fact's declared identity (S5, 0.2.0): the fact
	// type's schema identifier (`rec1.orders.v1`) and the closed set of values
	// its `ev` column may carry. Both are authored, and a row whose shape is not
	// fact may not carry them: a series has no rows to fire and a snapshot is
	// current state rather than something that happened.
	Schema string   `json:"schema,omitempty"`
	Ev     []string `json:"ev,omitempty"`

	// External is authored: true when the fact type is produced outside this
	// project — a venue's or a connector's own wire shape — so its columns cannot
	// be reshaped here. It is the only thing that lets
	// events.envelope_overrides name the row (R13.3), and only a fact may carry
	// it: a series has no rows to fire. Absent means false, so an ordinary row is
	// judged by R7.1 with no exemption, and gen never writes or drops it.
	External bool `json:"external,omitempty"`

	// Sources is one entry per physical home: exactly one primary, any number of
	// replicas. Non-empty on every row a reader can trust.
	Sources []Source `json:"sources"`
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
//
// A nil source list is written as an empty one, so an unusable registry fails the
// schema's minItems loudly instead of writing `null` a reader has to special-case.
func (r Registry) Marshal() ([]byte, error) {
	if r.Rows == nil {
		r.Rows = map[string]Row{}
	}
	for name, row := range r.Rows {
		if row.Sources == nil {
			row.Sources = []Source{}
			r.Rows[name] = row
		}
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

// Load reads a committed registry and refuses one that breaks the model.
//
// An unknown key is an error rather than a silently dropped field: a typo in the
// authored half, or a file from an older schema (a single `store` or an
// `emitted`, say), must fail loudly here instead of being erased by the next gen
// run. The model rules fail here for the same reason: gen would carry the answer
// into the next registry untouched and every reader would have to guess.
//
// Load validates the model only. The rules that need the configured store list —
// an unknown store, a locator a store requires — are ValidateAgainst's, because
// they are answered by .paul/rules.yaml and not by the file.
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
	if violations := ValidateModel(r); len(violations) > 0 {
		return Registry{}, fmt.Errorf("%s: %s", path, FormatViolations(violations))
	}
	return r, nil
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
