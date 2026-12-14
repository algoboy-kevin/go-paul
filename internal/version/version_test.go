package version

import "testing"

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

			if got := String(); got != tc.want {
				t.Fatalf("String() = %q, want %q", got, tc.want)
			}
		})
	}
}
