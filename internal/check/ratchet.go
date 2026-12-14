package check

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/algoboy-kevin/go-paul/internal/registry"
)

// Base is the estate as it stood at the revision --diff named: the registry that
// was committed then, and the files this change touches since.
//
// It is what makes an existing estate adoptable. A violation that already stood at
// the base revision is reported as grandfathered and does not fail the gate; only
// the ones this change introduces do.
type Base struct {
	// Version is the revision the base was read from, as the caller named it.
	Version string

	// Registry is the committed registry at that revision. An empty registry means
	// the file did not exist there, so every row is new.
	Registry registry.Registry

	// Touched is the absolute path of every file this change adds or modifies.
	Touched map[string]bool
}

// LoadBase reads the base revision for the ratchet.
//
// It runs git rather than reading the object store itself: --diff is opt-in and
// resolving an arbitrary revision means reading packs, which is not a cost the
// rest of paul should carry. A missing git or an unknown revision is an error
// naming the fix, never a silent pass.
func LoadBase(dir, rev, registryPath string) (*Base, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" {
		return nil, errors.New("ratchet: --diff needs a revision, such as origin/wave/1-v0.1.0")
	}
	top, err := runGit(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, fmt.Errorf("ratchet: %s is not inside a git work tree: %w (--diff compares the estate against a revision, so it needs the repository)", dir, err)
	}
	// git reports the resolved path while a caller may hold a symlinked one, so
	// both sides are resolved before they are compared.
	repoRoot := resolvePath(strings.TrimSpace(string(top)))

	absRegistry, err := filepath.Abs(registryPath)
	if err != nil {
		return nil, fmt.Errorf("ratchet: resolve %s: %w", registryPath, err)
	}
	absRegistry = resolvePath(absRegistry)
	rel, err := filepath.Rel(repoRoot, absRegistry)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("ratchet: the registry %s is outside the repository at %s, so no revision holds it", absRegistry, repoRoot)
	}

	if _, err := runGit(dir, "rev-parse", "--verify", rev+"^{commit}"); err != nil {
		return nil, fmt.Errorf("ratchet: %w (pass --diff a revision that exists, such as origin/wave/1-v0.1.0 or HEAD~1)", err)
	}

	base := &Base{Version: rev, Registry: registry.New(), Touched: map[string]bool{}}
	if _, err := runGit(dir, "cat-file", "-e", rev+":"+filepath.ToSlash(rel)); err == nil {
		data, err := runGit(dir, "show", rev+":"+filepath.ToSlash(rel))
		if err != nil {
			return nil, fmt.Errorf("ratchet: %w", err)
		}
		base.Registry, err = decodeRegistryBytes(rel, data)
		if err != nil {
			return nil, fmt.Errorf("ratchet: %w", err)
		}
	}

	changed, err := runGit(dir, "diff", "--name-only", rev, "--")
	if err != nil {
		return nil, fmt.Errorf("ratchet: %w", err)
	}
	untracked, err := runGit(dir, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, fmt.Errorf("ratchet: %w", err)
	}
	for _, list := range [][]byte{changed, untracked} {
		for _, name := range strings.Split(strings.TrimSpace(string(list)), "\n") {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			base.Touched[filepath.Join(repoRoot, name)] = true
		}
	}
	return base, nil
}

// decodeRegistryBytes reads a registry from bytes the way Load reads a file, with
// one deliberate difference: it does not run the model rules.
//
// The base revision is evidence of what stood, and what stood may well break a
// model rule — that is what grandfathering exists for. Refusing to read it would
// make the ratchet unusable on exactly the estate that needs it.
func decodeRegistryBytes(path string, data []byte) (registry.Registry, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r registry.Registry
	if err := dec.Decode(&r); err != nil {
		return registry.Registry{}, fmt.Errorf("%s as committed at the base revision: %w (a key this paul does not know usually means the base revision is older than the registry format: pass a newer revision)", path, err)
	}
	if r.Rows == nil {
		r.Rows = map[string]registry.Row{}
	}
	if r.SchemaVersion != registry.SchemaVersion {
		return registry.Registry{}, fmt.Errorf("%s as committed at the base revision has schema_version %d, this paul reads %d",
			path, r.SchemaVersion, registry.SchemaVersion)
	}
	return r, nil
}

// resolvePath follows symlinks where it can. It falls back to the path as given,
// because a file that no longer exists is still a path worth reporting.
func resolvePath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// runGit runs one git command in dir and returns its standard output.
func runGit(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", strings.Join(args, " "), detail)
	}
	return stdout.Bytes(), nil
}

// deadCount is the number of rows whose evidence was absent while their authored
// status said active: the count the ratchet may only lower.
//
// A row outside the artefact's span is not counted: the base registry was written
// by some capture, and a capture that never reached a declaration never looked at
// it, so its row was `missing` without being observed absent. Counting those would
// let a narrow artefact inflate the baseline and then pass every later run that
// used an even narrower one.
func (b *Base) deadCount() int {
	spans := registry.Spans(b.Registry)
	count := 0
	for name, row := range b.Registry.Rows {
		idx := row.SourceIndex(registry.StorePrometheus)
		if idx < 0 {
			continue
		}
		if row.Sources[idx].Verdict == registry.VerdictMissing && row.Status == registry.StatusActive && spans[registry.StorePrometheus][name] {
			count++
		}
	}
	return count
}

// touched reports whether this change touches the file a finding points at. A
// producer is "file:line" or "hand:file:line" relative to the source tree; a
// schema path is a path. The hand prefix is stripped first: it says who vouched
// for the name, not where the construction is, and a file called
// "hand:metrics.go" matches no change, so a hand-resolved row's finding would be
// grandfathered on every --diff.
func (b *Base) touched(root, source string) bool {
	if source == "" {
		return false
	}
	file := registry.ProducerPosition(source)
	if i := strings.LastIndex(file, ":"); i > 0 {
		file = file[:i]
	}
	if !filepath.IsAbs(file) {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			return false
		}
		file = filepath.Join(rootAbs, file)
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return false
	}
	return b.Touched[resolvePath(abs)]
}

// applyRatchet grandfathers what the base revision already had and turns the dead
// count into a one-way ratchet.
//
// Dead rows are the exception to grandfathering and are never grandfathered
// silently: the rows may pass, but the count may not grow. A backlog that is
// published can be paid down; one that is grandfathered becomes invisible, and an
// absent data point a consumer still trusts is the failure this tool exists to
// catch.
func (c *checker) applyRatchet() {
	base := c.in.Base
	if base == nil {
		return
	}
	for i := range c.report.Violations {
		c.report.Violations[i].Grandfathered = c.grandfathered(c.report.Violations[i])
	}
	if c.report.Partial {
		c.notice("dead-count ratchet not judged: this view cannot call a row dead (R5.4)")
		return
	}

	baseDead := base.deadCount()
	c.report.DeadBaseline = baseDead
	c.report.DeadDelta = c.report.DeadCount - baseDead
	if !c.in.Rules.Ratchet.FailOnDeadDelta || c.report.DeadDelta <= 0 {
		return
	}
	c.add(Violation{
		Code:    CodeDeadGrowth,
		Rule:    "R2.3 / rules.ratchet.fail_on_dead_delta",
		Subject: fmt.Sprintf("%d->%d", baseDead, c.report.DeadCount),
		Detail: fmt.Sprintf("dead_count grew from %d at %s to %d: dead rows are never grandfathered, only paid down",
			baseDead, base.Version, c.report.DeadCount),
		Fix: "restore the absent data point, or set its authored status to idle (with a reason) or deprecated, or delete the row",
	})
}

// grandfathered reports whether the base revision already had this violation.
func (c *checker) grandfathered(v Violation) bool {
	base := c.in.Base
	if v.Row != "" {
		old, ok := base.Registry.Rows[v.Row]
		if !ok {
			// The row did not exist at the base revision, so this change introduced it.
			return false
		}
		if v.Code == CodeDriftAbsent {
			if idx := old.SourceIndex(registry.StorePrometheus); idx >= 0 && old.Sources[idx].Verdict != registry.VerdictMissing {
				// The base recorded the family as there (or nobody had looked), so this
				// death is new even though the row itself may be untouched.
				return false
			}
		}
		return reflect.DeepEqual(old, c.in.Registry.Rows[v.Row])
	}
	if v.Source != "" {
		return !base.touched(c.in.Root, v.Source)
	}
	return false
}
