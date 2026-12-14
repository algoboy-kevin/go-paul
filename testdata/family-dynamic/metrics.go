// Package familydynamic is the fixture for `family: dynamic`: the construction
// builds the family names at run time, so nobody can state them and only the
// evidence can.
//
// The static declaration is the control: an entry that defers families must never
// change a name paul could read.
package familydynamic

import "github.com/prometheus/client_golang/prometheus"

// latchedTotal is the declaration paul reads.
var latchedTotal = prometheus.NewCounter(prometheus.CounterOpts{
	Namespace: "fdyn",
	Name:      "latched_total",
	Help:      "Latch transitions.",
})

// profile is one publishing profile: the family it declares and the label names
// it publishes. Both are runtime values, which is the whole point.
type profile struct {
	name   string
	labels []string
}

// descs builds one descriptor per profile. The name is p.name and the label list
// is p.labels: paul reads neither, so the entry for this position says
// `family: dynamic` and the evidence states the rest.
func descs(profiles []profile) []*prometheus.Desc {
	out := make([]*prometheus.Desc, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, prometheus.NewDesc(p.name, "Profile series.", p.labels, nil))
	}
	return out
}
