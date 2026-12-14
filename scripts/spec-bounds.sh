#!/bin/sh
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

# spec-bounds.sh [check|write]: the "TLC bounds" table of spec/README.md,
# one row per TLC configuration (spec/*.cfg, spec/*/*.cfg) with the
# constants it is checked at (Mutant = "none" left out). TLC explores every
# state at those bounds only: a pass is no proof for larger ones.
#   check (make spec)  every row names an existing configuration and its
#                      constants as the file has them; a configuration with
#                      no row is named (write adds it), not an error, so
#                      branches that add configurations merge cleanly.
#   write              rewrite the table from the configurations.
# The same file in relay-core and link.
set -eu
cd "$(dirname "$0")/.."
readme=spec/README.md
begin='<!-- spec-bounds: begin (scripts/spec-bounds.sh write) -->'
end='<!-- spec-bounds: end -->'

# row CFG: "| `CFG` | constants |".
row() {
	awk -v f="$1" '
		/^[ \t]*\\\*/ { next }
		{ sub(/[ \t]*\\\*.*$/, "") }
		/^(CONSTANT|CONSTANTS)([ \t]|$)/ { on = 1; sub(/^CONSTANTS?[ \t]*/, ""); }
		/^(SPECIFICATION|INIT|NEXT|INVARIANT|INVARIANTS|PROPERTY|PROPERTIES|SYMMETRY|CONSTRAINT|CONSTRAINTS|ACTION_CONSTRAINT|ACTION_CONSTRAINTS|VIEW|CHECK_DEADLOCK|ALIAS|POSTCONDITION)([ \t]|$)/ { on = 0 }
		on {
			gsub(/^[ \t]+|[ \t]+$/, "")
			if ($0 == "" || $0 ~ /^Mutant[ \t]*=[ \t]*"none"$/) next
			gsub(/\|/, "\\|")
			out = out (out == "" ? "" : ", ") $0
		}
		END { printf "| `%s` | %s |\n", f, (out == "" ? "(none)" : out) }
	' "spec/$1"
}

cfgs() { (cd spec && ls *.cfg */*.cfg 2>/dev/null | grep -v '^testdata/' | LC_ALL=C sort); }

table() {
	echo '| configuration | bounds (CONSTANTS) |'
	echo '|---|---|'
	for c in $(cfgs); do row "$c"; done
}

case ${1:-check} in
write)
	t=$(mktemp "${TMPDIR:-/tmp}/bounds.XXXXXX")
	table >"$t"
	awk -v b="$begin" -v e="$end" -v t="$t" '
		$0 == b { print; while ((getline l < t) > 0) print l; skip = 1; next }
		$0 == e { skip = 0 }
		!skip { print }
	' "$readme" >"$t.new"
	grep -qxF "$begin" "$readme" || { rm -f "$t" "$t.new"; echo "spec-bounds: $readme has no line $begin" >&2; exit 2; }
	mv "$t.new" "$readme"
	rm -f "$t"
	;;
check)
	have=$(awk -v b="$begin" -v e="$end" '$0 == e { on = 0 } on && /^\| `/ { print } $0 == b { on = 1 }' "$readme")
	[ -n "$have" ] || { echo "spec-bounds: no table between '$begin' and '$end' in $readme; run scripts/spec-bounds.sh write" >&2; exit 1; }
	echo "$have" | while IFS= read -r r; do
		c=$(echo "$r" | sed 's/^| `\([^`]*\)`.*/\1/')
		if [ ! -f "spec/$c" ]; then echo "spec-bounds: row for $c, which is gone; run scripts/spec-bounds.sh write" >&2; exit 1; fi
		[ "$(row "$c")" = "$r" ] || { echo "spec-bounds: $c is checked at $(row "$c" | cut -d'|' -f3), the table says $(echo "$r" | cut -d'|' -f3); run scripts/spec-bounds.sh write" >&2; exit 1; }
	done || exit 1
	for c in $(cfgs); do
		case "$have" in *"| \`$c\` |"*) ;; *) echo "spec-bounds: $c has no row in $readme's TLC bounds table (scripts/spec-bounds.sh write adds it)" ;; esac
	done
	echo "spec-bounds: $(echo "$have" | wc -l | tr -d ' ') rows match their configurations"
	;;
*) echo "usage: spec-bounds.sh [check|write]" >&2; exit 2 ;;
esac
