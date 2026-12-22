#!/bin/sh
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# trace-sample_test.sh: scripts/trace-sample.sh's pick (make spec-traces-ci
# runs it first), on traces written here.
# - Whatever the seed, the pick of a group holds every step any of its
#   traces holds: the one trace with a step of its own is always picked
#   (a stream's four window traces, of which only one carries the data
#   and its window updates: two of four picked by the day once passed a
#   broken data trace).
# - Both receiving ends of a stream's window traces are picked.
# - N more of the rest are picked, and the seeds go round them all.
# - Identical traces count once; a live trace's steps are its side's.
set -eu
cd "$(dirname "$0")/.."
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
fail() { echo "trace-sample_test: $*" >&2; exit 1; }
chk() { printf '%s\t%s\t%s\t%s\t%s\n' "$1" "$2" "$2" "$3" "${4:--}"; }
picked() { cut -f5 "$t/out" | sed 's|.*/||' | sort | tr '\n' ' '; }

# A stream's window traces: the data toward the client, three short ones.
{
	echo '{"ev":"Up","max":1048576,"n":131072}'
	i=0
	while [ $i -lt 40 ]; do
		i=$((i + 1))
		printf '{"ev":"Send","n":%s}\n{"ev":"Data","n":%s}\n{"ev":"Read","n":1000}\n' $((i * 1000)) $((i * 1000))
	done
	echo '{"ev":"Update","n":171072}'
	echo '{"ev":"Hear","n":171072}'
} >"$t/id-1-c.ndjson"
for f in 1-s:10 2-s:20 3-c:30; do
	printf '{"ev":"Up","max":1048576,"n":131072}\n{"ev":"Send","n":%s}\n{"ev":"Data","n":%s}\n' "${f#*:}" "${f#*:}" >"$t/id-${f%:*}.ndjson"
done
for f in "$t"/id-*.ndjson; do chk "autowin $(basename "$f")" "$f" awtrace; done >"$t/aw"
seed=0
while [ $seed -lt 12 ]; do
	scripts/trace-sample.sh 2 $seed <"$t/aw" >"$t/out" 2>"$t/err"
	[ "$(picked)" = "id-1-c.ndjson id-1-s.ndjson id-2-s.ndjson id-3-c.ndjson " ] || fail "seed $seed: window traces picked: $(picked), want all four"
	scripts/trace-sample.sh 0 $seed <"$t/aw" >"$t/out" 2>"$t/err"
	case $(picked) in
	"id-1-c.ndjson id-1-s.ndjson " | "id-1-c.ndjson id-2-s.ndjson ") ;;
	*) fail "seed $seed, no more than the cover: picked $(picked), want the data trace and one toward the server" ;;
	esac
	seed=$((seed + 1))
done
grep -q '^2 picked (2 to hold every step, 0 more) of 4 distinct$' "$t/err" || fail "the count: $(cat "$t/err")"

# Twelve traces of one checker: ten of the same steps, one with a step of
# its own (Reset), one with a frame type of its own (Recv goaway); and a
# copy of the first, which counts once.
i=0
while [ $i -lt 10 ]; do
	i=$((i + 1))
	printf '{"ev":"Up"}\n{"ev":"Recv","t":"data","n":%s}\n' $i >"$t/same$i.ndjson"
done
cp "$t/same1.ndjson" "$t/copy.ndjson"
printf '{"ev":"Up"}\n{"ev":"Recv","t":"data","n":11}\n{"ev":"Reset"}\n' >"$t/reset.ndjson"
printf '{"ev":"Up"}\n{"t":"goaway","ev":"Recv"}\n' >"$t/goaway.ndjson"
for f in "$t"/same*.ndjson "$t/copy.ndjson" "$t/reset.ndjson" "$t/goaway.ndjson"; do chk "trace $(basename "$f")" "$f" trace; done >"$t/tr"
: >"$t/seen"
seed=0
while [ $seed -lt 30 ]; do
	scripts/trace-sample.sh 2 $seed <"$t/tr" >"$t/out" 2>"$t/err"
	grep -q '^4 picked (2 to hold every step, 2 more) of 12 distinct$' "$t/err" || fail "seed $seed: the count: $(cat "$t/err"), want 4 picked (2, 2) of 12"
	for want in reset.ndjson goaway.ndjson; do
		case " $(picked)" in *" $want "*) ;; *) fail "seed $seed: $want, the only trace with its step, not picked: $(picked)" ;; esac
	done
	[ "$(cut -f1 "$t/out" | sort -u)" = trace:- ] || fail "group: $(cut -f1 "$t/out" | sort -u)"
	picked | tr ' ' '\n' >>"$t/seen"
	seed=$((seed + 1))
done
[ "$(sort -u "$t/seen" | grep -c 'same\|copy')" = 10 ] || fail "30 seeds picked $(sort -u "$t/seen" | grep -c 'same\|copy') of the 10 like traces, want each once at least"

# A live trace is checked a side at a time: only its side's steps count.
printf '{"ev":"Up","side":"d"}\n{"ev":"Up","side":"l"}\n{"ev":"Dead","side":"l"}\n' >"$t/a.ndjson.live"
for i in 1 2 3 4; do printf '{"ev":"Up","side":"d","n":%s}\n{"ev":"Up","side":"l"}\n' $i >"$t/b$i.ndjson.live"; done
for f in "$t"/*.ndjson.live; do chk "live $(basename "$f") d" "$f" live d; chk "live $(basename "$f") l" "$f" live l; done >"$t/lv"
scripts/trace-sample.sh 0 0 <"$t/lv" >"$t/out" 2>"$t/err"
[ "$(cut -f1 "$t/out" | sort | uniq -c | tr -s ' \n' ' ')" = " 1 live:d 1 live:l " ] || fail "live: $(cut -f1,5 "$t/out")"
[ "$(awk -F'\t' '$1 == "live:l" { print $5 }' "$t/out")" = "$t/a.ndjson.live" ] || fail "live l: the trace with Dead on side l not picked"
echo "trace-sample_test: ok"
