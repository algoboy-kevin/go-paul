package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckReportsWhatCobraRejects is issue #31. check silences cobra's own
// printing because its verdict is an error too, and that silence swallowed the
// two errors cobra raises before RunE ever runs: a flag it cannot parse and an
// argument the command does not take. The exit code was right and the operator
// was told nothing.
//
// Each case pins the whole contract of the fix: the code is still 2, the message
// is cobra's own text, it goes to stderr, and it appears exactly once — a fix
// that re-enabled cobra's printer on top of the command's own would say it twice.
func TestCheckReportsWhatCobraRejects(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want int
		// wantStderr is the line the operator must read, prefix included.
		wantStderr string
	}{
		{
			name:       "a flag cobra cannot parse",
			args:       []string{"check", "--bogus"},
			want:       exitUsage,
			wantStderr: "Error: unknown flag: --bogus",
		},
		{
			name:       "a positional argument check does not take",
			args:       []string{"check", "extra"},
			want:       exitUsage,
			wantStderr: `Error: unknown command "extra" for "paul check"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := exitRun(tc.args)
			if code != tc.want {
				t.Fatalf("exit code = %d, want %d (args %v)\nstdout:\n%s\nstderr:\n%s", code, tc.want, tc.args, stdout, stderr)
			}
			if !strings.Contains(stderr, tc.wantStderr) {
				t.Fatalf("stderr does not contain %q, so the run explained nothing:\nstdout:\n%s\nstderr:\n%s", tc.wantStderr, stdout, stderr)
			}
			if got := strings.Count(stderr, tc.wantStderr); got != 1 {
				t.Fatalf("stderr says %q %d times, want exactly once:\n%s", tc.wantStderr, got, stderr)
			}
			// The error belongs on stderr alone: stdout carries a report, and
			// this run never got as far as one.
			if strings.Contains(stdout, "Error:") {
				t.Fatalf("the error reached stdout as well:\n%s", stdout)
			}
		})
	}
}

// TestAFailingVerdictStaysReportOnly is the other half of the same switch. The
// verdict is exit 1 and the report is the whole answer, so a failing estate must
// not grow an "Error:" line now that check prints what cobra raises ahead of RunE.
func TestAFailingVerdictStaysReportOnly(t *testing.T) {
	code, stdout, stderr := exitRun(checkArgs(t, estatePath(t, "exposition-absent.prom")))

	if code != exitFindings {
		t.Fatalf("exit code = %d, want %d (findings)\nstdout:\n%s\nstderr:\n%s", code, exitFindings, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("a failing verdict wrote to stderr, want the report only:\n%s", stderr)
	}
	if strings.Contains(stdout, "Error:") {
		t.Fatalf("a failing verdict printed an error line over the report:\n%s", stdout)
	}
	// The sentinel is the verdict, not a malfunction: its own text must never
	// reach the operator, who reads the findings instead.
	if strings.Contains(stdout, errNotConformant.Error()) {
		t.Fatalf("the verdict's sentinel text leaked into the report:\n%s", stdout)
	}
	if !strings.Contains(stdout, "FAIL  drift.absent  row orders_total") {
		t.Fatalf("the report is missing the finding that failed the run:\n%s", stdout)
	}
}

// TestAConfigurationErrorIsPrintedOnce guards the seam the fix adds a second
// printer to: a run that could not start still says why, from runCheck's own
// line, and cobra does not add a copy now that check has its own printers.
func TestAConfigurationErrorIsPrintedOnce(t *testing.T) {
	missingRules := filepath.Join(t.TempDir(), "absent-rules.yaml")
	code, stdout, stderr := exitRun(checkArgs(t, estatePath(t, "exposition.prom"), "--rules", missingRules))

	if code != exitUsage {
		t.Fatalf("exit code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, exitUsage, stdout, stderr)
	}
	if !strings.Contains(stderr, missingRules) {
		t.Fatalf("stderr does not name the unreadable file %q:\n%s", missingRules, stderr)
	}
	if got := strings.Count(stderr, "Error:"); got != 1 {
		t.Fatalf("stderr carries %d error lines, want exactly one:\n%s", got, stderr)
	}
	if stdout != "" {
		t.Fatalf("a run that could not start wrote to stdout:\n%s", stdout)
	}
}
