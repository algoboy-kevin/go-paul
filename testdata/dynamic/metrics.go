// Package dynamic is the fixture for naming.dynamic_names: two of its metric
// families are assembled at run time, so paul cannot read their names and a human
// declares them in .paul/rules.yaml. The third is a plain literal, so a run over
// this tree has a parsed row beside the hand-declared ones.
package dynamic

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// requestsTotal is the declaration paul reads, and the control in the tests: an
// allowlist must never change a name it did not have to.
var requestsTotal = prometheus.NewCounter(prometheus.CounterOpts{
	Namespace: "dyn",
	Name:      "requests_total",
	Help:      "Requests served.",
})

// helps is a table of names, so one construction builds several families: the
// allowlist needs one entry per family at that construction, because each name is
// one row.
var helps = map[string]string{
	"queued":  "Requests waiting.",
	"dropped": "Requests dropped.",
}

// newDescs builds one descriptor per name in the table. The expression that builds
// the name is the one a human vouches for.
func newDescs() map[string]*prometheus.Desc {
	descs := make(map[string]*prometheus.Desc, len(helps))
	for name, help := range helps {
		descs[name] = prometheus.NewDesc("dyn_"+name, help, []string{"route"}, nil)
	}
	return descs
}

// exposure is one family whose suffix is chosen at run time, under a static
// namespace: a hand-declared family is the full name, namespace included.
var exposure = prometheus.NewGaugeVec(prometheus.GaugeOpts{
	Namespace: "dyn",
	Name:      fmt.Sprintf("dyn_%s_usd", "exposure"),
	Help:      "Exposure by route.",
}, []string{"route"})
