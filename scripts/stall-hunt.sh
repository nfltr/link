#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# stall-hunt.sh: TestPathSwitchUnderLoss (peerlink/quiclink, real UDP on
# the wall clock) on a starved machine, many copies at once, to catch a
# rare stall of the direct path with its qlog.
#
#   scripts/stall-hunt.sh <count> <copies>
#
# Each copy runs the test <count> times (6 cells each) at nice 19 beside
# as many CPU hogs as it has CPUs, also at nice 19, inside this job's
# cgroup (its cpu.max quota throttles them all). Copy i takes, in turn:
# GOMAXPROCS 1 or 2, pinned (taskset, where present) to that many CPUs,
# its UDP sockets' buffers at the system default or HUNT_SOCKBUF
# (default 16384) bytes, and running freely or frozen (SIGSTOP) now and
# then for up to HUNT_FREEZE_MAX (default 2) s, as a background process
# on a loaded macOS is (5-15 s seen there). A read waiting HUNT_STALL (default 6s) fails
# the cell, which logs both ends' state, every goroutine and the cell's
# qlog (QLOG-BEGIN ... QLOG-END: base64 tar.gz of the .sqlog files).
# Prints each copy's failed cells and a count of cells run and failed.
# Exit status: 1 when a cell failed.
set -u
count=${1:?usage: stall-hunt.sh <count> <copies>}
copies=${2:?usage: stall-hunt.sh <count> <copies>}
stall=${HUNT_STALL:-6s}
sockbuf=${HUNT_SOCKBUF:-16384}
freeze_max=${HUNT_FREEZE_MAX:-2}
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
pids=()
cleanup() {
	for p in "${pids[@]}"; do kill -TERM "$p" 2>/dev/null; done
	if [ -f "$work/hogs" ]; then
		while read -r p; do kill -TERM "$p" 2>/dev/null; kill -CONT "$p" 2>/dev/null; done <"$work/hogs"
	fi
	wait 2>/dev/null
	rm -rf "$work"
}
trap cleanup EXIT INT TERM

(cd "$here/../peerlink/quiclink" && GOWORK=off go test -c -o "$work/q.test" .) || exit 2

# cpus: the CPUs this process may run on (its affinity).
cpus=()
if command -v taskset >/dev/null; then
	for r in $(taskset -pc $$ | sed 's/.*: //' | tr ',' ' '); do
		case $r in
		*-*) for ((c = ${r%-*}; c <= ${r#*-}; c++)); do cpus+=("$c"); done ;;
		*) cpus+=("$r") ;;
		esac
	done
fi
echo "stall-hunt: $copies copies x $count runs x 6 cells, stall bound $stall, freezes up to ${freeze_max}s, job CPUs $("$here/jobcpus.sh"), affinity ${cpus[*]:-none (no taskset)}"

for ((i = 0; i < copies; i++)); do
	procs=$((i % 2 + 1))
	buf=0
	[ $((i / 2 % 2)) = 1 ] && buf=$sockbuf
	freeze=$((i / 4 % 2))
	pin=()
	if [ ${#cpus[@]} -gt 0 ]; then
		set_=${cpus[$((2 * i % ${#cpus[@]}))]}
		[ "$procs" = 2 ] && set_=$set_,${cpus[$(((2 * i + 1) % ${#cpus[@]}))]}
		pin=(taskset -c "$set_")
	fi
	(
		hogs=()
		for ((h = 0; h < procs; h++)); do
			"${pin[@]}" nice -n 19 sh -c 'while :; do :; done' &
			hogs+=($!)
			echo $! >>"$work/hogs"
		done
		echo "copy $i: GOMAXPROCS=$procs sockbuf=$buf freeze=$freeze ${pin[*]}"
		LINK_REALCLOCK=1 LINK_PATHLOSS_QLOG=1 LINK_PATHLOSS_STALL=$stall LINK_PATHLOSS_SOCKBUF=$buf GOMAXPROCS=$procs \
			"${pin[@]}" nice -n 19 "$work/q.test" -test.run '^TestPathSwitchUnderLoss$' -test.count="$count" -test.timeout 100m -test.v &
		t=$!
		echo "$t" >>"$work/hogs"
		if [ "$freeze" = 1 ]; then
			# frozen 0.1 s to HUNT_FREEZE_MAX after each 0.5-5 s it ran
			(while kill -0 "$t" 2>/dev/null; do
				r=$((RANDOM % 46 + 5))
				sleep "$((r / 10)).$((r % 10))"
				kill -STOP "$t" 2>/dev/null
				r=$((RANDOM % (freeze_max * 10) + 1))
				sleep "$((r / 10)).$((r % 10))"
				kill -CONT "$t" 2>/dev/null
			done) &
			echo $! >>"$work/hogs"
		fi
		wait "$t"
		echo "copy $i: exit $?"
		kill -TERM "${hogs[@]}" 2>/dev/null
	) >"$work/copy$i.log" 2>&1 &
	pids+=($!)
done
wait "${pids[@]}"
pids=()

ran=0 failed=0
for ((i = 0; i < copies; i++)); do
	l=$work/copy$i.log
	r=$(grep -c '^    --- \(PASS\|FAIL\): TestPathSwitchUnderLoss/' "$l")
	f=$(grep -c '^    --- FAIL: TestPathSwitchUnderLoss/' "$l")
	ran=$((ran + r)) failed=$((failed + f))
	head -n 1 "$l"
	tail -n 1 "$l"
	if [ "$f" -gt 0 ] || ! tail -n 1 "$l" | grep -q 'exit 0'; then
		grep -v -e '^=== RUN' -e '^    --- PASS' -e 'PATHLOSS to=' -e '^--- PASS' "$l"
	fi
done
echo "stall-hunt: the cells of the longest read waits (gap, of it stopped: the process not scheduled):"
cat "$work"/copy*.log | grep 'PATHLOSS to=' | sed 's/.* gap=\([0-9.]*\)/\1 &/' | sort -rn | head -n 10 | cut -d' ' -f2-
echo "stall-hunt: $ran cells, $failed failed"
[ "$failed" = 0 ]
