// Package corestatic is a fixture: a core package that imports nothing from the
// strategy side, so R3.2 has nothing to report about it.
//
// The Go tool ignores a testdata directory, so this file is never compiled.
package corestatic

import "github.com/prometheus/client_golang/prometheus"

// Health is a tier-0 family.
var Health = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "mm",
	Name:      "health_ratio",
	Help:      "Maintenance margin health ratio.",
})
