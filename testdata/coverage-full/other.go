package coveragefull

import "github.com/prometheus/client_golang/prometheus"

var (
	d = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "covf", Name: "d", Help: "D."})
	e = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "covf", Name: "e", Help: "E."})
)
