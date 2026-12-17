// Deprecated: pathswitch is a package of github.com/nfltr/link (same import
// path) since this version; require github.com/nfltr/link instead.
//
// This last version holds no packages, so a build that also requires an
// older version of this module selects this one and finds the package in
// github.com/nfltr/link alone (no ambiguous import).
module github.com/nfltr/link/pathswitch

// go 1.25.0: link's floor (scripts/check-go-floor.sh)
go 1.25.0
