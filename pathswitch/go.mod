module github.com/nfltr/link/pathswitch

// go 1.25.0: testing/synctest and testing.B.Loop (tests); scripts/check-go-floor.sh
go 1.25.0

// Its tests' benchmark runs a link Mux; the package itself is standard
// library only.
replace github.com/nfltr/link => ../

require github.com/nfltr/link v0.14.8-0.20261208053826-1ae960f81ac9
