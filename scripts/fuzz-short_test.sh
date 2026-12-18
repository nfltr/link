#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# fuzz-short_test.sh: scripts/fuzz-short.sh's SHARD=i/n runs every n-th
# target from the i-th (the shards of n together: each target once), and it
# refuses a malformed SHARD before running anything, naming the fix. With a
# fake go on PATH that only records each run's -fuzz pattern.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
cat >"$t/go" <<'G'
#!/usr/bin/env bash
while [ $# -gt 0 ]; do [ "$1" = -fuzz ] && echo "$(basename "$PWD") $2" >>"$FAKEGO_LOG"; shift; done
G
chmod +x "$t/go"
run() { : >"$t/log"; PATH="$t:$PATH" FAKEGO_LOG="$t/log" SHARD="$1" "$root/scripts/fuzz-short.sh" >"$t/out" 2>&1; }
fail() { echo "fuzz-short_test: $*" >&2; cat "$t/out" >&2; exit 1; }

run "" || fail "no SHARD: exit $?"
all=$(LC_ALL=C sort "$t/log")
n=$(wc -l <"$t/log" | tr -d " ")
[ "$n" -ge 2 ] || fail "no SHARD ran $n targets"
: >"$t/union"
for i in 1 2 3 4 5; do
	run "$i/5" || fail "SHARD=$i/5: exit $?"
	[ -s "$t/log" ] || fail "SHARD=$i/5 ran nothing"
	cat "$t/log" >>"$t/union"
done
[ "$(LC_ALL=C sort "$t/union")" = "$all" ] || fail "SHARD=1/5..5/5 do not run every target exactly once"
run "2/$n" && [ "$(wc -l <"$t/log")" -eq 1 ] || fail "SHARD=2/$n: not exactly one target"

for bad in 0/5 6/5 1/0 x 1/ /5 1-5 "1/5 "; do
	rc=0 && run "$bad" || rc=$?
	[ "$rc" -eq 2 ] || fail "SHARD='$bad': exit $rc, want 2 (refused)"
	[ ! -s "$t/log" ] || fail "SHARD='$bad' ran a target before refusing"
	grep -q "make fuzz-long SHARD=1/5" "$t/out" || fail "SHARD='$bad': refusal does not name the fix"
done
# A failing target prints the crasher go wrote, so a CI log carries it
# (SHARD=1/n runs the first target, ". FuzzRecv").
crasher=$root/testdata/fuzz/FuzzRecv/0fake-crasher
trap 'rm -rf "$t"; rm -f "$crasher"' EXIT
cat >"$t/go" <<'G'
#!/usr/bin/env bash
printf 'go test fuzz v1\nfake input\n' >testdata/fuzz/FuzzRecv/0fake-crasher
exit 1
G
rc=0 && run "1/$n" || rc=$?
[ "$rc" -eq 1 ] || fail "a failing target: exit $rc, want 1"
grep -q "crasher testdata/fuzz/FuzzRecv/0fake-crasher" "$t/out" && grep -q "fake input" "$t/out" ||
	fail "a failing target's crasher is not in the output"
echo "fuzz-short_test: ok"
