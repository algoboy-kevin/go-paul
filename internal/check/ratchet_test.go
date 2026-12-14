package check

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// deadRow is a row whose series is absent while its authored status says active:
// the one count the ratchet may only lower.
func deadRow() registry.Row {
	row := metric()
	row.Emitted = registry.EmittedAbsent
	return row
}

// baseOf is the registry as it stood at the revision --diff names.
func baseOf(t *testing.T, rows map[string]registry.Row, touched ...string) *Base {
	t.Helper()
	reg := registry.New()
	for name, row := range rows {
		reg.Rows[name] = row
	}
	set := map[string]bool{}
	for _, path := range touched {
		set[path] = true
	}
	return &Base{Version: "origin/development", Registry: reg, Touched: set}
}

// runOn runs the checker over an estate with no exposition, the way a run that
// judges the committed contract alone does.
func runOn(t *testing.T, rows map[string]registry.Row, mutate func(*Input)) Report {
	t.Helper()
	reg := registry.New()
	for name, row := range rows {
		reg.Rows[name] = row
	}
	doc, err := reg.Marshal()
	if err != nil {
		t.Fatalf("marshal the registry: %v", err)
	}
	in := Input{
		Registry:     reg,
		RegistryDoc:  doc,
		SchemaDoc:    repoFile(t, ".paul", "schema", "registry.schema.json"),
		RegistryPath: "registry.json",
		Rules:        committedRules(t),
		Root:         t.TempDir(),
	}
	if mutate != nil {
		mutate(&in)
	}
	report, err := Run(in)
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
	return report
}

// TestDeadRatchetFailsOnGrowth is the ratchet's whole purpose: in new_only mode the
// rows themselves are grandfathered, but the dead count may not grow.
func TestDeadRatchetFailsOnGrowth(t *testing.T) {
	base := baseOf(t, map[string]registry.Row{"mm_nav_usd": deadRow()})
	report := runOn(t,
		map[string]registry.Row{"mm_nav_usd": deadRow(), "mm_new_usd": deadRow()},
		func(in *Input) { in.Base = base },
	)

	if got, want := report.DeadBaseline, 1; got != want {
		t.Errorf("dead_baseline = %d, want %d", got, want)
	}
	if got, want := report.DeadCount, 2; got != want {
		t.Errorf("dead_count = %d, want %d", got, want)
	}
	if got, want := report.DeadDelta, 1; got != want {
		t.Errorf("dead_delta = %d, want %d", got, want)
	}
	if report.OK() {
		t.Fatalf("OK() = true, want false: the dead count grew\n%s", textOf(t, report))
	}
	growth := onlyViolation(t, report, CodeDeadGrowth)
	if growth.Grandfathered {
		t.Error("the dead-growth finding is grandfathered, want it to fail the gate")
	}
	if !strings.Contains(growth.Detail, "from 1") || !strings.Contains(growth.Detail, "to 2") {
		t.Errorf("detail = %q, want it to name the baseline and the new count", growth.Detail)
	}
	// The pre-existing dead row is still grandfathered: the ratchet is about the
	// count, not a licence to fail everything.
	for _, v := range report.Violations {
		if v.Code != CodeDriftAbsent || v.Row != "mm_nav_usd" {
			continue
		}
		if !v.Grandfathered {
			t.Errorf("the pre-existing dead row is not grandfathered: %+v", v)
		}
	}
}

// TestDeadRatchetPassesWhenItFalls is the other half: a backlog may be paid down.
func TestDeadRatchetPassesWhenItFalls(t *testing.T) {
	base := baseOf(t, map[string]registry.Row{"mm_a_usd": deadRow(), "mm_b_usd": deadRow()})
	recovered := metric()
	report := runOn(t,
		map[string]registry.Row{"mm_a_usd": deadRow(), "mm_b_usd": recovered},
		func(in *Input) { in.Base = base },
	)

	if got, want := report.DeadBaseline, 2; got != want {
		t.Errorf("dead_baseline = %d, want %d", got, want)
	}
	if got, want := report.DeadCount, 1; got != want {
		t.Errorf("dead_count = %d, want %d", got, want)
	}
	if got, want := report.DeadDelta, -1; got != want {
		t.Errorf("dead_delta = %d, want %d", got, want)
	}
	if !report.OK() {
		t.Fatalf("OK() = false, want true: the dead count fell\n%s", textOf(t, report))
	}
	for _, v := range report.Violations {
		if v.Code == CodeDeadGrowth {
			t.Fatalf("a dead-growth finding was reported although the count fell: %+v", v)
		}
	}
}

// TestGrandfatheredViolationPassesInRatchetMode is R2.3: a violation this change
// does not touch is reported as grandfathered and does not fail the gate.
func TestGrandfatheredViolationPassesInRatchetMode(t *testing.T) {
	base := baseOf(t, map[string]registry.Row{"mm_nav_usd": deadRow()})
	report := runOn(t,
		map[string]registry.Row{"mm_nav_usd": deadRow()},
		func(in *Input) { in.Base = base },
	)

	// R2.3 in one line: the gate passes, and the violation is still reported -- as
	// grandfathered rather than failing.
	if !report.OK() || len(report.Grandfathered()) != 1 {
		t.Fatalf("OK() = %v, grandfathered = %d, want true and 1: the violation predates the change\n%s",
			report.OK(), len(report.Grandfathered()), textOf(t, report))
	}
	v := report.Grandfathered()[0]
	if v.Code != CodeDriftAbsent || v.Row != "mm_nav_usd" {
		t.Fatalf("grandfathered finding = %+v, want drift.absent on mm_nav_usd", v)
	}
	text := textOf(t, report)
	if !strings.Contains(text, "GRAND") || !strings.Contains(text, "1 grandfathered") {
		t.Fatalf("report does not say the violation is grandfathered:\n%s", text)
	}
}

// TestRatchetStillFailsWhatTheChangeIntroduced keeps the ratchet honest: only the
// untouched violations pass.
func TestRatchetStillFailsWhatTheChangeIntroduced(t *testing.T) {
	base := baseOf(t, map[string]registry.Row{"mm_nav_usd": deadRow()})
	unauthored := metric()
	unauthored.Tier = nil
	report := runOn(t,
		map[string]registry.Row{"mm_nav_usd": deadRow(), "mm_new_usd": unauthored},
		func(in *Input) { in.Base = base },
	)

	if report.OK() {
		t.Fatalf("OK() = true, want false: the change introduced a row with no tier\n%s", textOf(t, report))
	}
	failing := report.Failing()
	if len(failing) != 1 || failing[0].Code != CodeAuthoredMissing || failing[0].Row != "mm_new_usd" {
		t.Fatalf("failing = %+v, want exactly authored.missing on mm_new_usd", failing)
	}
}

// TestDescriptorViolationIsGrandfatheredWhenItsSourceIsUntouched covers the case
// with no row to compare: a descriptor that had no row at the base revision either,
// declared in a file this change does not touch.
func TestDescriptorViolationIsGrandfatheredWhenItsSourceIsUntouched(t *testing.T) {
	root := t.TempDir()
	descriptor := registry.Descriptor{Name: "mm_new_total", Type: "counter", Producer: "internal/obs/metrics.go:41"}
	declaring := filepath.Join(root, "internal", "obs", "metrics.go")

	grandfathered := runOn(t, map[string]registry.Row{}, func(in *Input) {
		in.Root = root
		in.Drift = true
		in.Descriptors = []registry.Descriptor{descriptor}
		in.Base = baseOf(t, map[string]registry.Row{})
	})
	if !grandfathered.OK() {
		t.Fatalf("OK() = false, want true: no file this change touches declares the descriptor\n%s", textOf(t, grandfathered))
	}

	introduced := runOn(t, map[string]registry.Row{}, func(in *Input) {
		in.Root = root
		in.Drift = true
		in.Descriptors = []registry.Descriptor{descriptor}
		in.Base = baseOf(t, map[string]registry.Row{}, declaring)
	})
	if introduced.OK() {
		t.Fatalf("OK() = true, want false: the change touches the file declaring the descriptor\n%s", textOf(t, introduced))
	}
}

// TestDeadRatchetIsSkippedInAPartialView keeps R5.4 above the ratchet: a view that
// cannot call a row dead cannot ratchet on the count either.
func TestDeadRatchetIsSkippedInAPartialView(t *testing.T) {
	base := baseOf(t, map[string]registry.Row{"mm_nav_usd": deadRow()})
	report := runOn(t, map[string]registry.Row{"mm_nav_usd": deadRow(), "mm_new_usd": deadRow()}, func(in *Input) {
		in.Partial = true
		in.Base = base
	})
	if !report.OK() {
		t.Fatalf("OK() = false, want true: a partial view may not judge absence\n%s", textOf(t, report))
	}
	if !hasNotice(report, "ratchet not judged") {
		t.Errorf("notices = %v, want one saying the ratchet was not judged", report.Notices)
	}
}

// TestLoadBaseReadsTheBaseRevision runs git for real, because the ratchet is only
// worth having if --diff resolves an actual revision.
func TestLoadBaseReadsTheBaseRevision(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed, so --diff cannot be exercised here")
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")

	registryPath := filepath.Join(dir, ".paul", "registry.json")
	writeRegistry(t, registryPath, map[string]registry.Row{"mm_nav_usd": deadRow()})
	sourcePath := filepath.Join(dir, "internal", "obs", "metrics.go")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0o755); err != nil {
		t.Fatalf("create the source directory: %v", err)
	}
	if err := os.WriteFile(sourcePath, []byte("package obs\n"), 0o644); err != nil {
		t.Fatalf("write the source file: %v", err)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")

	base, err := LoadBase(dir, "HEAD", registryPath)
	if err != nil {
		t.Fatalf("LoadBase() error = %v, want nil", err)
	}
	if got, want := base.Registry.Rows["mm_nav_usd"].Status, registry.StatusActive; got != want {
		t.Errorf("base row status = %q, want %q", got, want)
	}
	if len(base.Touched) != 0 {
		t.Errorf("touched = %v, want nothing: the tree is clean at HEAD", base.Touched)
	}

	// A change to the source file is what "this change touches" means.
	if err := os.WriteFile(sourcePath, []byte("package obs\n\nvar x = 1\n"), 0o644); err != nil {
		t.Fatalf("modify the source file: %v", err)
	}
	base, err = LoadBase(dir, "HEAD", registryPath)
	if err != nil {
		t.Fatalf("LoadBase() error = %v, want nil", err)
	}
	if !base.Touched[resolvePath(sourcePath)] {
		t.Errorf("touched = %v, want it to carry %s", base.Touched, resolvePath(sourcePath))
	}

	if _, err := LoadBase(dir, "no-such-revision", registryPath); err == nil {
		t.Fatal("LoadBase() error = nil, want a refusal for a revision that does not exist")
	} else if !strings.Contains(err.Error(), "no-such-revision") {
		t.Fatalf("LoadBase() error = %v, want it to name the revision", err)
	}
}

func writeRegistry(t *testing.T, path string, rows map[string]registry.Row) {
	t.Helper()
	reg := registry.New()
	for name, row := range rows {
		reg.Rows[name] = row
	}
	data, err := reg.Marshal()
	if err != nil {
		t.Fatalf("marshal the registry: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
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
