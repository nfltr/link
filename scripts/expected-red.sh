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
#   expected-red.sh empty               exit 0 when both lists hold no test (a round or
#                                       tag refuses a non-empty list)
#
# A line: <package dir> <TestName> <owner> <added YYYY-MM-DD> <limit YYYY-MM-DD> <clearing condition...>
#
# The flaky list, scripts/flaky.txt: tests both green and red on one commit,
# quarantined while their owner fixes them. Skipped in the test passes like the expected reds; check
# runs each once and prints `FLAKY pass|fail <pkg> <TestName>`: either result
# is fine, a -race report or a missing test is not. lint refuses more than
# FLAKY_MAX (5) entries, an expiry past or more than 7 days out, and a name
# also on expected-red.txt. A line: <package dir> <TestName> <owner> <expiry YYYY-MM-DD> [why...]
# Top-level tests only; a name must be defined in its package dir alone (the
# skip is by name, so a namesake elsewhere would be skipped too). Each test
# runs in its package dir, so a nested module needs no go.work.
set -uo pipefail
ROOT="${XFAIL_ROOT:-$(cd "$(dirname "$0")/.." && pwd)}"
LIST="$ROOT/scripts/expected-red.txt"
FLAKY="$ROOT/scripts/flaky.txt"
FLAKY_MAX=5
TODAY="${XFAIL_TODAY:-$(date +%F)}"
# WEEK: TODAY plus 7 days, the latest expiry a flaky entry may carry.
WEEK="$(date -u -d "$TODAY +7 days" +%F 2>/dev/null || date -u -j -v+7d -f %F "$TODAY" +%F)"
# Reliability gates (the anon, chain and netem rows) are never expected red:
# a test whose name matches is refused.
RELIABILITY='Anon|Chain|Netem|NetEm|Reliab'

# entries: the list's lines without comments and blanks.
entries() { [ -f "${1:-$LIST}" ] && sed -e 's/#.*//' -e '/^[[:space:]]*$/d' "${1:-$LIST}"; true; }

# defined_in <TestName>: the package dirs defining it.
defined_in() {
	(cd "$ROOT" && grep -rlE "^func $1\(" --include='*_test.go' --exclude-dir=vendor --exclude-dir=node_modules . 2>/dev/null | sed 's|^\./||; s|/[^/]*$||; s|^[^/]*_test\.go$|.|' | sort -u)
}

lint_flaky() {
	local bad=0 n=0 pkg name owner expiry why seen=" " defs where
	while read -r pkg name owner expiry why; do
		[ -n "$pkg" ] || continue
		n=$((n + 1))
		where="expected-red: $FLAKY: $name"
		if [ -z "$expiry" ] || ! grep -Eq '^Test[A-Za-z0-9_]*$' <<<"$name"; then
			echo "expected-red: $FLAKY: entry $n: want <package dir> <TestName> <owner> <expiry YYYY-MM-DD> [why], TestName top-level" >&2
			bad=1
			continue
		fi
		case "$seen" in *" $name "*) echo "$where is listed twice" >&2 && bad=1 ;; esac
		seen="$seen$name "
		entries | awk -v n="$name" '$2 == n { f = 1 } END { exit !f }' && { echo "$where is on expected-red.txt too: keep it on one list" >&2 && bad=1; }
		if ! grep -Eq '^[0-9]{4}-[0-9]{2}-[0-9]{2}$' <<<"$expiry"; then
			echo "$where: expiry $expiry is not YYYY-MM-DD" >&2 && bad=1
		elif [[ "$expiry" < "$TODAY" ]]; then
			echo "$where expired $expiry (owner $owner): fix it and remove the line, or the owner re-lists it with a new expiry and a reason" >&2 && bad=1
		elif [[ "$expiry" > "$WEEK" ]]; then
			echo "$where: expiry $expiry is more than 7 days out: set it to $WEEK at most" >&2 && bad=1
		fi
		defs="$(defined_in "$name")"
		if [ "$defs" != "${pkg#./}" ] && [ "$defs" != "$pkg" ]; then
			echo "$where: defined in [${defs//$'\n'/ }], listed in $pkg: name the one package that defines it, or remove the line" >&2
			bad=1
		fi
	done <<EOF
$(entries "$FLAKY")
EOF
	if [ "$n" -gt "$FLAKY_MAX" ]; then
		echo "expected-red: $FLAKY lists $n tests, more than $FLAKY_MAX: fix one and remove its line before listing another" >&2
		bad=1
	fi
	return "$bad"
}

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
		defs="$(defined_in "$name")"
		if [ "$defs" != "${pkg#./}" ] && [ "$defs" != "$pkg" ]; then
			echo "$where: defined in [${defs//$'\n'/ }], listed in $pkg: list it in the one package that defines it (and rename a namesake: the skip is by name)" >&2
			bad=1
		fi
	done <<EOF
$(entries)
EOF
	lint_flaky || bad=1
	return "$bad"
}

goflags() {
	local names
	names="$({ entries; entries "$FLAKY"; } | awk '$2 ~ /^Test[A-Za-z0-9_]*$/ { print $2 }' | paste -sd'|' -)"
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
	while read -r pkg name owner limit cond; do
		[ -n "$name" ] || continue
		out="$(cd "$ROOT/$pkg" && go test -count=1 -v "$@" -skip= -run "^$name\$" . 2>&1)"
		rc=$?
		if grep -q 'WARNING: DATA RACE' <<<"$out"; then
			printf '%s\n' "$out"
			echo "expected-red: FAIL $pkg $name: a -race report is always real, also in a flaky test: fix the race" >&2
			bad=1
		elif grep -q "^--- FAIL: $name " <<<"$out"; then
			printf '%s\n' "$out" | tail -n 30
			echo "FLAKY fail $pkg $name (owner $owner, expiry $limit): not counted; fix it and remove it from scripts/flaky.txt"
		elif [ "$rc" -eq 0 ] && grep -q "^--- PASS: $name " <<<"$out"; then
			echo "FLAKY pass $pkg $name (owner $owner, expiry $limit)"
		else
			printf '%s\n' "$out"
			echo "expected-red: FAIL $pkg $name did not run (exit $rc): fix the entry in scripts/flaky.txt" >&2
			bad=1
		fi
	done <<EOF
$(entries "$FLAKY")
EOF
	[ "$bad" = 0 ] && echo "expected-red: ok, $(entries | wc -l | tr -d ' ') listed, $(entries "$FLAKY" | wc -l | tr -d ' ') flaky"
	return "$bad"
}

case "${1:-}" in
lint) lint ;;
goflags) goflags ;; # lint runs in check: a bad list fails that step, not the whole run
check) shift && check "$@" ;;
empty)
	n="$(entries | wc -l | tr -d ' ')"
	[ "$n" = 0 ] || { echo "expected-red: $n test(s) still on $LIST: a round or tag needs it empty" >&2 && exit 1; }
	n="$(entries "$FLAKY" | wc -l | tr -d ' ')"
	[ "$n" = 0 ] || { echo "expected-red: $n test(s) still on $FLAKY: a round or tag needs it empty (fix them, then remove their lines)" >&2 && exit 1; }
	;;
*) echo "usage: scripts/expected-red.sh lint|goflags|check [go test flags...]|empty" >&2 && exit 2 ;;
esac
