package familydynamicnarrow

import "github.com/prometheus/client_golang/prometheus"

// hedged is the static declaration that lets a capture demonstrate it reached
// this file at all.
var hedged = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "fdn",
	Name:      "hedged",
	Help:      "Hedged position, in units.",
})

// profile is one publishing profile: the family it declares and the labels it
// publishes. Both are runtime values, which is the whole point.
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
		out = append(out, prometheus.NewDesc(p.name, "Strategy series.", p.labels, nil))
	}
	return out
}
