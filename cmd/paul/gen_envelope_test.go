package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// envelopeFixture names one file of the envelope fixture estate: two fact rows in
// two stores whose columns agree on schema, run_id, seq, wall_ns and mono_ns and
// disagree on everything else, so an intersection and a union are different answers.
func envelopeFixture(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join(repoRoot(t), "testdata", "gen", name)
}

// envelopeSeed is the two-fact registry the envelope fixtures describe.
func envelopeSeed(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(envelopeFixture(t, "registry.envelope.json"))
	if err != nil {
		t.Fatalf("read the envelope fixture registry: %v", err)
	}
	return data
}

// envelopeGen runs `gen` in a temporary worktree seeded with one registry, with the
// repository's own rule set and schema, and returns its stdout, the error and the
// registry file as it stands afterwards.
//
// The source tree is empty on purpose: these cases are about the columns the
// evidence reports, so every fact about the estate comes from the two dumps.
func envelopeGen(t *testing.T, seed []byte, args ...string) (stdout string, after []byte, err error) {
	t.Helper()
	root := repoRoot(t)
	dir := t.TempDir()
	registryPath := filepath.Join(dir, "registry.json")
	if seed != nil {
		if writeErr := os.WriteFile(registryPath, seed, 0o644); writeErr != nil {
			t.Fatalf("seed the registry: %v", writeErr)
		}
	}
	tree := filepath.Join(dir, "tree")
	if mkErr := os.MkdirAll(tree, 0o755); mkErr != nil {
		t.Fatalf("create the source tree: %v", mkErr)
	}
	base := []string{
		"gen",
		"--root", tree,
		"--registry", registryPath,
		"--schema", filepath.Join(root, ".paul", "schema", "registry.schema.json"),
		"--rules", filepath.Join(root, ".paul", "rules.yaml"),
		"--git-sha", testCommit,
		"--verdict-as-of", testAsOf,
	}
	stdout, err = run(t, append(base, args...)...)
	after, readErr := os.ReadFile(registryPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatalf("read the registry gen left: %v", readErr)
	}
	return stdout, after, err
}

// twoHomes is the evidence of both fact homes, spelled the way an operator spells it.
func twoHomes(t *testing.T) []string {
	t.Helper()
	return []string{
		"--evidence", "s3=" + envelopeFixture(t, "manifest.fills.json"),
		"--evidence", "postgres=" + envelopeFixture(t, "catalog.orders.json"),
	}
}

// TestGenProposesTheEnvelopeItsFactHomesShare is R10.2: given an estate whose fact
// homes all declare schema, run_id, seq, wall_ns and mono_ns, gen given evidence and
// no --envelope prints the proposal line with exactly those columns — the
// intersection, in the order of the fact row whose name sorts first — and writes no
// file with that value, which is why the rule set's bytes are compared.
func TestGenProposesTheEnvelopeItsFactHomesShare(t *testing.T) {
	rulesPath := filepath.Join(repoRoot(t), ".paul", "rules.yaml")
	before, err := os.ReadFile(rulesPath)
	if err != nil {
		t.Fatalf("read the rule set: %v", err)
	}

	stdout, after, err := envelopeGen(t, envelopeSeed(t), twoHomes(t)...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	want := "gen: events.required_envelope: [schema, run_id, seq, wall_ns, mono_ns]"
	if got := strings.Count(stdout, want); got != 1 {
		t.Fatalf("stdout carries the proposal line %d times, want exactly once:\n%s", got, stdout)
	}
	if strings.Count(stdout, "gen: events.required_envelope: ") != 1 {
		t.Fatalf("stdout carries more than one envelope line:\n%s", stdout)
	}
	// The proposal is a proposal: gen proposes, the operator writes it down.
	afterRules, err := os.ReadFile(rulesPath)
	if err != nil {
		t.Fatalf("read the rule set after the run: %v", err)
	}
	if !bytes.Equal(before, afterRules) {
		t.Fatalf("gen rewrote %s: the envelope is authored policy and gen only prints it", rulesPath)
	}
	if len(after) == 0 {
		t.Fatal("gen wrote no registry: the proposal must not replace the run")
	}
}

// TestGenAcceptsAnEnvelopeEveryFactHomeDeclares is R10.4: --envelope states the
// list, order preserved, and the output proposes exactly those columns.
func TestGenAcceptsAnEnvelopeEveryFactHomeDeclares(t *testing.T) {
	stdout, _, err := envelopeGen(t, envelopeSeed(t), append(twoHomes(t), "--envelope", "seq,schema,run_id")...)
	if err != nil {
		t.Fatalf("gen error = %v, want nil\n%s", err, stdout)
	}
	if want := "gen: events.required_envelope: [seq, schema, run_id]"; !strings.Contains(stdout, want) {
		t.Fatalf("stdout = %q, want it to carry %q in the order it was given", stdout, want)
	}
}

// TestGenRefusesAnEnvelopeColumnAFactHomeLacks is R10.3: the error names the row,
// the home's store, the missing column and the columns that home reports, and the
// registry is left exactly as it was.
func TestGenRefusesAnEnvelopeColumnAFactHomeLacks(t *testing.T) {
	seed := envelopeSeed(t)
	stdout, after, err := envelopeGen(t, seed, append(twoHomes(t), "--envelope", "schema,venue")...)
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for a column a fact home does not carry\n%s", stdout)
	}
	for _, want := range []string{"venue", "fills", "s3", "s3://lake/fills/dt=*/", "schema, run_id, seq, wall_ns, mono_ns, size_bytes", "--envelope"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", err, want)
		}
	}
	if !bytes.Equal(seed, after) {
		t.Fatalf("gen wrote the registry before refusing the envelope:\n%s", after)
	}
}

// TestGenRefusesAnEnvelopeThatNamesAColumnTwice keeps the stated list a set with an
// order: a duplicated column is an operator mistake named as one, not a list paul
// writes down (S3).
func TestGenRefusesAnEnvelopeThatNamesAColumnTwice(t *testing.T) {
	stdout, _, err := envelopeGen(t, envelopeSeed(t), append(twoHomes(t), "--envelope", "seq,schema,seq")...)
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for a duplicated column\n%s", stdout)
	}
	if !strings.Contains(err.Error(), `"seq"`) || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("error = %q, want it to name the column and the duplication", err)
	}
}

// TestGenRefusesAnEnvelopeFlagWithNoColumns covers a flag passed and left empty: it
// is a mistake to name, not an instruction to derive one silently.
func TestGenRefusesAnEnvelopeFlagWithNoColumns(t *testing.T) {
	stdout, _, err := envelopeGen(t, envelopeSeed(t), append(twoHomes(t), "--envelope", "")...)
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for an empty --envelope\n%s", stdout)
	}
	if !strings.Contains(err.Error(), "--envelope") || !strings.Contains(err.Error(), "empty column") {
		t.Fatalf("error = %q, want it to name the flag and the empty column", err)
	}
}

// TestGenRefusesToDeriveAnEnvelopeWithNoFactHome is R10.5: an estate with no fact
// home, asked for a proposal, gets an error naming --envelope as the fix — and the
// run still succeeds when nobody asked, because an estate with no fact row has no
// envelope to state.
func TestGenRefusesToDeriveAnEnvelopeWithNoFactHome(t *testing.T) {
	stdout, _, err := envelopeGen(t, nil, "--propose-envelope", "--evidence", "postgres="+envelopeFixture(t, "catalog.orders.json"))
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal when no fact home was observed\n%s", stdout)
	}
	for _, want := range []string{"no fact home", "--envelope", "k1,k2"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", err, want)
		}
	}

	quiet, _, err := envelopeGen(t, nil, "--evidence", "postgres="+envelopeFixture(t, "catalog.orders.json"))
	if err != nil {
		t.Fatalf("gen error = %v, want nil: a run that observed no fact home says nothing about the envelope\n%s", err, quiet)
	}
	if strings.Contains(quiet, "events.required_envelope") {
		t.Fatalf("stdout = %q, want no envelope line from a run that observed no fact home", quiet)
	}
}

// TestGenRefusesStatingAndDerivingAnEnvelope: the two flags are two answers to one
// question, so passing both is refused rather than silently resolved.
func TestGenRefusesStatingAndDerivingAnEnvelope(t *testing.T) {
	stdout, _, err := envelopeGen(t, envelopeSeed(t), append(twoHomes(t), "--envelope", "seq", "--propose-envelope")...)
	if err == nil {
		t.Fatalf("gen error = nil, want a refusal for two contradictory requests\n%s", stdout)
	}
	for _, want := range []string{"--envelope", "--propose-envelope"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error = %q, want it to name %q", err, want)
		}
	}
}
