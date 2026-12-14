// Package labelsdynamic is the fixture for the label lists paul must keep
// refusing: one built by a call, one reassigned after the declaration that used
// it, one a package-level literal is appended to, one a package-level var is
// assigned from a call, and one that arrives as a parameter. Following a literal
// is the rule; guessing where no literal exists is what the rule forbids.
package labelsdynamic

import "github.com/prometheus/client_golang/prometheus"

// grown is a literal the package appends to, so today's literal is not the list
// the process registers.
var grown = []string{"symbol"}

// built is a package-level label list assembled at run time.
var built = buildLabels()

func init() {
	grown = append(grown, "kind")
}

func descs() []*prometheus.Desc {
	appended := append([]string{"symbol"}, "side")
	reassigned := []string{"symbol", "venue"}
	out := []*prometheus.Desc{
		prometheus.NewDesc("dyn_appended_total", "built by append", appended, nil),
		prometheus.NewDesc("dyn_reassigned_total", "reassigned after this use", reassigned, nil),
		prometheus.NewDesc("dyn_grown_total", "appended to at package level", grown, nil),
		prometheus.NewDesc("dyn_built_total", "built by a call", built, nil),
	}
	reassigned = append(reassigned, "kind")
	out = append(out, fromParameter([]string{"symbol"})...)
	return out
}

// fromParameter takes the label list as a parameter: what the caller passes is
// not a literal paul read, whatever the caller wrote at the call site.
func fromParameter(labels []string) []*prometheus.Desc {
	return []*prometheus.Desc{
		prometheus.NewDesc("dyn_parameter_total", "label list from a parameter", labels, nil),
	}
}

func buildLabels() []string { return []string{"symbol", "venue"} }
