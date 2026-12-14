package goext_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/extract"
	goext "github.com/algoboy-kevin/go-paul/internal/extract/go"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// extractOptions is what gen hands an extractor: the tree to read and the run's
// exposition bytes.
func extractOptions(root string, exposition []byte) extract.Options {
	return extract.Options{Root: root, ExpositionPath: "testdata/exposition/estate.prom", Exposition: exposition}
}

// repoRoot is the checkout this test runs in.
func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

// TestExtractCarriesProducerAsFileColonLine asserts R5.2: a declaration the Go
// extractor reads produces a row whose producer is the file and line of the
// declaration, and that line really is the declaration.
func TestExtractCarriesProducerAsFileColonLine(t *testing.T) {
	root := repoRoot(t)
	fixture := filepath.Join(root, "testdata", "source")
	exposition, err := os.ReadFile(filepath.Join(root, "testdata", "exposition", "estate.prom"))
	if err != nil {
		t.Fatalf("read exposition: %v", err)
	}

	result, err := goext.New().Extract(extractOptions(fixture, exposition))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}

	wantLines := map[string]int{
		// One entry per declaration in testdata/source/metrics.go.
		"mm_portfolio_nav_usd":      19,
		"mm_fills_total":            26,
		"mm_health_ratio":           32,
		"mm_order_latency_seconds":  40,
		"mm_gms_shadow_picks_total": 48,
	}
	if len(result.Descriptors) != len(wantLines) {
		t.Fatalf("descriptors = %d (%v), want %d", len(result.Descriptors), result.Descriptors, len(wantLines))
	}
	for _, d := range result.Descriptors {
		line, ok := wantLines[d.Name]
		if !ok {
			t.Fatalf("unexpected descriptor %q", d.Name)
		}
		if want := "metrics.go:" + strconv.Itoa(line); d.Producer != want {
			t.Fatalf("%s producer = %q, want %q", d.Name, d.Producer, want)
		}
		assertLineDeclares(t, filepath.Join(fixture, "metrics.go"), line)
	}
}

// TestExtractReadsShapeAndLabels asserts the generated half the extractor supplies:
// names resolved through package constants, the type from the constructor, and the
// label list in source order.
func TestExtractReadsShapeAndLabels(t *testing.T) {
	root := repoRoot(t)
	fixture := filepath.Join(root, "testdata", "source")
	exposition, err := os.ReadFile(filepath.Join(root, "testdata", "exposition", "estate.prom"))
	if err != nil {
		t.Fatalf("read exposition: %v", err)
	}
	result, err := goext.New().Extract(extractOptions(fixture, exposition))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}

	want := map[string]registry.Descriptor{
		// navName, fillsName and shadowName are package consts, and namespace is a
		// const too: all three levels are joined into the family name.
		"mm_portfolio_nav_usd":      {Name: "mm_portfolio_nav_usd", Type: "gauge", Labels: []string{"venue"}},
		"mm_fills_total":            {Name: "mm_fills_total", Type: "counter", Labels: []string{"symbol", "side"}},
		"mm_health_ratio":           {Name: "mm_health_ratio", Type: "gauge"},
		"mm_order_latency_seconds":  {Name: "mm_order_latency_seconds", Type: "histogram", Labels: []string{"venue"}},
		"mm_gms_shadow_picks_total": {Name: "mm_gms_shadow_picks_total", Type: "counter", Labels: []string{"model"}},
	}
	for _, d := range result.Descriptors {
		wantDescriptor, ok := want[d.Name]
		if !ok {
			t.Fatalf("unexpected descriptor %q", d.Name)
		}
		if d.Type != wantDescriptor.Type {
			t.Fatalf("%s type = %q, want %q", d.Name, d.Type, wantDescriptor.Type)
		}
		if strings.Join(d.Labels, ",") != strings.Join(wantDescriptor.Labels, ",") {
			t.Fatalf("%s labels = %v, want %v", d.Name, d.Labels, wantDescriptor.Labels)
		}
	}
}

// TestExtractNamesTheComponentThatDeclaresAFamily asserts producer_group: the
// component is the declaring package's path relative to the tree that was read,
// or the package's own name when the file sits at the root of that tree. Two
// packages in one tree are two groups, which is what R3.2 compares.
func TestExtractNamesTheComponentThatDeclaresAFamily(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "metrics.go"), `package svc

import "github.com/prometheus/client_golang/prometheus"

var rootTotal = prometheus.NewCounter(prometheus.CounterOpts{
	Namespace: "svc",
	Name:      "requests_total",
	Help:      "requests served",
})
`)
	write(t, filepath.Join(root, "internal", "obs", "metrics.go"), `package obs

import "github.com/prometheus/client_golang/prometheus"

var obsTotal = prometheus.NewCounter(prometheus.CounterOpts{
	Namespace: "svc",
	Name:      "observed_total",
	Help:      "observations read",
})
`)

	result, err := goext.New().Extract(extractOptions(root, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}

	want := map[string]string{
		"svc_requests_total": "svc",
		"svc_observed_total": "internal/obs",
	}
	if len(result.Descriptors) != len(want) {
		t.Fatalf("descriptors = %v, want the two declarations", result.Descriptors)
	}
	for _, d := range result.Descriptors {
		group, ok := want[d.Name]
		if !ok {
			t.Fatalf("unexpected descriptor %q", d.Name)
		}
		if d.ProducerGroup != group {
			t.Fatalf("%s producer_group = %q, want %q", d.Name, d.ProducerGroup, group)
		}
	}
}

// TestExtractResolvesConstsAcrossFilesOfAPackage covers the case that makes a
// literal-only reader useless: the name lives in another file of the same package.
func TestExtractResolvesConstsAcrossFilesOfAPackage(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "names.go"), `package svc

const (
	namespace = "mm"
	gaugeName = "exposure_usd"
)
`)
	write(t, filepath.Join(dir, "metrics.go"), `package svc

import "github.com/prometheus/client_golang/prometheus"

var exposure = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Namespace: namespace,
	Name:      gaugeName,
	Help:      "exposure by venue",
}, []string{"venue"})

var custom = prometheus.NewDesc(namespace+"_custom_total", "custom", nil, nil)
`)
	result, err := goext.New().Extract(extractOptions(dir, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}
	got := map[string]registry.Descriptor{}
	for _, d := range result.Descriptors {
		got[d.Name] = d
	}
	if d, ok := got["mm_exposure_usd"]; !ok {
		t.Fatalf("descriptors = %v, want mm_exposure_usd resolved through two constants in another file", got)
	} else if d.Type != "gauge" || strings.Join(d.Labels, ",") != "venue" {
		t.Fatalf("mm_exposure_usd = %+v, want a gauge over venue", d)
	}
	// A descriptor carries a name but no type, so paul records it as untyped rather
	// than guessing a counter from the _total suffix.
	if d, ok := got["mm_custom_total"]; !ok {
		t.Fatalf("descriptors = %v, want mm_custom_total from NewDesc", got)
	} else if d.Type != "untyped" {
		t.Fatalf("mm_custom_total type = %q, want untyped", d.Type)
	}
}

// TestExtractFailsLoudlyOnWhatItCannotResolve is the rule that makes a missing row
// impossible to mistake for a clean tree: every unresolved construction is listed
// with its file and line, and nothing is written.
func TestExtractFailsLoudlyOnWhatItCannotResolve(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "unresolved")
	_, err := goext.New().Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for the two constructions it cannot read")
	}
	var unresolved *goext.UnresolvedError
	if !errors.As(err, &unresolved) {
		t.Fatalf("Extract() error = %v, want an *UnresolvedError", err)
	}
	if len(unresolved.Items) != 2 {
		t.Fatalf("unresolved = %+v, want exactly two items", unresolved.Items)
	}
	text := err.Error()
	for _, want := range []string{"metrics.go:17", "fmt.Sprintf", "metrics.go:27", "labels", "will not guess"} {
		if !strings.Contains(text, want) {
			t.Fatalf("Extract() error = %q, want it to contain %q", text, want)
		}
	}
	// The remedy is the one that works. Before naming.dynamic_names existed the
	// message promised that declaring the row by hand in the registry would help,
	// which it cannot: gen fails before it reads the registry. A message that
	// names a dead end is worse than no message, because an operator follows it.
	for _, want := range []string{"naming.dynamic_names", ".paul/rules.yaml"} {
		if !strings.Contains(text, want) {
			t.Fatalf("Extract() error = %q, want the fix to name %q", text, want)
		}
	}
	if strings.Contains(text, "declare the row by hand in the registry") {
		t.Fatalf("Extract() error = %q, still promises the registry hand-declaration that cannot work", text)
	}
}

// dynamicFixture is the tree whose two families are assembled at run time, with the
// positions an operator copies out of the unresolved error.
const dynamicFixture = "dynamic"

// handNames are the entries a human writes for the whole dynamic fixture: two
// families at one construction (a loop over a table of names) and one under a
// static namespace.
func handNames() []registry.DynamicName {
	return []registry.DynamicName{
		{File: "metrics.go", Line: 34, Family: "dyn_queued", Why: "the name comes from the helps table"},
		{File: "metrics.go", Line: 34, Family: "dyn_dropped", Why: "the name comes from the helps table"},
		{File: "metrics.go", Line: 43, Family: "dyn_exposure_usd", Why: "the suffix is chosen at run time"},
	}
}

// TestExtractResolvesListedNamesByHand is the exemption: a listed construction
// contributes the families the human wrote, and its rows say so, while every name
// paul could read keeps the producer it had.
func TestExtractResolvesListedNamesByHand(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicFixture)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 34, `prometheus.NewDesc("dyn_"+name`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 43, `fmt.Sprintf("dyn_%s_usd"`)

	result, err := goext.New().WithDynamicNames(handNames()).Extract(extractOptions(fixture, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil with every position listed", err)
	}

	want := map[string]registry.Descriptor{
		// The static declaration is untouched: an allowlist changes only what paul
		// could not read.
		"dyn_requests_total": {Type: "counter", Producer: "metrics.go:15"},
		// One construction, two families: each name is a row, and each points at
		// the construction with the prefix that says a human vouched for it.
		"dyn_queued":  {Type: "untyped", Labels: []string{"route"}, Producer: "hand:metrics.go:34"},
		"dyn_dropped": {Type: "untyped", Labels: []string{"route"}, Producer: "hand:metrics.go:34"},
		// The type and the labels are read from the declaration; only the name was
		// unreadable, so only the name is exempt.
		"dyn_exposure_usd": {Type: "gauge", Labels: []string{"route"}, Producer: "hand:metrics.go:41"},
	}
	if len(result.Descriptors) != len(want) {
		t.Fatalf("descriptors = %+v, want %d", result.Descriptors, len(want))
	}
	hand := 0
	for _, d := range result.Descriptors {
		wantDescriptor, ok := want[d.Name]
		if !ok {
			t.Fatalf("unexpected descriptor %q", d.Name)
		}
		if d.Producer != wantDescriptor.Producer {
			t.Fatalf("%s producer = %q, want %q", d.Name, d.Producer, wantDescriptor.Producer)
		}
		if d.Type != wantDescriptor.Type {
			t.Fatalf("%s type = %q, want %q", d.Name, d.Type, wantDescriptor.Type)
		}
		if strings.Join(d.Labels, ",") != strings.Join(wantDescriptor.Labels, ",") {
			t.Fatalf("%s labels = %v, want %v", d.Name, d.Labels, wantDescriptor.Labels)
		}
		if registry.IsHandProducer(d.Producer) {
			hand++
		}
	}
	if hand != 3 {
		t.Fatalf("hand-resolved descriptors = %d, want 3 (the two table names and the run-time suffix)", hand)
	}
}

// TestExtractRefusesAnAllowlistEntryTheSourceNoLongerHas is the anti-rot rule: a
// listed position that holds no unresolvable name is an error, never a silent pass.
// An entry that outlives its code is an exemption nobody can review.
func TestExtractRefusesAnAllowlistEntryTheSourceNoLongerHas(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicFixture)
	entries := append(handNames(),
		// A line that exists but holds no dynamic name (the static declaration).
		registry.DynamicName{File: "metrics.go", Line: 24, Family: "dyn_requests_total", Why: "stale: the name became static"},
		// A line past the end of the file.
		registry.DynamicName{File: "metrics.go", Line: 99, Family: "dyn_gone_usd", Why: "stale: the code moved"},
		// A file the tree does not have.
		registry.DynamicName{File: "gone.go", Line: 7, Family: "dyn_vanished_total", Why: "stale: the file was deleted"},
	)

	_, err := goext.New().WithDynamicNames(entries).Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for three entries the source no longer has")
	}
	var stale *goext.DynamicNameError
	if !errors.As(err, &stale) {
		t.Fatalf("Extract() error = %v, want a *DynamicNameError", err)
	}
	if len(stale.Items) != 3 {
		t.Fatalf("problems = %+v, want exactly the three stale entries", stale.Items)
	}
	text := err.Error()
	for _, want := range []string{
		"metrics.go:24 (dyn_requests_total)",
		"metrics.go:99 (dyn_gone_usd)",
		"gone.go:7 (dyn_vanished_total)",
		"the file is not in the source tree",
		"remove the entry",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("Extract() error = %q, want it to contain %q", text, want)
		}
	}
}

// TestExtractRefusesAHandFamilyThatDisagreesWithTheNamespace covers the footgun the
// prefix can cause: a hand-declared family is used exactly as written, so an entry
// that writes the short name under a static namespace would build a family the
// exposition never shows.
func TestExtractRefusesAHandFamilyThatDisagreesWithTheNamespace(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicFixture)
	entries := []registry.DynamicName{
		{File: "metrics.go", Line: 34, Family: "dyn_queued", Why: "table name"},
		{File: "metrics.go", Line: 34, Family: "dyn_dropped", Why: "table name"},
		{File: "metrics.go", Line: 43, Family: "exposure_usd", Why: "the namespace is already declared in the struct"},
	}

	_, err := goext.New().WithDynamicNames(entries).Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for a family that omits the declared namespace")
	}
	var problem *goext.DynamicNameError
	if !errors.As(err, &problem) {
		t.Fatalf("Extract() error = %v, want a *DynamicNameError", err)
	}
	if len(problem.Items) != 1 {
		t.Fatalf("problems = %+v, want exactly the miswritten entry", problem.Items)
	}
	for _, want := range []string{"metrics.go:43 (exposure_usd)", `builds "dyn_" families`, "write the full name"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Extract() error = %q, want it to contain %q", err, want)
		}
	}
}

// mustLine asserts that a fixture line holds what the test's positions assume, so a
// fixture edit cannot silently turn a position test into a tautology.
func mustLine(t *testing.T, path string, line int, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	lines := strings.Split(string(data), "\n")
	if line < 1 || line > len(lines) {
		t.Fatalf("%s has %d lines, the test assumes line %d", path, len(lines), line)
	}
	if !strings.Contains(lines[line-1], want) {
		t.Fatalf("%s:%d = %q, want it to contain %q", path, line, lines[line-1], want)
	}
}

// TestExtractSkipsFixturesTestsAndVendor keeps a fixture out of a service's
// contract: only the tree's own non-test source declares rows.
func TestExtractSkipsFixturesTestsAndVendor(t *testing.T) {
	dir := t.TempDir()
	declaration := `package svc

import "github.com/prometheus/client_golang/prometheus"

var m = prometheus.NewGauge(prometheus.GaugeOpts{Name: "%s"})
`
	write(t, filepath.Join(dir, "real.go"), fmt.Sprintf(declaration, "mm_real"))
	write(t, filepath.Join(dir, "fake_test.go"), fmt.Sprintf(declaration, "mm_test_only"))
	write(t, filepath.Join(dir, "testdata", "fixture.go"), fmt.Sprintf(declaration, "mm_fixture"))
	write(t, filepath.Join(dir, "vendor", "dep.go"), fmt.Sprintf(declaration, "mm_vendored"))
	write(t, filepath.Join(dir, ".git", "hook.go"), fmt.Sprintf(declaration, "mm_hidden"))

	result, err := goext.New().Extract(extractOptions(dir, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil", err)
	}
	if len(result.Descriptors) != 1 || result.Descriptors[0].Name != "mm_real" {
		t.Fatalf("descriptors = %v, want only mm_real", result.Descriptors)
	}
}

func assertLineDeclares(t *testing.T, path string, line int) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	lines := strings.Split(string(data), "\n")
	if line < 1 || line > len(lines) {
		t.Fatalf("%s has %d lines, producer points at line %d", path, len(lines), line)
	}
	if !strings.Contains(lines[line-1], "prometheus.New") {
		t.Fatalf("%s:%d = %q, want the line that declares the metric", path, line, lines[line-1])
	}
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// rangedDescriptors extracts testdata/ranged, whose loops build their names from
// package-level literal tables. Every test below asserts the whole set as well as
// its own families, so a table that resolves too much fails as loudly as one that
// resolves too little.
func rangedDescriptors(t *testing.T) map[string]registry.Descriptor {
	t.Helper()
	fixture := filepath.Join(repoRoot(t), "testdata", "ranged")
	// The lines these tests point at must still be the ones the fixture intends:
	// a producer is a claim about a line, so the fixture's shape is part of the
	// test, not a detail of it.
	mustLine(t, filepath.Join(fixture, "names.go"), 9, `var Names = []string{"cross_a_total", "cross_b_total"}`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 7, `var Table = []string{"a_total", "b_total"}`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 17, `for _, n := range Table {`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 21, `prometheus.NewDesc(prefix+n`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 23, `for name := range map[string]string{"map_one"`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 26, `for name, help := range map[string]string{"kv_one"`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 29, `for _, n := range Names {`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 32, `for _, n := range twice {`)

	result, err := goext.New().Extract(extractOptions(fixture, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil: every table in this fixture is a literal", err)
	}
	got := map[string]registry.Descriptor{}
	for _, d := range result.Descriptors {
		got[d.Name] = d
	}
	if len(result.Descriptors) != len(got) {
		t.Fatalf("descriptors = %d, distinct names = %d: a family is one row however many loops build it", len(result.Descriptors), len(got))
	}
	// two table elements, two prefixed ones, two map keys, two key:value keys, two
	// from another file, and one duplicate.
	if len(got) != 11 {
		t.Fatalf("descriptors = %v, want 11", namesOf(got))
	}
	return got
}

// TestExtractResolvesNamesRangedOverALiteralSlice is the case that made the
// extractor refuse six of go-mm-driver's declarations: a loop over a
// package-level table of literal names is one construction and one family per
// element, each with the construction site as its producer.
func TestExtractResolvesNamesRangedOverALiteralSlice(t *testing.T) {
	got := rangedDescriptors(t)
	for _, name := range []string{"a_total", "b_total"} {
		d, ok := got[name]
		if !ok {
			t.Fatalf("descriptors = %v, want %s from the table", namesOf(got), name)
		}
		if d.Producer != "metrics.go:18" {
			t.Fatalf("%s producer = %q, want metrics.go:18 (the NewDesc line)", name, d.Producer)
		}
	}
	// The duplicate element is one family, not two rows: the loop is one
	// construction and the name is the identity of a family.
	if d, ok := got["once_total"]; !ok {
		t.Fatalf("descriptors = %v, want once_total once", namesOf(got))
	} else if d.Producer != "metrics.go:33" {
		t.Fatalf("once_total producer = %q, want metrics.go:33", d.Producer)
	}
}

// TestExtractResolvesNamesBuiltFromALiteralPrefix covers the shape go-mm-driver's
// signals package uses: a literal prefix concatenated with a table element is the
// same evidence as a literal name, and the family carries the prefix.
func TestExtractResolvesNamesBuiltFromALiteralPrefix(t *testing.T) {
	got := rangedDescriptors(t)
	for _, name := range []string{"lit_a_total", "lit_b_total"} {
		if _, ok := got[name]; !ok {
			t.Fatalf("descriptors = %v, want %s from the prefix plus the table", namesOf(got), name)
		}
	}
}

// TestExtractResolvesNamesRangedOverALiteralMap covers a map literal: every
// literal key is one family, whether the loop reads the key alone or the key
// beside a value paul does not need to read.
func TestExtractResolvesNamesRangedOverALiteralMap(t *testing.T) {
	got := rangedDescriptors(t)
	want := map[string]string{
		"map_one": "metrics.go:24",
		"map_two": "metrics.go:24",
		"kv_one":  "metrics.go:27",
		"kv_two":  "metrics.go:27",
	}
	for name, producer := range want {
		d, ok := got[name]
		if !ok {
			t.Fatalf("descriptors = %v, want %s from a map literal key", namesOf(got), name)
		}
		if d.Producer != producer {
			t.Fatalf("%s producer = %q, want %q", name, d.Producer, producer)
		}
	}
}

// TestExtractResolvesNamesRangedOverATableInAnotherFileOfThePackage mirrors the
// const behaviour: the table is a property of the package, and the file that
// ranges over it is not the file that declares it.
func TestExtractResolvesNamesRangedOverATableInAnotherFileOfThePackage(t *testing.T) {
	got := rangedDescriptors(t)
	for _, name := range []string{"cross_a_total", "cross_b_total"} {
		d, ok := got[name]
		if !ok {
			t.Fatalf("descriptors = %v, want %s from the table in names.go", namesOf(got), name)
		}
		if d.Producer != "metrics.go:30" {
			t.Fatalf("%s producer = %q, want metrics.go:30 (the loop lives in metrics.go)", name, d.Producer)
		}
	}
}

// TestExtractRefusesNamesRangedOverTablesItCannotRead is the other half of
// following a literal: where the facts are not in the file, the declaration is
// still an error naming its file and line, and nothing is written. Each of these
// four shapes is one step past a literal — a call, a computed element, an append,
// a parameter — and each must refuse rather than guess.
func TestExtractRefusesNamesRangedOverTablesItCannotRead(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "ranged-dynamic")
	mustLine(t, filepath.Join(fixture, "metrics.go"), 11, `var built = buildNames()`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 16, `var partly = []string{"part_a_total", buildName()}`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 28, `appended = append(appended, "app_b_total")`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 48, `func fromParameter(shared []string)`)

	_, err := goext.New().Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for four tables paul cannot read")
	}
	var unresolved *goext.UnresolvedError
	if !errors.As(err, &unresolved) {
		t.Fatalf("Extract() error = %v, want an *UnresolvedError", err)
	}
	wantPositions := []string{"metrics.go:34", "metrics.go:37", "metrics.go:40", "metrics.go:51"}
	if len(unresolved.Items) != len(wantPositions) {
		t.Fatalf("unresolved = %+v, want exactly four items", unresolved.Items)
	}
	for i, want := range wantPositions {
		if unresolved.Items[i].Position != want {
			t.Fatalf("unresolved[%d] = %+v, want %s", i, unresolved.Items[i], want)
		}
		if !strings.Contains(unresolved.Items[i].Detail, "not a static string") {
			t.Fatalf("unresolved[%d] detail = %q, want it to say the name is not static", i, unresolved.Items[i].Detail)
		}
	}
	if text := err.Error(); !strings.Contains(text, "will not guess") {
		t.Fatalf("Extract() error = %q, want the refusal to say it will not guess", text)
	}
}

// namesOf lists the family names of a fixture run, for a failure message that says
// what paul did build beside what the test expected.
func namesOf(descriptors map[string]registry.Descriptor) []string {
	names := make([]string, 0, len(descriptors))
	for name := range descriptors {
		names = append(names, name)
	}
	return names
}

// labelDescriptors extracts one label-list fixture and returns its rows by name.
// A family is one row, so a fixture where one name arrived twice fails here rather
// than being averaged away by the map.
func labelDescriptors(t *testing.T, fixture string) map[string]registry.Descriptor {
	t.Helper()
	root := filepath.Join(repoRoot(t), "testdata", fixture)
	result, err := goext.New().Extract(extractOptions(root, nil))
	if err != nil {
		t.Fatalf("Extract(%s) error = %v, want nil: every label list in this fixture is a literal paul can read", fixture, err)
	}
	got := map[string]registry.Descriptor{}
	for _, d := range result.Descriptors {
		got[d.Name] = d
	}
	if len(got) != len(result.Descriptors) {
		t.Fatalf("descriptors = %d, distinct names = %d: a family is one row", len(result.Descriptors), len(got))
	}
	return got
}

// TestExtractResolvesLabelsHeldInALiteralVariable is the case that made paul
// refuse 35 declarations in go-mm-driver: a label list held in a variable whose
// one write is a literal slice is the list the process registers, and the row's
// producer is still the NewDesc line rather than the variable's.
func TestExtractResolvesLabelsHeldInALiteralVariable(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "labels")
	mustLine(t, filepath.Join(fixture, "metrics.go"), 14, `lbl := []string{"symbol", "venue"}`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 15, `var side = []string{"symbol", "side"}`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 18, `NewDesc("label_local_total"`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 19, `NewDesc("label_var_total"`)

	got := labelDescriptors(t, "labels")
	want := map[string]struct {
		labels   []string
		producer string
	}{
		// A local written once, with `:=`.
		"label_local_total": {labels: []string{"symbol", "venue"}, producer: "metrics.go:18"},
		// A local declared with var.
		"label_var_total": {labels: []string{"symbol", "side"}, producer: "metrics.go:19"},
		// A package-level list declared in another file of the package.
		"label_shared_total": {labels: []string{"venue", "stream"}, producer: "metrics.go:20"},
		// The same local list spread with an ellipsis.
		"label_spread_total": {labels: []string{"symbol", "venue"}, producer: "metrics.go:21"},
		// A NewCounterVec-style constructor reads its list the same way.
		"label_vec_total": {labels: []string{"venue", "stream"}, producer: "metrics.go:27"},
	}
	if len(got) != len(want) {
		t.Fatalf("descriptors = %v, want %d rows", namesOf(got), len(want))
	}
	for name, expected := range want {
		d, ok := got[name]
		if !ok {
			t.Fatalf("descriptors = %v, want %s", namesOf(got), name)
		}
		if joined, wantJoined := strings.Join(d.Labels, ","), strings.Join(expected.labels, ","); joined != wantJoined {
			t.Fatalf("%s labels = %v, want %v (source order)", name, d.Labels, expected.labels)
		}
		if d.Producer != expected.producer {
			t.Fatalf("%s producer = %q, want %q (the NewDesc line, not the variable's)", name, d.Producer, expected.producer)
		}
	}
}

// TestExtractResolvesAPackageLevelLabelListFromAnotherFile pins the cross-file
// half on its own: the list is declared in names.go and used in metrics.go, and
// the row's producer is the declaration that uses it.
func TestExtractResolvesAPackageLevelLabelListFromAnotherFile(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "labels")
	mustLine(t, filepath.Join(fixture, "names.go"), 7, `var sharedLabels = []string{"venue", "stream"}`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 20, `NewDesc("label_shared_total"`)

	d, ok := labelDescriptors(t, "labels")["label_shared_total"]
	if !ok {
		t.Fatal("label_shared_total = missing, want the row whose list lives in names.go")
	}
	if joined := strings.Join(d.Labels, ","); joined != "venue,stream" {
		t.Fatalf("label_shared_total labels = %q, want \"venue,stream\"", joined)
	}
	if d.Producer != "metrics.go:20" {
		t.Fatalf("label_shared_total producer = %q, want metrics.go:20", d.Producer)
	}
}

// TestExtractResolvesLabelsPassedVariadically covers the spread form: the label
// list argument is the same variable, written with an ellipsis, and the labels are
// the ones it holds.
func TestExtractResolvesLabelsPassedVariadically(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "labels")
	mustLine(t, filepath.Join(fixture, "metrics.go"), 21, `lbl...)`)

	d, ok := labelDescriptors(t, "labels")["label_spread_total"]
	if !ok {
		t.Fatal("label_spread_total = missing, want the row whose list is spread with an ellipsis")
	}
	if joined := strings.Join(d.Labels, ","); joined != "symbol,venue" {
		t.Fatalf("label_spread_total labels = %q, want \"symbol,venue\"", joined)
	}
	if d.Producer != "metrics.go:21" {
		t.Fatalf("label_spread_total producer = %q, want metrics.go:21", d.Producer)
	}
}

// TestExtractRefusesLabelListsItCannotRead is the other half of following a
// literal: five shapes are one step past one — a slice built by append, a list
// reassigned after the use, a package literal appended to, a package var built by
// a call, and a parameter — and each refuses with its file:line instead of being
// guessed.
func TestExtractRefusesLabelListsItCannotRead(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "labels-dynamic")
	mustLine(t, filepath.Join(fixture, "metrics.go"), 22, `appended := append([]string{"symbol"}, "side")`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 30, `reassigned = append(reassigned, "kind")`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 37, `func fromParameter(labels []string)`)

	_, err := goext.New().Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for five label lists paul cannot read")
	}
	var unresolved *goext.UnresolvedError
	if !errors.As(err, &unresolved) {
		t.Fatalf("Extract() error = %v, want an *UnresolvedError", err)
	}
	want := []struct{ position, expr string }{
		{"metrics.go:25", "appended"},
		{"metrics.go:26", "reassigned"},
		{"metrics.go:27", "grown"},
		{"metrics.go:28", "built"},
		{"metrics.go:39", "labels"},
	}
	if len(unresolved.Items) != len(want) {
		t.Fatalf("unresolved = %+v, want exactly %d items", unresolved.Items, len(want))
	}
	for i, expected := range want {
		item := unresolved.Items[i]
		if item.Position != expected.position {
			t.Fatalf("unresolved[%d] = %+v, want %s", i, item, expected.position)
		}
		if item.Expr != expected.expr {
			t.Fatalf("unresolved[%d] expr = %q, want %q", i, item.Expr, expected.expr)
		}
		if !strings.Contains(item.Detail, "the label list is a variable, so its labels cannot be read") {
			t.Fatalf("unresolved[%d] detail = %q, want the label-list refusal", i, item.Detail)
		}
	}
}

// TestExtractRefusesADuplicateLabel covers the list that names one label twice: a
// descriptor with a repeated variable label cannot register, so the error names
// the label, whether it was written in the literal or read from the variable.
func TestExtractRefusesADuplicateLabel(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", "labels-duplicate")
	mustLine(t, filepath.Join(fixture, "metrics.go"), 11, `var repeated = []string{"venue", "symbol", "venue"}`)

	_, err := goext.New().Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for two lists naming a label twice")
	}
	var unresolved *goext.UnresolvedError
	if !errors.As(err, &unresolved) {
		t.Fatalf("Extract() error = %v, want an *UnresolvedError", err)
	}
	if len(unresolved.Items) != 2 {
		t.Fatalf("unresolved = %+v, want the literal and the variable", unresolved.Items)
	}
	wantPositions := []string{"metrics.go:13", "metrics.go:15"}
	for i, item := range unresolved.Items {
		if item.Position != wantPositions[i] {
			t.Fatalf("unresolved[%d] = %+v, want %s", i, item, wantPositions[i])
		}
		if !strings.Contains(item.Detail, `"venue"`) || !strings.Contains(item.Detail, "twice") {
			t.Fatalf("unresolved[%d] detail = %q, want it to name the label and say it repeats", i, item.Detail)
		}
	}
}

// dynamicLabelsFixture is the tree whose one NewDesc takes a runtime name AND a
// runtime label list: paul can read neither, so an entry has to state both or say
// that the evidence does.
const dynamicLabelsFixture = "dynamic-labels"

// dynamicLabelsLine is the line every entry for that fixture points at, asserted
// below so a fixture edit cannot turn these tests into a tautology.
const dynamicLabelsLine = 26

// dynamicLabelEntries is the allowlist an operator writes for the fixture: one
// family states its set, one defers to the evidence, and one defers with nothing
// written down for it yet.
func dynamicLabelEntries() []registry.DynamicName {
	return []registry.DynamicName{
		{
			File:   "metrics.go",
			Line:   dynamicLabelsLine,
			Family: "dynl_spread_bps",
			Labels: registry.DynamicLabels{Set: true, Names: []string{"venue", "symbol"}},
			Why:    "the profile supplies the name and the label names",
		},
		{
			File:   "metrics.go",
			Line:   dynamicLabelsLine,
			Family: "dynl_edge_bps",
			Labels: registry.DynamicLabels{Set: true, Dynamic: true},
			Why:    "the profile appends its own label names",
		},
	}
}

// TestExtractRefusesARunTimeLabelListWithoutAnEntry is the unchanged half at the new
// fixture: with no entry the run refuses and names the exact file:line, because a
// row that goes missing silently is the failure paul exists to prevent.
func TestExtractRefusesARunTimeLabelListWithoutAnEntry(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicLabelsFixture)
	mustLine(t, filepath.Join(fixture, "metrics.go"), dynamicLabelsLine, `prometheus.NewDesc(p.name, "Profile series.", p.labels, nil)`)

	_, err := goext.New().Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for a name paul cannot read")
	}
	var unresolved *goext.UnresolvedError
	if !errors.As(err, &unresolved) {
		t.Fatalf("Extract() error = %v, want an *UnresolvedError", err)
	}
	if len(unresolved.Items) != 1 {
		t.Fatalf("unresolved = %+v, want exactly the one declaration", unresolved.Items)
	}
	item := unresolved.Items[0]
	wantPosition := fmt.Sprintf("metrics.go:%d", dynamicLabelsLine)
	if item.Position != wantPosition {
		t.Fatalf("unresolved[0] position = %q, want %q", item.Position, wantPosition)
	}
	if !strings.Contains(item.Detail, "name") || !strings.Contains(item.Expr, "p.name") {
		t.Fatalf("unresolved[0] = %+v, want the name and the expression as written", item)
	}
	if !strings.Contains(err.Error(), "naming.dynamic_names") {
		t.Fatalf("Extract() error = %q, want the fix to name the allowlist", err)
	}
}

// TestExtractTakesTheAuthoredLabelList is the explicit half of the field: the entry
// states the set, so it stands in for a literal paul could not read, in the order
// the author wrote it.
func TestExtractTakesTheAuthoredLabelList(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicLabelsFixture)

	result, err := goext.New().WithDynamicNames(dynamicLabelEntries()).Extract(extractOptions(fixture, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil with the position listed", err)
	}
	got := map[string]registry.Descriptor{}
	for _, d := range result.Descriptors {
		got[d.Name] = d
	}
	want := map[string]registry.Descriptor{
		// The authored list, in the authored order: a set has no order of its own,
		// so paul keeps the one the human wrote instead of sorting it away.
		"dynl_spread_bps": {
			Type:     "untyped",
			Labels:   []string{"venue", "symbol"},
			Producer: "hand:metrics.go:26",
		},
		// `labels: dynamic`: no labels from source at all. The row is not written
		// with a set the author never stated.
		"dynl_edge_bps": {
			Type:     "untyped",
			Labels:   nil,
			Producer: "hand:metrics.go:26",
		},
	}
	if len(result.Descriptors) != len(want) {
		t.Fatalf("descriptors = %+v, want %d", result.Descriptors, len(want))
	}
	for name, wantDescriptor := range want {
		d, ok := got[name]
		if !ok {
			t.Fatalf("no descriptor for %q (got %+v)", name, result.Descriptors)
		}
		if d.Producer != wantDescriptor.Producer {
			t.Fatalf("%s producer = %q, want %q", name, d.Producer, wantDescriptor.Producer)
		}
		if strings.Join(d.Labels, ",") != strings.Join(wantDescriptor.Labels, ",") {
			t.Fatalf("%s labels = %v, want %v", name, d.Labels, wantDescriptor.Labels)
		}
	}
	// The deferred family is still a hand-resolved row: a reader of the committed
	// registry can tell it from a name paul parsed, whatever the labels say.
	if !registry.IsHandProducer(got["dynl_edge_bps"].Producer) {
		t.Fatalf("dynl_edge_bps producer = %q, want the hand: prefix kept", got["dynl_edge_bps"].Producer)
	}
}

// TestExtractStillRefusesALabelListAnEntryDidNotState is the rule that keeps an
// entry honest: at the same construction, a family whose entry states no labels is
// not excused from the label list. The exemption is per fact, not per position.
func TestExtractStillRefusesALabelListAnEntryDidNotState(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicLabelsFixture)
	entries := []registry.DynamicName{
		{File: "metrics.go", Line: dynamicLabelsLine, Family: "dynl_spread_bps", Why: "only the name is vouched for"},
	}

	_, err := goext.New().WithDynamicNames(entries).Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for the label list no entry stated")
	}
	var unresolved *goext.UnresolvedError
	if !errors.As(err, &unresolved) {
		t.Fatalf("Extract() error = %v, want an *UnresolvedError", err)
	}
	want := "the label list is an expression paul cannot read"
	if len(unresolved.Items) != 1 || !strings.Contains(unresolved.Items[0].Detail, want) {
		t.Fatalf("unresolved = %+v, want one item that says %q", unresolved.Items, want)
	}
}

// familyDynamicFixture is the tree whose NewDesc builds its family names from the
// profile, so a `family: dynamic` entry is the only thing that can catalogue it.
const familyDynamicFixture = "family-dynamic"

// familyDynamicLine is the NewDesc line the entry points at, asserted in each test
// below so a fixture edit cannot turn this into a tautology.
const familyDynamicLine = 31

func familyDynamicEntries() []registry.DynamicName {
	return []registry.DynamicName{{
		File:   "metrics.go",
		Line:   familyDynamicLine,
		Family: registry.FamilyDynamic,
		Why:    "the profile supplies the family name at run time",
	}}
}

// TestExtractDefersTheFamilySetToTheEvidence is the extractor half of `family:
// dynamic`: the site contributes no family and no row, it contributes a site the
// merge can attribute evidence to, and the static declaration beside it is
// untouched.
func TestExtractDefersTheFamilySetToTheEvidence(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", familyDynamicFixture)
	mustLine(t, filepath.Join(fixture, "metrics.go"), familyDynamicLine, `prometheus.NewDesc(p.name, "Profile series.", p.labels, nil)`)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 12, `prometheus.NewCounter(`)

	result, err := goext.New().WithDynamicNames(familyDynamicEntries()).Extract(extractOptions(fixture, nil))
	if err != nil {
		t.Fatalf("Extract() error = %v, want nil with the position deferred", err)
	}

	var families, sites int
	for _, d := range result.Descriptors {
		if d.Deferred {
			sites++
			if d.Name != "" {
				t.Fatalf("deferred site = %+v, want no family: a site names nothing, so merge cannot mistake it for a row", d)
			}
			if d.Producer != "metrics.go:31" {
				t.Fatalf("deferred site producer = %q, want metrics.go:31 (the line the entry names)", d.Producer)
			}
			if d.Type != "untyped" {
				t.Fatalf("deferred site type = %q, want untyped (NewDesc declares none)", d.Type)
			}
			if d.ProducerGroup != "familydynamic" {
				t.Fatalf("deferred site group = %q, want familydynamic", d.ProducerGroup)
			}
			// The hand: prefix marks a name a human vouched for. A deferred site
			// names none, so it must not wear it before the evidence does.
			if registry.IsHandProducer(d.Producer) {
				t.Fatalf("deferred site producer = %q, want no hand: prefix", d.Producer)
			}
			continue
		}
		families++
		if d.Name != "fdyn_latched_total" || d.Producer != "metrics.go:12" {
			t.Fatalf("descriptor = %+v, want the one static declaration untouched", d)
		}
	}
	if families != 1 || sites != 1 {
		t.Fatalf("descriptors = %+v, want one family and one deferred site", result.Descriptors)
	}
}

// TestExtractRefusesADeferredEntryBesideANamedOne covers the one contradiction an
// operator can write at a single position: the site defers its families and names
// one too. Paul refuses rather than reading it as "this name, plus whatever the
// evidence says".
func TestExtractRefusesADeferredEntryBesideANamedOne(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", familyDynamicFixture)
	entries := append(familyDynamicEntries(), registry.DynamicName{
		File:   "metrics.go",
		Line:   familyDynamicLine,
		Family: "fdyn_edge_bps",
		Why:    "and this one is named",
	})

	_, err := goext.New().WithDynamicNames(entries).Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for a site that names a family and defers the rest")
	}
	var problem *goext.DynamicNameError
	if !errors.As(err, &problem) {
		t.Fatalf("Extract() error = %v, want a *DynamicNameError", err)
	}
	if len(problem.Items) != 1 {
		t.Fatalf("problems = %+v, want exactly the contradictory position", problem.Items)
	}
	for _, want := range []string{"metrics.go:31 (dynamic)", "never both"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Extract() error = %q, want it to contain %q", err, want)
		}
	}
}

// TestExtractRefusesADeferredEntryAtAStaticPosition is the anti-rot rule applied to
// a deferred entry: a name paul can read is never deferred, so an entry pointing at
// one is an exemption for code that does not exist.
func TestExtractRefusesADeferredEntryAtAStaticPosition(t *testing.T) {
	fixture := filepath.Join(repoRoot(t), "testdata", dynamicFixture)
	mustLine(t, filepath.Join(fixture, "metrics.go"), 17, `Name:      "requests_total"`)

	entries := append(handNames(), registry.DynamicName{
		File:   "metrics.go",
		Line:   17,
		Family: registry.FamilyDynamic,
		Why:    "points at a name paul can read, so nothing is deferred here",
	})
	_, err := goext.New().WithDynamicNames(entries).Extract(extractOptions(fixture, nil))
	if err == nil {
		t.Fatal("Extract() error = nil, want a refusal for a deferred entry at a static position")
	}
	var problem *goext.DynamicNameError
	if !errors.As(err, &problem) {
		t.Fatalf("Extract() error = %v, want a *DynamicNameError", err)
	}
	if len(problem.Items) != 1 {
		t.Fatalf("problems = %+v, want exactly the entry that points at a static name", problem.Items)
	}
	for _, want := range []string{"metrics.go:17 (dynamic)", "the position holds no name paul could not read"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("Extract() error = %q, want it to contain %q", err, want)
		}
	}
}
