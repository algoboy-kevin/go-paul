// Package estate is a fixture, not a service: it declares the metric families
// that testdata/exposition/estate.prom shows, so one golden registry can be built
// by either extractor from equivalent input. The Go tool ignores a testdata
// directory, so this file is never compiled into paul.
package estate

import "github.com/prometheus/client_golang/prometheus"

const (
	namespace  = "mm"
	navName    = "nav_usd"
	fillsName  = "fills_total"
	shadowName = "shadow_picks_total"
)

var (
	// A vector that emits as soon as one venue is wired: two series in the
	// exposition, two observed.
	nav = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: namespace,
		Subsystem: "portfolio",
		Name:      navName,
		Help:      "Gross net asset value at the last tick.",
	}, []string{"venue"})

	fills = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Name:      fillsName,
		Help:      "Fills observed, by symbol and side.",
	}, []string{"symbol", "side"})

	health = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace,
		Name:      "health_ratio",
		Help:      "Maintenance margin health ratio.",
	})

	// Declared and registered but never observed: nothing calls
	// WithLabelValues on it, so the exposition carries no series of it at all.
	orderLatency = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Name:      "order_latency_seconds",
		Help:      "Order round trip latency.",
	}, []string{"venue"})

	// An experimental family that is declared, never wired, and never authored:
	// the case gen must write as absent with status proposed rather than invent.
	shadowPicks = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: "gms",
		Name:      shadowName,
		Help:      "Strategy shadow picks.",
	}, []string{"model"})
)
