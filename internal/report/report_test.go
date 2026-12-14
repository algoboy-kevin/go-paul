package report_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
	"github.com/algoboy-kevin/go-paul/internal/report"
)

// envelope is the fact envelope the fixture renders against. It is passed in
// rather than read from a file here, because the package's only input besides the
// registry is this list; the command tests read it from a rule set.
var envelope = []string{"ts_ns", "mono_ns", "seq", "run_id", "type", "payload"}

// signal is a series row: a number at a time, with a label set and a bound.
func signal(level, status string, verdict registry.Verdict) registry.Row {
	row := registry.Row{
		Producer:      "obs/metrics.go:26",
		ProducerGroup: "obs",
		Shape:         registry.ShapeSeries,
		Stability:     level,
		Unit:          "count",
		Definition:    "requests answered, by route",
		Consumer:      "the status page",
		Owner:         "platform",
		Status:        registry.Status(status),
		Aggregation:   "cumulative",
		Sources: []registry.Source{{
			Store:            "prometheus",
			Role:             registry.RolePrimary,
			Type:             "counter",
			Labels:           []string{"route"},
			SeriesObserved:   intPtr(2),
			CardinalityBound: intPtr(4),
			CardinalityNote:  "routes(4) = 4",
			Verdict:          verdict,
			VerdictAsOf:      "2026-12-14T00:00:00Z",
			EvidenceRunID:    evidence(verdict),
		}},
	}
	return row
}

// table is a snapshot row: a table of current rows, described by its columns.
func table(level string) registry.Row {
	return registry.Row{
		Shape:        registry.ShapeSnapshot,
		Stability:    level,
		Unit:         "count",
		Definition:   "one row per tenant account",
		Consumer:     "the admin console",
		Owner:        "growth",
		Status:       registry.StatusActive,
		RowEstimated: intPtr(18400),
		Sources: []registry.Source{{
			Store:           "postgres",
			Locator:         "public.tenants",
			Role:            registry.RolePrimary,
			Columns:         []registry.Column{{Name: "id", Type: "string"}, {Name: "plan", Type: "string"}},
			Verdict:         registry.VerdictDeclared,
			VerdictAsOf:     "2026-11-30T09:00:00Z",
			CardinalityNote: "",
		}},
	}
}

// event is a fact row: the envelope plus one promoted column.
func event(level string, verdict registry.Verdict) registry.Row {
	return registry.Row{
		Shape:      registry.ShapeFact,
		Stability:  level,
		Unit:       "count",
		Definition: "one fill acknowledged by a venue",
		Consumer:   "the tape replay",
		Owner:      "trading",
		Status:     registry.StatusActive,
		Sources: []registry.Source{{
			Store:         "parquet",
			Locator:       "s3://lake/fills/dt=*/",
			Role:          registry.RolePrimary,
			Verdict:       verdict,
			VerdictAsOf:   "2026-12-14T00:00:00Z",
			EvidenceRunID: evidence(verdict),
			Columns: []registry.Column{
				{Name: "ts_ns", Type: "int64"},
				{Name: "mono_ns", Type: "int64"},
				{Name: "seq", Type: "int64"},
				{Name: "run_id", Type: "string"},
				{Name: "type", Type: "string"},
				{Name: "payload", Type: "string"},
				{Name: "fill_qty", Type: "float64"},
			},
		}},
	}
}

// unassignedRow is a row gen discovered and nobody has authored: no stability, no
// shape, no unit. It is legal in the registry model and a failure in `paul check`,
// so the report has to render it without inventing an answer.
func unassignedRow() registry.Row {
	return registry.Row{
		Status: registry.StatusProposed,
		Sources: []registry.Source{{
			Store:       "prometheus",
			Role:        registry.RolePrimary,
			Verdict:     registry.VerdictDeclared,
			VerdictAsOf: "2026-12-14T00:00:00Z",
		}},
	}
}

// estate is the registry every test renders: one row of each shape at each level,
// a contradictory-looking pair on purpose (idle and declared), and one row nobody
// has authored.
func estate() registry.Registry {
	return registry.Registry{
		SchemaVersion: registry.SchemaVersion,
		View:          registry.ViewComplete,
		Rows: map[string]registry.Row{
			"http_requests_total":    signal(registry.StabilityPublic, "active", registry.VerdictVerified),
			"orders":                 table(registry.StabilityInternal),
			"fill":                   event(registry.StabilityPublic, registry.VerdictDeclared),
			"shadow_picks_total":     signal(registry.StabilityExperimental, "idle", registry.VerdictDeclared),
			"queue_depth_gauge":      signal(registry.StabilityInternal, "active", registry.VerdictMissing),
			"webhook_failures_total": signal(registry.StabilityPublic, "deprecated", registry.VerdictVerified),
			"new_family":             unassignedRow(),
		},
	}
}

func intPtr(n int) *int { return &n }

// evidence is the run id a verified or missing verdict must name, and "" for a
// declared one, where nobody looked and there is nothing to name.
func evidence(verdict registry.Verdict) string {
	if verdict == registry.VerdictDeclared {
		return ""
	}
	return "sha256:evidence"
}

func render(t *testing.T, reg registry.Registry) (string, string) {
	t.Helper()
	files := report.Render(reg, report.Options{Envelope: envelope})
	return string(files.Inventory), string(files.Events)
}

// entry locates a row's entry: the level-2 section it sits under, and how many
// times its entry heading appears in the document.
func entry(doc, name string) (section string, count int) {
	current := ""
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "## ") {
			current = strings.TrimSpace(strings.TrimPrefix(line, "## "))
			continue
		}
		if line == "### `"+name+"`" {
			count++
			section = current
		}
	}
	return section, count
}

// TestRenderPutsEveryRowInExactlyOneStabilitySection is R6.1's own sentence: every
// row appears in exactly one section, and a fact appears in EVENTS.md while a
// series or a snapshot appears in INVENTORY.md.
func TestRenderPutsEveryRowInExactlyOneStabilitySection(t *testing.T) {
	inventory, events := render(t, estate())

	want := map[string]string{
		"http_requests_total":    "public",
		"webhook_failures_total": "public",
		"fill":                   "public",
		"orders":                 "internal",
		"queue_depth_gauge":      "internal",
		"shadow_picks_total":     "experimental",
		"new_family":             "unassigned",
	}
	for name, level := range want {
		invSection, invCount := entry(inventory, name)
		evSection, evCount := entry(events, name)
		if invCount+evCount != 1 {
			t.Errorf("%s appears %d times (%d in INVENTORY.md, %d in EVENTS.md), want exactly once",
				name, invCount+evCount, invCount, evCount)
			continue
		}
		gotSection := invSection
		if evCount == 1 {
			gotSection = evSection
		}
		if gotSection != level {
			t.Errorf("%s appears under %q, want %q", name, gotSection, level)
		}
	}

	// The shape decides the document, not the store.
	if section, count := entry(events, "fill"); count != 1 || section != "public" {
		t.Errorf("the fact fill is in EVENTS.md under %q (%d entries), want public (1)", section, count)
	}
	if _, count := entry(inventory, "fill"); count != 0 {
		t.Errorf("the fact fill also appears in INVENTORY.md %d times: a fact lives in one document", count)
	}
	for _, name := range []string{"http_requests_total", "orders"} {
		if _, count := entry(events, name); count != 0 {
			t.Errorf("%s is a non-fact row and must not be listed as an event", name)
		}
	}
}

// TestRenderSectionsAreStabilityLevelsOnly is the card's rule that no domain word
// names a section: the headings are the three promises, the store table, the
// envelope, and the unassigned bucket — nothing else, ever.
func TestRenderSectionsAreStabilityLevelsOnly(t *testing.T) {
	inventory, events := render(t, estate())

	wantInventory := []string{"Store coverage", "public", "internal", "experimental", "unassigned"}
	if got := sections(inventory); !equal(got, wantInventory) {
		t.Errorf("INVENTORY.md sections = %v, want %v", got, wantInventory)
	}
	wantEvents := []string{"The envelope", "public", "internal", "experimental"}
	if got := sections(events); !equal(got, wantEvents) {
		t.Errorf("EVENTS.md sections = %v, want %v (no fact is unassigned in this fixture)", got, wantEvents)
	}

	// Without an unassigned row the bucket disappears entirely: it is not a level.
	withoutUnassigned := estate()
	delete(withoutUnassigned.Rows, "new_family")
	inventory, _ = render(t, withoutUnassigned)
	want := []string{"Store coverage", "public", "internal", "experimental"}
	if got := sections(inventory); !equal(got, want) {
		t.Errorf("INVENTORY.md sections without an unassigned row = %v, want %v", got, want)
	}
}

// TestRenderRendersAnUnassignedRowInItsOwnBucket proves the card's rule that a row
// with no stability is neither dropped nor given one: it renders as unassigned and
// `paul check` is what fails it.
func TestRenderRendersAnUnassignedRowInItsOwnBucket(t *testing.T) {
	inventory, events := render(t, estate())

	section, count := entry(inventory, "new_family")
	if count != 1 || section != "unassigned" {
		t.Fatalf("new_family is under %q (%d entries), want one entry under unassigned", section, count)
	}
	if _, count := entry(events, "new_family"); count != 0 {
		t.Fatalf("new_family appears %d times in EVENTS.md: it has no shape, so it is not a fact", count)
	}
	if !strings.Contains(inventory, "| `new_family` | unassigned | unassigned | proposed | declared | unassigned | unassigned |") {
		t.Fatalf("the unassigned row's index line does not render every unauthored field as unassigned:\n%s",
			line(inventory, "`new_family` |"))
	}
	for _, invented := range registry.StabilityLevels() {
		if strings.Contains(line(inventory, "`new_family` |"), "| "+invented+" |") {
			t.Fatalf("the unassigned row renders the invented level %q", invented)
		}
	}
}

// TestStatusAndVerdictAreTwoColumns is the card's rule a reader can tell "declared
// and idle" from "declared and dead" without opening the definition.
func TestStatusAndVerdictAreTwoColumns(t *testing.T) {
	inventory, events := render(t, estate())

	header := "| name | shape | unit | status | verdict | owner | consumer |"
	if !strings.Contains(inventory, header) {
		t.Fatalf("INVENTORY.md index header is not %q", header)
	}
	// An idle row nobody has looked at: two facts, two columns.
	if !strings.Contains(inventory, "| `shadow_picks_total` | series | count | idle | declared | platform | the status page |") {
		t.Fatalf("the idle+declared row does not render both columns:\n%s", line(inventory, "`shadow_picks_total` |"))
	}
	// A dead row: active intent, missing evidence. The columns must disagree
	// visibly, which is the whole point of keeping them apart.
	if !strings.Contains(inventory, "| `queue_depth_gauge` | series | count | active | missing | platform | the status page |") {
		t.Fatalf("the active+missing row does not render both columns:\n%s", line(inventory, "`queue_depth_gauge` |"))
	}
	if !strings.Contains(events, "| name | unit | status | verdict | owner | consumer |") {
		t.Fatalf("EVENTS.md index has no status and verdict columns")
	}
}

// TestRenderShowsASeriesByItsLabelsAndASnapshotByItsColumns covers what S1 splits:
// a series is described by labels and an observed count, a snapshot by typed
// columns.
func TestRenderShowsASeriesByItsLabelsAndASnapshotByItsColumns(t *testing.T) {
	inventory, _ := render(t, estate())

	for _, want := range []string{
		"| source | role | store | locator | verdict | as of | unit_scale | type | labels | series_observed | cardinality_bound |",
		"| 1 | primary | prometheus | metrics: http_requests_total | verified | 2026-12-14T00:00:00Z | - | counter | route | 2 | 4 |",
		"- aggregation: cumulative",
		"- source 1 cardinality note: routes(4) = 4",
	} {
		if !strings.Contains(inventory, want) {
			t.Errorf("INVENTORY.md does not contain %q", want)
		}
	}

	// The snapshot's columns get their own typed table, and its row count is printed.
	for _, want := range []string{
		"#### source 1 · postgres · `public.tenants`",
		"| id | string |",
		"- row_estimated: 18400",
	} {
		if !strings.Contains(inventory, want) {
			t.Errorf("INVENTORY.md does not contain %q", want)
		}
	}
}

// TestRenderMarksTheEnvelopeInAFactColumnTable makes the join key visible: the
// envelope the rule set names is marked, and a promoted column is not.
func TestRenderMarksTheEnvelopeInAFactColumnTable(t *testing.T) {
	_, events := render(t, estate())

	for _, want := range []string{
		"## The envelope",
		"| ts_ns | int64 | 1 of 1 |",
		"| column | type | envelope |",
		"| ts_ns | int64 | yes |",
		"| fill_qty | float64 | - |",
	} {
		if !strings.Contains(events, want) {
			t.Errorf("EVENTS.md does not contain %q", want)
		}
	}
}

// TestRenderIsByteIdenticalOnASecondRun is R6.2 at the unit edge: rendering is a
// pure function, so the same registry renders the same bytes twice — and map
// iteration order cannot reach the output.
func TestRenderIsByteIdenticalOnASecondRun(t *testing.T) {
	first := report.Render(estate(), report.Options{Envelope: envelope})
	second := report.Render(estate(), report.Options{Envelope: envelope})
	if !bytes.Equal(first.Inventory, second.Inventory) {
		t.Fatalf("INVENTORY.md is not byte-identical on a second render")
	}
	if !bytes.Equal(first.Events, second.Events) {
		t.Fatalf("EVENTS.md is not byte-identical on a second render")
	}

	// A registry built in a different insertion order is the same registry.
	shuffled := registry.New()
	for _, name := range []string{"new_family", "queue_depth_gauge", "orders", "fill", "shadow_picks_total", "webhook_failures_total", "http_requests_total"} {
		shuffled.Rows[name] = estate().Rows[name]
	}
	third := report.Render(shuffled, report.Options{Envelope: envelope})
	if !bytes.Equal(first.Inventory, third.Inventory) || !bytes.Equal(first.Events, third.Events) {
		t.Fatalf("two registries with the same rows rendered differently: map order reached the output")
	}
}

// TestCatalogIsVersionedAndRowComplete covers R6.3 at the unit edge: every row is
// emitted, nothing is dropped, and the document is versioned.
func TestCatalogIsVersionedAndRowComplete(t *testing.T) {
	reg := estate()
	data, err := report.CatalogJSON(reg, false)
	if err != nil {
		t.Fatalf("CatalogJSON error = %v, want nil", err)
	}

	var doc struct {
		InventoryVersion      int                     `json:"inventory_version"`
		RegistrySchemaVersion int                     `json:"registry_schema_version"`
		View                  registry.View           `json:"view"`
		Rows                  map[string]registry.Row `json:"rows"`
		Stores                []registry.StoreCount   `json:"stores"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatalf("decode the catalog: %v (a field outside the model is a field the registry does not declare)", err)
	}
	if doc.InventoryVersion != report.CatalogVersion {
		t.Errorf("inventory_version = %d, want %d", doc.InventoryVersion, report.CatalogVersion)
	}
	if doc.RegistrySchemaVersion != registry.SchemaVersion {
		t.Errorf("registry_schema_version = %d, want %d", doc.RegistrySchemaVersion, registry.SchemaVersion)
	}
	if len(doc.Rows) != len(reg.Rows) {
		t.Fatalf("the catalog has %d rows, the registry declares %d: a row was dropped", len(doc.Rows), len(reg.Rows))
	}
	if doc.Stores != nil {
		t.Errorf("stores is present without --by-store: %v", doc.Stores)
	}
	// The authored and generated halves both survive the round trip.
	row := doc.Rows["http_requests_total"]
	if row.Unit != "count" || row.Owner != "platform" || row.Producer != "obs/metrics.go:26" {
		t.Errorf("row http_requests_total = %+v, want its authored and generated fields", row)
	}
	if got := row.Sources[0]; got.Verdict != registry.VerdictVerified || got.SeriesObserved == nil || *got.SeriesObserved != 2 {
		t.Errorf("source = %+v, want the generated verdict and the observed count", got)
	}
}

// TestCatalogAndMarkdownAgreeRowForRow is the card's agreement rule: the machine
// catalog and the two documents describe the same rows, once each.
func TestCatalogAndMarkdownAgreeRowForRow(t *testing.T) {
	reg := estate()
	inventory, events := render(t, reg)
	data, err := report.CatalogJSON(reg, false)
	if err != nil {
		t.Fatalf("CatalogJSON error = %v, want nil", err)
	}
	var catalog struct {
		Rows map[string]registry.Row `json:"rows"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatalf("decode the catalog: %v", err)
	}

	listed := 0
	for name, row := range catalog.Rows {
		invSection, invCount := entry(inventory, name)
		evSection, evCount := entry(events, name)
		listed += invCount + evCount
		if invCount+evCount != 1 {
			t.Errorf("%s: %d entries across the documents, want exactly one", name, invCount+evCount)
			continue
		}
		doc := inventory
		if evCount == 1 {
			doc = events
			if row.Shape != registry.ShapeFact {
				t.Errorf("%s is a %s in the catalog but is listed in EVENTS.md (section %q)", name, row.Shape, evSection)
			}
		} else if row.Shape == registry.ShapeFact {
			t.Errorf("%s is a fact but is listed in INVENTORY.md (section %q)", name, invSection)
		}
		// The authored half a reader looks a row up by must be in the document.
		for _, value := range []string{row.Unit, string(row.Status), row.Owner} {
			if value != "" && !strings.Contains(doc, value) {
				t.Errorf("%s: the catalog says %q, which the document does not render", name, value)
			}
		}
	}
	if listed != len(catalog.Rows) {
		t.Fatalf("the documents list %d rows, the catalog has %d", listed, len(catalog.Rows))
	}
}

// TestCatalogByStoreCountsADeclaredOnlyStore is R9.3's sentence at the unit edge: a
// store nobody has looked at is reported, with a zero in verified, instead of being
// omitted and read as watched.
func TestCatalogByStoreCountsADeclaredOnlyStore(t *testing.T) {
	reg := estate()
	data, err := report.CatalogJSON(reg, true)
	if err != nil {
		t.Fatalf("CatalogJSON error = %v, want nil", err)
	}
	var doc struct {
		Stores []registry.StoreCount `json:"stores"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode the catalog: %v", err)
	}

	byStore := map[string]registry.StoreCount{}
	for _, store := range doc.Stores {
		byStore[store.Store] = store
	}
	postgres, ok := byStore["postgres"]
	if !ok {
		t.Fatalf("postgres is absent from --by-store output: a store with no verified row is the one a reader must see")
	}
	if postgres.Verified != 0 || postgres.Declared != 1 || postgres.Missing != 0 {
		t.Errorf("postgres = %+v, want 0 verified, 1 declared, 0 missing", postgres)
	}
	prometheus := byStore["prometheus"]
	if prometheus.Verified != 2 || prometheus.Missing != 1 || prometheus.Declared != 2 {
		t.Errorf("prometheus = %+v, want 2 verified, 2 declared, 1 missing", prometheus)
	}
	if len(doc.Stores) != len(report.Stores(reg)) {
		t.Errorf("the catalog lists %d stores, the renderer %d", len(doc.Stores), len(report.Stores(reg)))
	}
}

// TestCatalogJSONIsByteIdenticalOnASecondRun keeps R6.2 true for the machine
// document too: a notebook that diffs two runs must not see map order.
func TestCatalogJSONIsByteIdenticalOnASecondRun(t *testing.T) {
	first, err := report.CatalogJSON(estate(), true)
	if err != nil {
		t.Fatalf("CatalogJSON error = %v, want nil", err)
	}
	second, err := report.CatalogJSON(estate(), true)
	if err != nil {
		t.Fatalf("CatalogJSON error = %v, want nil", err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("the catalog is not byte-identical on a second run")
	}
	if !bytes.HasSuffix(first, []byte("}\n")) {
		t.Fatalf("the catalog does not end with a newline, so a shell prompt lands on the JSON")
	}
}

// TestInventoryTextReportsDeclaredOnlyStores covers the terminal answer: the table
// lists a store whose every data point is declared, and says what that means.
func TestInventoryTextReportsDeclaredOnlyStores(t *testing.T) {
	text := report.InventoryText(estate(), true)
	for _, want := range []string{
		"paul inventory: 7 data points",
		"postgres             0         1        0      1  snapshot",
		"Nothing has verified a data point in `parquet` or `postgres`.",
		"unproven, not gone",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("inventory text does not contain %q:\n%s", want, text)
		}
	}
	if strings.Contains(report.InventoryText(estate(), false), "verified") {
		t.Errorf("inventory without --by-store printed the store table")
	}
}

// TestWriteLeavesTheSameBytesOnASecondRun is the working-tree guarantee: report run
// twice over one registry writes the same bytes, so the second run is a no-op.
func TestWriteLeavesTheSameBytesOnASecondRun(t *testing.T) {
	dir := t.TempDir()
	files := report.Render(estate(), report.Options{Envelope: envelope})
	paths, err := report.Write(dir, files)
	if err != nil {
		t.Fatalf("Write error = %v, want nil", err)
	}
	if len(paths) != 2 {
		t.Fatalf("Write returned %d paths, want 2", len(paths))
	}
	first := make(map[string][]byte, 2)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		first[path] = data
	}

	if _, err := report.Write(dir, report.Render(estate(), report.Options{Envelope: envelope})); err != nil {
		t.Fatalf("second Write error = %v, want nil", err)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s after the second run: %v", path, err)
		}
		if !bytes.Equal(first[path], data) {
			t.Fatalf("%s changed on a second render of the same registry", path)
		}
	}
}

// TestRenderHandlesAnEmptyRegistry keeps a fresh repository honest: nothing is
// declared, the sections say so, and the documents are still well formed.
func TestRenderHandlesAnEmptyRegistry(t *testing.T) {
	inventory, events := render(t, registry.New())

	for _, want := range []string{
		"# Inventory",
		"The registry declares no data point yet",
		"No store is named yet",
		"## public",
		"## internal",
		"## experimental",
	} {
		if !strings.Contains(inventory, want) {
			t.Errorf("INVENTORY.md of an empty registry does not contain %q", want)
		}
	}
	if strings.Contains(inventory, "## unassigned") {
		t.Errorf("INVENTORY.md of an empty registry has an unassigned section")
	}
	for _, want := range []string{
		"# Events",
		"The registry declares no fact",
		"| ts_ns | - | 0 of 0 |",
		"No fact home exists yet",
	} {
		if !strings.Contains(events, want) {
			t.Errorf("EVENTS.md of an empty registry does not contain %q", want)
		}
	}
}

func line(doc, contains string) string {
	for _, candidate := range strings.Split(doc, "\n") {
		if strings.Contains(candidate, contains) {
			return candidate
		}
	}
	return "(no line contains " + contains + ")"
}

// sections returns the level-2 headings in document order.
func sections(doc string) []string {
	var found []string
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "## ") {
			found = append(found, strings.TrimSpace(strings.TrimPrefix(line, "## ")))
		}
	}
	return found
}

func equal(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// TestRenderSaysNoEnvelopeIsDeclaredWhenTheRuleSetStatesNone is S3's report half
// (R10): the envelope is the project's own list, so an unset key renders that fact —
// and never a built-in list, which would be a second contract the rule set does not
// hold and a column the project's recorder may never have written.
func TestRenderSaysNoEnvelopeIsDeclaredWhenTheRuleSetStatesNone(t *testing.T) {
	unset := report.Render(estate(), report.Options{})
	document := string(unset.Events)

	for _, want := range []string{
		"## The envelope",
		"The rule set states no envelope",
		"event.envelope-unset",
	} {
		if !strings.Contains(document, want) {
			t.Fatalf("EVENTS.md does not contain %q:\n%s", want, document)
		}
	}
	// Not one row of a built-in envelope table: with no envelope declared, the only
	// thing EVENTS.md may say about it is that the rule set states none.
	for _, forbidden := range []string{"Every fact carries these columns", "| field | type | declared by |"} {
		if strings.Contains(document, forbidden) {
			t.Fatalf("EVENTS.md prints %q with no envelope declared: paul imposes no envelope (R10)", forbidden)
		}
	}
	// The set case is the other half: the same registry with a list renders the table
	// from that list alone, so the difference is the rule set and nothing else. Only
	// the envelope section is inspected: a fact's own column table names its columns
	// whatever the rule set says.
	stated := string(report.Render(estate(), report.Options{Envelope: []string{"schema", "wall_ns"}}).Events)
	envelopeSection := stated
	if i := strings.Index(stated, "\n## public"); i > 0 {
		envelopeSection = stated[:i]
	}
	if !strings.Contains(envelopeSection, "| schema |") || !strings.Contains(envelopeSection, "| wall_ns |") {
		t.Fatalf("EVENTS.md does not render the stated envelope's fields:\n%s", envelopeSection)
	}
	if strings.Contains(envelopeSection, "| ts_ns |") {
		t.Fatalf("EVENTS.md renders ts_ns in the envelope table, which the stated envelope does not name: the table is the rule set's list:\n%s", envelopeSection)
	}
}
