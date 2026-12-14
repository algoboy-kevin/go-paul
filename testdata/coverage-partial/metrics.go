// Package coveragepartial is the fixture for a narrow artefact: five families are
// declared, two of them in this file, and the capture contains only those two.
//
// The artefact demonstrates it reached this file, so the two rows here are inside
// its span. The three declared in other.go are not: nothing the capture shows comes
// from that file, so their absence is a fact about the capture rather than about
// the estate.
package coveragepartial

import "github.com/prometheus/client_golang/prometheus"

var (
	a = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "cov", Name: "a", Help: "A."})
	b = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "cov", Name: "b", Help: "B."})
)
