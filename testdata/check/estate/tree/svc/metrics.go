// Package svc is a fixture, not a service: it declares the metric family that
// testdata/check/estate/exposition.prom shows, so `paul check` sees a declaration,
// an evidence sample and a row that agree. The Go tool ignores a testdata
// directory, so this file is never compiled into paul.
package svc

import "github.com/prometheus/client_golang/prometheus"

var orders = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "orders_total",
	Help: "Orders accepted in the window, by plan.",
}, []string{"plan"})
