// Package goext reads Go source for Prometheus metric declarations.
//
// It uses the standard library's parser and ast only: no go/types, no go list,
// no new module dependency. A name it cannot resolve statically is an error and
// not a warning — an unresolved name is a row that goes missing, and a missing
// row is indistinguishable from a clean tree, which is the failure paul exists to
// prevent.
package goext

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/extract"
	"github.com/algoboy-kevin/go-paul/internal/extract/exposition"
	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// prometheusImport is the package whose constructors declare a metric family. Any
// other package's NewGaugeVec is somebody else's type and is not paul's business.
const prometheusImport = "github.com/prometheus/client_golang/prometheus"

// Extractor reads Go source for declarations and the exposition for existence.
type Extractor struct {
	// dynamic is the authored naming.dynamic_names allowlist this extractor
	// honours, carried on the value rather than in package state: two runs in one
	// process must not see each other's exemptions, and a package-level variable
	// would make a test order a change of meaning.
	dynamic []registry.DynamicName
}

// New returns the Go extractor.
func New() Extractor { return Extractor{} }

// WithDynamicNames returns a copy of the extractor that honours an authored
// naming.dynamic_names allowlist. The slice is copied: the caller's policy is not
// aliased, so a later edit to it cannot change a run already under way.
//
// The method returns extract.Extractor rather than goext.Extractor so the
// language-agnostic command can reach it through an interface it declares itself:
// `gen` names no language beyond the registered catalogue (R5).
func (e Extractor) WithDynamicNames(names []registry.DynamicName) extract.Extractor {
	e.dynamic = append([]registry.DynamicName(nil), names...)
	return e
}

// Lang is the --lang value that selects this extractor.
func (Extractor) Lang() string { return "go" }

// ReadsSource is true: this extractor sees every declared family, so a family
// missing from the exposition can honestly be called absent.
func (Extractor) ReadsSource() bool { return true }

// Extract reads the source tree for declarations and the exposition for
// existence. Existence is never inferred from a declaration: a descriptor found
// in source grants nothing (R4.2).
func (e Extractor) Extract(opts extract.Options) (extract.Result, error) {
	root := opts.Root
	if root == "" {
		root = "."
	}
	files, err := sourceFiles(root)
	if err != nil {
		return extract.Result{}, err
	}
	descriptors, err := scan(root, files, e.dynamic)
	if err != nil {
		return extract.Result{}, err
	}

	families, err := exposition.Parse(opts.Exposition)
	if err != nil {
		return extract.Result{}, fmt.Errorf("go: %s: %w", opts.ExpositionPath, err)
	}
	result := extract.Result{Descriptors: descriptors, Observations: make([]registry.Observation, 0, len(families))}
	for _, f := range families {
		result.Observations = append(result.Observations, registry.Observation{
			Store:  registry.StorePrometheus,
			Family: f.Name,
			// An exposition is a set of series: that is the shape this evidence
			// implies, and a row authored with another shape disagrees with it.
			Shape:  registry.ShapeSeries,
			Type:   f.Type,
			Unit:   f.Unit,
			Labels: f.Labels,
			Series: f.Series,
		})
	}
	return result, nil
}

// Unresolved is one declaration whose metric name could not be worked out
// statically.
type Unresolved struct {
	Position string // file:line, relative to the tree that was read
	Detail   string // what paul could not resolve
	Expr     string // the expression as written, for a fix without a search
}

// UnresolvedError lists every unresolved declaration in one run. gen exits
// non-zero on it: skipping a family would make a missing row look like a clean
// tree.
type UnresolvedError struct {
	Items []Unresolved
}

func (e *UnresolvedError) Error() string {
	lines := make([]string, 0, len(e.Items))
	for _, item := range e.Items {
		line := item.Position + ": " + item.Detail
		if item.Expr != "" {
			line += ": " + item.Expr
		}
		lines = append(lines, line)
	}
	return fmt.Sprintf("%d metric declaration(s) could not be resolved statically, so paul will not guess a name:\n  %s\nfix: write the name as a literal or a package const, or list this exact file:line under naming.dynamic_names in .paul/rules.yaml with the family it builds — a hand-declared name is the path that makes the run proceed, and the row it writes says so",
		len(e.Items), strings.Join(lines, "\n  "))
}

// DynamicNameProblem is one naming.dynamic_names entry this run could not use:
// an entry whose position holds no name paul could not read (the code moved, the
// name became static, or the entry is a typo), or one whose declared family
// disagrees with the declaration it points at.
type DynamicNameProblem struct {
	Position string // file:line the entry points at
	Family   string // the family the entry declares
	Reason   string // why paul could not use it
}

// DynamicNameError lists every allowlist entry paul could not use. gen exits
// non-zero on it: an exemption that outlives its code is a comment nobody can
// review, and a comment is not a reason to catalogue a name paul did not read.
type DynamicNameError struct {
	Items []DynamicNameProblem
}

func (e *DynamicNameError) Error() string {
	lines := make([]string, 0, len(e.Items))
	for _, item := range e.Items {
		lines = append(lines, fmt.Sprintf("%s (%s): %s", item.Position, item.Family, item.Reason))
	}
	return fmt.Sprintf("%d naming.dynamic_names entr(y/ies) could not be used:\n  %s\nfix: remove the entry, or repoint it at the construction that builds the name; an allowlist entry must match the code it vouches for on every run, or it is an exemption nobody can justify",
		len(e.Items), strings.Join(lines, "\n  "))
}

// allowlist is the authored naming.dynamic_names exemptions of one run resolved to
// positions: which ones the scan used, and which ones the source no longer has.
//
// It is per-run state passed down the scan, never package state (AGENTS.md): the
// same process generates two projects in one test run, and exemption of one must
// not leak into the other.
type allowlist struct {
	entries []registry.DynamicName
	byPos   map[string][]int
	used    map[int]bool
	inTree  map[string]bool
	invalid []DynamicNameProblem
}

// newAllowlist indexes the entries by position and remembers which files the scan
// actually read, so a stale entry can say whether its file is gone or its line is.
func newAllowlist(entries []registry.DynamicName, root string, files []string) *allowlist {
	a := &allowlist{
		entries: entries,
		byPos:   make(map[string][]int, len(entries)),
		used:    make(map[int]bool, len(entries)),
		inTree:  make(map[string]bool, len(files)),
	}
	for i, entry := range entries {
		a.byPos[entry.Position()] = append(a.byPos[entry.Position()], i)
	}
	for _, path := range files {
		rel := path
		if r, err := filepath.Rel(root, path); err == nil {
			rel = r
		}
		a.inTree[filepath.ToSlash(rel)] = true
	}
	return a
}

// lookup returns the entries a human wrote for one position and marks them used.
// More than one entry at a position is legal: a loop over a table of names builds
// several families at one construction, and each name is one row.
func (a *allowlist) lookup(position string) ([]registry.DynamicName, bool) {
	if a == nil {
		return nil, false
	}
	indexes, listed := a.byPos[position]
	if !listed || len(indexes) == 0 {
		return nil, false
	}
	out := make([]registry.DynamicName, 0, len(indexes))
	for _, i := range indexes {
		a.used[i] = true
		out = append(out, a.entries[i])
	}
	return out, true
}

// refuse records an entry that matched a position but could not be used.
func (a *allowlist) refuse(problem DynamicNameProblem) {
	a.invalid = append(a.invalid, problem)
}

// problems reports every entry this run could not use: the ones refused at a
// position they did match, and the ones no position matched at all.
func (a *allowlist) problems() []DynamicNameProblem {
	out := append([]DynamicNameProblem(nil), a.invalid...)
	for i, entry := range a.entries {
		if a.used[i] {
			continue
		}
		reason := "the position holds no name paul could not read: the declaration moved, the name became static, or the entry is a typo"
		if !a.inTree[entry.File] {
			reason = "the file is not in the source tree paul read (testdata/, vendor/ and _test.go are never read), so the entry points at code this run cannot see"
		}
		out = append(out, DynamicNameProblem{Position: entry.Position(), Family: entry.Family, Reason: reason})
	}
	return out
}

// declaration is one metric family found in source.
type declaration struct {
	name     string
	typ      string
	unit     string
	labels   []string
	producer string
	group    string
}

// producerGroup names the component that declares a data point: the declaring
// package's directory relative to the tree that was read, or the package's own
// name when the file sits at the root of that tree. It is what R3.2 compares to
// notice a public promise living inside a component that also holds an
// experiment, so it has to be the same string for every family one package
// declares and different for another package with the same file:line shape.
func producerGroup(root, path string, file *ast.File) string {
	rel, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil {
		// Two roots that share no prefix: an empty group is honest, and a
		// guessed one would put two components in one group.
		return ""
	}
	group := filepath.ToSlash(rel)
	if group == "." || group == "" {
		return file.Name.Name
	}
	return group
}

// sourceFiles lists the Go files of the tree. It skips hidden directories,
// vendor, testdata and _test.go: a fixture or a test must not become a row in the
// service's contract.
func sourceFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path == root {
				return nil
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" || name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("go: read %s: %w (is --root the tree that declares the metrics?)", root, err)
	}
	sort.Strings(files)
	return files, nil
}

// scan parses the tree and returns one descriptor per declared family.
func scan(root string, files []string, dynamic []registry.DynamicName) ([]registry.Descriptor, error) {
	allow := newAllowlist(dynamic, root, files)
	fset := token.NewFileSet()
	type parsedFile struct {
		path string
		dir  string
		file *ast.File
	}
	parsed := make([]parsedFile, 0, len(files))
	constsByDir := map[string]map[string]string{}
	varsByDir := map[string]*literalValues{}

	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("go: parse %s: %w", path, err)
		}
		dir := filepath.Dir(path)
		if constsByDir[dir] == nil {
			constsByDir[dir] = map[string]string{}
		}
		if varsByDir[dir] == nil {
			varsByDir[dir] = newLiteralValues()
		}
		collectConsts(constsByDir[dir], file)
		parsed = append(parsed, parsedFile{path: path, dir: dir, file: file})
	}

	// The package's literal var initialisers are read after every const in the
	// package is known, because a slice of consts is a slice paul can read, and
	// they are re-read for writes afterwards: a var something assigns to or
	// appends to is not the literal it was declared as.
	for _, pf := range parsed {
		collectRangeVars(varsByDir[pf.dir], pf.file, constsByDir[pf.dir])
	}
	for _, pf := range parsed {
		collectRangeVarWrites(varsByDir[pf.dir], pf.file)
	}

	declared := map[string]declaration{}
	var unresolved []Unresolved
	var sites []registry.Descriptor
	for _, pf := range parsed {
		aliases := prometheusAliases(pf.file)
		if len(aliases) == 0 {
			continue
		}
		s := &scanner{
			root:     root,
			path:     pf.path,
			file:     pf.file,
			fset:     fset,
			consts:   constsByDir[pf.dir],
			vars:     varsByDir[pf.dir],
			promPkgs: aliases,
			group:    producerGroup(root, pf.path, pf.file),
			dynamic:  allow,
		}
		s.walk(&declared)
		unresolved = append(unresolved, s.unresolved...)
		sites = append(sites, s.sites...)
	}

	if len(unresolved) > 0 {
		sort.Slice(unresolved, func(i, j int) bool { return unresolved[i].Position < unresolved[j].Position })
		return nil, &UnresolvedError{Items: unresolved}
	}
	// A listed entry no longer matched by the source is an error and not a silent
	// pass: the point of counting exemptions is that every one of them is a claim
	// somebody made about today's code (S1).
	if problems := allow.problems(); len(problems) > 0 {
		return nil, &DynamicNameError{Items: problems}
	}

	out := make([]registry.Descriptor, 0, len(declared))
	for _, d := range declared {
		out = append(out, registry.Descriptor{
			Store:         registry.StorePrometheus,
			Name:          d.name,
			Type:          d.typ,
			Unit:          d.unit,
			Labels:        d.labels,
			Producer:      d.producer,
			ProducerGroup: d.group,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	// The deferred sites come last: they carry no family name, so ordering them
	// among the families would put an empty name first and read as a family paul
	// could not name. Their order is the position, so two runs agree.
	sort.Slice(sites, func(i, j int) bool { return sites[i].Producer < sites[j].Producer })
	out = append(out, sites...)
	return out, nil
}

// scanner reads one file.
type scanner struct {
	root       string
	path       string
	file       *ast.File
	fset       *token.FileSet
	consts     map[string]string
	vars       *literalValues
	promPkgs   map[string]bool
	group      string
	dynamic    *allowlist
	unresolved []Unresolved
	// sites are the naming.dynamic_names entries of this file that deferred their
	// family names to the evidence: the scan hands them to the merge, which is the
	// only place that can name them.
	sites []registry.Descriptor
	// ranges are this file's loop bodies with the bindings each one gives, and
	// scope is what they bind at the construction being read. Both are per-run
	// state passed down the scan, never package state.
	ranges []rangeScope
	scope  map[string]binding
	// funcs are this file's function bodies, so a label-list variable is read
	// inside the one function that holds its literal.
	funcs []funcScope
}

func (s *scanner) walk(declared *map[string]declaration) {
	s.ranges = s.rangeScopes()
	s.funcs = s.funcScopes()
	ast.Inspect(s.file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := selector.X.(*ast.Ident)
		if !ok || !s.promPkgs[pkg.Name] {
			return true
		}
		name := selector.Sel.Name
		switch {
		case name == "NewDesc":
			s.newDesc(call, declared)
		case strings.HasPrefix(name, "New"):
			s.newMetric(call, strings.TrimPrefix(name, "New"), declared)
		}
		return true
	})
}

// newMetric handles prometheus.NewCounter, NewGaugeVec, NewHistogramVec and their
// siblings.
func (s *scanner) newMetric(call *ast.CallExpr, kind string, declared *map[string]declaration) {
	base, isVec := strings.CutSuffix(kind, "Vec")
	typ := strings.ToLower(base)
	switch typ {
	case "counter", "gauge", "histogram", "summary":
	default:
		return // not a metric constructor
	}
	s.scope = s.bindingsAt(call.Pos())
	if len(call.Args) == 0 {
		s.addUnresolved(call, kind+" declares no options")
		return
	}
	opts, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		s.addUnresolved(call.Args[0], kind+" options are not a struct literal, so the metric name cannot be read")
		return
	}
	fields, ok := s.metricFields(opts)
	if !ok {
		return
	}

	sets := make([][]string, len(fields.names))
	if isVec {
		if len(call.Args) < 2 {
			s.addUnresolved(call, kind+" declares no label list")
			return
		}
		sets, ok = s.labelSets(call.Args[1], fields.names)
		if !ok {
			return
		}
	}
	for i, name := range fields.names {
		if name.deferred {
			s.recordDeferred(name.pos, typ, fields.unit)
			continue
		}
		s.record(declared, call.Pos(), name.family, typ, fields.unit, sets[i], fields.hand)
	}
}

// newDesc handles prometheus.NewDesc, the constructor a hand-written collector
// uses inside Describe.
func (s *scanner) newDesc(call *ast.CallExpr, declared *map[string]declaration) {
	if len(call.Args) < 3 {
		s.addUnresolved(call, "NewDesc needs a name, a help string and a variable-label list")
		return
	}
	s.scope = s.bindingsAt(call.Pos())
	names, hand, ok := s.names(call.Args[0], "", "", "the NewDesc name is not a static string")
	if !ok {
		return
	}
	sets, ok := s.labelSets(call.Args[2], names)
	if !ok {
		return
	}
	// A descriptor carries a name but no type. Prometheus's own default for a
	// family without a # TYPE line is untyped, and guessing counter or gauge from
	// the name would be exactly the inference this tool forbids.
	for i, name := range names {
		if name.deferred {
			s.recordDeferred(name.pos, "untyped", "")
			continue
		}
		s.record(declared, call.Pos(), name.family, "untyped", "", sets[i], hand)
	}
}

// declaredName is one metric family a declaration builds, and the allowlist entry
// that named it when paul could not read the name itself.
type declaredName struct {
	family string

	// entry is the naming.dynamic_names entry that named this family, nil when
	// paul read the name from the source. A nil entry means the label set is the
	// one the declaration states, because nothing else has been vouched for.
	entry *registry.DynamicName

	// deferred marks an entry that handed the family names to the evidence
	// (`family: dynamic`): the site names no family, so it contributes no row of
	// its own and only merge can turn the evidence into rows.
	deferred bool

	// pos is the site position of a deferred entry: the expression paul could not
	// read, which is exactly the line the human wrote in the rule set.
	pos token.Pos
}

// names resolves the metric-name expression of one declaration to the families it
// builds.
//
// A static string is one family paul read. An expression paul cannot read is an
// error — unless its exact position is listed under naming.dynamic_names, and then
// the families the human wrote are what this declaration contributes and the rows
// say they were resolved by hand. One position may carry several families: a loop
// over a table of names builds them all at one construction, and paul does not
// guess which iteration runs.
//
// An entry may instead defer the family names to the evidence (`family: dynamic`).
// Then the site contributes a deferred marker and no family: the evidence is the
// only thing that can name a family the code assembles, and a name paul invented
// here is a row nobody could ever prove.
func (s *scanner) names(expr ast.Expr, namespace, subsystem, detail string) (families []declaredName, hand, ok bool) {
	if values, resolved := s.expand(expr); resolved {
		families = make([]declaredName, 0, len(values))
		for _, value := range values {
			families = append(families, declaredName{family: qualify(value, namespace, subsystem)})
		}
		return families, false, true
	}
	position := s.position(expr.Pos())
	entries, listed := s.dynamic.lookup(position)
	if !listed {
		s.addUnresolved(expr, detail)
		return nil, false, false
	}
	// One position either names its families or defers them to the evidence; an
	// entry of each kind at one site is a statement and its negation, so it is
	// refused rather than read as "these names, and also whatever the artefact
	// says".
	for _, entry := range entries {
		if !entry.DefersFamily() {
			continue
		}
		if len(entries) > 1 {
			s.dynamic.refuse(DynamicNameProblem{
				Position: position,
				Family:   registry.FamilyDynamic,
				Reason: fmt.Sprintf("this position lists %d entries and one of them is family: %s: a site either names the family it builds or defers it to the evidence, never both — keep the deferred entry alone",
					len(entries), registry.FamilyDynamic),
			})
			return nil, false, false
		}
		return []declaredName{{deferred: true, pos: expr.Pos()}}, true, true
	}
	// A hand-declared family is the full metric name, used exactly as written:
	// prefixing it with the namespace again would build a family the exposition
	// never shows. So an entry that does not start with the qualifier this
	// declaration really applies is a mistake worth stopping for, not a row to
	// guess about.
	prefix := qualify("", namespace, subsystem)
	for i := range entries {
		entry := &entries[i]
		if prefix != "" && !strings.HasPrefix(entry.Family, prefix) {
			s.dynamic.refuse(DynamicNameProblem{
				Position: position,
				Family:   entry.Family,
				Reason: fmt.Sprintf("the declaration at this position builds %q families (namespace %q, subsystem %q), and a hand-declared family is used exactly as written: write the full name",
					prefix, namespace, subsystem),
			})
			return nil, false, false
		}
		families = append(families, declaredName{family: entry.Family, entry: entry})
	}
	return families, true, true
}

// metricOptions is what one options struct literal says about a declaration.
type metricOptions struct {
	names     []declaredName
	hand      bool
	namespace string
	subsystem string
	unit      string
}

// metricFields reads Name, Namespace, Subsystem and Unit out of an options struct
// literal. The Name is resolved after the loop, because a hand-declared family is
// the full name and has to be checked against the namespace and subsystem the same
// literal declares, wherever they appear in it.
func (s *scanner) metricFields(opts *ast.CompositeLit) (metricOptions, bool) {
	var out metricOptions
	var nameExpr ast.Expr
	ok := true
	for _, element := range opts.Elts {
		kv, isKV := element.(*ast.KeyValueExpr)
		if !isKV {
			s.addUnresolved(element, "a metric option is not a key:value pair, so the name cannot be read")
			ok = false
			continue
		}
		key, isIdent := kv.Key.(*ast.Ident)
		if !isIdent {
			continue
		}
		switch key.Name {
		case "Name", "Namespace", "Subsystem", "Unit":
		default:
			continue
		}
		if key.Name == "Name" {
			nameExpr = kv.Value
			continue
		}
		value, resolved := s.staticString(kv.Value)
		if !resolved {
			s.addUnresolved(kv.Value, "the metric "+strings.ToLower(key.Name)+" is not a static string")
			ok = false
			continue
		}
		switch key.Name {
		case "Namespace":
			out.namespace = value
		case "Subsystem":
			out.subsystem = value
		case "Unit":
			out.unit = value
		}
	}
	if nameExpr == nil {
		if ok {
			s.addUnresolved(opts, "the metric options declare no Name")
		}
		return metricOptions{}, false
	}
	names, hand, resolved := s.names(nameExpr, out.namespace, out.subsystem, "the metric name is not a static string")
	if !resolved {
		return metricOptions{}, false
	}
	out.names, out.hand = names, hand
	return out, ok
}

// qualify builds the family name Prometheus builds from the parts: namespace,
// then subsystem, then the name, joined with an underscore.
func qualify(name, namespace, subsystem string) string {
	full := name
	if subsystem != "" {
		full = subsystem + "_" + full
	}
	if namespace != "" {
		full = namespace + "_" + full
	}
	return full
}

// labelSets returns the label set of every family one declaration builds.
//
// The set comes from the declaration — a literal, nil, or a variable holding one
// of those — unless the allowlist entry that named that family states it. Two
// authored forms are honoured, and they mean different things:
//
//   - an explicit list is the set the construction uses, in order, so it stands in
//     for a literal paul could not read;
//   - `labels: dynamic` says the set varies by the profile that supplies the name.
//     The declaration then contributes no labels at all, and the evidence states
//     them; a deferred set is never quietly an empty one.
//
// The declaration's own list is read at most once, and only when at least one
// family still needs it: a run that reads it for a family whose entry stated the
// set would refuse a list nobody asked it to read.
func (s *scanner) labelSets(expr ast.Expr, names []declaredName) ([][]string, bool) {
	sets := make([][]string, 0, len(names))
	var source []string
	read, ok := false, false
	for _, name := range names {
		if name.deferred {
			// The labels of a deferred site are the evidence's too: reading the
			// declaration's list here would refuse a construction whose set only
			// the store can state, which is the whole point of the deferral.
			sets = append(sets, nil)
			continue
		}
		if name.entry != nil && name.entry.Labels.Set {
			if name.entry.Labels.Deferred() {
				sets = append(sets, nil)
				continue
			}
			// Copied: the row must not alias the policy the caller handed in,
			// for the same reason WithDynamicNames copies its slice.
			sets = append(sets, append([]string(nil), name.entry.Labels.Names...))
			continue
		}
		if !read {
			read = true
			if source, ok = s.labelList(expr); !ok {
				return nil, false
			}
		}
		sets = append(sets, source)
	}
	return sets, true
}

// labelList reads a []string{...} label list, nil for no labels, or a variable
// holding one of those.
func (s *scanner) labelList(expr ast.Expr) ([]string, bool) {
	switch v := expr.(type) {
	case *ast.Ident:
		if v.Name == "nil" {
			return nil, true
		}
		labels, ok := s.labelVariable(v)
		if !ok {
			s.addUnresolved(expr, "the label list is a variable, so its labels cannot be read")
			return nil, false
		}
		return s.labelled(expr, labels)
	case *ast.CompositeLit:
		labels := make([]string, 0, len(v.Elts))
		for _, element := range v.Elts {
			label, ok := s.staticString(element)
			if !ok {
				s.addUnresolved(element, "a metric label is not a static string")
				return nil, false
			}
			labels = append(labels, label)
		}
		return s.labelled(expr, labels)
	case *ast.ParenExpr:
		return s.labelList(v.X)
	default:
		s.addUnresolved(expr, "the label list is an expression paul cannot read")
		return nil, false
	}
}

// labelled refuses a list that names the same label twice. Prometheus rejects a
// descriptor whose variable labels repeat at registration, so a resolved list
// that repeats one describes a family no scrape can ever show; the error names
// the label rather than the expression, because the fix is the list's content.
func (s *scanner) labelled(expr ast.Expr, labels []string) ([]string, bool) {
	seen := make(map[string]bool, len(labels))
	for _, label := range labels {
		if seen[label] {
			s.addUnresolved(expr, fmt.Sprintf("the label list names the label %q twice, so Prometheus cannot register the descriptor", label))
			return nil, false
		}
		seen[label] = true
	}
	return labels, true
}

// labelVariable resolves a label-list identifier to the literal slice it holds.
//
// Two places hold one: a variable of the same function whose single write is a
// literal composite before the use, and a package-level var whose declaration is
// that literal and that nothing in the package assigns to, appends to, or takes
// as a parameter. Everything else — a slice built by a call, appended to after
// the literal, passed in as a parameter, assigned from another package, or
// reassigned — is not the list the process registers, so it refuses rather than
// guessing.
func (s *scanner) labelVariable(id *ast.Ident) ([]string, bool) {
	// A loop variable shadows a package table of the same name: what it holds is
	// that loop's element, not the table.
	if _, bound := s.scope[id.Name]; bound {
		return nil, false
	}
	if labels, defined, ok := s.localLabels(id.Name, id.Pos()); defined {
		return labels, ok
	}
	if s.vars == nil || s.vars.unreadable[id.Name] {
		return nil, false
	}
	labels, ok := s.vars.slices[id.Name]
	return labels, ok
}

// localLabels resolves a label-list variable declared in the function that uses
// it. defined is false when that function does not declare the name, so the
// caller can fall back to the package-level table; a function that does declare
// it is the authority, and an unreadable local refuses rather than falling back
// to a var the local shadows.
//
// Only a declaration in the function's own body block counts. A declaration in a
// nested block may mean a different variable there, and paul does not follow a
// scope it did not read — so that case refuses like any other unreadable list.
func (s *scanner) localLabels(name string, use token.Pos) (labels []string, defined, ok bool) {
	scope := s.enclosingFunc(use)
	if scope == nil {
		return nil, false, false
	}
	if scope.params[name] {
		// Inside the function the parameter is what the declaration receives,
		// whatever a package var of the same name holds.
		return nil, true, false
	}
	definition, initialiser := bodyDefinition(scope.body, name)
	if definition == nil || definition.Pos() > use {
		// Declared after the use, if at all: at the use the name is whatever
		// the package declares. A shadowing declaration paul did not read is
		// already a refusal at the package level: an assignment makes the
		// package var unreadable, and a parameter is caught above.
		return nil, false, false
	}
	if writtenAfterOrAround(scope.body, definition, name) {
		// One literal write and another write somewhere in the function: the
		// literal is not the list every run of the function registers.
		return nil, true, false
	}
	lit, isLit := initialiser.(*ast.CompositeLit)
	if !isLit {
		return nil, true, false
	}
	values, indexed, read := compositeStrings(lit, s.consts)
	if !read || !indexed {
		return nil, true, false
	}
	return values, true, true
}

// funcScope is one function body of the file and the parameters it declares.
type funcScope struct {
	start, end token.Pos
	params     map[string]bool
	body       *ast.BlockStmt
}

// funcScopes collects the function bodies of the file in source order, so the
// innermost one around a use can be found without a second walk of the tree.
func (s *scanner) funcScopes() []funcScope {
	var out []funcScope
	ast.Inspect(s.file, func(node ast.Node) bool {
		switch v := node.(type) {
		case *ast.FuncDecl:
			if v.Body != nil {
				out = append(out, funcScope{start: v.Body.Pos(), end: v.Body.End(), params: paramNames(v.Type.Params), body: v.Body})
			}
		case *ast.FuncLit:
			out = append(out, funcScope{start: v.Body.Pos(), end: v.Body.End(), params: paramNames(v.Type.Params), body: v.Body})
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

// enclosingFunc returns the innermost function body that holds pos, or nil at
// package level.
func (s *scanner) enclosingFunc(pos token.Pos) *funcScope {
	var best *funcScope
	for i := range s.funcs {
		scope := &s.funcs[i]
		if pos < scope.start || pos >= scope.end {
			continue
		}
		if best == nil || scope.start > best.start {
			best = scope
		}
	}
	return best
}

// paramNames lists the parameters a function signature declares.
func paramNames(fields *ast.FieldList) map[string]bool {
	if fields == nil {
		return nil
	}
	out := map[string]bool{}
	for _, field := range fields.List {
		for _, name := range field.Names {
			out[name.Name] = true
		}
	}
	return out
}

// bodyDefinition finds the one statement of a function's own body block that
// declares name with a value: `name := expr` or `var name = expr`.
func bodyDefinition(body *ast.BlockStmt, name string) (ast.Node, ast.Expr) {
	for _, stmt := range body.List {
		switch v := stmt.(type) {
		case *ast.AssignStmt:
			if v.Tok != token.DEFINE || len(v.Lhs) != len(v.Rhs) {
				continue
			}
			for i, lhs := range v.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Name == name {
					return v, v.Rhs[i]
				}
			}
		case *ast.DeclStmt:
			gen, ok := v.Decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				continue
			}
			for _, spec := range gen.Specs {
				value, ok := spec.(*ast.ValueSpec)
				if !ok || len(value.Values) != len(value.Names) {
					continue
				}
				for i, declared := range value.Names {
					if declared.Name == name {
						return value, value.Values[i]
					}
				}
			}
		}
	}
	return nil, nil
}

// writtenAfterOrAround reports whether a function writes name anywhere other
// than the declaration bodyDefinition found: an assignment, a redeclaration in a
// nested block, an append, a range assignment, or taking its address. Any one of
// them means today's literal is not what the function registers.
func writtenAfterOrAround(body *ast.BlockStmt, definition ast.Node, name string) bool {
	written := false
	ast.Inspect(body, func(node ast.Node) bool {
		if node == nil || node == definition {
			return true
		}
		switch v := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range v.Lhs {
				if id, ok := lhs.(*ast.Ident); ok && id.Name == name {
					written = true
				}
			}
		case *ast.DeclStmt:
			gen, ok := v.Decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.VAR {
				return true
			}
			for _, spec := range gen.Specs {
				if spec == definition {
					// The declaration being read is not a second write.
					continue
				}
				value, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for _, declared := range value.Names {
					if declared.Name == name {
						written = true
					}
				}
			}
		case *ast.RangeStmt:
			if v.Tok != token.ASSIGN {
				return true
			}
			for _, expr := range []ast.Expr{v.Key, v.Value} {
				if id, ok := expr.(*ast.Ident); ok && id.Name == name {
					written = true
				}
			}
		case *ast.IncDecStmt:
			if id, ok := v.X.(*ast.Ident); ok && id.Name == name {
				written = true
			}
		case *ast.UnaryExpr:
			if v.Op == token.AND {
				if id, ok := v.X.(*ast.Ident); ok && id.Name == name {
					written = true
				}
			}
		case *ast.CallExpr:
			if id, ok := v.Fun.(*ast.Ident); !ok || id.Name != "append" {
				return true
			}
			for _, arg := range v.Args {
				if a, ok := arg.(*ast.Ident); ok && a.Name == name {
					written = true
				}
			}
		}
		return true
	})
	return written
}

// staticString resolves an expression to a string when that needs no type
// information: a literal, a package-level const, a concatenation of those, or one
// of them in parentheses. Anything else — fmt.Sprintf, a function call, a field
// of a struct — is unresolvable and the caller reports it.
func (s *scanner) staticString(expr ast.Expr) (string, bool) {
	return staticStringOf(expr, s.consts)
}

// staticStringOf is staticString against one package's constants, so the walk over
// a package's var initialisers can use it before a scanner exists.
func staticStringOf(expr ast.Expr, consts map[string]string) (string, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		if v.Kind != token.STRING {
			return "", false
		}
		value, err := strconv.Unquote(v.Value)
		if err != nil {
			return "", false
		}
		return value, true
	case *ast.Ident:
		value, ok := consts[v.Name]
		return value, ok
	case *ast.ParenExpr:
		return staticStringOf(v.X, consts)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		left, ok := staticStringOf(v.X, consts)
		if !ok {
			return "", false
		}
		right, ok := staticStringOf(v.Y, consts)
		if !ok {
			return "", false
		}
		return left + right, true
	default:
		return "", false
	}
}

// expand resolves a metric-name expression to every family it can build: a
// literal or a package const is one, a concatenation of them is their product,
// and an identifier a range statement bound to a literal table is one per element
// (or per key) of that table.
//
// It follows exactly one level of indirection. A name built from a value paul did
// not read — a function call, a struct field, a loop over a slice built at run
// time — is not resolvable, and false is the honest answer rather than a guess.
func (s *scanner) expand(expr ast.Expr) ([]string, bool) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		value, ok := staticStringOf(v, nil)
		if !ok {
			return nil, false
		}
		return []string{value}, true
	case *ast.Ident:
		// A loop variable shadows a package const of the same name, whether or
		// not paul could read what the loop iterates over.
		if bound, isBound := s.scope[v.Name]; isBound {
			if !bound.read {
				return nil, false
			}
			return bound.values, true
		}
		value, ok := s.consts[v.Name]
		if !ok {
			return nil, false
		}
		return []string{value}, true
	case *ast.ParenExpr:
		return s.expand(v.X)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return nil, false
		}
		left, ok := s.expand(v.X)
		if !ok {
			return nil, false
		}
		right, ok := s.expand(v.Y)
		if !ok {
			return nil, false
		}
		values := make([]string, 0, len(left)*len(right))
		for _, l := range left {
			for _, r := range right {
				values = append(values, l+r)
			}
		}
		return values, true
	default:
		return nil, false
	}
}

// binding is what one identifier means at one construction site.
type binding struct {
	// values are the strings the identifier can take there, one family each,
	// when paul read the literal behind them. An empty list is a loop over an
	// empty literal: it builds no family and is not an error.
	values []string
	// read is false when the identifier is a loop variable over something paul
	// could not read — a slice built at run time, a map of computed keys, a
	// value passed in as a parameter. The name then refuses, and it refuses even
	// when a package const of the same name exists, because the loop variable
	// shadows it.
	read bool
}

// rangeScope is one `for ... := range X` body and the bindings it gives that
// body.
type rangeScope struct {
	start, end token.Pos
	binds      map[string]binding
}

// rangeScopes collects the loop bodies of the file and what each one binds, in
// source order: an inner loop is applied after the outer one and so wins.
func (s *scanner) rangeScopes() []rangeScope {
	var out []rangeScope
	ast.Inspect(s.file, func(node ast.Node) bool {
		stmt, ok := node.(*ast.RangeStmt)
		if !ok {
			return true
		}
		if binds := s.rangeBindings(stmt); len(binds) > 0 {
			out = append(out, rangeScope{start: stmt.Body.Pos(), end: stmt.Body.End(), binds: binds})
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

// bindingsAt returns the range-variable bindings in force at one position, so a
// construction inside a loop is read once per iteration the source proves.
func (s *scanner) bindingsAt(pos token.Pos) map[string]binding {
	var out map[string]binding
	for _, scope := range s.ranges {
		if pos < scope.start || pos >= scope.end {
			continue
		}
		if out == nil {
			out = map[string]binding{}
		}
		for name, bound := range scope.binds {
			out[name] = bound
		}
	}
	return out
}

// rangeBindings reads what one range statement iterates over and binds its
// variables. A slice's value variable takes the literal elements, a map's key
// variable takes the literal keys, and every other variable — a slice index, a
// map value paul does not read, a loop over an unreadable expression — is bound as
// unreadable so a name built from it refuses instead of resolving to something
// else.
func (s *scanner) rangeBindings(stmt *ast.RangeStmt) map[string]binding {
	values, indexed, read := s.rangeValues(stmt.X)
	binds := map[string]binding{}
	// element is what the loop produces as a string: a slice's element or a
	// map's key. The index of a slice and the value of a map are not names.
	element := binding{values: values, read: read}
	if stmt.Value != nil && stmt.Key != nil {
		// Over a map the key variable is the name and the value variable is not;
		// over a slice the value variable is the name and the key variable is an
		// integer index, which is never a family name.
		keyBound, valueBound := element, binding{}
		if indexed {
			keyBound, valueBound = binding{}, element
		}
		if key, ok := stmt.Key.(*ast.Ident); ok && key.Name != "_" {
			binds[key.Name] = keyBound
		}
		if value, ok := stmt.Value.(*ast.Ident); ok && value.Name != "_" {
			binds[value.Name] = valueBound
		}
		return binds
	}
	if stmt.Value == nil && stmt.Key != nil {
		// `for name := range X`: a map's key is the name, a slice's index is not.
		if key, ok := stmt.Key.(*ast.Ident); ok && key.Name != "_" {
			if indexed {
				binds[key.Name] = binding{}
			} else {
				binds[key.Name] = element
			}
		}
	}
	return binds
}

// rangeValues reads what a range statement iterates over: the literal elements of
// a slice or array, or the literal keys of a map literal, and whether the key
// variable is an integer index (a slice) rather than a name (a map).
func (s *scanner) rangeValues(expr ast.Expr) (values []string, indexed, read bool) {
	switch v := expr.(type) {
	case *ast.CompositeLit:
		return compositeStrings(v, s.consts)
	case *ast.Ident:
		if s.vars == nil || s.vars.unreadable[v.Name] {
			return nil, false, false
		}
		if elements, ok := s.vars.slices[v.Name]; ok {
			return elements, true, true
		}
		if keys, ok := s.vars.maps[v.Name]; ok {
			return keys, false, true
		}
		return nil, false, false
	case *ast.ParenExpr:
		return s.rangeValues(v.X)
	default:
		return nil, false, false
	}
}

// literalValues is the package-level var initialisers paul can read: a
// `var X = []string{...}` whose every element is a static string, and a
// `var X = map[string]string{...}` whose every key is one. A name in unreadable
// was declared as such a literal but something in the package writes to it, so
// today's literal is not what the process registers and a range over it refuses.
type literalValues struct {
	slices     map[string][]string
	maps       map[string][]string
	unreadable map[string]bool
}

func newLiteralValues() *literalValues {
	return &literalValues{
		slices:     map[string][]string{},
		maps:       map[string][]string{},
		unreadable: map[string]bool{},
	}
}

// declared reports whether the package declares name as a readable literal.
func (v *literalValues) declared(name string) bool {
	if _, ok := v.slices[name]; ok {
		return true
	}
	_, ok := v.maps[name]
	return ok
}

// collectRangeVars records the package-level var initialisers of one file that
// paul can read whole. A call, an append, a partly literal literal or a var
// declared without a value is left out, and a range over it stays a refusal.
func collectRangeVars(dst *literalValues, file *ast.File, consts map[string]string) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Values) != len(value.Names) {
				continue
			}
			for i, name := range value.Names {
				lit, isLit := value.Values[i].(*ast.CompositeLit)
				if !isLit {
					continue
				}
				values, indexed, ok := compositeStrings(lit, consts)
				if !ok {
					continue
				}
				if indexed {
					dst.slices[name.Name] = values
				} else {
					dst.maps[name.Name] = values
				}
			}
		}
	}
}

// collectRangeVarWrites marks the package-level literal vars a file assigns to or
// appends to, wherever that happens: a slice a constructor appends names to is
// built at run time, and reading today's literal would catalogue names the
// process never registers. It also marks a var a function takes as a parameter,
// because inside that function the parameter is what the loop iterates over.
func collectRangeVarWrites(dst *literalValues, file *ast.File) {
	// target names the package var an expression writes to, if it writes to one.
	target := func(expr ast.Expr) string {
		switch v := expr.(type) {
		case *ast.Ident:
			return v.Name
		case *ast.IndexExpr:
			if id, ok := v.X.(*ast.Ident); ok {
				return id.Name
			}
		}
		return ""
	}
	mark := func(name string) {
		if name != "" && dst.declared(name) {
			dst.unreadable[name] = true
		}
	}
	ast.Inspect(file, func(node ast.Node) bool {
		switch v := node.(type) {
		case *ast.AssignStmt:
			for _, lhs := range v.Lhs {
				mark(target(lhs))
			}
		case *ast.CallExpr:
			if id, ok := v.Fun.(*ast.Ident); !ok || id.Name != "append" {
				return true
			}
			for _, arg := range v.Args {
				mark(target(arg))
			}
		case *ast.FuncDecl:
			markParams(v.Type.Params, mark)
		case *ast.FuncLit:
			markParams(v.Type.Params, mark)
		}
		return true
	})
}

// markParams marks every parameter name a function declares, so a parameter that
// shadows a package literal var is never mistaken for it.
func markParams(fields *ast.FieldList, mark func(string)) {
	if fields == nil {
		return
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			mark(name.Name)
		}
	}
}

// compositeStrings reads a literal whose every element is a static string: the
// elements of `[]string{"a", "b"}` or the keys of `map[string]string{"k": "v"}`.
// A single element paul cannot read makes the whole literal unreadable — a name
// list that is partly a guess is exactly the catalogue paul must not write.
//
// indexed is true for an element list and false for a map's key list.
func compositeStrings(lit *ast.CompositeLit, consts map[string]string) (values []string, indexed, ok bool) {
	isMap := false
	for _, element := range lit.Elts {
		if _, isKeyValue := element.(*ast.KeyValueExpr); isKeyValue {
			isMap = true
			break
		}
	}
	values = make([]string, 0, len(lit.Elts))
	for _, element := range lit.Elts {
		if isMap {
			keyValue, isKeyValue := element.(*ast.KeyValueExpr)
			if !isKeyValue {
				return nil, false, false
			}
			key, ok := staticStringOf(keyValue.Key, consts)
			if !ok {
				return nil, false, false
			}
			values = append(values, key)
			continue
		}
		value, ok := staticStringOf(element, consts)
		if !ok {
			return nil, false, false
		}
		values = append(values, value)
	}
	return values, !isMap, true
}

// record stores one declaration under its family name, with the provenance of the
// construction that declares it: file:line for a name paul read, hand:file:line for
// a family a human declared in naming.dynamic_names.
func (s *scanner) record(declared *map[string]declaration, pos token.Pos, full, typ, unit string, labels []string, hand bool) {
	producer := s.position(pos)
	if hand {
		producer = registry.HandPrefix + producer
	}
	d := declaration{
		name:     full,
		typ:      typ,
		unit:     unit,
		labels:   labels,
		producer: producer,
		group:    s.group,
	}
	previous, exists := (*declared)[full]
	if !exists {
		(*declared)[full] = d
		return
	}
	if previous.typ != d.typ {
		s.addUnresolvedAt(pos, fmt.Sprintf("%s is declared twice with different types (%s at %s, %s here)", full, previous.typ, previous.producer, d.typ))
		return
	}
	// Keep the first declaration: it is the one a reader finds first.
}

// recordDeferred records a naming.dynamic_names site whose family set the author
// left to the evidence (`family: dynamic`). It contributes no row: the site is not
// a family, and merge attributes the evidence's families to it, with producer
// hand:<site>.
//
// The position is the expression the human wrote in the rule set, so the row's
// provenance and the entry point at the same line. The type is read from the
// constructor: that is a fact about the code, and the evidence supplies only the
// names, the labels and the series counts.
func (s *scanner) recordDeferred(pos token.Pos, typ, unit string) {
	s.sites = append(s.sites, registry.Descriptor{
		Store:         registry.StorePrometheus,
		Type:          typ,
		Unit:          unit,
		Producer:      s.position(pos),
		ProducerGroup: s.group,
		Deferred:      true,
	})
}

// addUnresolved records an expression that must be fixed before gen can run.
func (s *scanner) addUnresolved(node ast.Node, detail string) {
	s.addUnresolvedAt(node.Pos(), detail, node)
}

func (s *scanner) addUnresolvedAt(pos token.Pos, detail string, nodes ...ast.Node) {
	item := Unresolved{Position: s.position(pos), Detail: detail}
	if len(nodes) > 0 && nodes[0] != nil {
		var text strings.Builder
		if err := printer.Fprint(&text, s.fset, nodes[0]); err == nil {
			item.Expr = text.String()
		}
	}
	s.unresolved = append(s.unresolved, item)
}

// position renders file:line relative to the tree that was read, which is the
// form an operator can open.
func (s *scanner) position(pos token.Pos) string {
	p := s.fset.Position(pos)
	path := p.Filename
	if rel, err := filepath.Rel(s.root, p.Filename); err == nil {
		path = rel
	}
	return fmt.Sprintf("%s:%d", filepath.ToSlash(path), p.Line)
}

// prometheusAliases returns the file-local names the Prometheus client package is
// imported under.
func prometheusAliases(file *ast.File) map[string]bool {
	aliases := map[string]bool{}
	for _, spec := range file.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil || path != prometheusImport {
			continue
		}
		if spec.Name == nil {
			aliases["prometheus"] = true
			continue
		}
		aliases[spec.Name.Name] = true
	}
	return aliases
}

// collectConsts records the package-level string constants of a file, so a name
// declared as `const navName = "nav_usd"` resolves.
func collectConsts(dst map[string]string, file *ast.File) {
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value, ok := spec.(*ast.ValueSpec)
			if !ok || len(value.Values) != len(value.Names) {
				continue
			}
			for i, name := range value.Names {
				literal, ok := value.Values[i].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					continue
				}
				text, err := strconv.Unquote(literal.Value)
				if err != nil {
					continue
				}
				dst[name.Name] = text
			}
		}
	}
}

func init() { extract.Register(New()) }
