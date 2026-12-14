package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// estatePath is one file of the check fixture estate.
func estatePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "testdata", "check", "estate", name)
}

// checkArgs is one check invocation against the fixture estate, spelled the way an
// operator would spell it.
func checkArgs(t *testing.T, exposition string, extra ...string) []string {
	t.Helper()
	root := repoRoot(t)
	args := []string{
		"check",
		"--root", filepath.Join(root, "testdata", "check", "estate", "tree"),
		"--exposition", exposition,
		"--registry", estatePath(t, "registry.json"),
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, "testdata", "check", "rules", "valid.yaml"),
	}
	return append(args, extra...)
}

// TestCheckPassesAConformantEstate is the command working end to end: a
// declaration, an evidence sample and a row that agree, and an exit code that says
// so.
func TestCheckPassesAConformantEstate(t *testing.T) {
	stdout, err := run(t, checkArgs(t, estatePath(t, "exposition.prom"))...)
	if err != nil {
		t.Fatalf("check error = %v, want nil\n%s", err, stdout)
	}
	for _, want := range []string{"check: pass", "dead_count 0", "idle_count 0"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output does not contain %q:\n%s", want, stdout)
		}
	}
}

// TestCheckFailsWhenTheEvidenceDoesNotShowTheRow is R2.2 through the command: the
// row is named, the dead count is printed and the exit code is the verdict.
func TestCheckFailsWhenTheEvidenceDoesNotShowTheRow(t *testing.T) {
	stdout, err := run(t, checkArgs(t, estatePath(t, "exposition-absent.prom"))...)
	if err != errNotConformant {
		t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
	}
	for _, want := range []string{"FAIL  drift.absent  row orders_total", "dead_count 1"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output does not contain %q:\n%s", want, stdout)
		}
	}
	// The fact row lives in a store this run read no evidence for, so it is not
	// called dead: the exposition cannot testify about a warehouse.
	if strings.Contains(stdout, "row job_runs") {
		t.Fatalf("output calls the fact row dead:\n%s", stdout)
	}
}

// TestCheckJSONIsTheMachineVerdict keeps --json a document a CI step can read.
func TestCheckJSONIsTheMachineVerdict(t *testing.T) {
	stdout, err := run(t, checkArgs(t, estatePath(t, "exposition-absent.prom"), "--json")...)
	if err != errNotConformant {
		t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
	}
	var doc struct {
		OK           bool `json:"ok"`
		DeadCount    int  `json:"dead_count"`
		DriftChecked bool `json:"drift_checked"`
		Violations   []struct {
			Code string `json:"code"`
			Row  string `json:"row"`
		} `json:"violations"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("decode the json report: %v\n%s", err, stdout)
	}
	if doc.OK || doc.DeadCount != 1 || !doc.DriftChecked {
		t.Fatalf("report = %+v, want ok false, dead_count 1, drift checked", doc)
	}
	if len(doc.Violations) == 0 || doc.Violations[0].Code != "drift.absent" || doc.Violations[0].Row != "orders_total" {
		t.Fatalf("violations = %+v, want drift.absent on orders_total", doc.Violations)
	}
}

// TestCheckStrictFailsAnUnverifiedPromise is the --strict wiring: the flag asks a
// question the rule set has already agreed to answer.
func TestCheckStrictFailsAnUnverifiedPromise(t *testing.T) {
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	doc, err := os.ReadFile(estatePath(t, "registry.json"))
	if err != nil {
		t.Fatalf("read the fixture registry: %v", err)
	}
	var reg map[string]any
	if err := json.Unmarshal(doc, &reg); err != nil {
		t.Fatalf("decode the fixture registry: %v", err)
	}
	rows := reg["rows"].(map[string]any)
	source := rows["orders_total"].(map[string]any)["sources"].([]any)[0].(map[string]any)
	source["verdict"] = "declared"
	delete(source, "evidence_run_id")
	edited, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		t.Fatalf("encode the registry: %v", err)
	}
	if err := os.WriteFile(registryPath, edited, 0o644); err != nil {
		t.Fatalf("write the registry: %v", err)
	}

	args := checkArgs(t, estatePath(t, "exposition.prom"), "--strict", "--registry", registryPath)
	stdout, err := run(t, args...)
	if err != errNotConformant {
		t.Fatalf("check --strict error = %v, want errNotConformant\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "strict.declared-public") {
		t.Fatalf("output does not report the unverified promise:\n%s", stdout)
	}
}

// TestCheckRefusesARuleSetItCannotActOn is S2 through the command: an unknown key
// stops the run instead of doing nothing quietly.
func TestCheckRefusesARuleSetItCannotActOn(t *testing.T) {
	body, err := os.ReadFile(filepath.Join(repoRoot(t), "testdata", "check", "rules", "valid.yaml"))
	if err != nil {
		t.Fatalf("read the rules fixture: %v", err)
	}
	rulesPath := filepath.Join(t.TempDir(), "rules.yaml")
	broken := strings.Replace(string(body), "  counter_suffix: _total", "  counter_suffix: _total\n  counter_sufix: _total", 1)
	if err := os.WriteFile(rulesPath, []byte(broken), 0o644); err != nil {
		t.Fatalf("write the rules fixture: %v", err)
	}

	stdout, err := run(t, checkArgs(t, estatePath(t, "exposition.prom"), "--rules", rulesPath)...)
	if err == nil {
		t.Fatalf("check accepted a rule set with an unknown key\n%s", stdout)
	}
	if !strings.Contains(err.Error(), "counter_sufix") {
		t.Fatalf("error = %q, want it to name the unknown key", err)
	}
}

// TestCheckRefusesARevisionThatDoesNotExist keeps --diff from becoming a silent
// pass when the revision is a typo.
func TestCheckRefusesARevisionThatDoesNotExist(t *testing.T) {
	_, err := run(t, checkArgs(t, estatePath(t, "exposition.prom"), "--diff", "no-such-rev")...)
	if err == nil {
		t.Fatal("check accepted --diff no-such-rev")
	}
	if !strings.Contains(err.Error(), "--diff") {
		t.Fatalf("error = %q, want it to name --diff", err)
	}
}

// TestCheckRefusesAMissingRegistry names the fix instead of reporting every row
// absent.
func TestCheckRefusesAMissingRegistry(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "registry.json")
	_, err := run(t, checkArgs(t, estatePath(t, "exposition.prom"), "--registry", missing)...)
	if err == nil {
		t.Fatal("check accepted a registry that does not exist")
	}
	if !strings.Contains(err.Error(), "does not exist") || !strings.Contains(err.Error(), "paul gen") {
		t.Fatalf("error = %q, want it to name the missing file and the fix", err)
	}
}

// rulesEdit is one line of the fixture rule set replaced by another.
type rulesEdit struct{ old, new string }

// treeCopy copies the fixture source tree into a temporary directory, so a case
// can add a declaration without touching the fixture.
func treeCopy(t *testing.T) string {
	t.Helper()
	src := filepath.Join(repoRoot(t), "testdata", "check", "estate", "tree")
	dst := filepath.Join(t.TempDir(), "tree")
	err := filepath.WalkDir(src, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copy the fixture tree: %v", err)
	}
	return dst
}

// registryVariant loads the fixture registry, lets the case edit it and writes it
// out, so a case states the one field it changed.
func registryVariant(t *testing.T, edit func(*registry.Registry)) string {
	t.Helper()
	reg, err := registry.Load(estatePath(t, "registry.json"))
	if err != nil {
		t.Fatalf("load the fixture registry: %v", err)
	}
	edit(&reg)
	path := filepath.Join(t.TempDir(), "registry.json")
	if _, err := registry.Save(path, reg); err != nil {
		t.Fatalf("write the registry variant: %v", err)
	}
	return path
}

// rulesVariant writes the fixture rule set with one line replaced.
func rulesVariant(t *testing.T, edits ...rulesEdit) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "testdata", "check", "rules", "valid.yaml"))
	if err != nil {
		t.Fatalf("read the rules fixture: %v", err)
	}
	body := string(data)
	for _, edit := range edits {
		changed := strings.Replace(body, edit.old, edit.new, 1)
		if changed == body {
			t.Fatalf("the rule edit %q is not in the fixture", edit.old)
		}
		body = changed
	}
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write the rules variant: %v", err)
	}
	return path
}

// TestCheckNamesEachViolationThroughTheCommand is the conformance table at the
// command boundary: every criterion of PD-2 is proved the way an operator meets
// it, by running `paul check` over a real estate and reading the finding it
// prints. The unit table in internal/check proves the rule; this proves the verb.
func TestCheckNamesEachViolationThroughTheCommand(t *testing.T) {
	cases := []struct {
		name             string
		edit             func(*registry.Registry)
		rules            []rulesEdit
		exposition       string
		extraDeclaration bool
		want             string
	}{
		{
			name: "R1.3 an authored field is missing",
			edit: func(reg *registry.Registry) {
				row := reg.Rows["job_runs"]
				row.Owner = ""
				reg.Rows["job_runs"] = row
			},
			want: "authored.missing  row job_runs  subject owner",
		},
		{
			name:             "R2.1 a declared family has no row",
			extraDeclaration: true,
			want:             "drift.no-row  subject orphan_total",
		},
		{
			name:       "R2.2 a row the evidence does not show",
			exposition: "absent",
			want:       "drift.absent  row orders_total",
		},
		{
			name:  "R3.1 a public row carries a word the project forbids",
			rules: []rulesEdit{{"forbidden_words_in_public_names: []", "forbidden_words_in_public_names: [orders]"}},
			want:  "stability.forbidden-word  row orders_total  subject orders",
		},
		{
			name: "R3.2 a promise shares its module with an experiment",
			edit: func(reg *registry.Registry) {
				row := reg.Rows["orders_total"]
				row.Stability = "experimental"
				reg.Rows["svc_trial_total"] = row
			},
			want: "stability.shared-producer-group  row orders_total  subject svc",
		},
		{
			name: "R3.3 the same rule binds a fact row",
			edit: func(reg *registry.Registry) {
				fact := reg.Rows["job_runs"]
				fact.Stability = "public"
				reg.Rows["job_runs"] = fact
				row := reg.Rows["orders_total"]
				row.Stability = "experimental"
				reg.Rows["svc_trial_total"] = row
			},
			want: "stability.shared-producer-group  row job_runs  subject svc",
		},
		{
			name: "R7.1 a fact has no envelope column",
			edit: func(reg *registry.Registry) {
				row := reg.Rows["job_runs"]
				kept := row.Sources[0].Columns[:0:0]
				for _, column := range row.Sources[0].Columns {
					if column.Name != "seq" {
						kept = append(kept, column)
					}
				}
				row.Sources[0].Columns = kept
				reg.Rows["job_runs"] = row
			},
			want: "event.envelope-field  row job_runs  subject seq",
		},
		{
			name: "R7.3 a column the tape cannot decode",
			edit: func(reg *registry.Registry) {
				row := reg.Rows["job_runs"]
				columns := append([]registry.Column(nil), row.Sources[0].Columns...)
				for i := range columns {
					if columns[i].Name == "payload" {
						columns[i].Type = "object"
					}
				}
				row.Sources[0].Columns = columns
				reg.Rows["job_runs"] = row
			},
			want: "event.column-type  row job_runs  subject payload",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := ""
			if tc.extraDeclaration {
				root = treeCopy(t)
				extra := "package extra\n\nimport \"github.com/prometheus/client_golang/prometheus\"\n\n" +
					"var orphan = prometheus.NewCounterVec(prometheus.CounterOpts{\n\tName: \"orphan_total\",\n\tHelp: \"A family no row mentions.\",\n}, []string{\"plan\"})\n"
				if err := os.WriteFile(filepath.Join(root, "orphan.go"), []byte(extra), 0o644); err != nil {
					t.Fatalf("write the extra declaration: %v", err)
				}
			}
			registryPath := estatePath(t, "registry.json")
			if tc.edit != nil {
				registryPath = registryVariant(t, tc.edit)
			}
			rulesPath := filepath.Join(repoRoot(t), "testdata", "check", "rules", "valid.yaml")
			if len(tc.rules) > 0 {
				rulesPath = rulesVariant(t, tc.rules...)
			}
			exposition := estatePath(t, "exposition.prom")
			if tc.exposition == "absent" {
				exposition = estatePath(t, "exposition-absent.prom")
			}

			args := []string{
				"check",
				"--registry", registryPath,
				"--rules", rulesPath,
				"--schema", filepath.Join(repoRoot(t), ".paul", "schema", "registry.schema.json"),
				"--exposition", exposition,
			}
			if root != "" {
				args = append(args, "--root", root)
			}
			stdout, err := run(t, args...)
			if err != errNotConformant {
				t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
			}
			if !strings.Contains(stdout, tc.want) {
				t.Fatalf("output does not contain %q:\n%s", tc.want, stdout)
			}
		})
	}
}

// TestCheckGrandfathersAViolationThroughTheCommand proves R2.3 the way a team
// adopts paul: the estate it already has keeps its violation, reported as
// grandfathered, and only the one this change adds fails.
func TestCheckGrandfathersAViolationThroughTheCommand(t *testing.T) {
	// The layout is the product's: .paul holds the registry, the rule set and the
	// schema, and the source tree sits beside it.
	dir := t.TempDir()
	paulDir := filepath.Join(dir, ".paul")
	if err := os.MkdirAll(filepath.Join(paulDir, "schema"), 0o755); err != nil {
		t.Fatalf("create .paul: %v", err)
	}
	copyFile(t, filepath.Join(repoRoot(t), "testdata", "check", "rules", "valid.yaml"), filepath.Join(paulDir, "rules.yaml"))
	copyFile(t, filepath.Join(repoRoot(t), ".paul", "schema", "registry.schema.json"), filepath.Join(paulDir, "schema", "registry.schema.json"))

	// The estate as committed: one authored gap (the fact has no owner).
	committed := registryVariant(t, func(reg *registry.Registry) {
		row := reg.Rows["job_runs"]
		row.Owner = ""
		reg.Rows["job_runs"] = row
	})
	copyFile(t, committed, filepath.Join(paulDir, "registry.json"))
	gitInitCommit(t, dir)

	// This change adds a second gap and touches nothing else.
	next := registryVariant(t, func(reg *registry.Registry) {
		fact := reg.Rows["job_runs"]
		fact.Owner = ""
		reg.Rows["job_runs"] = fact
		row := reg.Rows["orders_total"]
		row.Definition = ""
		reg.Rows["orders_total"] = row
	})
	copyFile(t, next, filepath.Join(paulDir, "registry.json"))

	stdout, err := run(t,
		"check",
		"--registry", filepath.Join(paulDir, "registry.json"),
		"--rules", filepath.Join(paulDir, "rules.yaml"),
		"--schema", filepath.Join(paulDir, "schema", "registry.schema.json"),
		"--root", dir,
		"--diff", "HEAD",
	)
	if err != errNotConformant {
		t.Fatalf("check --diff error = %v, want errNotConformant\n%s", err, stdout)
	}
	for _, want := range []string{
		"GRAND authored.missing  row job_runs  subject owner",
		"FAIL  authored.missing  row orders_total  subject definition",
		"check: fail (1 failing, 1 grandfathered)",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("output does not contain %q:\n%s", want, stdout)
		}
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatalf("read %s: %v", from, err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", to, err)
	}
}

// gitInitCommit commits the tree so --diff has a revision to read. The identity is
// a fixture local to a throwaway directory, not a contributor to any repository.
func gitInitCommit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "fixture"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid",
			"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// TestCheckEnforcesPerStoreNaming is PD-10 through the command: a convention stated
// for one store fails a source in that store naming the store, the row and the field;
// a convention a store's shape cannot carry, and the unit rule's off-switch, are
// printed as notices; and a convention stated for one store never reaches another.
func TestCheckEnforcesPerStoreNaming(t *testing.T) {
	t.Run("a postgres convention fails its unnamable table and column", func(t *testing.T) {
		rulesPath := editedRules(t, "  stores: {}\n",
			"  stores:\n    postgres: {case: snake_case, column_case: camelCase}\n")
		registryPath := estateWithTenants(t, "Tenants", "plan_type")

		stdout, err := run(t, checkArgs(t, estatePath(t, "exposition.prom"), "--rules", rulesPath, "--registry", registryPath)...)
		if err != errNotConformant {
			t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
		}
		for _, want := range []string{
			"FAIL  naming.case  row tenants  subject Tenants",
			"FAIL  naming.column-case  row tenants  subject plan_type",
			"sources[0] postgres",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("output does not name the store, the row and the field (%q missing):\n%s", want, stdout)
			}
		}
		// The convention belongs to the postgres store: no prometheus row is
		// judged by it, and the run fails for the two names above and nothing
		// else.
		for _, line := range strings.Split(stdout, "\n") {
			if strings.HasPrefix(line, "FAIL") && !strings.Contains(line, "row tenants") {
				t.Fatalf("a convention stated for postgres judged another store:\n%s", stdout)
			}
		}
	})

	t.Run("a rule the store cannot carry and the unit off-switch are notices", func(t *testing.T) {
		rulesPath := editedRules(t, "  stores: {}",
			"  stores:\n    prometheus: {column_case: snake_case}")

		stdout, err := run(t, checkArgs(t, estatePath(t, "exposition.prom"), "--rules", rulesPath)...)
		if err != nil {
			t.Fatalf("check error = %v, want nil: a notice is not a finding\n%s", err, stdout)
		}
		for _, want := range []string{
			"note  rules.naming.stores.prometheus.column_case is not enforced",
			"note  rules.naming.allow_dimensionless is true",
			"naming.unit does not run",
			"check: pass",
		} {
			if !strings.Contains(stdout, want) {
				t.Fatalf("output does not contain %q:\n%s", want, stdout)
			}
		}
	})
}

// editedRules writes the check rules fixture with one replacement, so a case states
// the convention it is about and leaves every other rule as the fixture has it.
func editedRules(t *testing.T, old, new string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(repoRoot(t), "testdata", "check", "rules", "valid.yaml"))
	if err != nil {
		t.Fatalf("read the rules fixture: %v", err)
	}
	edited := strings.Replace(string(body), old, new, 1)
	if edited == string(body) {
		t.Fatalf("the rules fixture does not contain %q", old)
	}
	path := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatalf("write the rules: %v", err)
	}
	return path
}

// estateWithTenants is the fixture registry plus one postgres snapshot whose table and
// column names are what the case says, written where check can read it.
func estateWithTenants(t *testing.T, table, column string) string {
	t.Helper()
	doc, err := os.ReadFile(estatePath(t, "registry.json"))
	if err != nil {
		t.Fatalf("read the fixture registry: %v", err)
	}
	var reg map[string]any
	if err := json.Unmarshal(doc, &reg); err != nil {
		t.Fatalf("decode the fixture registry: %v", err)
	}
	rows := reg["rows"].(map[string]any)
	rows["tenants"] = map[string]any{
		"producer":       "svc/db.go:40",
		"producer_group": "svc",
		"shape":          "snapshot",
		"stability":      "internal",
		"unit":           "count",
		"definition":     "one row per tenant account",
		"owner":          "svc",
		"status":         "active",
		"sources": []any{map[string]any{
			"store":   "postgres",
			"locator": "public." + table,
			"role":    "primary",
			"columns": []any{
				map[string]any{"name": "id", "type": "string"},
				map[string]any{"name": column, "type": "string"},
			},
			"verdict":       "declared",
			"verdict_as_of": "2026-12-14T00:00:00Z",
		}},
	}
	edited, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		t.Fatalf("encode the registry: %v", err)
	}
	path := filepath.Join(t.TempDir(), "registry.json")
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatalf("write the registry: %v", err)
	}
	return path
}
