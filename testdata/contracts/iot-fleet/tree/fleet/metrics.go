// Package fleet is a fixture, not a service: it declares the one metric family
// this contract's row names in the prometheus store. paul reads it with
// go/ast, so the declaration has to be a static struct literal.
package fleet

import "github.com/prometheus/client_golang/prometheus"

var family = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Name: "fleet_online_ratio",
	Help: "Devices with a heartbeat in the last 5m over devices provisioned",
}, []string{"cohort"})
