// Package obs is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package obs

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "spread_income",
	Help: "Captured spread in quote terms over the run",
}, []string{"symbol"})
