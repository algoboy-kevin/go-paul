// Package money is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package money

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "settlement_amount",
	Help: "Settled amount in minor units, summed over the window",
}, []string{"currency"})
