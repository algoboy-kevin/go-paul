// Package all registers every extractor paul ships.
//
// It is a catalogue, not a check: one blank import per language, no logic, no
// branch. A new language adds its package under internal/extract/<lang>/ and one
// line here; the schema, the merge rule, the checks and the reports do not change
// (R5.1).
package all

import (
	// The language extractors. Each registers itself from init().
	_ "github.com/algoboy-kevin/go-paul/internal/extract/go"
	_ "github.com/algoboy-kevin/go-paul/internal/extract/scrape"
)
