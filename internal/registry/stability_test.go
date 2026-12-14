package registry

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeRow puts one row in a registry file and loads it back, so the assertion is
// about what a reader of the committed file gets, not about a Go literal.
func writeRow(t *testing.T, row string) (Registry, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "registry.json")
	body := `{"schema_version": 1, "view": "complete", "rows": {"mm_x_usd": ` + row + `}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return Load(path)
}

// TestLoadAcceptsEachStabilityLevel is the authored half's contract: the three
// levels paul names are all valid, and a row nobody has authored yet (no
// stability at all) is valid too, because gen writes such a row as proposed and a
// human fills the promise in.
func TestLoadAcceptsEachStabilityLevel(t *testing.T) {
	tests := []struct {
		name      string
		stability string
	}{
		{name: "a public promise", stability: StabilityPublic},
		{name: "an internal operational number", stability: StabilityInternal},
		{name: "an experimental rollout", stability: StabilityExperimental},
		{name: "nobody has decided yet", stability: ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := `{"type": "gauge", "labels": [], "series_observed": 1, "emitted": "exists", "status": "active"`
			if tc.stability != "" {
				row += `, "stability": "` + tc.stability + `"`
			}
			row += `}`

			got, err := writeRow(t, row)
			if err != nil {
				t.Fatalf("Load() error = %v, want nil for stability %q", err, tc.stability)
			}
			if level := got.Rows["mm_x_usd"].Stability; level != tc.stability {
				t.Fatalf("stability = %q, want %q: the authored value survives the round trip", level, tc.stability)
			}
		})
	}
}

// TestLoadRejectsAnUnknownStability is the loud failure the card asks for: the
// error names the row and the value, so a reviewer can open the file and fix the
// row it is about. It is a refusal rather than a warning because the alternative
// is a registry that says a row is "beta" and a report that has to guess which
// section it belongs to.
func TestLoadRejectsAnUnknownStability(t *testing.T) {
	// The trading vocabulary the field replaced, a typo, and a case that would
	// otherwise pass a case-insensitive comparison: all refused.
	for _, level := range []string{"beta", "core", "portfolio", "strategy", "tier-0", "PUBLIC", "public "} {
		t.Run(level, func(t *testing.T) {
			row := `{"type": "gauge", "labels": [], "series_observed": 1, "emitted": "exists", "status": "active", "stability": "` + level + `"}`
			_, err := writeRow(t, row)
			if err == nil {
				t.Fatalf("Load() error = nil, want a refusal for stability %q", level)
			}
			text := err.Error()
			if !strings.Contains(text, `"mm_x_usd"`) {
				t.Fatalf("error = %q, want it to name the row", text)
			}
			if !strings.Contains(text, `"`+level+`"`) {
				t.Fatalf("error = %q, want it to name the value %q", text, level)
			}
			for _, known := range StabilityLevels() {
				if !strings.Contains(text, known) {
					t.Fatalf("error = %q, want it to list %q among the levels paul knows", text, known)
				}
			}
		})
	}
}

// TestStabilityLevelsIsAFreshSlice keeps the levels a constant of the package: a
// caller that sorts or trims the list cannot change what paul accepts for
// everybody else in the same process.
func TestStabilityLevelsIsAFreshSlice(t *testing.T) {
	levels := StabilityLevels()
	levels[0] = "whatever"
	if got := StabilityLevels()[0]; got != StabilityPublic {
		t.Fatalf("StabilityLevels()[0] = %q after a caller mutated its copy, want %q", got, StabilityPublic)
	}
	if !IsKnownStability(StabilityExperimental) {
		t.Fatal("IsKnownStability(experimental) = false, want true")
	}
	if IsKnownStability("") || IsKnownStability("beta") {
		t.Fatal("IsKnownStability accepted a level paul does not know")
	}
}
