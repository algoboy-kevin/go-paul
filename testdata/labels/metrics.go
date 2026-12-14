// Package labels is the fixture for label lists held in a variable: a local var
// whose only write is a literal slice, one declared with `var`, and one declared
// at package level in another file of the package. Each names the list the
// process registers, so paul reads it instead of refusing the declaration.
package labels

import "github.com/prometheus/client_golang/prometheus"

// descs builds the descriptors whose label lists are variables. The producer of
// every family below is the NewDesc line, never the variable's line: the
// declaration is what registers the family, the list is only its labels.
func descs() []*prometheus.Desc {
	// written once, as a literal, before the declarations that use it.
	lbl := []string{"symbol", "venue"}
	var side = []string{"symbol", "side"}

	return []*prometheus.Desc{
		prometheus.NewDesc("label_local_total", "labels from a local var", lbl, nil),
		prometheus.NewDesc("label_var_total", "labels from a var declaration", side, nil),
		prometheus.NewDesc("label_shared_total", "labels declared in another file", sharedLabels, nil),
		prometheus.NewDesc("label_spread_total", "labels spread with an ellipsis", lbl...),
	}
}

// vec is a NewCounterVec-style constructor over the same package-level list: the
// resolution belongs to the constructor, not to NewDesc.
var vec = prometheus.NewCounterVec(prometheus.CounterOpts{
	Namespace: "label",
	Name:      "vec_total",
	Help:      "labels from another file",
}, sharedLabels)
