// Package webhook is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package webhook

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewCounterVec(prometheus.CounterOpts{
	Name: "webhook_failures",
	Help: "Failed webhook deliveries in the window, per plan bucket",
}, []string{"plan"})
