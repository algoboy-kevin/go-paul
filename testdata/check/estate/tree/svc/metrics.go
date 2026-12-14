// Package svc is a fixture, not a service: it declares the metric families that
// testdata/check/estate/exposition.prom shows, so `paul check` sees a declaration,
// an evidence sample and a row that agree. The Go tool ignores a testdata
// directory, so this file is never compiled into paul.
//
// health_ratio is declared here for one reason: coverage is judged against the
// declaration positions an artefact demonstrably reached, and an artefact that
// shows health_ratio has shown it reaches into this file. That is what lets
// exposition-absent.prom prove orders_total's absence is a death rather than a
// narrow capture.
package svc

import "github.com/prometheus/client_golang/prometheus"

var orders = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "orders_total",
	Help: "Orders accepted in the window, by plan.",
}, []string{"plan"})

var health = prometheus.NewGauge(prometheus.GaugeOpts{
	Name: "health_ratio",
	Help: "Maintenance margin health ratio.",
})
