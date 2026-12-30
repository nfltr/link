#!/bin/sh
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# traces-all_test.sh: spec.sh traces-all's verdicts, on one test's traces,
# with a stand-in java (no TLC runs: each check sleeps or fails).
# - A check past TRACE_ALL_TLC_TIMEOUT is no verdict, never a reject: exit 75,
#   a NO VERDICT line naming the trace, the same line in $CI_NO_VERDICT
#   (a CI runner's mark: its job ended with no verdict, run it again).
# - A rejected check is a red (exit 1), CI_NO_VERDICT not written.
# - The checked set is comparable between runs: its (test, checker,
#   argument) pairs' count and cksum are the same in two runs.
# - scripts/jobcpus.sh: the least of the CPUs, GOMAXPROCS and the cgroup's
#   cpu.max quota.
set -eu
cd "$(dirname "$0")/.."
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
fail() { echo "traces-all_test: $*" >&2; exit 1; }

n=$(getconf _NPROCESSORS_ONLN)
[ "$(GOMAXPROCS=1 scripts/jobcpus.sh)" = 1 ] || fail "jobcpus: GOMAXPROCS=1 not 1"
[ "$(GOMAXPROCS=100000 scripts/jobcpus.sh)" -le "$n" ] || fail "jobcpus: more than the $n CPUs"
mkdir "$t/cg"
echo "150000 100000" >"$t/cg/cpu.max"
[ "$n" -lt 2 ] || [ "$(JOBCPUS_CGROUP=$t/cg scripts/jobcpus.sh)" = 2 ] || fail "jobcpus: cpu.max 1.5 CPUs not 2"
echo "max 100000" >"$t/cg/cpu.max"
[ "$(GOMAXPROCS= JOBCPUS_CGROUP=$t/cg scripts/jobcpus.sh)" = "$n" ] || fail "jobcpus: cpu.max max not the $n CPUs"

# java MODE: answers -version; a TLC run sleeps (slow) or fails (bad).
for m in slow bad; do
	printf '#!/bin/sh\n[ "$1" != -version ] || exit 0\n[ %s = bad ] && exit 1\nexec sleep 60\n' "$m" >"$t/java-$m"
	chmod +x "$t/java-$m"
done
run() { # run MODE OUT: traces-all on one test, its exit status in OUT.st
	st=0
	CICACHE_DIR=$t/cache-$2 JAVA=$t/java-$1 CI_NO_VERDICT=$t/$2.nv TLC_JOBS=2 TRACE_ALL_TLC_TIMEOUT=2 \
		TRACE_ALL_PKGS=. TRACE_ALL_RUN='^TestSessionCleanEnd$' TRACE_ALL_EVERY= \
		scripts/spec.sh traces-all >"$t/$2" 2>&1 || st=$?
	echo "$st" >"$t/$2.st"
}
run slow a
[ "$(cat "$t/a.st")" = 75 ] || { cat "$t/a"; fail "a timed-out check: exit $(cat "$t/a.st"), not 75 (no verdict)"; }
grep -q '^traces-all: NO VERDICT: .*TestSessionCleanEnd' "$t/a" || { cat "$t/a"; fail "no NO VERDICT line naming the trace"; }
grep -q 'TestSessionCleanEnd' "$t/a.nv" || fail "CI_NO_VERDICT not written"
grep -qE 'starved, not rejected; run make spec-traces again\): .*\([a-z]+ .*, [0-9]+ lines\)' "$t/a.nv" || { cat "$t/a.nv"; fail "a timed-out check: no line count, or not called starved"; }
! grep -q REJECTED "$t/a" || fail "a timed-out check reported REJECTED"

# A trace too long to finish is said to be that: a second run ends the same.
TRACE_ALL_LONG=1 run slow l
[ "$(cat "$t/l.st")" = 75 ] || { cat "$t/l"; fail "a trace too long: exit $(cat "$t/l.st"), not 75 (no verdict)"; }
grep -qE 'over 1 lines.* make its test send less.* lines, TOO LONG\)' "$t/l.nv" || { cat "$t/l.nv"; fail "a trace too long is not said to be a test to make smaller"; }

run bad b
[ "$(cat "$t/b.st")" = 1 ] || { cat "$t/b"; fail "a rejected check: exit $(cat "$t/b.st"), not 1"; }
[ ! -e "$t/b.nv" ] || fail "a rejected check wrote CI_NO_VERDICT"

run bad c
p() { sed -n 's/^traces-all: checked .*(\([0-9]* pairs, cksum [0-9]*\)).*/\1/p' "$1"; }
[ -n "$(p "$t/b")" ] || { cat "$t/b"; fail "no checked-pairs line"; }
[ "$(p "$t/b")" = "$(p "$t/c")" ] || fail "two runs checked different pairs: $(p "$t/b") / $(p "$t/c")"
echo "traces-all_test: ok (timeout: no verdict, 75; reject: 1; pairs: $(p "$t/b"))"
