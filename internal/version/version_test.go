package version

import "testing"

// TestStringReportsTheBuildVersion keeps the old promise: a binary stamped at
// release time says so.
func TestStringReportsTheBuildVersion(t *testing.T) {
	tests := []struct {
		name    string
		version string
		want    string
	}{
		{name: "development default", version: "0.0.0-dev", want: "0.0.0-dev"},
		{name: "release stamp", version: "v0.1.0", want: "v0.1.0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			original := Version
			Version = tc.version
			t.Cleanup(func() { Version = original })

			// No module version in a test binary, so the stamped value is what
			// resolve() must return.
			if got := resolve(tc.version, "", devVersion); got != tc.want {
				t.Fatalf("resolve(%q) = %q, want %q", tc.version, got, tc.want)
			}
		})
	}
}

// TestResolveFallsBackToTheModuleVersion is the v0.1.1 fix in one table: a binary
// installed with `go install ...@v0.1.0` carries no stamp, and reporting
// "0.0.0-dev" for a tagged release is the one thing the version command must never
// do.
func TestResolveFallsBackToTheModuleVersion(t *testing.T) {
	tests := []struct {
		name    string
		stamped string
		module  string
		want    string
	}{
		{name: "stamp wins over module", stamped: "v0.1.1", module: "v0.1.0", want: "v0.1.1"},
		{name: "go install, no stamp", stamped: devVersion, module: "v0.1.0", want: "v0.1.0"},
		{name: "working tree build", stamped: devVersion, module: "(devel)", want: devVersion},
		{name: "no build info at all", stamped: devVersion, module: "", want: devVersion},
		{name: "empty stamp with a module", stamped: "", module: "v0.2.0", want: "v0.2.0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolve(tc.stamped, tc.module, devVersion); got != tc.want {
				t.Fatalf("resolve(stamped=%q, module=%q) = %q, want %q", tc.stamped, tc.module, got, tc.want)
			}
		})
	}
}
