// Package ranking is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package ranking

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "ranking_score_v2",
	Help: "Mean ranking score of the candidate model, per variant",
}, []string{"variant"})
