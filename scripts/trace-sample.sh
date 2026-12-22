#!/bin/sh
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# trace-sample.sh N SEED <CHECKS: make spec-traces-ci's pick of the trace
# checks spec.sh traces listed (CHECKS: label, file, output, checker and
# argument, tab-separated, one check a line).
#
# Checks of one checker and argument are a group; identical traces of a
# group (cksum) count once. A trace's steps are the events it holds: each
# "ev" value, with its "t" (a frame's type, a pick's outcome) and its "by"
# (the end that took it) where a line has them; of a live trace its side's
# only; an autowin trace also has its receiving end (c or s, its file
# name's). Of each group the pick is
#   - a cover: traces that between them hold every step any trace of the
#     group holds (the trace with the most steps not yet held, again and
#     again), so every run checks each step the tests took at least once:
#     a recorder broken for one kind of trace, say the direction that
#     carries the data, cannot pass on a lucky pick;
#   - N more of the rest.
# Among equals, and for the rest, SEED decides (spec.sh: the day), so the
# days go round them all.
#
# Output, one picked check a line: group, cksum, lines, then the five
# fields of CHECKS. The last line of stderr counts them:
# "<picked> picked (<cover> to hold every step, <more> more) of <distinct> distinct".
set -eu
n=${1:?usage: trace-sample.sh N SEED <CHECKS}
seed=${2:?usage: trace-sample.sh N SEED <CHECKS}
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
cat >"$t/checks"
[ -s "$t/checks" ] || { echo "0 picked (0 to hold every step, 0 more) of 0 distinct" >&2; exit 0; }
cut -f2 "$t/checks" | sort -u | xargs cksum >"$t/sums"
awk -F'\t' -v sums="$t/sums" '
	FILENAME == sums { split($0, w, " "); sum[w[3]] = w[1] "_" w[2]; next }
	{
		f = $2
		if (!(f in lines)) {
			lines[f] = 0
			while ((getline line <f) > 0) {
				lines[f]++
				if (!match(line, /"ev":"[A-Za-z0-9]*"/)) continue
				s = substr(line, RSTART + 6, RLENGTH - 7)
				if (match(line, /"t":"[A-Za-z0-9]*"/)) s = s "/" substr(line, RSTART + 5, RLENGTH - 6)
				if (match(line, /"by":"[A-Za-z0-9]*"/)) s = s "/" substr(line, RSTART + 6, RLENGTH - 7)
				side = match(line, /"side":"[a-z]*"/) ? substr(line, RSTART + 8, RLENGTH - 9) : ""
				if (!((f, "", s) in seen)) { seen[f, "", s] = 1; steps[f, ""] = steps[f, ""] s " " }
				if (side != "" && !((f, side, s) in seen)) { seen[f, side, s] = 1; steps[f, side] = steps[f, side] s " " }
			}
			close(f)
		}
		st = $4 == "live" ? steps[f, $5] : steps[f, ""]
		if ($4 == "awtrace" && f ~ /-[cs]\.ndjson$/) st = st substr(f, length(f) - 8, 2) # -c, -s
		print $4 ":" $5 FS sum[f] FS lines[f] FS $1 FS f FS $3 FS $4 FS $5 FS st
	}' "$t/sums" "$t/checks" | sort -t'	' -k1,1 -k2,2 -u | awk -F'\t' -v n="$n" -v seed="$seed" '
	# gain(i): the steps of item i no picked item holds
	function gain(i,   k, g, w) {
		g = 0
		k = split(steps[i], w, " ")
		while (k > 0) if (!(w[k--] in held)) g++
		return g
	}
	function pick(i,   k, w) {
		print it[i]
		it[i] = ""
		k = split(steps[i], w, " ")
		while (k > 0) held[w[k--]] = 1
	}
	function flush(   i, j, m, s, step, best, g) {
		s = seed % items
		for (;;) { # the cover; among equals the first from the seed on
			best = 0
			for (j = 0; j < items; j++) {
				i = (s + j) % items + 1
				if (it[i] != "" && (g = gain(i)) > best) { best = g; m = i }
			}
			if (best == 0) break
			pick(m)
			cover++
		}
		m = 0
		for (i = 1; i <= items; i++) if (it[i] != "") rest[++m] = i
		if (m > 0 && n > 0) { # n of the rest, evenly apart
			s = seed % m
			step = int((m + n - 1) / n)
			for (i = 0; i < n && i < m; i++) {
				j = rest[(s + i * step) % m + 1]
				if (it[j] != "") { pick(j); more++ }
			}
		}
		split("", held); split("", rest)
		items = 0
	}
	$1 != group { if (NR > 1) flush(); group = $1 }
	{
		it[++items] = $1 FS $2 FS $3 FS $4 FS $5 FS $6 FS $7 FS $8
		steps[items] = $9
	}
	END {
		if (NR > 0) flush()
		print cover + more " picked (" cover + 0 " to hold every step, " more + 0 " more) of " NR " distinct" >"/dev/stderr"
	}'
