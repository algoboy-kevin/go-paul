// Package ranged is the fixture for names built by ranging over a literal
// table, and for the tables paul must keep refusing: a list declared in this
// package, a list declared in another file of it, and a name assembled from a
// literal prefix.
package ranged

// Names is declared in a file the loop below does not live in: a package-level
// table is a property of the package, not of the file that ranges over it.
var Names = []string{"cross_a_total", "cross_b_total"}

// prefix is a package const, so a table element and a prefix are the same
// evidence a plain literal name is.
const prefix = "lit_"
