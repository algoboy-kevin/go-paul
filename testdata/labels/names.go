// Package labels is the fixture for label lists held in a variable: the list
// below is declared in a file the descriptions that use it do not live in,
// because a package-level label list is a property of the package.
package labels

// sharedLabels is declared here and read from metrics.go.
var sharedLabels = []string{"venue", "stream"}
