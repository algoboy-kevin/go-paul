package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/algoboy-kevin/go-paul/internal/version"
)

func TestVersionCommandPrintsTheBuildVersion(t *testing.T) {
	original := version.Version
	version.Version = "v9.9.9"
	t.Cleanup(func() { version.Version = original })

	var out bytes.Buffer
	cmd := newRootCommand()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"version"})

	if err := cmd.Execute(); err != nil {
		t.Fatalf("Execute() error = %v, want nil", err)
	}
	if got, want := strings.TrimSpace(out.String()), "v9.9.9"; got != want {
		t.Fatalf("version output = %q, want %q", got, want)
	}
}

func TestUnknownCommandFails(t *testing.T) {
	cmd := newRootCommand()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"nosuchcommand"})

	if err := cmd.Execute(); err == nil {
		t.Fatal("Execute() error = nil, want an error for an unknown command")
	}
}
