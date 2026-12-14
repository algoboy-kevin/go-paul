package registry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Defect is one schema violation, addressed the way a reviewer can act on it: the
// JSON path of the offending value and what is wrong with it.
type Defect struct {
	Path    string
	Problem string
}

// ValidateDocument checks doc against the registry JSON Schema in schema.
//
// The schema in .paul/schema/ is the contract, so it is read as bytes and checked
// as data rather than restated as a Go type: a generator that drifts from the
// committed schema must fail here, not in a reviewer's head. The validator
// implements the subset of JSON Schema 2020-12 that the registry schema uses and
// refuses any keyword it does not implement, so a schema that grows a construct
// nobody checks fails loudly instead of silently checking nothing.
func ValidateDocument(schema, doc []byte) ([]Defect, error) {
	root, err := decodeJSON(schema)
	if err != nil {
		return nil, fmt.Errorf("registry: schema is not valid JSON: %w", err)
	}
	value, err := decodeJSON(doc)
	if err != nil {
		return nil, fmt.Errorf("registry: document is not valid JSON: %w", err)
	}
	var defects []Defect
	if err := checkNode(root, root, value, "", &defects); err != nil {
		return nil, err
	}
	sort.Slice(defects, func(i, j int) bool { return defects[i].Path < defects[j].Path })
	return defects, nil
}

// FormatDefects renders defects one per line, for an error message that names the
// field and the fix.
func FormatDefects(defects []Defect) string {
	lines := make([]string, 0, len(defects))
	for _, d := range defects {
		path := d.Path
		if path == "" {
			path = "(root)"
		}
		lines = append(lines, path+": "+d.Problem)
	}
	return strings.Join(lines, "\n  ")
}

func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// supported keywords. Anything else in the schema is a validator gap, not a
// no-op.
var schemaKeywords = map[string]bool{
	"$schema": true, "$id": true, "$defs": true, "$ref": true, "$comment": true,
	"title": true, "description": true, "default": true, "examples": true, "deprecated": true,
	"type": true, "const": true, "enum": true, "oneOf": true,
	"required": true, "properties": true, "additionalProperties": true,
	"items": true, "minItems": true, "maxItems": true,
	"minLength": true, "maxLength": true, "pattern": true,
	"minimum": true, "maximum": true,
}

func checkNode(root, node, value any, path string, defects *[]Defect) error {
	switch n := node.(type) {
	case bool:
		// JSON Schema allows a boolean schema; false accepts nothing.
		if !n {
			*defects = append(*defects, Defect{Path: path, Problem: "the schema forbids a value here"})
		}
		return nil
	case map[string]any:
		return checkObjectNode(root, n, value, path, defects)
	default:
		return fmt.Errorf("registry: a schema node at %q is neither an object nor a boolean", path)
	}
}

func checkObjectNode(root any, node map[string]any, value any, path string, defects *[]Defect) error {
	if ref, ok := node["$ref"]; ok {
		target := pointer(root, ref)
		if target == nil {
			return fmt.Errorf("registry: the schema ref %v does not resolve inside the document", ref)
		}
		if err := checkNode(root, target, value, path, defects); err != nil {
			return err
		}
	}

	for keyword := range node {
		if !schemaKeywords[keyword] {
			return fmt.Errorf("registry: the schema uses %q, which paul's validator does not implement: implement it or remove it, but do not let it check nothing", keyword)
		}
	}

	if raw, ok := node["oneOf"]; ok {
		return checkOneOf(root, raw, value, path, defects)
	}

	if raw, ok := node["type"]; ok {
		if !matchesType(raw, value) {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %s, want %v", typeName(value), raw)})
			return nil // the deeper checks describe a value of the wrong shape
		}
	}

	if raw, ok := node["const"]; ok && !jsonEqual(raw, value) {
		*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %s, want %s", compact(value), compact(raw))})
	}
	if raw, ok := node["enum"]; ok {
		allowed, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("registry: the schema's enum at %q is not an array", path)
		}
		found := false
		for _, a := range allowed {
			if jsonEqual(a, value) {
				found = true
				break
			}
		}
		if !found {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %s, want one of %s", compact(value), compact(raw))})
		}
	}

	switch v := value.(type) {
	case map[string]any:
		return checkObjectKeywords(root, node, v, path, defects)
	case []any:
		return checkArrayKeywords(root, node, v, path, defects)
	case string:
		return checkStringKeywords(node, v, path, defects)
	case json.Number:
		return checkNumberKeywords(node, v, path, defects)
	}
	return nil
}

// checkOneOf accepts a value that matches exactly one of the listed shapes. It is
// how the registry says "a row is a metric row or an event row, never a mixture"
// without inventing a discriminator field the registry does not need.
func checkOneOf(root, raw, value any, path string, defects *[]Defect) error {
	branches, ok := raw.([]any)
	if !ok || len(branches) == 0 {
		return fmt.Errorf("registry: oneOf at %q is not a non-empty array", path)
	}
	matched := 0
	var deepest []Defect
	for _, branch := range branches {
		var branchDefects []Defect
		if err := checkNode(root, branch, value, path, &branchDefects); err != nil {
			return err
		}
		if len(branchDefects) == 0 {
			matched++
			continue
		}
		// The shape that came closest is the one the author meant: a metric row
		// missing one generated field, not the event shape it shares nothing with.
		if deepest == nil || len(branchDefects) < len(deepest) {
			deepest = branchDefects
		}
	}
	if matched == 1 {
		return nil
	}
	if matched == 0 && len(deepest) > 0 {
		// Report the closest shape's defects: they carry the path of the field that
		// actually needs fixing, which a summary of two shapes does not.
		*defects = append(*defects, deepest...)
		return nil
	}
	*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("matches %d of the %d allowed shapes, want exactly one", matched, len(branches))})
	return nil
}

func checkObjectKeywords(root any, node map[string]any, value map[string]any, path string, defects *[]Defect) error {
	if raw, ok := node["required"]; ok {
		names, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("registry: required at %q is not an array", path)
		}
		for _, name := range names {
			key, _ := name.(string)
			if _, present := value[key]; !present {
				*defects = append(*defects, Defect{Path: join(path, key), Problem: "is missing"})
			}
		}
	}

	properties, _ := node["properties"].(map[string]any)
	additional, hasAdditional := node["additionalProperties"]

	for _, key := range sortedKeys(value) {
		if sub, ok := properties[key]; ok {
			if err := checkNode(root, sub, value[key], join(path, key), defects); err != nil {
				return err
			}
			continue
		}
		if !hasAdditional {
			continue
		}
		switch a := additional.(type) {
		case bool:
			if !a {
				*defects = append(*defects, Defect{Path: join(path, key), Problem: "is not a key the schema names (remove it, or add it to .paul/schema/registry.schema.json)"})
			}
		case map[string]any:
			if err := checkNode(root, a, value[key], join(path, key), defects); err != nil {
				return err
			}
		default:
			return fmt.Errorf("registry: additionalProperties at %q is neither a boolean nor a schema", path)
		}
	}
	return nil
}

func checkArrayKeywords(root, node any, value []any, path string, defects *[]Defect) error {
	if raw, ok := node.(map[string]any)["items"]; ok {
		for i, item := range value {
			if err := checkNode(root, raw, item, fmt.Sprintf("%s[%d]", path, i), defects); err != nil {
				return err
			}
		}
	}
	if raw, ok := node.(map[string]any)["minItems"]; ok {
		if want, err := asInt(raw); err == nil && len(value) < want {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("has %d items, want at least %d", len(value), want)})
		}
	}
	if raw, ok := node.(map[string]any)["maxItems"]; ok {
		if want, err := asInt(raw); err == nil && len(value) > want {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("has %d items, want at most %d", len(value), want)})
		}
	}
	return nil
}

func checkStringKeywords(node map[string]any, value, path string, defects *[]Defect) error {
	if raw, ok := node["minLength"]; ok {
		if want, err := asInt(raw); err == nil && len(value) < want {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %q (%d characters), want at least %d", value, len(value), want)})
		}
	}
	if raw, ok := node["maxLength"]; ok {
		if want, err := asInt(raw); err == nil && len(value) > want {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %d characters, want at most %d", len(value), want)})
		}
	}
	if raw, ok := node["pattern"]; ok {
		pattern, ok := raw.(string)
		if !ok {
			return fmt.Errorf("registry: pattern at %q is not a string", path)
		}
		match, err := regexp.MatchString(pattern, value)
		if err != nil {
			return fmt.Errorf("registry: pattern %q at %q does not compile: %w", pattern, path, err)
		}
		if !match {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %q, want a value matching %s", value, pattern)})
		}
	}
	return nil
}

func checkNumberKeywords(node map[string]any, value json.Number, path string, defects *[]Defect) error {
	number, err := value.Float64()
	if err != nil {
		return fmt.Errorf("registry: %s is not a number: %w", path, err)
	}
	if raw, ok := node["minimum"]; ok {
		if min, err := asFloat(raw); err == nil && number < min {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %v, want at least %v", number, min)})
		}
	}
	if raw, ok := node["maximum"]; ok {
		if max, err := asFloat(raw); err == nil && number > max {
			*defects = append(*defects, Defect{Path: path, Problem: fmt.Sprintf("is %v, want at most %v", number, max)})
		}
	}
	return nil
}

func matchesType(raw any, value any) bool {
	switch want := raw.(type) {
	case string:
		return matchesSingleType(want, value)
	case []any:
		for _, item := range want {
			if name, ok := item.(string); ok && matchesSingleType(name, value) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func matchesSingleType(want string, value any) bool {
	switch want {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number":
		_, ok := value.(json.Number)
		return ok
	case "integer":
		number, ok := value.(json.Number)
		if !ok {
			return false
		}
		if _, err := strconv.ParseInt(number.String(), 10, 64); err == nil {
			return true
		}
		if f, err := strconv.ParseFloat(number.String(), 64); err == nil {
			return f == float64(int64(f))
		}
		return false
	default:
		return false
	}
}

func typeName(value any) string {
	switch value.(type) {
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	case nil:
		return "null"
	default:
		return "an unknown value"
	}
}

// pointer resolves a local JSON pointer such as "#/$defs/row".
func pointer(root any, ref any) any {
	text, ok := ref.(string)
	if !ok || !strings.HasPrefix(text, "#") {
		return nil
	}
	node := root
	for _, part := range strings.Split(strings.TrimPrefix(text, "#"), "/") {
		if part == "" {
			continue
		}
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		object, ok := node.(map[string]any)
		if !ok {
			return nil
		}
		next, ok := object[part]
		if !ok {
			return nil
		}
		node = next
	}
	return node
}

func jsonEqual(a, b any) bool {
	return compact(a) == compact(b)
}

func compact(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(data)
}

func asInt(raw any) (int, error) {
	number, ok := raw.(json.Number)
	if !ok {
		return 0, fmt.Errorf("not a number")
	}
	i, err := strconv.Atoi(number.String())
	return i, err
}

func asFloat(raw any) (float64, error) {
	number, ok := raw.(json.Number)
	if !ok {
		return 0, fmt.Errorf("not a number")
	}
	return number.Float64()
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
