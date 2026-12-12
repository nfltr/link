#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# data-load.sh: the data path's gate on a starved machine (make ci's race
# job, its last step; the same gate as relay-core's carrier-load, lead
# 2026-12-12: a data-path change does not land without it). When the
# commits since origin/main change a data-path file (DATA_PATHS: the
# session's own Go files, peerlink, pathswitch, quiclink, their go.mod),
# on Linux:
#   1. the session (.), peerlink, pathswitch and quiclink's tests under
#      test-under-load (GOMAXPROCS 2 beside an uncached build of std, at
#      nice 19): a fixed wait that a starved machine misses fails here;
#   2. pathswitch's tests under -race DATA_RACE_COUNT (2) times more than
#      check-pathswitch's one (stress-race).
# Else it says why it skipped: no such change, or not Linux
# (DATA_LOAD=1 runs it anywhere, DATA_LOAD=0 never).
set -euo pipefail
cd "$(dirname "$0")/.."

DATA_PATHS='^[a-z0-9_]+\.go$|^(peerlink|pathswitch)/.*\.go$|^(pathswitch/|peerlink/quiclink/)?go\.(mod|sum)$'

mode=${DATA_LOAD:-auto}
if [ "$mode" = 0 ]; then
	echo "data-load: skipped (DATA_LOAD=0)"
	exit 0
fi
if [ "$mode" != 1 ]; then
	if [ "$(uname -s)" != Linux ]; then
		echo "data-load: skipped on $(uname -s): the gate runs on Linux (DATA_LOAD=1 runs it here)"
		exit 0
	fi
	git rev-parse -q --verify origin/main >/dev/null 2>&1 ||
		git fetch -q --filter=blob:none --depth=200 origin main:refs/remotes/origin/main 2>/dev/null || true
	if base=$(git merge-base origin/main HEAD 2>/dev/null); then
		changed=$(git diff --name-only "$base" HEAD | grep -E "$DATA_PATHS" | grep -v '_test\.go$' || true)
		if [ -z "$changed" ]; then
			echo "data-load: skipped: no data-path file changed since origin/main ($DATA_PATHS, tests aside)"
			exit 0
		fi
		echo "data-load: data-path files changed since origin/main:"
		printf '  %s\n' $changed
	else
		echo "data-load: no common history with origin/main here: running"
	fi
fi
start=$(date +%s)
export LOAD_TIMEOUT=${LOAD_TIMEOUT:-25m} GOWORK=off
echo "data-load: 1/2 the data path's tests under load (scripts/test-under-load.sh)"
./scripts/test-under-load.sh 1 . ./peerlink/
./scripts/test-under-load.sh 1 -C pathswitch ./...
./scripts/test-under-load.sh 1 -C peerlink/quiclink ./...
echo "data-load: 2/2 pathswitch's tests under -race, ${DATA_RACE_COUNT:-2} times"
(cd pathswitch && go test -race -count="${DATA_RACE_COUNT:-2}" -timeout 20m ./...)
echo "data-load: green in $(($(date +%s) - start)) s"
