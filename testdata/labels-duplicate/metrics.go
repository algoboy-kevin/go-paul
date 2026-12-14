// Package labelsduplicate is the fixture for a label list that names the same
// label twice. Prometheus refuses such a descriptor at registration, so paul
// refuses it too, and the error names the label: a family whose descriptor can
// never register has no row to catalogue.
package labelsduplicate

import "github.com/prometheus/client_golang/prometheus"

// repeated is a variable holding a literal that repeats a label: the resolution
// reads it like any other literal list, and the duplicate check still applies.
var repeated = []string{"venue", "symbol", "venue"}

var literalDup = prometheus.NewDesc("dup_literal_total", "repeats a label in the literal", []string{"venue", "venue"}, nil)

var variableDup = prometheus.NewDesc("dup_variable_total", "repeats a label in the variable", repeated, nil)
