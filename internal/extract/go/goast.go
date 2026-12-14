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
type Extractor struct{}

// New returns the Go extractor.
func New() Extractor { return Extractor{} }

// Lang is the --lang value that selects this extractor.
func (Extractor) Lang() string { return "go" }

// ReadsSource is true: this extractor sees every declared family, so a family
// missing from the exposition can honestly be called absent.
func (Extractor) ReadsSource() bool { return true }

// Extract reads the source tree for declarations and the exposition for
// existence. Existence is never inferred from a declaration: a descriptor found
// in source grants nothing (R4.2).
func (Extractor) Extract(opts extract.Options) (extract.Result, error) {
	root := opts.Root
	if root == "" {
		root = "."
	}
	files, err := sourceFiles(root)
	if err != nil {
		return extract.Result{}, err
	}
	descriptors, err := scan(root, files)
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
	return fmt.Sprintf("%d metric declaration(s) could not be resolved statically, so paul will not guess a name:\n  %s\nfix: write the name as a literal or a package const, or declare the row by hand in the registry",
		len(e.Items), strings.Join(lines, "\n  "))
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
func scan(root string, files []string) ([]registry.Descriptor, error) {
	fset := token.NewFileSet()
	type parsedFile struct {
		path string
		dir  string
		file *ast.File
	}
	parsed := make([]parsedFile, 0, len(files))
	constsByDir := map[string]map[string]string{}

	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("go: parse %s: %w", path, err)
		}
		dir := filepath.Dir(path)
		if constsByDir[dir] == nil {
			constsByDir[dir] = map[string]string{}
		}
		collectConsts(constsByDir[dir], file)
		parsed = append(parsed, parsedFile{path: path, dir: dir, file: file})
	}

	declared := map[string]declaration{}
	var unresolved []Unresolved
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
			promPkgs: aliases,
			group:    producerGroup(root, pf.path, pf.file),
		}
		s.walk(&declared)
		unresolved = append(unresolved, s.unresolved...)
	}

	if len(unresolved) > 0 {
		sort.Slice(unresolved, func(i, j int) bool { return unresolved[i].Position < unresolved[j].Position })
		return nil, &UnresolvedError{Items: unresolved}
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
	return out, nil
}

// scanner reads one file.
type scanner struct {
	root       string
	path       string
	file       *ast.File
	fset       *token.FileSet
	consts     map[string]string
	promPkgs   map[string]bool
	group      string
	unresolved []Unresolved
}

func (s *scanner) walk(declared *map[string]declaration) {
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
	if len(call.Args) == 0 {
		s.addUnresolved(call, kind+" declares no options")
		return
	}
	opts, ok := call.Args[0].(*ast.CompositeLit)
	if !ok {
		s.addUnresolved(call.Args[0], kind+" options are not a struct literal, so the metric name cannot be read")
		return
	}
	name, namespace, subsystem, unit, ok := s.metricFields(opts)
	if !ok {
		return
	}

	var labels []string
	if isVec {
		if len(call.Args) < 2 {
			s.addUnresolved(call, kind+" declares no label list")
			return
		}
		labels, ok = s.labelList(call.Args[1])
		if !ok {
			return
		}
	}
	s.record(declared, call.Pos(), name, namespace, subsystem, typ, unit, labels)
}

// newDesc handles prometheus.NewDesc, the constructor a hand-written collector
// uses inside Describe.
func (s *scanner) newDesc(call *ast.CallExpr, declared *map[string]declaration) {
	if len(call.Args) < 3 {
		s.addUnresolved(call, "NewDesc needs a name, a help string and a variable-label list")
		return
	}
	name, ok := s.staticString(call.Args[0])
	if !ok {
		s.addUnresolved(call.Args[0], "the NewDesc name is not a static string")
		return
	}
	labels, ok := s.labelList(call.Args[2])
	if !ok {
		return
	}
	// A descriptor carries a name but no type. Prometheus's own default for a
	// family without a # TYPE line is untyped, and guessing counter or gauge from
	// the name would be exactly the inference this tool forbids.
	s.record(declared, call.Pos(), name, "", "", "untyped", "", labels)
}

// metricFields reads Name, Namespace, Subsystem and Unit out of an options struct
// literal.
func (s *scanner) metricFields(opts *ast.CompositeLit) (name, namespace, subsystem, unit string, ok bool) {
	ok = true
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
		value, resolved := s.staticString(kv.Value)
		if !resolved {
			s.addUnresolved(kv.Value, "the metric "+strings.ToLower(key.Name)+" is not a static string")
			ok = false
			continue
		}
		switch key.Name {
		case "Name":
			name = value
		case "Namespace":
			namespace = value
		case "Subsystem":
			subsystem = value
		case "Unit":
			unit = value
		}
	}
	if name == "" && ok {
		s.addUnresolved(opts, "the metric options declare no Name")
		ok = false
	}
	return name, namespace, subsystem, unit, ok
}

// labelList reads a []string{...} label list, or nil for no labels.
func (s *scanner) labelList(expr ast.Expr) ([]string, bool) {
	switch v := expr.(type) {
	case *ast.Ident:
		if v.Name == "nil" {
			return nil, true
		}
		s.addUnresolved(expr, "the label list is a variable, so its labels cannot be read")
		return nil, false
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
		return labels, true
	default:
		s.addUnresolved(expr, "the label list is an expression paul cannot read")
		return nil, false
	}
}

// staticString resolves an expression to a string when that needs no type
// information: a literal, a package-level const, a concatenation of those, or one
// of them in parentheses. Anything else — fmt.Sprintf, a function call, a field
// of a struct — is unresolvable and the caller reports it.
func (s *scanner) staticString(expr ast.Expr) (string, bool) {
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
		value, ok := s.consts[v.Name]
		return value, ok
	case *ast.ParenExpr:
		return s.staticString(v.X)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", false
		}
		left, ok := s.staticString(v.X)
		if !ok {
			return "", false
		}
		right, ok := s.staticString(v.Y)
		if !ok {
			return "", false
		}
		return left + right, true
	default:
		return "", false
	}
}

// record stores one declaration under its fully qualified name.
func (s *scanner) record(declared *map[string]declaration, pos token.Pos, name, namespace, subsystem, typ, unit string, labels []string) {
	full := name
	if subsystem != "" {
		full = subsystem + "_" + full
	}
	if namespace != "" {
		full = namespace + "_" + full
	}
	d := declaration{
		name:     full,
		typ:      typ,
		unit:     unit,
		labels:   labels,
		producer: s.position(pos),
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
