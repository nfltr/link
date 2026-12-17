#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# expected-red.sh: the expected-red list, scripts/expected-red.txt: Go tests
# known red until a named condition clears (a test that needs artefacts
# not yet released; a flake: green and red on one commit, listed with an
# owner and a 48 h limit). make ci skips them in its test passes
# (scripts/ci.sh exports `goflags` in GOFLAGS) and runs them in their own
# step (`check`), so every other job still gives its verdict.
#
#   expected-red.sh lint                the list is well formed, not past a limit date,
#                                       and names no reliability gate
#   expected-red.sh goflags             the -skip=... flag for GOFLAGS (empty: none)
#   expected-red.sh check [go test flags...]
#                                       lint, then run each listed test (-count=1 -v):
#                                       red -> XFAIL; green -> fail ("remove it");
#                                       not found, or a -race report -> fail
#   expected-red.sh empty               exit 0 when the list holds no test (a round or
#                                       tag refuses a non-empty list)
#
# A line: <package dir> <TestName> <owner> <added YYYY-MM-DD> <limit YYYY-MM-DD> <clearing condition...>
# Top-level tests only; a name must be defined in its package dir alone (the
# skip is by name, so a namesake elsewhere would be skipped too). Each test
# runs in its package dir, so a nested module needs no go.work.
set -uo pipefail
ROOT="${XFAIL_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
LIST="$ROOT/scripts/expected-red.txt"
TODAY="${XFAIL_TODAY:-$(date +%F)}"
# Reliability gates (the anon, chain and netem rows) are never expected red:
# a test whose name matches is refused.
RELIABILITY='Anon|Chain|Netem|NetEm|Reliab'

# entries: the list's lines without comments and blanks.
entries() { [ -f "$LIST" ] && sed -e 's/#.*//' -e '/^[[:space:]]*$/d' "$LIST"; true; }

lint() {
	local bad=0 n=0 pkg name owner added limit cond seen=" " defs where d
	while read -r pkg name owner added limit cond; do
		[ -n "$pkg" ] || continue
		n=$((n + 1))
		where="expected-red: $LIST: $name"
		if [ -z "$cond" ]; then
			echo "expected-red: $LIST: entry $n has fewer than 6 fields: <package dir> <TestName> <owner> <added> <limit> <clearing condition>" >&2
			bad=1
			continue
		fi
		case "$name" in Test*) ;; *) name="" ;; esac
		if [ -z "$name" ] || ! grep -Eq '^Test[A-Za-z0-9_]*$' <<<"$name"; then
			echo "expected-red: $LIST: entry $n: a top-level Go test name (TestX) is required" >&2
			bad=1
			continue
		fi
		if grep -Eq "$RELIABILITY" <<<"$name"; then
			echo "$where is a reliability gate ($RELIABILITY): it can never be expected red; fix it instead" >&2
			bad=1
		fi
		case "$seen" in *" $name "*) echo "$where is listed twice" >&2 && bad=1 ;; esac
		seen="$seen$name "
		for d in "$added" "$limit"; do
			grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}$' <<<"$d" || { echo "$where: date $d is not YYYY-MM-DD" >&2 && bad=1; }
		done
		[[ ! "$limit" < "$added" ]] || { echo "$where: limit $limit is before added $added" >&2 && bad=1; }
		if [[ "$limit" < "$TODAY" ]]; then
			echo "$where is past its limit $limit (owner $owner): fix it, or the owner moves the limit with a reason" >&2
			bad=1
		fi
		defs="$(cd "$ROOT" && grep -rlE "^func $name\(" --include='*_test.go' --exclude-dir=vendor --exclude-dir=node_modules . 2>/dev/null | sed 's|^\./||; s|/[^/]*$||; s|^[^/]*_test\.go$|.|' | sort -u)"
		if [ "$defs" != "${pkg#./}" ] && [ "$defs" != "$pkg" ]; then
			echo "$where: defined in [${defs//$'\n'/ }], listed in $pkg: list it in the one package that defines it (and rename a namesake: the skip is by name)" >&2
			bad=1
		fi
	done <<EOF
$(entries)
EOF
	return "$bad"
}

goflags() {
	local names
	names="$(entries | awk '$2 ~ /^Test[A-Za-z0-9_]*$/ { print $2 }' | paste -sd'|' -)"
	[ -z "$names" ] || echo "-skip=^($names)\$"
}

check() {
	local bad=0 pkg name owner added limit cond out rc
	lint || return 1
	while read -r pkg name owner added limit cond; do
		[ -n "$name" ] || continue
		out="$(cd "$ROOT/$pkg" && go test -count=1 -v "$@" -skip= -run "^$name\$" . 2>&1)"
		rc=$?
		if grep -q 'WARNING: DATA RACE' <<<"$out"; then
			printf '%s\n' "$out"
			echo "expected-red: FAIL $pkg $name: a -race report is never an expected red: fix the race" >&2
			bad=1
		elif grep -q "^--- FAIL: $name " <<<"$out"; then
			echo "XFAIL $pkg $name: red as expected (owner $owner, limit $limit, clears: $cond)"
		elif [ "$rc" -eq 0 ] && grep -q "^--- PASS: $name " <<<"$out"; then
			echo "expected-red: FAIL $pkg $name passes: remove it from scripts/expected-red.txt" >&2
			bad=1
		else
			printf '%s\n' "$out"
			echo "expected-red: FAIL $pkg $name did not run (exit $rc): fix the entry in scripts/expected-red.txt" >&2
			bad=1
		fi
	done <<EOF
$(entries)
EOF
	[ "$bad" = 0 ] && echo "expected-red: ok, $(entries | wc -l | tr -d ' ') listed"
	return "$bad"
}

case "${1:-}" in
lint) lint ;;
goflags) goflags ;; # lint runs in check: a bad list fails that step, not the whole run
check) shift && check "$@" ;;
empty)
	n="$(entries | wc -l | tr -d ' ')"
	[ "$n" = 0 ] || { echo "expected-red: $n test(s) still on $LIST: a round or tag needs it empty" >&2 && exit 1; }
	;;
*) echo "usage: scripts/expected-red.sh lint|goflags|check [go test flags...]|empty" >&2 && exit 2 ;;
esac
