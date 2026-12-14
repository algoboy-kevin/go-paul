package check

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// TestJSONReportCarriesTheCountsAndCodes is the machine-readable contract: a
// caller reads counts and codes, not prose.
func TestJSONReportCarriesTheCountsAndCodes(t *testing.T) {
	report := runOn(t, map[string]registry.Row{"mm_nav_usd": deadRow()}, nil)
	var buf bytes.Buffer
	if err := report.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("the report is not valid JSON: %v\n%s", err, buf.String())
	}
	if doc["ok"] != false {
		t.Errorf("ok = %v, want false", doc["ok"])
	}
	if got, want := doc["dead_count"], float64(1); got != want {
		t.Errorf("dead_count = %v, want %v", got, want)
	}
	if got, want := doc["idle_count"], float64(0); got != want {
		t.Errorf("idle_count = %v, want %v", got, want)
	}
	if _, present := doc["dead_baseline"]; present {
		t.Error("dead_baseline is present without a ratchet base, want it absent: a delta against nothing is unknown, not zero")
	}
	violations, ok := doc["violations"].([]any)
	if !ok || len(violations) != 1 {
		t.Fatalf("violations = %v, want one", doc["violations"])
	}
	first, ok := violations[0].(map[string]any)
	if !ok {
		t.Fatalf("violation = %v, want an object", violations[0])
	}
	if first["code"] != CodeDriftAbsent {
		t.Errorf("violation code = %v, want %v", first["code"], CodeDriftAbsent)
	}
	if first["row"] != "mm_nav_usd" {
		t.Errorf("violation row = %v, want mm_nav_usd", first["row"])
	}

	ratcheted := runOn(t, map[string]registry.Row{"mm_nav_usd": deadRow()}, func(in *Input) {
		in.Base = baseOf(t, map[string]registry.Row{"mm_nav_usd": deadRow()})
	})
	buf.Reset()
	if err := ratcheted.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON() error = %v", err)
	}
	doc = map[string]any{}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("the report is not valid JSON: %v", err)
	}
	if _, present := doc["dead_baseline"]; !present {
		t.Error("dead_baseline is absent with a ratchet base, want it present")
	}
	if doc["ok"] != true {
		t.Errorf("ok = %v, want true: the violation is grandfathered", doc["ok"])
	}
}

// TestTextReportPrintsIdleRows keeps the exemption visible: a row paul stopped
// failing still has to appear, or the exemption grows quietly.
func TestTextReportPrintsIdleRows(t *testing.T) {
	idle := metric()
	idle.Status = registry.StatusIdle
	idle.Emitted = registry.EmittedAbsent
	report := runOn(t, map[string]registry.Row{"mm_nav_usd": idle}, nil)
	text := textOf(t, report)
	if !strings.Contains(text, "idle  row mm_nav_usd") {
		t.Fatalf("report does not print the idle row:\n%s", text)
	}
	if !strings.Contains(text, "check: pass") {
		t.Fatalf("report does not pass:\n%s", text)
	}
}
