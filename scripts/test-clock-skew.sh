#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# test-clock-skew.sh [GO TEST FLAG...]: from the repository root, the tests
# of every package whose tests name a date or an expiry (time.Date,
# time.Unix, NotAfter, NotBefore, ExpiresAt, CRL), run with time.Now moved
# CLOCK_SKEW_DAYS (400) days ahead. A fixture issued at a fixed date that
# the code then checks against the wall clock fails here at once, not on
# the day it expires (relay client/orgid's test organisation expired on
# 2026-12-09, 30 days after its fixed t0). The same file in each Go
# repository of nfltr.
set -eu
days=${CLOCK_SKEW_DAYS:-400}
tmp=$(mktemp -d)
trap 'chmod -R u+w "$tmp" && rm -rf "$tmp"' EXIT
# The skew is a copy of GOROOT (symlinks, but for src/time) whose
# time.Now adds it; nothing is installed. (A -overlay cannot: go refuses
# one for a toolchain go downloaded into GOMODCACHE.)
goroot=$(go env GOROOT)
root=$tmp/goroot
mkdir -p "$root/src"
for f in "$goroot"/*; do [ "${f##*/}" = src ] || ln -s "$f" "$root/${f##*/}"; done
for f in "$goroot"/src/*; do [ "${f##*/}" = time ] || ln -s "$f" "$root/src/${f##*/}"; done
cp -R "$goroot/src/time" "$root/src/time"
chmod u+w "$root/src/time" "$root/src/time/time.go"
sed "s/^	sec, nsec, mono := runtimeNow()\$/&\\
	sec += $days * 86400/" "$goroot/src/time/time.go" >"$root/src/time/time.go"
grep -q "sec += $days \* 86400" "$root/src/time/time.go" || {
	echo "test-clock-skew: $goroot/src/time/time.go has no 'sec, nsec, mono := runtimeNow()' line in Now: update this script for $(go env GOVERSION)" >&2
	exit 1
}
# The skew must take: a time.Now that does not move would pass everything.
mkdir "$tmp/check"
printf 'module check\n' >"$tmp/check/go.mod"
printf 'package main\n\nimport (\n\t"fmt"\n\t"time"\n)\n\nfunc main() { fmt.Println(time.Now().Unix()) }\n' >"$tmp/check/main.go"
now=$(cd "$tmp/check" && GOROOT=$root GOTOOLCHAIN=local GOFLAGS= "$goroot/bin/go" run .)
[ $((now - $(date +%s))) -ge $((days * 86400 - 3600)) ] || {
	echo "test-clock-skew: time.Now under $root is $now, not $days days ahead; nothing was tested" >&2
	exit 1
}
pkgs=
# shellcheck disable=SC2046 # one pattern per module (go.work: each of its modules)
for d in $(go list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.Dir}}{{end}}' $(go list -m -f '{{.Dir}}/...')); do
	p=.${d#"$PWD"}
	# scripts/test-clock-skew.skip: "./pkg reason" per package whose tests
	# compare with a clock the skew cannot move (SQL's now, a released binary).
	if [ -f scripts/test-clock-skew.skip ] && cut -d' ' -f1 scripts/test-clock-skew.skip | grep -qxF "$p"; then
		continue
	fi
	if grep -qE 'time\.Date\(|time\.Unix\(|NotAfter|NotBefore|ExpiresAt|CRL' "$d"/*_test.go; then
		pkgs="$pkgs $p"
	fi
done
[ -n "$pkgs" ] || { echo "test-clock-skew: no package's tests name a date or an expiry; nothing to run"; exit 0; }
echo "test-clock-skew: time.Now +$days days:$pkgs"
# shellcheck disable=SC2086 # pkgs is a list of package paths
GOROOT=$root GOTOOLCHAIN=local "$goroot/bin/go" test -count=1 "$@" $pkgs
