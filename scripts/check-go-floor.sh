#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# check-go-floor.sh: every module's go.mod `go` directive is its floor, the
# lowest Go that builds it and passes its tests (README.md "Go version"):
#   - no `toolchain` line (it would make every user download a newer Go);
#   - the line just above the directive is `// go <same version>: <reason>`
#     (the dependency or feature that sets the floor), so a directive that
#     rises without a reason, e.g. after `go get`, fails here;
#   - with no argument also: go vet and go test -count=1 of each module
#     under exactly that Go (GOTOOLCHAIN=go<version>). The other CI jobs run
#     the newest Go.
#
#   scripts/check-go-floor.sh            the directives, then vet and test at each floor
#   scripts/check-go-floor.sh directives the directives only (check-go-floor_test.sh)
set -euo pipefail
cd "$(dirname "$0")/.."
fail=0
mods=$(git ls-files 'go.mod' '*/go.mod')
for m in $mods; do
	v=$(sed -n 's/^go \([0-9][0-9.]*\)$/\1/p' "$m")
	if [ -z "$v" ]; then
		echo "check-go-floor: $m: no go directive" >&2; fail=1; continue
	fi
	if grep -q '^toolchain ' "$m"; then
		echo "check-go-floor: $m: remove the toolchain line (the go directive is the floor; see README.md \"Go version\")" >&2; fail=1
	fi
	prev=$(awk -v d="go $v" '$0 == d { print p; exit } { p = $0 }' "$m")
	case "$prev" in
	"// go $v: "?*) ;;
	*)
		echo "check-go-floor: $m: go $v has no reason above it; add \"// go $v: <the dependency or feature that needs it>\" (or lower the directive back to the floor)" >&2
		fail=1
		;;
	esac
done
[ "$fail" = 0 ] || exit 1
[ "${1:-}" = directives ] && { echo "check-go-floor: directives ok"; exit 0; }
for m in $mods; do
	d=$(dirname "$m") v=$(sed -n 's/^go \([0-9][0-9.]*\)$/\1/p' "$m")
	echo "check-go-floor: $d at go$v"
	# soak/cmd/linkhop: its TestChain* overshoot their in-flight bound by
	# 1-4 frames at every Go, main too (7 of 48 runs, go1.27.5; finding
	# GOFLOOR-1); make ci does not run them at the newest Go either.
	(cd "$d" && export GOWORK=off GOTOOLCHAIN="go$v" && go vet ./... &&
		go test -count=1 -timeout 30m $(go list ./... | grep -vx 'github.com/nfltr/link/soak/cmd/linkhop')) || {
		echo "check-go-floor: $d fails at go$v: raise its go directive with the reason above it, or keep the code to go$v" >&2
		fail=1
	}
done
exit "$fail"
