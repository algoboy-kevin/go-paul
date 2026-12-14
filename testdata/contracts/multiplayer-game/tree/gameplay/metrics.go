// Package gameplay is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package gameplay

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewHistogramVec(prometheus.HistogramOpts{
	Name: "match_duration",
	Help: "Wall duration of a completed match, histogram",
}, []string{"mode", "region"})
