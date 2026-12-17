#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# stress-flaky.sh: hammer the quarantined flaky tests of scripts/flaky.txt
# on a starved machine, to reproduce a flake on demand on the Mac
# (`taskpolicy -b make stress-flaky`).
#
#   scripts/stress-flaky.sh [list]
#
# Each list line (scripts/expected-red.sh's flaky list; # starts a comment):
# <package dir> <TestName> <owner> <expiry YYYY-MM-DD> [why...]. Each line
# runs ^TestName$ in its package dir through scripts/test-under-load.sh
# (GOMAXPROCS LOAD_GOMAXPROCS, a build looping beside it) with -race -count
# STRESS_COUNT (default 10), every line even after a failure. A fixed test
# leaves the list in its fix's commit. The same file in every repository
# that has it.
# Exit status: 1 when any line failed, 2 on a malformed list.
set -u
list=${1:-scripts/flaky.txt}
root=$(pwd)
[ -f "$list" ] || { echo "stress-flaky: no $list" >&2; exit 2; }
failed=() n=0
while read -r dir test owner expiry rest || [ -n "${dir:-}" ]; do
	case ${dir:-#} in \#*) continue ;; esac
	if [ -z "${expiry:-}" ] || ! [[ "$test" =~ ^Test[A-Za-z0-9_]*$ ]]; then
		echo "stress-flaky: $list: malformed line: $dir ${test:-} ${owner:-} ${expiry:-} ${rest:-}" >&2
		exit 2
	fi
	n=$((n + 1))
	echo "── stress-flaky: $dir -run ^$test\$ ($owner, expires $expiry) -count ${STRESS_COUNT:-10}" >&2
	start=$(date +%s)
	(cd "$dir" && LOAD_TEST_FLAGS="-race -run ^$test\$" "$root/scripts/test-under-load.sh" "${STRESS_COUNT:-10}" .)
	rc=$?
	echo "── stress-flaky: $dir $test: exit $rc in $(($(date +%s) - start))s" >&2
	[ "$rc" = 0 ] || failed+=("$dir $test")
done <"$list"
echo "stress-flaky: $n line(s), ${#failed[@]} failed" >&2
for f in ${failed[@]+"${failed[@]}"}; do echo "  FAIL $f" >&2; done
[ ${#failed[@]} = 0 ]
