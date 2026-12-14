package registry

import "strings"

// HandPrefix marks a producer a human declared rather than paul read.
//
// A producer has exactly two shapes (S1): `file:line` is a declaration paul read
// from source, and `hand:file:line` is a name paul could not read — it is
// assembled at run time — and a human declared in `naming.dynamic_names`,
// pointing at the construction that builds it. The prefix is load-bearing, not
// formatting: it is the only thing a reader of the committed registry has to tell
// a row that was parsed from a row that was vouched for. So it is never stripped
// from a report, and every run counts the rows that carry it.
const HandPrefix = "hand:"

// IsHandProducer reports whether a producer was declared by hand.
func IsHandProducer(producer string) bool {
	return strings.HasPrefix(producer, HandPrefix)
}

// ProducerPosition returns the `file:line` a producer points at, without the hand
// prefix: the prefix says who vouched for the name, not where the construction
// is.
//
// A caller that resolves a producer to a file must strip it first, or
// `hand:metrics.go:17` reads as the file `hand:metrics.go` — a path no change
// touches, so every drift finding about a hand-resolved row would be silently
// grandfathered by the ratchet.
func ProducerPosition(producer string) string {
	return strings.TrimPrefix(producer, HandPrefix)
}
