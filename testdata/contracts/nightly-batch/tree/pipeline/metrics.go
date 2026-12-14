// Package pipeline is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package pipeline

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "pipeline_freshness",
	Help: "Now minus the maximum output timestamp for the table",
}, []string{"table"})
