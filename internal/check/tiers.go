package check

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// checkTiers enforces the tier boundary as a rule, not a label (R3).
//
// Three shapes, because a strategy can leak into core in three places: in the
// name of a core row, in an import from the package that declares a core row to
// the package that declares a strategy row, and inside the event store, which is
// a place rather than a layer and carries the same boundary within it.
func (c *checker) checkTiers() {
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		words := c.in.Rules.ForbiddenWordsIn(name)
		if len(words) == 0 || row.Tier == nil {
			continue
		}

		// R3.1: a core row may not carry strategy vocabulary. A row with no tier yet
		// is R1.3's finding, not this one: nothing claims it is core.
		if *row.Tier == 0 {
			c.add(Violation{
				Code:    CodeTierWord,
				Rule:    "R3.1 / rules.tiers.core_forbidden_words",
				Row:     name,
				Subject: words[0],
				Detail: fmt.Sprintf("a %s row (tier 0) contains the strategy word%s %s",
					c.in.Rules.Tiers.Levels[0], plural(len(words)), listQuoted(words)),
				Fix:    fmt.Sprintf("rename the row without %s, or move it to tier 2 under its own strategy namespace", strings.Join(words, "/")),
				Source: row.Producer,
			})
		}

		// R3.3: the boundary runs inside the event store too, so a strategy event is
		// tier 2 whatever its tier says. This is the case R3.1 cannot state: a tier-1
		// event row carrying strategy vocabulary is still a leak.
		if row.IsEvent() && *row.Tier != 2 {
			c.add(Violation{
				Code:    CodeEventTier,
				Rule:    "R3.3 / .paul/rules.yaml tiers.core_forbidden_words",
				Row:     name,
				Subject: words[0],
				Detail: fmt.Sprintf("event %s carries the strategy word%s %s inside the event store, so it is tier 2, but its tier is %d",
					name, plural(len(words)), listQuoted(words), *row.Tier),
				Fix:    fmt.Sprintf("set rows[%q].tier to 2: the store is a place, not a layer, and a strategy event is still a strategy row", name),
				Source: row.Producer,
			})
		}
	}
	c.checkTierImports()
}

// checkTierImports reports a core row whose package imports the package declaring
// a strategy row (R3.2).
//
// It reads package imports, not a call graph: `import` is the dependency a
// reviewer can see, it is already in the source, and it is cheap to read. A
// call-graph analysis would answer a different question (whether the dependency
// is exercised) at a cost that does not belong in a gate.
func (c *checker) checkTierImports() {
	if !c.in.Rules.ForbidsDependency(0, 2) {
		return
	}

	// The directories that declare tier-2 rows, and which rows they declare.
	strategyPkgs := map[string][]string{}
	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.Tier == nil || *row.Tier != 2 {
			continue
		}
		dir, ok := producerDir(row.Producer)
		if !ok {
			continue
		}
		strategyPkgs[dir] = append(strategyPkgs[dir], name)
	}
	if len(strategyPkgs) == 0 {
		return
	}
	dirs := make([]string, 0, len(strategyPkgs))
	for dir := range strategyPkgs {
		sort.Strings(strategyPkgs[dir])
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	for _, name := range c.in.Registry.Names() {
		row := c.in.Registry.Rows[name]
		if row.Tier == nil || *row.Tier != 0 {
			continue
		}
		dir, ok := producerDir(row.Producer)
		if !ok {
			continue
		}
		for _, imported := range c.packageImports(dir) {
			for _, strategyDir := range dirs {
				if !importsPackage(imported, strategyDir) {
					continue
				}
				c.add(Violation{
					Code:    CodeTierImport,
					Rule:    "R3.2 / rules.tiers.forbidden_dependencies",
					Row:     name,
					Subject: imported,
					Detail: fmt.Sprintf("tier-0 row %s is declared in package %s, which imports %s, where tier-2 row%s %s %s declared",
						name, dir, imported, plural(len(strategyPkgs[strategyDir])), listQuoted(strategyPkgs[strategyDir]), isAre(len(strategyPkgs[strategyDir]))),
					Fix:    fmt.Sprintf("remove the import %s: core may not depend on a strategy package (move the shared code down a tier, or the row up)", imported),
					Source: row.Producer,
				})
			}
		}
	}
}

// packageImports returns the import paths of the package in dir, relative to the
// source tree, sorted and de-duplicated. A directory that cannot be read is a
// notice, not a silent pass: the checked-in producer path should exist.
func (c *checker) packageImports(dir string) []string {
	if paths, ok := c.imports[dir]; ok {
		return paths
	}
	if c.imports == nil {
		c.imports = map[string][]string{}
	}
	target := filepath.Join(c.in.Root, dir)
	entries, err := os.ReadDir(target)
	if err != nil {
		if !c.missingDir[dir] {
			if c.missingDir == nil {
				c.missingDir = map[string]bool{}
			}
			c.missingDir[dir] = true
			c.notice("tier imports not checked for package %s: %v (the producer path in the registry names a directory that is not there)", dir, err)
		}
		c.imports[dir] = nil
		return nil
	}
	seen := map[string]bool{}
	var paths []string
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		path := filepath.Join(target, entry.Name())
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			if !c.walked[path] {
				if c.walked == nil {
					c.walked = map[string]bool{}
				}
				c.walked[path] = true
				c.notice("tier imports not checked for %s: %v", path, err)
			}
			continue
		}
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil || seen[importPath] {
				continue
			}
			seen[importPath] = true
			paths = append(paths, importPath)
		}
	}
	sort.Strings(paths)
	c.imports[dir] = paths
	return paths
}

// producerDir returns the package directory a producer "file:line" names,
// relative to the source tree, and "." for a file at the tree's root.
func producerDir(producer string) (string, bool) {
	if producer == "" {
		return "", false
	}
	i := strings.LastIndex(producer, ":")
	if i <= 0 {
		return "", false
	}
	file := producer[:i]
	dir := filepath.Dir(file)
	if dir == "" {
		return ".", true
	}
	return dir, true
}

// importsPackage reports whether an import path names the package in dir.
//
// The registry records producer paths relative to the tree, while an import path
// is absolute from the module root, so the test is a path-boundary suffix rather
// than equality: "github.com/acme/svc/internal/strategy/gms" imports
// "internal/strategy/gms".
func importsPackage(importPath, dir string) bool {
	if dir == "" || dir == "." {
		return false
	}
	importPath = strings.TrimSuffix(importPath, "/")
	if importPath == dir {
		return true
	}
	return strings.HasSuffix(importPath, "/"+dir)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// isAre picks the verb for a count, so a message with one row does not read like a
// message with three.
func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}
