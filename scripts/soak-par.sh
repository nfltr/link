#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# soak-par.sh PAR HOURS OUT: PAR soaks (make soak) of HOURS each at once,
# each with a random seed of its own, summaries and logs in OUT. Prints
# each summary as one "soak-result: " line (what scripts/soak-record.sh
# keeps from a CI log) and exits 1 when any run failed, naming its seed
# and the command that replays it.
set -uo pipefail
par=${1:?usage: soak-par.sh PAR HOURS OUT} hours=${2:?HOURS} out=${3:?OUT}
mkdir -p "$out" || exit 1
(cd "$(dirname "$0")/../soak" && GOWORK=off go test -c -o "$out/soak.test" .) || exit 1
pids=()
for i in $(seq 1 "$par"); do
	(cd "$out" && SOAKTIME=${hours}h SOAKOUT="$out/soak-$i.json" exec ./soak.test -test.run '^TestSoak$' -test.timeout 0 -test.v >"$out/soak-$i.log" 2>&1) &
	pids+=($!)
done
rc=0
for i in $(seq 1 "$par"); do
	wait "${pids[$((i - 1))]}" || rc=1
done
for i in $(seq 1 "$par"); do
	j="$out/soak-$i.json"
	if [ ! -s "$j" ]; then
		echo "soak-par: run $i wrote no summary; its log's end:"
		tail -n 20 "$out/soak-$i.log"
		rc=1
		continue
	fi
	echo "soak-result: $(tr -d '\n' <"$j")"
	if ! grep -q '"pass": true' "$j"; then
		seed=$(sed -n 's/^  "seed": \([0-9]*\),$/\1/p' "$j")
		echo "soak-par: run $i (seed $seed) FAILED:"
		grep -E '^\s+soak_test.go:[0-9]+: ' "$out/soak-$i.log" | tail -n 12
		if [ -s "$out/soak-$i-silent.txt" ]; then # a peer silent's diagnostics (soak/diag_test.go)
			echo "soak-par: run $i diagnostics ($out/soak-$i-silent.txt):"
			cat "$out/soak-$i-silent.txt"
		fi
		echo "soak-par: replay: make soak SEED=$seed HOURS=$hours (EPOCH=<n> for epoch n alone: its plan is in the summary)"
	fi
done
exit $rc
