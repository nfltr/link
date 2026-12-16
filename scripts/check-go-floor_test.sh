#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# check-go-floor_test.sh: scripts/check-go-floor.sh directives takes a go
# directive with its reason above it and refuses a toolchain line, a
# directive without a reason and one raised without its reason. Offline,
# in a temp repository.
set -euo pipefail
src="$(cd "$(dirname "$0")" && pwd)/check-go-floor.sh"
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
unset "${!GIT_@}"
cd "$t"
git init -q .
mkdir scripts sub && cp "$src" scripts/
fail=0
expect() { # expect <0|1> <what> <want stderr> <go.mod> <sub/go.mod>
	printf '%s\n' "$4" >go.mod
	printf '%s\n' "$5" >sub/go.mod
	git add -A
	if scripts/check-go-floor.sh directives 2>err >/dev/null; then got=0; else got=1; fi
	[ "$got" = "$1" ] || { echo "FAIL: $2: exit $got, want $1" >&2; fail=1; }
	[ -z "$3" ] || grep -qF -- "$3" err || { echo "FAIL: $2: stderr lacks: $3" >&2; cat err >&2; fail=1; }
}
good='module m

// go 1.25.0: sync.WaitGroup.Go
go 1.25.0'
sub='module m/sub

// go 1.26.0: golang.org/x/net requires it
go 1.26.0'
expect 0 "a floor with its reason" "" "$good" "$sub"
expect 1 "a toolchain line" "remove the toolchain line" "$good

toolchain go1.27.5" "$sub"
expect 1 "no reason" 'add "// go 1.25.0: <the dependency' 'module m

go 1.25.0' "$sub"
expect 1 "raised without its reason (sub-module)" "sub/go.mod: go 1.27.0 has no reason" "$good" 'module m/sub

// go 1.26.0: golang.org/x/net requires it
go 1.27.0'
expect 1 "an empty reason" "has no reason" 'module m

// go 1.25.0:
go 1.25.0' "$sub"
[ "$fail" = 0 ] && echo "check-go-floor_test: ok"
exit "$fail"
