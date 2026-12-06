#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# soak-record.sh LOG...: keeps each "soak-result: " line of the logs (a CI
# run of make soak-nightly or soak-par) as soak/results/<start>-seed<seed>.json,
# the runs make check-soak counts. Safe to re-run: a run already kept is
# written again unchanged.
set -euo pipefail
dir="$(cd "$(dirname "$0")/.." && pwd)/soak/results"
[ $# -gt 0 ] || { echo "usage: soak-record.sh LOG... (a CI log of make soak-nightly)" >&2; exit 2; }
n=0
for log in "$@"; do
	while IFS= read -r line; do
		json=${line#soak-result: }
		start=$(printf '%s' "$json" | sed -n 's/.*"start": *"\([0-9-]*\)T\([0-9]*\):\([0-9]*\):\([0-9]*\).*/\1-\2\3\4/p')
		seed=$(printf '%s' "$json" | sed -n 's/.*"seed": *\([0-9]*\).*/\1/p')
		[ -n "$start" ] && [ -n "$seed" ] || { echo "soak-record: $log: a soak-result line without start or seed" >&2; exit 1; }
		printf '%s\n' "$json" >"$dir/$start-seed$seed.json"
		n=$((n + 1))
	done < <(grep '^soak-result: ' "$log" || true)
done
echo "soak-record: $n runs kept in soak/results; next: make check-soak"
