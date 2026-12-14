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
