package version

// Version is the version of this build. Release builds set it with
// -ldflags "-X github.com/algoboy-kevin/go-paul/internal/version.Version=vX.Y.Z";
// a plain `go build` keeps the development value.
var Version = "0.0.0-dev"

// String returns the version as it is printed to the user.
func String() string { return Version }
