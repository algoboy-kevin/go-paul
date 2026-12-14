package coveragepartial

import "github.com/prometheus/client_golang/prometheus"

// The three families this narrow capture never reaches.
var (
	c = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "cov", Name: "c", Help: "C."})
	d = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "cov", Name: "d", Help: "D."})
	e = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "cov", Name: "e", Help: "E."})
)
