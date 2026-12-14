package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/check"
)

// checkEstate is a tiny estate written into a temp directory: one declared family,
// one series in the exposition, one authored row. It is small enough that a reader
// can see why it passes, and it does not borrow the fixtures another card owns.
func checkEstate(t *testing.T, extraRows ...string) (root, source, exposition, registryPath string) {
	t.Helper()
	root = t.TempDir()
	source = filepath.Join(root, "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatalf("create the source tree: %v", err)
	}
	declaration := `package obs

import "github.com/prometheus/client_golang/prometheus"

var Nav = prometheus.NewGauge(prometheus.GaugeOpts{
	Namespace: "mm",
	Name:      "nav_usd",
	Help:      "Gross net asset value at the last tick.",
})
`
	if err := os.WriteFile(filepath.Join(source, "metrics.go"), []byte(declaration), 0o644); err != nil {
		t.Fatalf("write the declaration: %v", err)
	}
	exposition = filepath.Join(root, "estate.prom")
	body := "# HELP mm_nav_usd Gross net asset value at the last tick.\n# TYPE mm_nav_usd gauge\nmm_nav_usd 1.2042e+06\n"
	if err := os.WriteFile(exposition, []byte(body), 0o644); err != nil {
		t.Fatalf("write the exposition: %v", err)
	}
	registryPath = filepath.Join(root, "registry.json")
	writeEstateRegistry(t, registryPath, extraRows...)
	return root, source, exposition, registryPath
}

// writeEstateRegistry authors the one conforming row plus whatever extra rows a
// test is about, so a case states its estate in one place.
func writeEstateRegistry(t *testing.T, registryPath string, extraRows ...string) {
	t.Helper()
	rows := strings.Join(extraRows, ",\n")
	if rows != "" {
		rows = ",\n" + rows
	}
	registry := `{
  "schema_version": 1,
  "view": "complete",
  "rows": {
    "mm_nav_usd": {
      "type": "gauge",
      "labels": [],
      "series_observed": 1,
      "producer": "metrics.go:5",
      "emitted": "exists",
      "tier": 1,
      "store": "prometheus",
      "definition": "gross net asset value of the book at the last tick",
      "owner": "kevin",
      "status": "active",
      "aggregation": "instant"
    }` + rows + `
  }
}`
	if err := os.WriteFile(registryPath, []byte(registry), 0o644); err != nil {
		t.Fatalf("write the registry: %v", err)
	}
}

// deadRowJSON is an authored row whose series stopped emitting: dead, and therefore
// the thing the ratchet counts.
func deadRowJSON(name string) string {
	return `    "` + name + `": {"type": "gauge", "labels": [], "series_observed": 0, "emitted": "absent", ` +
		`"tier": 1, "store": "prometheus", "definition": "a series that stopped emitting", "owner": "kevin", "status": "active"}`
}

// gitInit makes the estate a repository and commits it, so --diff has a base.
func gitInit(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "base"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=paul test", "GIT_AUTHOR_EMAIL=paul@example.test",
			"GIT_COMMITTER_NAME=paul test", "GIT_COMMITTER_EMAIL=paul@example.test",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
}

// checkArgs is one check invocation with the repository's own rule set and schemas,
// so a test asserts what an operator sees rather than a private copy of the policy.
func checkArgs(t *testing.T, source, exposition, registryPath string, extra ...string) []string {
	t.Helper()
	repo := repoRoot(t)
	args := []string{
		"check",
		"--registry", registryPath,
		"--schema", filepath.Join(repo, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(repo, ".paul", "rules.yaml"),
		"--events", filepath.Join(repo, ".paul", "schema", "event-envelope.json"),
		"--root", source,
	}
	if exposition != "" {
		args = append(args, "--exposition", exposition)
	}
	return append(args, extra...)
}

// TestCheckPassesOnAConformingEstate is the command's contract: read-only, exit
// code zero, and the two counts printed on every run.
func TestCheckPassesOnAConformingEstate(t *testing.T) {
	_, source, exposition, registryPath := checkEstate(t)
	before, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry: %v", err)
	}

	stdout, err := run(t, checkArgs(t, source, exposition, registryPath)...)
	if err != nil {
		t.Fatalf("check error = %v, want nil\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "check: pass") {
		t.Fatalf("output does not print a pass:\n%s", stdout)
	}
	if !strings.Contains(stdout, "dead_count 0  idle_count 0") {
		t.Fatalf("output does not print both counts:\n%s", stdout)
	}

	after, err := os.ReadFile(registryPath)
	if err != nil {
		t.Fatalf("read the registry again: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("check wrote the registry: it is read-only")
	}
}

// TestCheckFailsOnDriftAndNamesTheRow is R2.1 and R2.2 at the command surface: the
// exit code is the verdict and the row is named.
func TestCheckFailsOnDriftAndNamesTheRow(t *testing.T) {
	root, source, exposition, registryPath := checkEstate(t)
	// A second declared family with no row, and the exposition without the family
	// the registry documents: drift in both directions at once.
	declaration := `package obs

import "github.com/prometheus/client_golang/prometheus"

var Fills = prometheus.NewCounter(prometheus.CounterOpts{
	Namespace: "mm",
	Name:      "fills_total",
	Help:      "Fills observed.",
})
`
	if err := os.WriteFile(filepath.Join(source, "metrics.go"), []byte(declaration), 0o644); err != nil {
		t.Fatalf("rewrite the declaration: %v", err)
	}
	if err := os.WriteFile(exposition, []byte("# TYPE mm_fills_total counter\nmm_fills_total 12\n"), 0o644); err != nil {
		t.Fatalf("rewrite the exposition: %v", err)
	}
	_ = root

	stdout, err := run(t, checkArgs(t, source, exposition, registryPath)...)
	if !errors.Is(err, errNotConformant) {
		t.Fatalf("check error = %v, want errNotConformant\n%s", err, stdout)
	}
	for _, want := range []string{"drift.no-row", "mm_fills_total", "drift.absent", "mm_nav_usd", "check: fail"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not carry %q:\n%s", want, stdout)
		}
	}
}

// TestCheckJSONIsOneDocument is the shape CI reads.
func TestCheckJSONIsOneDocument(t *testing.T) {
	_, source, exposition, registryPath := checkEstate(t)
	stdout, err := run(t, checkArgs(t, source, exposition, registryPath, "--json")...)
	if err != nil {
		t.Fatalf("check error = %v, want nil\n%s", err, stdout)
	}
	var report check.JSONReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("--json did not write one JSON document: %v\n%s", err, stdout)
	}
	if !report.OK || report.DeadCount != 0 || report.IdleCount != 0 {
		t.Fatalf("report = %+v, want ok with both counts at zero", report)
	}
	if report.View != "complete" || !report.DriftChecked {
		t.Fatalf("report = %+v, want view complete and drift checked", report)
	}
}

// TestCheckWithoutAnExpositionSaysDriftIsNotChecked keeps the gate honest: a run
// that cannot see an exposition must not imply it checked drift.
func TestCheckWithoutAnExpositionSaysDriftIsNotChecked(t *testing.T) {
	_, source, _, registryPath := checkEstate(t)
	stdout, err := run(t, checkArgs(t, source, "", registryPath)...)
	if err != nil {
		t.Fatalf("check error = %v, want nil\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "drift not checked") {
		t.Fatalf("output does not say drift was not checked:\n%s", stdout)
	}
}

// TestCheckRejectsAnUnknownRevision keeps the ratchet's failure loud: a bad --diff
// must not read as a clean estate.
func TestCheckRejectsAnUnknownRevision(t *testing.T) {
	root, source, exposition, registryPath := checkEstate(t)
	gitInit(t, root)
	stdout, err := run(t, checkArgs(t, source, exposition, registryPath, "--diff", "no-such-revision")...)
	if err == nil {
		t.Fatalf("check error = nil, want a refusal for an unknown revision\n%s", stdout)
	}
	if !strings.Contains(err.Error(), "no-such-revision") {
		t.Fatalf("error = %v, want it to name the revision", err)
	}
}

// TestCheckRatchetGrandfathersTheBaseAndFailsGrowth is R2.3 and the dead ratchet at
// the command surface, against a real revision: the row the base already had passes
// and is reported, and one more dead row fails the gate.
func TestCheckRatchetGrandfathersTheBaseAndFailsGrowth(t *testing.T) {
	root, source, exposition, registryPath := checkEstate(t, deadRowJSON("mm_old_usd"))
	gitInit(t, root)

	stdout, err := run(t, checkArgs(t, source, exposition, registryPath, "--diff", "HEAD")...)
	if err != nil {
		t.Fatalf("check error = %v, want nil: the dead row predates the change\n%s", err, stdout)
	}
	for _, want := range []string{"GRAND", "drift.absent", "mm_old_usd", "dead_delta +0"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not carry %q:\n%s", want, stdout)
		}
	}

	// One more dead row: the rows may be grandfathered, the count may not grow.
	writeEstateRegistry(t, registryPath, deadRowJSON("mm_old_usd"), deadRowJSON("mm_older_usd"))
	stdout, err = run(t, checkArgs(t, source, exposition, registryPath, "--diff", "HEAD")...)
	if !errors.Is(err, errNotConformant) {
		t.Fatalf("check error = %v, want errNotConformant: the dead count grew\n%s", err, stdout)
	}
	for _, want := range []string{"ratchet.dead-growth", "from 1", "to 2", "dead_delta +1"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("output does not carry %q:\n%s", want, stdout)
		}
	}
}

// TestCheckStrictRatchetGrandfathersNothing is the rule set's other mode: strict
// fails every violation, and --diff cannot quietly soften it.
func TestCheckStrictRatchetGrandfathersNothing(t *testing.T) {
	root, source, exposition, registryPath := checkEstate(t, deadRowJSON("mm_old_usd"))
	gitInit(t, root)
	args := checkArgs(t, source, exposition, registryPath, "--diff", "HEAD")
	for i, arg := range args {
		if arg == "--rules" && i+1 < len(args) {
			args[i+1] = filepath.Join(repoRoot(t), "testdata", "check", "rules", "strict.yaml")
		}
	}

	stdout, err := run(t, args...)
	if !errors.Is(err, errNotConformant) {
		t.Fatalf("check error = %v, want errNotConformant: strict mode grandfathers nothing\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "strict") {
		t.Fatalf("output does not say the rule set is strict:\n%s", stdout)
	}
	if strings.Contains(stdout, "GRAND") {
		t.Fatalf("output grandfathers a violation under strict mode:\n%s", stdout)
	}
}

// TestCheckRefusesAMissingRegistry names the fix rather than failing with a bare
// file error.
func TestCheckRefusesAMissingRegistry(t *testing.T) {
	_, source, exposition, _ := checkEstate(t)
	missing := filepath.Join(t.TempDir(), "registry.json")
	stdout, err := run(t, checkArgs(t, source, exposition, missing)...)
	if err == nil {
		t.Fatalf("check error = nil, want a refusal\n%s", stdout)
	}
	if !strings.Contains(err.Error(), "paul gen") {
		t.Fatalf("error = %v, want it to name the fix", err)
	}
}
