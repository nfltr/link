#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# fuzz-short.sh: every Go fuzz target (every decoder), FUZZTIME each
# (default 10s; make fuzz-long: 30m each). FUZZPARALLEL caps the workers
# per target (default: GOMAXPROCS). A crasher fails the run and go writes
# it to <package>/testdata/fuzz/<Target>/; commit it with the fix as a
# regression seed (it then runs in every plain `go test`). FUZZING.md
# records the long runs. SHARD=i/n (1 <= i <= n) runs only every n-th
# target from the i-th (a long run split across CI jobs: SHARD=1/5 ...
# SHARD=5/5 together run every target once); the list check runs either way.
set -uo pipefail
cd "$(dirname "$0")/.."
TARGETS=(
	". FuzzRecv"
	". FuzzSendRecvRoundTrip"
	". FuzzParseLiveness"
	". FuzzServerHello"
	". FuzzClientReply"
	". FuzzRecvV2"
	". FuzzMuxServeV2"
	". FuzzParseWindow"
	". FuzzForward"
	". FuzzSessionAPI"
	"peerlink/quiclink FuzzPreamble"
	"peerlink/quiclink FuzzAnswer"
	"peerlink/quiclink FuzzPeerStreams"
	"peerlink/quiclink FuzzSimBlackout"
	"pathswitch FuzzReadFrame"
	"pathswitch FuzzPeer"
	"pathswitch FuzzPathswitch"
)
# Every fuzz target of the repository, by directory, is in TARGETS and
# nothing else is: go test -fuzz passes on a name that matches nothing.
want=$(grep -rHoE '^func Fuzz[A-Za-z0-9_]+' --include='*_test.go' . |
	sed -E 's|^\./||; s|/[^/]*:func | |; s|^[^/ ]*:func |. |' | LC_ALL=C sort)
have=$(printf '%s\n' "${TARGETS[@]}" | LC_ALL=C sort)
if [ "$want" != "$have" ]; then
	echo "fuzz-short: TARGETS differs from the repository's fuzz targets:" >&2
	diff <(echo "$have") <(echo "$want") >&2
	exit 1
fi
shard_i=1 shard_n=1
if [ -n "${SHARD:-}" ]; then
	if ! [[ "$SHARD" =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]] || [ "${BASH_REMATCH[1]}" -gt "${BASH_REMATCH[2]}" ]; then
		echo "fuzz-short: SHARD='$SHARD': i/n with 1 <= i <= n (e.g. make fuzz-long SHARD=1/5); fix it and run again" >&2
		exit 2
	fi
	shard_i=${BASH_REMATCH[1]} shard_n=${BASH_REMATCH[2]}
fi
failed=0 k=0
for t in "${TARGETS[@]}"; do
	k=$((k + 1))
	[ $(((k - shard_i) % shard_n)) -eq 0 ] || continue
	read -r dir name <<<"$t"
	echo "── ${dir} ${name} (${FUZZTIME:-10s})"
	start=$(date +%s)
	(cd "${dir}" && GOWORK=off go test -run '^$' -fuzz "^${name}\$" -fuzztime "${FUZZTIME:-10s}" \
		-fuzzminimizetime 100x ${FUZZPARALLEL:+-parallel "${FUZZPARALLEL}"} .) || {
		failed=1
		# A crasher in the log, so a CI run's log alone is enough to commit
		# it as a regression seed (go writes it into the run's checkout).
		git ls-files --others --exclude-standard -- "${dir}/testdata/fuzz/${name}" | while read -r f; do
			echo "── crasher ${f} (commit it as a regression seed):"
			cat "${f}"
		done
	}
	echo "── ${dir} ${name}: $(($(date +%s) - start))s"
done
exit "${failed}"
