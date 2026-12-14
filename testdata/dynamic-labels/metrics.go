// Package dynamiclabels is the fixture for a declaration whose name and label set
// are both built at run time: a strategy profile supplies the family name and the
// label names that family carries, so paul can read neither from the source.
//
// It is the shape naming.dynamic_names has to accommodate: the entry that vouches
// for the name may state the label set too, or say `labels: dynamic` and let an
// evidence observation state it.
package dynamiclabels

import "github.com/prometheus/client_golang/prometheus"

// profile is one publishing profile: the family it declares and the label names it
// publishes. Both fields are runtime values, which is the whole point.
type profile struct {
	name   string
	labels []string
}

// descs builds one descriptor per profile.
//
// The name is p.name and the label list is p.labels: paul resolves neither, so the
// position below is what an operator copies into naming.dynamic_names.
func descs(profiles []profile) []*prometheus.Desc {
	out := make([]*prometheus.Desc, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, prometheus.NewDesc(p.name, "Profile series.", p.labels, nil))
	}
	return out
}
