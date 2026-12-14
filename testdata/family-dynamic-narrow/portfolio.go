// Package familydynamicnarrow is the fixture for a `family: dynamic` site the
// evidence may or may not reach.
//
// The two files split the point of the fixture:
//
//   - portfolio.go declares a family a narrow capture does contain, so the
//     artefact demonstrates it reached this file;
//   - strategy.go declares one family the capture may contain and one deferred
//     site that names its families at run time.
//
// With family-dynamic-narrow.prom (portfolio only) the artefact never reaches
// strategy.go: the deferral is unexercised, not stale. With
// family-dynamic-narrow-wide.prom (both files) the artefact reaches strategy.go
// and still names no unclaimed family: the deferral is stale and the run refuses
// it.
package familydynamicnarrow

import "github.com/prometheus/client_golang/prometheus"

// holdings is the family the narrow capture contains.
var holdings = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "fdn",
	Name:      "holdings",
	Help:      "Holdings, in units.",
})
