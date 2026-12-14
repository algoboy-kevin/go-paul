package evidence

import (
	"fmt"
	"sort"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Result is what one run's readings become: the observations registry.Merge
// accepts, and the objects no row claims.
type Result struct {
	Observations []registry.Observation

	// Unclaimed are objects a dump showed that no row in the registry addresses.
	// They are reported, never turned into rows: a table's locator is authored,
	// and gen does not invent coordinates for a home nobody documented.
	Unclaimed []Unclaimed
}

// Unclaimed is one dumped object that belongs to no row.
type Unclaimed struct {
	Store string
	Key   string
}

// Miss is one declared column the store's dump does not report: a contract with
// no column behind it, which is worse than a missing table because every reader
// of it silently reads garbage.
type Miss struct {
	Row     string
	Store   string
	Object  string
	Column  string
	Present []string
}

// String renders one miss the way an operator fixes it: the row, the column, the
// store's own object, what the store does have, and the two ways out.
func (m Miss) String() string {
	present := "no columns at all"
	if len(m.Present) > 0 {
		present = strings.Join(m.Present, ", ")
	}
	return fmt.Sprintf("rows[%q] declares column %q, which the %s dump for %s does not report (it has: %s): fix the row's columns, or add the column to the store — a declared column the store does not have is a contract no reader can honour",
		m.Row, m.Column, m.Store, m.Object, present)
}

// FormatMisses renders misses in a stable order, one per line.
func FormatMisses(misses []Miss) string {
	sorted := make([]Miss, len(misses))
	copy(sorted, misses)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Row != sorted[j].Row {
			return sorted[i].Row < sorted[j].Row
		}
		return sorted[i].Column < sorted[j].Column
	})
	lines := make([]string, 0, len(sorted))
	for _, miss := range sorted {
		lines = append(lines, miss.String())
	}
	return fmt.Sprintf("%d declared column(s) the store does not have:\n  %s", len(lines), strings.Join(lines, "\n  "))
}

// match is one row one reading speaks for, and the objects of that reading that
// address it. A dataset is a prefix of objects (one per partition), so several
// objects can address one row and their columns are unioned before the row is
// checked.
type match struct {
	row     string
	source  int
	objects []Object
	columns []registry.Column
	types   map[string]string
	// rows is the home's row summary, folded from the summaries its objects
	// carried: a dataset's count is the sum of what its files counted, never
	// whichever file the listing happened to put first.
	rows *registry.RowSummary
}

// addRows folds one object's row summary into the home's.
//
// A dataset is a set of files, so a home's row count is the sum of the counts its
// files reported and its sequence span is the union of theirs; taking the first
// object's summary would make rows_observed depend on the order the listing
// happened to use. A listing where only some objects carry a summary is refused
// instead: the sum would be the count of the files that happened to be complete,
// written down as the home's row count, which is the difference between a reading
// and a guess.
func (m *match) addRows(reading Reading, object Object) error {
	if object.Rows == nil {
		if m.rows != nil {
			return fmt.Errorf("%s: %s carries no rows block while %s of the same home does: a home's row summary must cover every object of the dataset, or none — otherwise rows_observed would be the count of the files that happened to carry one",
				reading.Path, object.Key, m.objects[0].Key)
		}
		return nil
	}
	if m.rows == nil {
		if len(m.objects) > 0 {
			return fmt.Errorf("%s: %s carries a rows block while %s of the same home does not: a home's row summary must cover every object of the dataset, or none — otherwise rows_observed would be the count of the files that happened to carry one",
				reading.Path, object.Key, m.objects[0].Key)
		}
		m.rows = &registry.RowSummary{
			RowCount:    object.Rows.RowCount,
			Ev:          copyCounts(object.Rows.Ev),
			MinSeq:      copyInt(object.Rows.MinSeq),
			MaxSeq:      copyInt(object.Rows.MaxSeq),
			SeqGapCount: copyInt(object.Rows.SeqGapCount),
		}
		return nil
	}
	if field, same := sameOptionalFields(m.rows, object.Rows); !same {
		return fmt.Errorf("%s: %s and %s of the same home disagree about the row summary (%s is reported by one and not the other): report the same optional members for every object, because a partly counted home cannot be counted",
			reading.Path, m.objects[0].Key, object.Key, field)
	}
	m.rows.RowCount += object.Rows.RowCount
	for value, count := range object.Rows.Ev {
		m.rows.Ev[value] += count
	}
	m.rows.MinSeq = minInt(m.rows.MinSeq, object.Rows.MinSeq)
	m.rows.MaxSeq = maxInt(m.rows.MaxSeq, object.Rows.MaxSeq)
	*m.rows.SeqGapCount += *object.Rows.SeqGapCount
	return nil
}

// sameOptionalFields reports which optional member two objects of one home
// disagree about, so a partial cover is refused by name.
func sameOptionalFields(a, b *registry.RowSummary) (string, bool) {
	for _, member := range []struct {
		name      string
		have, got bool
	}{
		{name: "ev", have: a.Ev != nil, got: b.Ev != nil},
		{name: "min_seq", have: a.MinSeq != nil, got: b.MinSeq != nil},
		{name: "max_seq", have: a.MaxSeq != nil, got: b.MaxSeq != nil},
		{name: "seq_gap_count", have: a.SeqGapCount != nil, got: b.SeqGapCount != nil},
	} {
		if member.have != member.got {
			return member.name, false
		}
	}
	return "", true
}

func copyCounts(counts map[string]int) map[string]int {
	if counts == nil {
		return nil
	}
	out := make(map[string]int, len(counts))
	for value, count := range counts {
		out[value] = count
	}
	return out
}

func copyInt(value *int) *int {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func minInt(a, b *int) *int {
	if a == nil || b == nil {
		return nil
	}
	if *b < *a {
		return copyInt(b)
	}
	return a
}

func maxInt(a, b *int) *int {
	if a == nil || b == nil {
		return nil
	}
	if *b > *a {
		return copyInt(b)
	}
	return a
}

// addColumns unions one object's columns into the row's, keeping the order the
// store reported them in and ignoring a name already seen.
func (m *match) addColumns(columns []registry.Column) {
	for _, column := range columns {
		seen := false
		for _, known := range m.columns {
			if known.Name == column.Name {
				seen = true
				break
			}
		}
		if !seen {
			m.columns = append(m.columns, column)
		}
	}
}

// Observations routes each reading's objects to the rows that claim them.
//
// The routing is the model's own rule, read the other way round: a row claims a
// home through its source's locator (or through the row name, where the store's
// name is already the locator, as Prometheus is). Evidence arrives named the way
// the store names it — `public.orders` — while the row may be called something
// else, so this is where the two are married. An object no row claims is
// reported, not invented: a table's coordinates are authored material.
//
// The second job here is the column rule: a row that declares columns is checked
// against the columns the dump reports, by name, and a declared column the store
// does not have is a Miss naming it. Labels are a series' shape and are never
// checked against a table's columns; a table has no labels.
func Observations(r registry.Registry, readings []Reading) (Result, []Miss, error) {
	var result Result
	var misses []Miss

	for _, reading := range readings {
		matched := map[string]*match{}
		order := make([]string, 0, len(reading.Objects))

		for _, object := range reading.Objects {
			claimants := claim(r, reading.Store, object)
			switch len(claimants) {
			case 0:
				result.Unclaimed = append(result.Unclaimed, Unclaimed{Store: reading.Store, Key: object.Key})
				continue
			case 1:
			default:
				names := make([]string, 0, len(claimants))
				for _, claimant := range claimants {
					names = append(names, claimant.row)
				}
				sort.Strings(names)
				return Result{}, nil, fmt.Errorf("%s: %s is claimed by %s: one home holds one data point, so two rows cannot share those coordinates",
					reading.Path, object.Key, strings.Join(names, " and "))
			}
			claimant := claimants[0]
			entry := matched[claimant.row]
			if entry == nil {
				entry = &match{row: claimant.row, source: claimant.source, types: map[string]string{}}
				matched[claimant.row] = entry
				order = append(order, claimant.row)
			}
			if err := mergeObject(entry.objects, object, reading, entry.types); err != nil {
				return Result{}, nil, err
			}
			if err := entry.addRows(reading, object); err != nil {
				return Result{}, nil, err
			}
			entry.objects = append(entry.objects, object)
			entry.addColumns(object.Columns)
		}

		sort.Strings(order)
		for _, rowName := range order {
			entry := matched[rowName]
			// Only a dump that reports columns can prove or disprove one: the
			// catalogue and the manifest require a column list per object, and a
			// topic listing has no notion of columns at all. An object with none
			// says "this store cannot answer" — never "the row's columns are
			// wrong" — so it is not checked, and the row's columns stay declared.
			if len(entry.columns) > 0 {
				misses = append(misses, checkColumns(r, rowName, entry.source, reading.Store, entry.objects[0].Key, entry.columns)...)
			}

			first := entry.objects[0]
			result.Observations = append(result.Observations, registry.Observation{
				Store:  reading.Store,
				Family: rowName,
				Shape:  first.Shape,
				Type:   first.Type,
				Unit:   first.Unit,
				Labels: first.Labels,
				Series: first.Series,
				Rows:   entry.rows,
			})
		}
	}
	return result, misses, nil
}

// claimant is one row that addresses an object, and the source that does it.
type claimant struct {
	row    string
	source int
}

// claim returns every row that addresses object in store. A row addresses it
// through the source whose locator matches, or whose family is the object's key
// where the store's name is already the locator.
func claim(r registry.Registry, store string, object Object) []claimant {
	var out []claimant
	for _, name := range r.Names() {
		for i, source := range r.Rows[name].Sources {
			if source.Store != store {
				continue
			}
			if !addresses(source, name, object.Key) {
				continue
			}
			out = append(out, claimant{row: name, source: i})
			break
		}
	}
	return out
}

// addresses reports whether one source names one object of its store.
func addresses(source registry.Source, rowName, key string) bool {
	if family := source.Family(rowName); family != "" {
		// A store paul reads a dialect for (Prometheus today) already answered:
		// the locator without its prefix, or the row name.
		return family == key
	}
	if source.Locator == "" {
		return false
	}
	return matches(source.Locator, key)
}

// mergeObject refuses two objects of one row that disagree about what the data
// is. A partitioned dataset that changed a column's type between partitions is a
// schema change, and half the row would be read by the wrong decoder.
func mergeObject(seen []Object, object Object, reading Reading, types map[string]string) error {
	for _, prior := range seen {
		if object.Shape != "" && prior.Shape != "" && object.Shape != prior.Shape {
			return fmt.Errorf("%s: %s and %s disagree about the shape (%s and %s): one home holds one kind of thing",
				reading.Path, prior.Key, object.Key, prior.Shape, object.Shape)
		}
		if object.Type != "" && prior.Type != "" && object.Type != prior.Type {
			return fmt.Errorf("%s: %s and %s disagree about the type (%s and %s): one data point has one type",
				reading.Path, prior.Key, object.Key, prior.Type, object.Type)
		}
		if object.Unit != "" && prior.Unit != "" && object.Unit != prior.Unit {
			return fmt.Errorf("%s: %s and %s disagree about the unit (%s and %s): one data point has one canonical unit",
				reading.Path, prior.Key, object.Key, prior.Unit, object.Unit)
		}
	}
	for _, column := range object.Columns {
		if prior, ok := types[column.Name]; ok && prior != column.Type {
			return fmt.Errorf("%s: column %q is %s in %s and %s in %s: partitions of one dataset share a schema, so this is a schema change to fix rather than a difference to average out",
				reading.Path, column.Name, prior, firstName(seen), column.Type, object.Key)
		}
		types[column.Name] = column.Type
	}
	return nil
}

// firstName is the first object's key, for a message that names where a column
// was seen before.
func firstName(objects []Object) string {
	if len(objects) == 0 {
		return "the first object"
	}
	return objects[0].Key
}

// checkColumns compares a row's declared columns with the ones the store reports.
func checkColumns(r registry.Registry, rowName string, source int, store, object string, observed []registry.Column) []Miss {
	row, ok := r.Rows[rowName]
	if !ok || source < 0 || source >= len(row.Sources) {
		return nil
	}
	declared := row.Sources[source].Columns
	if len(declared) == 0 {
		return nil
	}
	have := make(map[string]bool, len(observed))
	present := make([]string, 0, len(observed))
	for _, column := range observed {
		have[column.Name] = true
		present = append(present, column.Name)
	}
	sort.Strings(present)
	var misses []Miss
	for _, column := range declared {
		if have[column.Name] {
			continue
		}
		misses = append(misses, Miss{Row: rowName, Store: store, Object: object, Column: column.Name, Present: present})
	}
	return misses
}

// matches reports whether one store locator addresses one object of that store.
//
// The locator is coordinates in the store's own dialect, so this is the only
// place paul looks inside one: it drops the dialect prefix a locator may carry
// (`metrics: `, `topic: `, `keys: `), accepts an exact name, accepts a prefix when
// the locator ends in `/` — which is how a dataset is written — and accepts `*`
// as a wildcard inside any path segment, which is how a partitioned dataset is
// written. Nothing else is interpreted: a locator is not a query language.
func matches(locator, key string) bool {
	pattern := stripDialect(locator)
	if pattern == "" {
		return false
	}
	if pattern == key {
		return true
	}
	if strings.HasSuffix(pattern, "/") {
		// A dataset is written as a directory: its segments must match the head
		// of the object's path, and the object may have more below it.
		return matchSegments(strings.Split(strings.TrimSuffix(pattern, "/"), "/"), strings.Split(key, "/"), true)
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(key, "/"), false)
}

// dialects are the locator prefixes DOC3 gives a store.
var dialects = []string{"metrics:", "topic:", "keys:"}

// stripDialect removes a store's locator prefix.
func stripDialect(locator string) string {
	locator = strings.TrimSpace(locator)
	for _, dialect := range dialects {
		if rest, ok := strings.CutPrefix(locator, dialect); ok {
			return strings.TrimSpace(rest)
		}
	}
	return locator
}

// matchSegments matches a path segment by segment, where `*` inside a segment
// matches any run of characters and a trailing `**` matches whatever remains.
// `prefix` says the pattern may stop before the key does, which is how a dataset
// locator addresses the files inside it.
func matchSegments(want, got []string, prefix bool) bool {
	if prefix {
		// A dataset locator must address something *below* it: the directory's own
		// marker object is not one of its files.
		if len(want) >= len(got) {
			return false
		}
	} else if len(want) != len(got) {
		return false
	}
	for i, segment := range want {
		if segment == "**" {
			return true
		}
		if !segmentMatches(segment, got[i]) {
			return false
		}
	}
	return true
}

// segmentMatches matches one path segment, where `*` matches any run of
// characters including none and every other byte is literal.
func segmentMatches(pattern, value string) bool {
	p, v := 0, 0
	star, mark := -1, 0
	for v < len(value) {
		switch {
		case p < len(pattern) && pattern[p] == value[v]:
			p++
			v++
		case p < len(pattern) && pattern[p] == '*':
			star = p
			p++
			mark = v
		case star >= 0:
			p = star + 1
			mark++
			v = mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}
