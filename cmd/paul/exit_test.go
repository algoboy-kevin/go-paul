package main

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/version"
)

// exitRun executes the command tree the way main does and returns the code it
// would hand the shell, plus everything the run printed.
func exitRun(args []string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = exitCode(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// TestExitCodesAreTheContractTheRootHelpStates is the promise the root help makes,
// pinned per class: 0 nothing to report, 1 findings, 2 a usage or configuration
// error. A pipeline reads the code, so a case here is a pipeline's guarantee.
func TestExitCodesAreTheContractTheRootHelpStates(t *testing.T) {
	missingRules := filepath.Join(t.TempDir(), "absent-rules.yaml")
	missingRegistry := filepath.Join(t.TempDir(), "absent-registry.json")

	cases := []struct {
		name string
		args []string
		want int
		// wantText is what the run must say about itself, so a code is never
		// pinned for a run that explained nothing: every case names the message
		// the operator reads. A case that cannot name one fails the table below.
		wantText string
	}{
		{
			name:     "a clean check is 0",
			args:     typesArgs(t, "registry-good.json", "good.json"),
			want:     exitNothingToReport,
			wantText: "check: pass",
		},
		{
			name:     "a failing check is 1",
			args:     checkArgs(t, estatePath(t, "exposition-absent.prom")),
			want:     exitFindings,
			wantText: "FAIL  drift.absent  row orders_total",
		},
		{
			name:     "a malformed --type-registry is 2",
			args:     typesArgs(t, "registry-good.json", "duplicate-schema.json"),
			want:     exitUsage,
			wantText: `repeats schema "svc.job_runs.v1"`,
		},
		{
			name:     "--diff naming no revision is 2",
			args:     checkArgs(t, estatePath(t, "exposition.prom"), "--diff", "no-such-rev"),
			want:     exitUsage,
			wantText: "no-such-rev",
		},
		{
			name:     "an unreadable rule set is 2",
			args:     checkArgs(t, estatePath(t, "exposition.prom"), "--rules", missingRules),
			want:     exitUsage,
			wantText: missingRules,
		},
		{
			name:     "a registry that does not exist is 2",
			args:     checkArgs(t, estatePath(t, "exposition.prom"), "--registry", missingRegistry),
			want:     exitUsage,
			wantText: "run paul gen first",
		},
		{
			name:     "an unknown extractor is 2",
			args:     checkArgs(t, estatePath(t, "exposition.prom"), "--lang", "rust"),
			want:     exitUsage,
			wantText: `--lang "rust" is not an extractor`,
		},
		{
			name:     "a malformed --evidence is 2",
			args:     []string{"gen", "--evidence", "prometheus"},
			want:     exitUsage,
			wantText: "is not store=path",
		},
		{
			name:     "a report with no registry is 2",
			args:     []string{"report", "--registry", missingRegistry},
			want:     exitUsage,
			wantText: "run paul gen first",
		},
		{
			// check silences cobra's printer (its verdict is an error too), so
			// the command prints the flag cobra rejects before RunE itself. The
			// message is cobra's, the code is still the class: issue #31.
			name:     "an unknown flag is 2",
			args:     []string{"check", "--bogus"},
			want:     exitUsage,
			wantText: "Error: unknown flag: --bogus",
		},
		{
			name:     "a malformed --envelope is 2",
			args:     genArgs(t, repoRoot(t), filepath.Join(t.TempDir(), "registry.json"), "--envelope", "schema,,seq"),
			want:     exitUsage,
			wantText: `--envelope "schema,,seq" has an empty column`,
		},
		{
			name:     "a command that names no command is 2",
			args:     []string{"bogus-command"},
			want:     exitUsage,
			wantText: `unknown command "bogus-command"`,
		},
		{
			name:     "a positional argument to a verb is 2",
			args:     []string{"check", "extra"},
			want:     exitUsage,
			wantText: `Error: unknown command "extra" for "paul check"`,
		},
		{
			name:     "version is 0",
			args:     []string{"version"},
			want:     exitNothingToReport,
			wantText: version.String(),
		},
		{
			name:     "paul alone prints its help and is 0",
			args:     []string{},
			want:     exitNothingToReport,
			wantText: "2  a usage or configuration error",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.wantText == "" {
				t.Fatalf("case %q pins exit code %d without naming what the run says: a code nobody explained is not evidence", tc.name, tc.want)
			}
			code, stdout, stderr := exitRun(tc.args)
			if code != tc.want {
				t.Fatalf("exit code = %d, want %d (args %v)\nstdout:\n%s\nstderr:\n%s", code, tc.want, tc.args, stdout, stderr)
			}
			if combined := stdout + stderr; !strings.Contains(combined, tc.wantText) {
				t.Fatalf("output does not contain %q:\nstdout:\n%s\nstderr:\n%s", tc.wantText, stdout, stderr)
			}
		})
	}
}

// TestTheClassesAreDistinct is the point of the change: the three codes are three
// answers, and the same invocation never carries two of them. It pins that a
// malformed input and a failing estate are told apart, which is the whole reason a
// pipeline can read the code instead of the message.
func TestTheClassesAreDistinct(t *testing.T) {
	clean, _, _ := exitRun(typesArgs(t, "registry-good.json", "good.json"))
	findings, _, _ := exitRun(checkArgs(t, estatePath(t, "exposition-absent.prom")))
	config, _, _ := exitRun(typesArgs(t, "registry-good.json", "duplicate-schema.json"))

	if clean == findings || findings == config || clean == config {
		t.Fatalf("codes = clean %d, findings %d, config %d: want three distinct answers", clean, findings, config)
	}
	if got, want := []int{clean, findings, config}, []int{exitNothingToReport, exitFindings, exitUsage}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("codes = %v, want %v", got, want)
	}
}

// TestConfigErrorsAreTypedNotMatched proves the classification is a type, not a
// string: the command layer marks the error and main reads the mark. A rewrite that
// went back to matching text (or dropped the mark) fails here even while every exit
// code above still happens to be right.
func TestConfigErrorsAreTypedNotMatched(t *testing.T) {
	_, err := run(t, typesArgs(t, "registry-good.json", "duplicate-schema.json")...)
	if err == nil {
		t.Fatal("check accepted a duplicate-schema type registry")
	}
	var usage usageError
	if !errors.As(err, &usage) {
		t.Fatalf("error = %T (%v), want a usageError so the exit code needs no message match", err, err)
	}
	// The class is added, not a new message: an operator's stderr reads the same.
	if !strings.HasPrefix(err.Error(), "check: ") {
		t.Fatalf("error = %q, want the command layer's message unchanged", err)
	}
}

// TestAVerdictIsNotAUsageError keeps the two classes apart at the error level: a
// failing estate is errNotConformant and must never be typed as a usage error,
// or `paul check` in a pipeline would exit 2 on drift.
func TestAVerdictIsNotAUsageError(t *testing.T) {
	_, err := run(t, checkArgs(t, estatePath(t, "exposition-absent.prom"))...)
	if !errors.Is(err, errNotConformant) {
		t.Fatalf("check error = %v, want errNotConformant", err)
	}
	var usage usageError
	if errors.As(err, &usage) {
		t.Fatalf("a findings verdict was classified as a usage error: %v", err)
	}
}

// TestAsUsageErrorKeepsTheCause is the wrapper's own contract: it carries the exit
// class and nothing else, so errors.Is/As still reach the error the layer below
// returned and the message is byte-identical.
func TestAsUsageErrorKeepsTheCause(t *testing.T) {
	cause := errors.New("the rule set is unreadable")
	marked := asUsageError(fmt.Errorf("check: %w", cause))

	if got, want := marked.Error(), "check: the rule set is unreadable"; got != want {
		t.Fatalf("message = %q, want %q: classification must not rewrite the message", got, want)
	}
	if !errors.Is(marked, cause) {
		t.Fatal("the wrapped cause is no longer reachable with errors.Is")
	}
	if !isUsageError(marked) {
		t.Fatal("isUsageError = false for a marked error")
	}
	if isUsageError(cause) {
		t.Fatal("isUsageError = true for an unmarked error")
	}
	if again := asUsageError(marked); again != marked {
		t.Fatal("asUsageError wrapped an already classified error a second time")
	}
	if asUsageError(nil) != nil || isUsageError(nil) {
		t.Fatal("nil must stay nil and unclassified")
	}
}
