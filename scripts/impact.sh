#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# impact.sh: what `make ci-impact BASE=<ref>` tests (the same file in every
# nfltr Go repository). An iteration ticket only: a land/*
# head still needs its full make ci.
#
#   scripts/impact.sh select BASE   "full", or one line per package to test:
#                                   <module dir><TAB><import path>
#   scripts/impact.sh tests BASE    the Test functions added or changed since BASE:
#                                   <module dir><TAB><import path><TAB><name>
#   scripts/impact.sh run BASE      go test -race of the selection, then the
#                                   changed tests COUNT times (default 20; RUN
#                                   overrides their names)
#
# The change is BASE against the working tree (untracked files included).
# Selection, per changed file:
#   - go.mod, go.sum, vendor/, anything under a testdata/ directory, scripts/,
#     a Makefile, .github/, and any file outside a Go package directory that
#     is not Markdown: full (IMPACT_FULL);
#   - Markdown outside a package directory: nothing (check-fast's source
#     tests read it);
#   - any other file in a Go package directory (an embedded file too): that
#     package and every package of its module whose code or tests import it,
#     directly or not (go list -deps -test);
#   - a .go file in a directory that is no package here: full.
# Environment: IMPACT_TEST (default "go test -race"), IMPACT_FULL (default
# IMPACT_TEST ./... in each module), COUNT, RUN.
set -euo pipefail

die() { echo "impact: $*" >&2; exit 2; }
[ $# -eq 2 ] || die "usage: $0 select|tests|run BASE (e.g. BASE=origin/main)"
mode=$1 base=$2
root="$(git rev-parse --show-toplevel)" || die "not in a git checkout"
cd "$root"
git rev-parse -q --verify "$base^{commit}" >/dev/null || die "BASE '$base' is no commit here: git fetch, or give a sha (make ci-impact BASE=<sha>)"
test_cmd=${IMPACT_TEST:-go test -race}

# modules: every go.mod dir, deepest first ("." for the root).
modules() {
	git ls-files --cached --others --exclude-standard -- 'go.mod' '*/go.mod' |
		grep -v -e '^vendor/' -e '/vendor/' -e '/testdata/' -e '^testdata/' |
		sed -e 's#/\{0,1\}go.mod$##' -e 's#^$#.#' | awk '{ print gsub("/", "/") "\t" $0 }' | sort -rn | cut -f2
}
# module_of FILE: the deepest module directory holding FILE.
module_of() {
	local m
	while read -r m; do
		case $m in .) echo . && return ;; esac
		case $1 in "$m"/*) echo "$m" && return ;; esac
	done <"$tmp/mods"
	echo .
}
changed() {
	{ git diff --name-only --no-renames "$base" -- . && git ls-files --others --exclude-standard; } | sort -u
}

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
modules >"$tmp/mods"
changed >"$tmp/changed"

# pkgdirs MOD: "<dir relative to repo><TAB><import path>" for MOD's packages.
pkgdirs() {
	local mp ip r
	mp=$(cd "$1" && go list -m -f '{{.Path}}')
	(cd "$1" && go list -e -f '{{.ImportPath}}' ./...) | while read -r ip; do
		r=${ip#"$mp"}
		r=${r#/}
		if [ "$1" = . ]; then printf '%s\t%s\n' "${r:-.}" "$ip"; else printf '%s\t%s\n' "$1${r:+/$r}" "$ip"; fi
	done
}

# select_pkgs: writes $tmp/sel (module<TAB>pkg), or prints full and returns 1.
select_pkgs() {
	local f m d p rel
	: >"$tmp/seeds"
	while read -r f; do
		[ -n "$f" ] || continue
		case /$f in
		*/go.mod | */go.sum | */vendor/* | */testdata/* | /scripts/* | */Makefile | */GNUmakefile | /.github/*) return 1 ;;
		esac
		m=$(module_of "$f")
		[ -f "$tmp/pk.$(echo "$m" | tr / _)" ] || pkgdirs "$m" >"$tmp/pk.$(echo "$m" | tr / _)"
		d=$(dirname "$f")
		p=$(awk -F'\t' -v d="$d" '$1 == d { print $2; exit }' "$tmp/pk.$(echo "$m" | tr / _)")
		if [ -n "$p" ]; then
			printf '%s\t%s\n' "$m" "$p" >>"$tmp/seeds"
		else
			case $f in *.md) ;; *) return 1 ;; esac
		fi
	done <"$tmp/changed"
	: >"$tmp/sel"
	for m in $(cut -f1 "$tmp/seeds" | sort -u); do
		grep -F "$(printf '%s\t' "$m")" "$tmp/seeds" | awk -F'\t' -v m="$m" '$1 == m { print $2 }' | sort -u >"$tmp/s"
		# Each package (its test variants folded in) with its deps, test imports included.
		(cd "$m" && go list -e -test -f '{{if .ForTest}}{{.ForTest}}{{else}}{{.ImportPath}}{{end}}|{{join .Deps "|"}}' ./...) |
			awk -F'|' -v m="$m" 'NR == FNR { seed[$0] = 1; next }
				$1 ~ /\.test$/ { next }
				{ p = $1; sub(/ \[.*/, "", p); if (p in seed) { hit[p] = 1; next }
				  for (i = 2; i <= NF; i++) { d = $i; sub(/ \[.*/, "", d); if (d in seed) { hit[p] = 1; break } } }
				END { for (p in hit) print m "\t" p }' "$tmp/s" - >>"$tmp/sel"
	done
	sort -u -o "$tmp/sel" "$tmp/sel"
}

# changed_tests: module<TAB>pkg<TAB>Test name, from the _test.go hunks.
changed_tests() {
	local f m p
	while read -r f; do
		case $f in *_test.go) ;; *) continue ;; esac
		[ -f "$f" ] || continue
		m=$(module_of "$f")
		p=$(cd "$(dirname "$f")" && go list -e -f '{{.ImportPath}}' . 2>/dev/null) || continue
		if git cat-file -e "$base:$f" 2>/dev/null; then
			git diff -U0 --no-renames "$base" -- "$f"
		else
			sed 's/^/+/' "$f"
		fi | sed -n -e 's/^+func \(Test[A-Za-z0-9_]*\)(.*/\1/p' -e 's/^@@.*@@ func \(Test[A-Za-z0-9_]*\)(.*/\1/p' |
			sort -u | while read -r t; do printf '%s\t%s\t%s\n' "$m" "$p" "$t"; done
	done <"$tmp/changed"
}

case $mode in
select)
	if select_pkgs; then cat "$tmp/sel"; else echo full; fi ;;
tests)
	changed_tests ;;
run)
	if select_pkgs; then
		if [ ! -s "$tmp/sel" ]; then
			echo "ci-impact: no Go package changed since $base (check-fast covered the rest)"
		else
			for m in $(cut -f1 "$tmp/sel" | sort -u); do
				# shellcheck disable=SC2046 # import paths: no spaces
				set -- $(awk -F'\t' -v m="$m" '$1 == m { print $2 }' "$tmp/sel")
				echo "ci-impact: ($m) $test_cmd $*"
				(cd "$m" && $test_cmd "$@")
			done
		fi
	elif [ -n "${IMPACT_FULL:-}" ]; then
		echo "ci-impact: a change since $base selects every package: $IMPACT_FULL"
		sh -c "$IMPACT_FULL"
	else
		while read -r m; do
			echo "ci-impact: a change since $base selects every package: ($m) $test_cmd ./..."
			(cd "$m" && $test_cmd ./...)
		done <"$tmp/mods"
	fi
	# Stress: the changed tests (RUN: that pattern instead) in their packages
	# (with RUN and no changed test: the selection's, or all).
	changed_tests >"$tmp/tests"
	if [ -s "$tmp/tests" ]; then cut -f1,2 "$tmp/tests" | sort -u >"$tmp/spk"
	elif [ -n "${RUN:-}" ]; then { [ -s "$tmp/sel" ] && cat "$tmp/sel" || cut -f1 "$tmp/mods" | sed 's#$#	./...#'; } >"$tmp/spk"
	else : >"$tmp/spk"; fi
	for m in $(cut -f1 "$tmp/spk" | sort -u); do
		run=${RUN:-^($(awk -F'\t' -v m="$m" '$1 == m { print $3 }' "$tmp/tests" | sort -u | paste -sd'|' -))\$}
		# shellcheck disable=SC2046 # import paths: no spaces
		set -- $(awk -F'\t' -v m="$m" '$1 == m { print $2 }' "$tmp/spk")
		echo "ci-impact: stress ($m) $test_cmd -count=${COUNT:-20} -run '$run' $*"
		(cd "$m" && $test_cmd -count="${COUNT:-20}" -run "$run" "$@")
	done
	echo "ci-impact: green since $base (an iteration ticket: the land/* head still needs its make ci)" ;;
*) die "usage: $0 select|tests|run BASE" ;;
esac
