package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// typesPath is one fixture of the declared type registry estate.
func typesPath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "testdata", "check", "types", name)
}

// typesArgs is one check invocation against the type-registry estate, spelled the
// way an operator would spell it. An empty registry name leaves --type-registry out,
// which is the 0.1.0 invocation.
func typesArgs(t *testing.T, registryName, typeRegistryName string, extra ...string) []string {
	t.Helper()
	args := []string{
		"check",
		"--registry", typesPath(t, registryName),
		"--schema", filepath.Join(repoRoot(t), ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(repoRoot(t), "testdata", "check", "rules", "valid.yaml"),
	}
	if typeRegistryName != "" {
		args = append(args, "--type-registry", typesPath(t, typeRegistryName))
	}
	return append(args, extra...)
}

// TestCheckRetiresTheNoticeWhenARegistryIsSupplied is R11.1 at the command's edge:
// a fact whose schema, columns and ev match the declared type passes, and the 0.1.0
// not-enforced notice is gone because the rule now runs.
func TestCheckRetiresTheNoticeWhenARegistryIsSupplied(t *testing.T) {
	stdout, err := run(t, typesArgs(t, "registry-good.json", "good.json")...)
	if err != nil {
		t.Fatalf("check --type-registry error = %v, want nil\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "check: pass") {
		t.Fatalf("output does not contain the pass verdict:\n%s", stdout)
	}
	if strings.Contains(stdout, "not enforced in v0.1.0") {
		t.Fatalf("the not-enforced notice is still printed with a registry supplied:\n%s", stdout)
	}

	// The machine report carries the same verdict: no type finding, no notice.
	stdout, err = run(t, typesArgs(t, "registry-good.json", "good.json", "--json")...)
	if err != nil {
		t.Fatalf("check --type-registry --json error = %v, want nil\n%s", err, stdout)
	}
	var doc struct {
		OK      bool     `json:"ok"`
		Notices []string `json:"notices"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, stdout)
	}
	if !doc.OK {
		t.Fatalf("json ok = false, want a clean verdict:\n%s", stdout)
	}
	for _, notice := range doc.Notices {
		if strings.Contains(notice, "require_declared_type is not enforced") {
			t.Fatalf("json notices = %v, want the not-enforced notice retired", doc.Notices)
		}
	}
}

// TestCheckNamesEachDeclaredTypeViolationThroughTheCommand is R11.2–R11.5 the way an
// operator meets them: a real registry file and a real type registry, one finding per
// break, the row and the field named, and exit 1 as the verdict.
func TestCheckNamesEachDeclaredTypeViolationThroughTheCommand(t *testing.T) {
	cases := []struct {
		name     string
		registry string
		want     []string
	}{
		{
			name:     "R11.5 a fact with no schema",
			registry: "registry-schema-missing.json",
			want: []string{
				"FAIL  event.schema-missing  row job_runs",
				`author rows["job_runs"].schema`,
			},
		},
		{
			name:     "R11.2 a schema the type registry does not declare",
			registry: "registry-undeclared-type.json",
			want: []string{
				"FAIL  event.undeclared-type  row job_runs  subject svc.job_runs.v0",
				`declare "svc.job_runs.v0" in the type registry`,
			},
		},
		{
			name:     "R11.3 a column its type does not declare",
			registry: "registry-column-undeclared.json",
			want: []string{
				"FAIL  event.column-undeclared  row job_runs  subject tenant",
				"svc.job_runs.v1",
			},
		},
		{
			name:     "R11.4 an ev enum the type disagrees with",
			registry: "registry-ev-mismatch.json",
			want: []string{
				"FAIL  event.ev-mismatch  row job_runs  subject svc.job_runs.v1",
				"declares ev [intent_place] and the type registry entry \"svc.job_runs.v1\" declares ev [intent_place, result]",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, err := run(t, typesArgs(t, tc.registry, "good.json")...)
			if err != errNotConformant {
				t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
			}
			for _, want := range tc.want {
				if !strings.Contains(stdout, want) {
					t.Fatalf("output does not contain %q:\n%s", want, stdout)
				}
			}
		})
	}
}

// TestCheckRefusesATypeRegistryItCannotUse is S4's config-error half: a duplicate
// schema, an unknown key and a column type no reader decodes are exit-2 errors that
// name the file, the entry and the fix — never a report.
func TestCheckRefusesATypeRegistryItCannotUse(t *testing.T) {
	cases := []struct {
		name string
		file string
		want []string
	}{
		{
			name: "a duplicate schema names both entries",
			file: "duplicate-schema.json",
			want: []string{`repeats schema "svc.job_runs.v1"`, "types[0]", "types[1]", "duplicate-schema.json"},
		},
		{
			name: "an unknown key names the key and the shape",
			file: "unknown-key.json",
			want: []string{"colums", "type-registry.schema.json"},
		},
		{
			name: "a column type a reader cannot decode names the type and the list",
			file: "bad-column-type.json",
			want: []string{`"object"`, "int64, float64, string, bool"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, err := run(t, typesArgs(t, "registry-good.json", tc.file)...)
			if err == nil {
				t.Fatalf("check accepted %s\n%s", tc.file, stdout)
			}
			if err == errNotConformant {
				t.Fatalf("check reported a verdict instead of a config error for %s", tc.file)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want it to name %q", err, want)
				}
			}
			if strings.Contains(stdout, "check: pass") || strings.Contains(stdout, "FAIL") {
				t.Fatalf("check wrote a report for a registry it could not read:\n%s", stdout)
			}
		})
	}
}

// TestCheckWithoutATypeRegistryKeepsTheNotice is R11.6: the 0.1.0 invocation is
// unchanged — the notice is printed with its exact text and no type-registry finding
// is raised, so a project that never supplies the file sees what it saw before.
func TestCheckWithoutATypeRegistryKeepsTheNotice(t *testing.T) {
	stdout, err := run(t, typesArgs(t, "registry-undeclared-type.json", "")...)
	if err != nil {
		t.Fatalf("check error = %v, want nil: no registry supplied means no type finding\n%s", err, stdout)
	}
	if want := "note  rules.events.require_declared_type is not enforced in v0.1.0: a fact row is its own declared type, so there is no separate event-type registry to disagree with (R7.2 has no artifact)"; !strings.Contains(stdout, want) {
		t.Fatalf("output does not contain the unchanged 0.1.0 notice %q:\n%s", want, stdout)
	}
	for _, unwanted := range []string{"event.schema-missing", "event.undeclared-type", "event.column-undeclared", "event.ev-mismatch"} {
		if strings.Contains(stdout, unwanted) {
			t.Fatalf("output raises %s with no --type-registry:\n%s", unwanted, stdout)
		}
	}
}

// TestCheckDoesNotJudgeTypesWhenTheRuleIsOff is the other switch: a registry supplied
// under a rule set that does not require a declared type is read but raises nothing
// and prints no notice, because the rule is off rather than unenforced.
func TestCheckDoesNotJudgeTypesWhenTheRuleIsOff(t *testing.T) {
	rulesPath := rulesVariant(t, rulesEdit{
		old: "  require_declared_type: true",
		new: "  require_declared_type: false",
	})
	stdout, err := run(t, typesArgs(t, "registry-undeclared-type.json", "good.json", "--rules", rulesPath)...)
	if err != nil {
		t.Fatalf("check error = %v, want nil with the rule off\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "check: pass") {
		t.Fatalf("output does not contain the pass verdict:\n%s", stdout)
	}
	for _, unwanted := range []string{"event.undeclared-type", "not enforced in v0.1.0"} {
		if strings.Contains(stdout, unwanted) {
			t.Fatalf("output contains %q with the rule off:\n%s", unwanted, stdout)
		}
	}
}
