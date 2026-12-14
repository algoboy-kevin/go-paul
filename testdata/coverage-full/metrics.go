// Package coveragefull is the fixture for a capture that reaches every declared
// family: all five are present in the artefact, so there is nothing to caveat.
package coveragefull

import "github.com/prometheus/client_golang/prometheus"

var (
	a = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "covf", Name: "a", Help: "A."})
	b = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "covf", Name: "b", Help: "B."})
	c = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "covf", Name: "c", Help: "C."})
)
