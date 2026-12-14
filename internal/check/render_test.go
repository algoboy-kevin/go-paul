package check

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// deadReport is a run with one dead row and the ratchet on, which is the shape the
// renderers have to carry without losing a count.
func deadReport(t *testing.T) Report {
	t.Helper()
	reg := baseRegistry()
	// The artefact verified a family declared in the same file, so it
	// demonstrably reaches svc/metrics.go and the absent orders_total is a death
	// rather than a narrow capture.
	reg.Rows["metrics_sibling_total"] = verifiedSeries("svc2", registry.StabilityInternal)
	row := reg.Rows["orders_total"]
	row.Sources[0].Verdict = registry.VerdictMissing
	reg.Rows["orders_total"] = row
	return runFixture(t, reg, baseRules(t), func(in *Input) {
		in.Base = baseOf(baseRegistry())
	})
}

func TestReportJSONCarriesTheCountsAndTheRatchet(t *testing.T) {
	report := deadReport(t)
	var buf bytes.Buffer
	if err := report.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	var doc struct {
		OK           bool `json:"ok"`
		DeadCount    int  `json:"dead_count"`
		IdleCount    int  `json:"idle_count"`
		UnknownCount int  `json:"unknown_count"`
		DeadBaseline *int `json:"dead_baseline"`
		DeadDelta    *int `json:"dead_delta"`
		Failing      int  `json:"failing"`
		Violations   []struct {
			Code string `json:"code"`
			Row  string `json:"row"`
			Fix  string `json:"fix"`
		} `json:"violations"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, buf.String())
	}
	if doc.OK {
		t.Fatal("ok = true, want false for a dead row")
	}
	if doc.DeadCount != 1 || doc.DeadBaseline == nil || *doc.DeadBaseline != 0 || doc.DeadDelta == nil || *doc.DeadDelta != 1 {
		t.Fatalf("counts = %+v, want dead_count 1, baseline 0, delta 1", doc)
	}
	if doc.Failing != len(doc.Violations) {
		t.Fatalf("failing = %d but %d violations, want them to agree", doc.Failing, len(doc.Violations))
	}
	seen := false
	for _, v := range doc.Violations {
		if v.Code == CodeDriftAbsent && v.Row == "orders_total" && v.Fix != "" {
			seen = true
		}
	}
	if !seen {
		t.Fatalf("violations = %+v, want %q naming the row with a fix", doc.Violations, CodeDriftAbsent)
	}
}

func TestReportJSONOmitsADeltaItDoesNotHave(t *testing.T) {
	report := runFixture(t, baseRegistry(), baseRules(t), nil)
	var buf bytes.Buffer
	if err := report.WriteJSON(&buf); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	if strings.Contains(buf.String(), "dead_delta") {
		t.Fatalf("json carries dead_delta without a base revision:\n%s", buf.String())
	}
}

func TestReportTextPrintsBothCountsAndTheVerdict(t *testing.T) {
	report := deadReport(t)
	var buf bytes.Buffer
	if err := report.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"FAIL  drift.absent  row orders_total",
		"dead_count 1",
		"idle_count 0",
		"dead_baseline 0",
		"dead_delta +1",
		"check: fail",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("text report does not contain %q:\n%s", want, out)
		}
	}
}

func TestReportTextSaysAbsenceWasNotJudgedOnAPartialView(t *testing.T) {
	reg := baseRegistry()
	reg.View = registry.ViewPartial
	report := runFixture(t, reg, baseRules(t), nil)
	var buf bytes.Buffer
	if err := report.WriteText(&buf); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	if !strings.Contains(buf.String(), "dead_count not judged") {
		t.Fatalf("a partial view printed a dead count:\n%s", buf.String())
	}
}
