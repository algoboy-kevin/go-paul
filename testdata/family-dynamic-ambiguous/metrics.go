// Package familyambiguous is the fixture for two deferred sites in one package:
// two constructions of the same shape build families whose names only the evidence
// knows, so the evidence can never say which one built a family.
package familyambiguous

import "github.com/prometheus/client_golang/prometheus"

// profile is one publishing profile.
type profile struct {
	name   string
	labels []string
}

// descs builds one descriptor per profile.
func descs(profiles []profile) []*prometheus.Desc {
	out := make([]*prometheus.Desc, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, prometheus.NewDesc(p.name, "Profile series.", p.labels, nil))
	}
	return out
}

// offsets is the second deferred construction in the same package: paul cannot
// tell which of the two builds the family the evidence reports.
func offsets(profiles []profile) []*prometheus.Desc {
	out := make([]*prometheus.Desc, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, prometheus.NewDesc(p.name, "Offset series.", p.labels, nil))
	}
	return out
}
