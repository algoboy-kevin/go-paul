// Package gms is a fixture: the strategy package a core import must never reach.
//
// The Go tool ignores a testdata directory, so this file is never compiled.
package gms

import "github.com/prometheus/client_golang/prometheus"

// ShadowPicks is a tier-2 family: one strategy family's own view of the book.
var ShadowPicks = prometheus.NewCounterVec(prometheus.CounterOpts{
	Namespace: "mm",
	Subsystem: "gms",
	Name:      "shadow_picks_total",
	Help:      "Strategy shadow picks.",
}, []string{"model"})
