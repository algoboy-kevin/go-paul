// Package rangeddynamic is the fixture for the tables paul must keep refusing:
// one built by a call, one holding a computed element, one the package appends
// to after declaring it, and one a parameter shadows. Following a literal is the
// rule; guessing where no literal exists is what the rule forbids.
package rangeddynamic

import "github.com/prometheus/client_golang/prometheus"

// built is a slice assembled at run time: the literal lives inside buildNames,
// one level deeper than paul follows.
var built = buildNames()

// partly holds one literal element and one computed one: a single element paul
// cannot read makes the whole table unreadable, because a name list that is
// partly a guess is not a catalogue.
var partly = []string{"part_a_total", buildName()}

// appended is a literal the package appends to in init, so today's literal is
// not what the process registers.
var appended = []string{"app_a_total"}

// shared is a literal table a function below takes as a parameter of the same
// name: inside that function the parameter is what the loop iterates over, so
// the names there are not this table's.
var shared = []string{"shared_a_total"}

func init() {
	appended = append(appended, "app_b_total")
}

func descs() []*prometheus.Desc {
	var out []*prometheus.Desc
	for _, n := range built {
		out = append(out, prometheus.NewDesc(n, "built at run time", nil, nil))
	}
	for _, n := range partly {
		out = append(out, prometheus.NewDesc(n, "partly literal", nil, nil))
	}
	for _, n := range appended {
		out = append(out, prometheus.NewDesc(n, "appended to", nil, nil))
	}
	out = append(out, fromParameter([]string{"param_a_total"})...)
	return out
}

// fromParameter ranges over the slice it was handed, whose name is the name of a
// package table: the parameter wins, and a parameter is not a table paul read.
func fromParameter(shared []string) []*prometheus.Desc {
	var out []*prometheus.Desc
	for _, n := range shared {
		out = append(out, prometheus.NewDesc(n, "parameter", nil, nil))
	}
	return out
}

func buildNames() []string { return []string{"built_a_total"} }

func buildName() string { return "part_b_total" }
