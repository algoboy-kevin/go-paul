// Package extract is the seam between paul's language-agnostic core and the
// things that know how a service declares telemetry.
//
// An extractor returns descriptors and observations and nothing else. It never
// builds a registry row, it never decides emission for a family it did not see,
// and it never validates a row. Package registry owns the row model, the merge
// rule and the schema, so adding a language adds a package under
// internal/extract/<lang>/ instead of changing a check (R5).
package extract

import (
	"fmt"
	"sort"
	"sync"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Options is what one run hands an extractor.
type Options struct {
	// Root is the source tree to read. Empty means the working directory.
	Root string

	// ExpositionPath is where the exposition came from, for error messages.
	ExpositionPath string

	// Exposition is this run's Prometheus text exposition, already read, so the
	// extractor and the stamp's exposition_sha256 cover the same bytes.
	Exposition []byte
}

// Extractor reads declarations, and observations when it can.
type Extractor interface {
	// Lang is the --lang value that selects this extractor.
	Lang() string

	// ReadsSource reports whether the extractor reads program source. False
	// makes the run a partial view: the exposure-only extractor sees only what
	// the exposition shows, and an unobserved vector shows nothing at all, so its
	// silence proves nothing (R5.4).
	ReadsSource() bool

	// Extract returns what it found. It never returns a registry row.
	Extract(opts Options) (Result, error)
}

// Result is one extractor's whole contribution to a run.
type Result struct {
	Descriptors  []registry.Descriptor
	Observations []registry.Observation
}

var (
	mu         sync.RWMutex
	registered = map[string]Extractor{}
)

// Register installs an extractor under its own Lang. A language package calls it
// from init(), so the core never names a language: the only line outside the new
// package is its entry in the catalogue at internal/extract/all.
func Register(e Extractor) {
	if e == nil {
		panic("extract: Register(nil)")
	}
	lang := e.Lang()
	if lang == "" {
		panic("extract: an extractor must name its language")
	}
	mu.Lock()
	defer mu.Unlock()
	if _, exists := registered[lang]; exists {
		panic(fmt.Sprintf("extract: %q is registered twice", lang))
	}
	registered[lang] = e
}

// Lookup returns the extractor for a --lang value.
func Lookup(lang string) (Extractor, bool) {
	mu.RLock()
	defer mu.RUnlock()
	e, ok := registered[lang]
	return e, ok
}

// Langs returns the registered languages in a stable order, for the error message
// that tells an operator what --lang accepts.
func Langs() []string {
	mu.RLock()
	defer mu.RUnlock()
	langs := make([]string, 0, len(registered))
	for lang := range registered {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	return langs
}

// All returns every registered extractor in a stable order.
func All() []Extractor {
	langs := Langs()
	out := make([]Extractor, 0, len(langs))
	for _, lang := range langs {
		e, ok := Lookup(lang)
		if ok {
			out = append(out, e)
		}
	}
	return out
}
