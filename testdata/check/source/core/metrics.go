// Package core is a fixture, not a service: a core package that imports a
// strategy package. That import is the dependency R3.2 forbids, and it is the
// shape a call-graph analysis would find too late.
//
// The Go tool ignores a testdata directory, so this file is never compiled.
package core

import (
	"github.com/prometheus/client_golang/prometheus"

	"github.com/acme/svc/internal/strategy/gms"
)

// Nav is a tier-0 family: strategy-agnostic, and readable by a core dashboard.
var Nav = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Namespace: "mm",
	Name:      "nav_usd",
	Help:      "Gross net asset value of the book at the last tick.",
}, []string{"venue"})

// The import above is only used so the fixture reads like real code.
var _ = gms.ShadowPicks
