// Package exposition reads a Prometheus text exposition: the thing a scraper
// sees, and the only witness of existence paul accepts (R4).
//
// Nothing in this package knows what produced the bytes. That is the point: the
// same reader serves a Go service, a Python one and a saved fixture from last
// month, so a language cannot leak into a check (R5.3).
package exposition

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FetchTimeout bounds an http(s) exposition read. A scrape that hangs is a run
// that hangs, and gen is a command an operator runs interactively.
const FetchTimeout = 10 * time.Second

// Family is one metric family as an exposition shows it.
type Family struct {
	Name   string
	Type   string   // counter, gauge, histogram, summary, or untyped when no # TYPE line says otherwise
	Unit   string   // "# UNIT", empty when the exposition does not say
	Labels []string // sorted union of the family's label names, without le and quantile
	Series int      // distinct label sets, without le and quantile
}

// Read returns the exposition bytes from a path or an http(s) URL.
//
// A saved file is a first-class input, not a fallback: a tape read next month
// resolves against the exposition captured with it, not against a live service
// (R4.3).
func Read(source string) ([]byte, error) {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		client := &http.Client{Timeout: FetchTimeout}
		resp, err := client.Get(source)
		if err != nil {
			return nil, fmt.Errorf("read the exposition: %w (pass a saved /metrics file instead of the URL)", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("read the exposition: %s answered %s (a Prometheus endpoint answers 200 with the text format; pass a saved file instead)", source, resp.Status)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("read the exposition: %s: %w", source, err)
		}
		return data, nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, fmt.Errorf("read the exposition: %w (pass the path of a saved /metrics body, or an http(s) URL)", err)
	}
	return data, nil
}

// family accumulates one metric family while the exposition is read.
type family struct {
	name   string
	typ    string
	labels map[string]bool
	series map[string]bool
}

// labelPair is one label of one sample.
type labelPair struct {
	name  string
	value string
}

// Parse reads the text exposition into families, in name order.
//
// A malformed line is an error rather than a skip: a series silently dropped here
// would become an absent row, which is exactly the false claim paul exists to
// prevent.
func Parse(data []byte) ([]Family, error) {
	declared := map[string]string{} // family name -> declared type
	units := map[string]string{}    // family name -> declared unit
	families := map[string]*family{}

	get := func(name string) *family {
		f, ok := families[name]
		if !ok {
			f = &family{name: name, labels: map[string]bool{}, series: map[string]bool{}}
			families[name] = f
		}
		return f
	}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	line := 0
	for scanner.Scan() {
		line++
		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		if strings.HasPrefix(text, "#") {
			fields := strings.Fields(text)
			if len(fields) >= 2 && fields[0] == "#" {
				switch fields[1] {
				case "EOF":
					return collect(families, declared, units), nil
				case "TYPE":
					if len(fields) < 4 {
						return nil, fmt.Errorf("exposition line %d: %q is not `# TYPE <family> <type>`", line, text)
					}
					declared[fields[2]] = fields[3]
				case "UNIT":
					if len(fields) < 4 {
						return nil, fmt.Errorf("exposition line %d: %q is not `# UNIT <family> <unit>`", line, text)
					}
					units[fields[2]] = fields[3]
				}
			}
			continue
		}

		sample, pairs, err := splitSample(text)
		if err != nil {
			return nil, fmt.Errorf("exposition line %d: %w", line, err)
		}
		name, typ := resolve(sample, declared)
		f := get(name)
		if typ != "" {
			f.typ = typ
		}
		key := make([]string, 0, len(pairs))
		for _, p := range pairs {
			// le and quantile vary within a histogram or summary series; counting
			// them would multiply one series into hundreds.
			if p.name == "le" || p.name == "quantile" {
				continue
			}
			f.labels[p.name] = true
			key = append(key, p.name+"\x00"+p.value)
		}
		sort.Strings(key)
		f.series[strings.Join(key, "\x01")] = true
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read the exposition: %w", err)
	}
	return collect(families, declared, units), nil
}

// resolve maps a sample name to its family. A histogram's samples are
// name_bucket, name_sum and name_count under one declared family, and OpenMetrics
// declares a counter as name with name_total samples, so a plain name lookup
// would count one family three times and report the wrong name.
func resolve(sample string, declared map[string]string) (string, string) {
	if typ, ok := declared[sample]; ok {
		return sample, typ
	}
	for _, suffix := range []string{"_bucket", "_sum", "_count"} {
		if base, ok := strings.CutSuffix(sample, suffix); ok {
			if typ, declaredBase := declared[base]; declaredBase && (typ == "histogram" || typ == "summary") {
				return base, typ
			}
		}
	}
	if base, ok := strings.CutSuffix(sample, "_total"); ok {
		if typ, declaredBase := declared[base]; declaredBase && typ == "counter" {
			// The series is name_total; the declaration is name. Keep the series
			// name, which is what a dashboard queries, and take the type from the
			// declaration.
			return sample, typ
		}
	}
	return sample, ""
}

// collect turns the accumulated families into a sorted slice.
func collect(families map[string]*family, declared, units map[string]string) []Family {
	out := make([]Family, 0, len(families))
	for name, f := range families {
		typ := f.typ
		if typ == "" {
			typ = declared[name]
		}
		if typ == "" {
			// Prometheus's default type when a family carries no # TYPE line.
			typ = "untyped"
		}
		labels := make([]string, 0, len(f.labels))
		for label := range f.labels {
			labels = append(labels, label)
		}
		sort.Strings(labels)
		out = append(out, Family{
			Name:   name,
			Type:   typ,
			Unit:   units[name],
			Labels: labels,
			Series: len(f.series),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// splitSample reads one sample line: `name{k="v",...} value [timestamp]`, with an
// optional exemplar after the value.
func splitSample(text string) (string, []labelPair, error) {
	i := 0
	for i < len(text) && isNameChar(text[i]) {
		i++
	}
	if i == 0 {
		return "", nil, fmt.Errorf("%q is not a sample line", text)
	}
	name := text[:i]

	var pairs []labelPair
	if i < len(text) && text[i] == '{' {
		i++
		for {
			i = skipSpace(text, i)
			if i >= len(text) {
				return "", nil, fmt.Errorf("%q: unterminated label set", text)
			}
			if text[i] == '}' {
				i++
				break
			}
			start := i
			for i < len(text) && isNameChar(text[i]) {
				i++
			}
			if i == start {
				return "", nil, fmt.Errorf("%q: label name expected at column %d", text, start+1)
			}
			label := text[start:i]
			i = skipSpace(text, i)
			if i >= len(text) || text[i] != '=' {
				return "", nil, fmt.Errorf("%q: `=` expected after label %q", text, label)
			}
			i++
			i = skipSpace(text, i)
			if i >= len(text) || text[i] != '"' {
				return "", nil, fmt.Errorf("%q: a quoted value expected for label %q", text, label)
			}
			i++
			var value strings.Builder
			closed := false
			for i < len(text) {
				c := text[i]
				if c == '\\' && i+1 < len(text) {
					switch text[i+1] {
					case 'n':
						value.WriteByte('\n')
					case 't':
						value.WriteByte('\t')
					case '\\':
						value.WriteByte('\\')
					case '"':
						value.WriteByte('"')
					default:
						value.WriteByte(text[i+1])
					}
					i += 2
					continue
				}
				if c == '"' {
					i++
					closed = true
					break
				}
				value.WriteByte(c)
				i++
			}
			if !closed {
				return "", nil, fmt.Errorf("%q: unterminated value for label %q", text, label)
			}
			pairs = append(pairs, labelPair{name: label, value: value.String()})
			i = skipSpace(text, i)
			if i < len(text) && text[i] == ',' {
				i++
				continue
			}
			if i < len(text) && text[i] == '}' {
				i++
				break
			}
			return "", nil, fmt.Errorf("%q: `,` or `}` expected after label %q", text, label)
		}
	}

	rest := strings.TrimSpace(text[i:])
	if exemplar := strings.Index(rest, "#"); exemplar >= 0 {
		rest = strings.TrimSpace(rest[:exemplar])
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("%q: the sample line has no value", text)
	}
	if _, err := strconv.ParseFloat(fields[0], 64); err != nil {
		switch fields[0] {
		case "NaN", "+Inf", "-Inf":
		default:
			return "", nil, fmt.Errorf("%q: %q is not a sample value", text, fields[0])
		}
	}
	return name, pairs, nil
}

func skipSpace(text string, i int) int {
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	return i
}

func isNameChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z':
	case c >= 'A' && c <= 'Z':
	case c >= '0' && c <= '9':
	case c == '_' || c == ':':
	default:
		return false
	}
	return true
}
