// Package version reports which build of paul is running.
package version

import "runtime/debug"

// devVersion is what an unstamped build reports when nothing better is known.
const devVersion = "0.0.0-dev"

// Version is the version of this build. Release builds set it with
// -ldflags "-X github.com/algoboy-kevin/go-paul/internal/version.Version=vX.Y.Z";
// a plain `go build` keeps the development value.
var Version = devVersion

// String returns the version as it is printed to the user.
//
// A GoReleaser build stamps Version; `go install ...@v0.1.0` does not, and the
// module version the go command recorded in the binary is the truth there. Falling
// back to it is the difference between "this is v0.1.0" and "this is 0.0.0-dev" on
// the one command whose whole job is to say which build you are holding.
func String() string {
	return resolve(Version, moduleVersion(), devVersion)
}

// resolve picks the most specific version it is given, in order: the stamped
// version, the module version the toolchain recorded, then the development value.
// It is a pure function so the choice can be tested without controlling the build.
func resolve(stamped, module, dev string) string {
	if stamped != "" && stamped != dev {
		return stamped
	}
	if module != "" && module != "(devel)" {
		return module
	}
	return dev
}

// moduleVersion reads the main module version the go command wrote into the
// binary, or "" when there is none (a plain `go build`, or a binary built from a
// working tree).
func moduleVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return info.Main.Version
}
