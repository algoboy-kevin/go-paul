package registry

import (
	"strings"
	"testing"
)

// stabilityRow is a valid row carrying one stability level, so an assertion about
// stability cannot pass because the row was broken elsewhere.
func stabilityRow(level string) string {
	row := `{"shape": "series", "unit": "count", "status": "active", "sources": [{"store": "prometheus", "role": "primary", "verdict": "declared", "verdict_as_of": "2026-11-30T09:00:00Z"}]`
	if level != "" {
		row += `, "stability": "` + level + `"`
	}
	return row + `}`
}

// TestLoadAcceptsEachStabilityLevel is the authored half's contract: the three
// levels paul names are all valid, and a row nobody has authored yet (no
// stability at all) is valid too, because a human fills the promise in.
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
			got, err := loadRow(t, stabilityRow(tc.stability))
			if err != nil {
				t.Fatalf("Load() error = %v, want nil for stability %q", err, tc.stability)
			}
			if level := got.Rows["mm_x_usd"].Stability; level != tc.stability {
				t.Fatalf("stability = %q, want %q: the authored value survives the round trip", level, tc.stability)
			}
		})
	}
}

// TestLoadRejectsAnUnknownStability is the loud failure PD-5 asked for: the error
// names the row and the value, so a reviewer can open the file and fix the row it
// is about. It is a refusal rather than a warning because the alternative is a
// registry that says a row is "beta" and a report that has to guess which section
// it belongs to.
func TestLoadRejectsAnUnknownStability(t *testing.T) {
	// The trading vocabulary the field replaced, a typo, and a case that would
	// otherwise pass a case-insensitive comparison: all refused.
	for _, level := range []string{"beta", "core", "portfolio", "strategy", "tier-0", "PUBLIC", "public "} {
		t.Run(level, func(t *testing.T) {
			_, err := loadRow(t, stabilityRow(level))
			if err == nil {
				t.Fatalf("Load() error = nil, want a refusal for stability %q", level)
			}
			text := err.Error()
			if !strings.Contains(text, `rows["mm_x_usd"]`) {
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

// TestTheShapeRoleAndVerdictListsAreConstants pins the other three vocabularies the
// model owns, and proves the predicates refuse a value outside them.
func TestTheShapeRoleAndVerdictListsAreConstants(t *testing.T) {
	if got := strings.Join(Shapes(), ","); got != "series,fact,snapshot" {
		t.Fatalf("Shapes() = %q", got)
	}
	if got := strings.Join(Roles(), ","); got != "primary,replica" {
		t.Fatalf("Roles() = %q", got)
	}
	if got := strings.Join(Verdicts(), ","); got != "verified,declared,missing" {
		t.Fatalf("Verdicts() = %q", got)
	}
	if IsKnownShape("") || IsKnownShape("event") {
		t.Fatal("IsKnownShape accepted a shape paul does not know")
	}
	if IsKnownRole("") || IsKnownRole("leader") {
		t.Fatal("IsKnownRole accepted a role paul does not know")
	}
	if IsKnownVerdict("") || IsKnownVerdict("emitted") {
		t.Fatal("IsKnownVerdict accepted a verdict paul does not know")
	}
	if !IsKnownShape(ShapeFact) || !IsKnownRole(RoleReplica) || !IsKnownVerdict(VerdictDeclared) {
		t.Fatal("a known value was refused")
	}
}
