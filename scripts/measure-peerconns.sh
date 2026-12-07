#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# measure-peerconns.sh: quiclink's TestPeerConnsMeasure (relayed: link on
# one or P TCP connections, or quiclink on one; direct: quiclink on one or
# P QUIC connections) under netem, Linux only, no root: each loss rate runs in a fresh user and
# network namespace (unshare -rn) whose loopback has MTU 1500 and
# `netem delay RTT/2 loss L%` (every packet crosses lo once, so the round
# trip is RTT). Rows go to OUT/rows.jsonl, a table to OUT/table.md.
#
#   PEERCONNS_RTT (50ms) PEERCONNS_LOSS ("0 1", percent) PEERCONNS_BYTES (1 GiB per
#   transfer) PEERCONNS_PARALLEL ("1 4") PEERCONNS_CAP (60s per row) OUT
set -euo pipefail
cd "$(dirname "$0")/.."
OUT="${OUT:-${TMPDIR:-/tmp}/link-peerconns}"
RTT="${PEERCONNS_RTT:-50ms}"
ms="${RTT%ms}"
[[ "${ms}" =~ ^[0-9]+$ ]] || { echo "measure-peerconns: PEERCONNS_RTT ${RTT}: want <n>ms, e.g. 50ms" >&2; exit 2; }
command -v unshare >/dev/null && command -v tc >/dev/null || PATH="${PATH}:/sbin:/usr/sbin"
for c in unshare tc ip; do
    command -v "${c}" >/dev/null || { echo "measure-peerconns: no ${c} (it needs Linux with iproute2 and util-linux)" >&2; exit 2; }
done
mkdir -p "${OUT}"
: >"${OUT}/rows.jsonl"
(cd peerlink/quiclink && GOWORK=off go test -c -o "${OUT}/quiclink.test" .)
export PEERCONNS_MEASURE=1 PEERCONNS_OUT="${OUT}/rows.jsonl"
for loss in ${PEERCONNS_LOSS:-0 1}; do
    export PEERCONNS_NETEM="rtt ${RTT} loss ${loss}%"
    echo "measure-peerconns: ${PEERCONNS_NETEM}"
    unshare -rn sh -c 'ip link set lo mtu 1500 up &&
        tc qdisc add dev lo root netem delay "$1"ms loss "$2"% limit 200000 &&
        exec "$3" -test.run "^TestPeerConnsMeasure$" -test.v -test.timeout 2h' sh "$((ms / 2))" "${loss}" "${OUT}/quiclink.test" |
        grep -E '^(--- |ok|FAIL|panic)|peerconns_test' || true
done
python3 - "${OUT}/rows.jsonl" >"${OUT}/table.md" <<'PY'
import json, sys
rows = [json.loads(l) for l in open(sys.argv[1]) if l.strip()]
print("| netem | row | parallel | MB/s | complete |\n|---|---|---|---|---|")
for r in rows:
    print(f"| {r['netem']} | {r['row']} | {r['parallel']} | {r['MBps']:.1f} | {'yes' if r['complete'] else 'cap %.0fs' % r['seconds']} |")
PY
cat "${OUT}/table.md"
echo "measure-peerconns: ${OUT}/rows.jsonl, ${OUT}/table.md"
