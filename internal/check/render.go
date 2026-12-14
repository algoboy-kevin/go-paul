package check

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// JSONReport is the --json shape of one run. It is a stable document because CI,
// a dashboard and a report all read it instead of parsing prose: the fields a
// machine needs are counts and codes, and the prose stays in detail and fix.
type JSONReport struct {
	SchemaVersion int    `json:"schema_version"`
	OK            bool   `json:"ok"`
	Rows          int    `json:"rows"`
	View          string `json:"view"`
	Partial       bool   `json:"partial"`
	DriftChecked  bool   `json:"drift_checked"`
	Ratchet       bool   `json:"ratchet"`
	Strict        bool   `json:"strict"`

	DeadCount    int      `json:"dead_count"`
	IdleCount    int      `json:"idle_count"`
	UnknownCount int      `json:"unknown_count"`
	IdleRows     []string `json:"idle_rows"`

	// ScopedCount is the rows the evidence does not show that lie outside what the
	// artefact could speak to: absent from the capture, not absent from the
	// estate. DeferredUnexercised names the `family: dynamic` sites the artefact
	// attributed nothing to, so a machine reader can tell an unexercised deferral
	// from a stale one.
	ScopedCount         int      `json:"scoped_count"`
	DeferredUnexercised []string `json:"deferred_unexercised,omitempty"`

	// DeadBaseline and DeadDelta are present only when a base revision was loaded,
	// because a delta against nothing is not zero, it is unknown.
	DeadBaseline *int `json:"dead_baseline,omitempty"`
	DeadDelta    *int `json:"dead_delta,omitempty"`

	Failing       int             `json:"failing"`
	Grandfathered int             `json:"grandfathered"`
	Violations    []JSONViolation `json:"violations"`
	Notices       []string        `json:"notices"`
}

// JSONViolation is one finding in machine-readable form.
type JSONViolation struct {
	Code          string `json:"code"`
	Rule          string `json:"rule"`
	Row           string `json:"row,omitempty"`
	Subject       string `json:"subject,omitempty"`
	Detail        string `json:"detail"`
	Fix           string `json:"fix"`
	Source        string `json:"source,omitempty"`
	Grandfathered bool   `json:"grandfathered"`
}

// AsJSON returns the report as the --json document.
func (r Report) AsJSON() JSONReport {
	out := JSONReport{
		SchemaVersion:       1,
		OK:                  r.OK(),
		Rows:                r.Rows,
		View:                r.View,
		Partial:             r.Partial,
		DriftChecked:        r.DriftChecked,
		Ratchet:             r.Ratchet,
		DeadCount:           r.DeadCount,
		IdleCount:           r.IdleCount,
		UnknownCount:        r.UnknownCount,
		IdleRows:            append([]string{}, r.IdleRows...),
		ScopedCount:         r.ScopedCount,
		DeferredUnexercised: append([]string{}, r.DeferredUnexercised...),
		Failing:             len(r.Failing()),
		Grandfathered:       len(r.Grandfathered()),
		Violations:          make([]JSONViolation, 0, len(r.Violations)),
		Notices:             append([]string{}, r.Notices...),
	}
	if r.Ratchet {
		baseline, delta := r.DeadBaseline, r.DeadDelta
		out.DeadBaseline = &baseline
		out.DeadDelta = &delta
	}
	for _, v := range r.Violations {
		out.Violations = append(out.Violations, JSONViolation{
			Code:          v.Code,
			Rule:          v.Rule,
			Row:           v.Row,
			Subject:       v.Subject,
			Detail:        v.Detail,
			Fix:           v.Fix,
			Source:        v.Source,
			Grandfathered: v.Grandfathered,
		})
	}
	return out
}

// WriteJSON writes the machine-readable report.
func (r Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r.AsJSON()); err != nil {
		return fmt.Errorf("check: write the json report: %w", err)
	}
	return nil
}

// WriteText writes the report a person reads: one block per finding, the counts
// the ratchet is judged by, and one verdict line.
func (r Report) WriteText(w io.Writer) error {
	var b strings.Builder
	fmt.Fprintf(&b, "paul check: %d rows, view %s, drift %s%s\n", r.Rows, r.View, checkedWord(r.DriftChecked), ratchetSuffix(r))

	for _, notice := range r.Notices {
		fmt.Fprintf(&b, "note  %s\n", notice)
	}

	for _, v := range r.Violations {
		marker := "FAIL "
		if v.Grandfathered {
			marker = "GRAND"
		}
		fmt.Fprintf(&b, "%s %s\n", marker, v.String())
		fmt.Fprintf(&b, "      %s\n", v.Detail)
		fmt.Fprintf(&b, "      fix: %s\n", v.Fix)
	}

	for _, name := range r.IdleRows {
		fmt.Fprintf(&b, "idle  row %s  (status idle: absent and exempt, counted not failed)\n", name)
	}

	if r.Partial {
		b.WriteString("dead_count not judged  idle_count not judged  (a partial view may not call a row dead)\n")
	} else {
		fmt.Fprintf(&b, "dead_count %d  idle_count %d  unknown_count %d  scoped_count %d", r.DeadCount, r.IdleCount, r.UnknownCount, r.ScopedCount)
		if r.Ratchet {
			fmt.Fprintf(&b, "  dead_baseline %d  dead_delta %+d", r.DeadBaseline, r.DeadDelta)
		}
		b.WriteString("\n")
	}

	verdict := "pass"
	if !r.OK() {
		verdict = "fail"
	}
	fmt.Fprintf(&b, "check: %s (%d failing, %d grandfathered)\n", verdict, len(r.Failing()), len(r.Grandfathered()))

	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("check: write the report: %w", err)
	}
	return nil
}

func checkedWord(checked bool) string {
	if checked {
		return "checked"
	}
	return "not checked"
}

func ratchetSuffix(r Report) string {
	if !r.Ratchet {
		return ""
	}
	return ", ratchet on"
}
