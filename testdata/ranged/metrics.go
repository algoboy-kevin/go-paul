package ranged

import "github.com/prometheus/client_golang/prometheus"

// Table is the literal table the first two loops range over: every element is a
// string literal, so the loop is one construction and one family per element.
var Table = []string{"a_total", "b_total"}

// twice names the same family twice: a loop over a duplicate is still one row,
// because a family is a name and not an iteration.
var twice = []string{"once_total", "once_total"}

// descs builds one descriptor per name the tables hold. The producer of every
// family below is the NewDesc line, exactly as for a literal name.
func descs() []*prometheus.Desc {
	var out []*prometheus.Desc
	for _, n := range Table {
		out = append(out, prometheus.NewDesc(n, "literal table", nil, nil))
	}
	for _, n := range Table {
		out = append(out, prometheus.NewDesc(prefix+n, "literal prefix", nil, nil))
	}
	for name := range map[string]string{"map_one": "one", "map_two": "two"} {
		out = append(out, prometheus.NewDesc(name, "map literal key", nil, nil))
	}
	for name, help := range map[string]string{"kv_one": "one", "kv_two": "two"} {
		out = append(out, prometheus.NewDesc(name, help, nil, nil))
	}
	for _, n := range Names {
		out = append(out, prometheus.NewDesc(n, "another file", nil, nil))
	}
	for _, n := range twice {
		out = append(out, prometheus.NewDesc(n, "duplicate element", nil, nil))
	}
	return out
}
