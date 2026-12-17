#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# impact_test.sh: scripts/impact.sh's selection against a fixture repository
# (module ex.test/m: a; c imports a; d's test imports a; b alone; a nested
# module sub). Run by make test-impact (in check-fast).
set -euo pipefail
impact="$(cd "$(dirname "$0")" && pwd)/impact.sh"
w="$(mktemp -d)"
trap 'rm -rf "$w"' EXIT
fail=0
cd "$w"
export GOFLAGS=-mod=mod GOWORK=off GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
git init -q . && git config user.email t@example.com && git config user.name t
printf 'module ex.test/m\n\ngo 1.21\n' >go.mod
mkdir -p a b c d sub/s docs a/testdata
echo 'package a; func A() int { return 1 }' >a/a.go
echo 'x' >a/testdata/in.txt
echo 'package b; func B() int { return 2 }' >b/b.go
printf 'package b\nimport "testing"\nfunc TestB(t *testing.T) {}\n' >b/b_test.go
echo 'package c; import "ex.test/m/a"; func C() int { return a.A() }' >c/c.go
echo 'package d; func D() {}' >d/d.go
printf 'package d_test\nimport ("testing"; "ex.test/m/a")\nfunc TestD(t *testing.T) { _ = a.A() }\n' >d/d_test.go
printf 'module ex.test/sub\n\ngo 1.21\n' >sub/go.mod
echo 'package s; func S() {}' >sub/s/s.go
echo '# doc' >docs/x.md
echo 'all:' >Makefile
git add -A && git commit -qm base
base=$(git rev-parse HEAD)

# check NAME MODE WANT: impact.sh MODE's output equals WANT (lines).
check() {
	local got
	got=$("$impact" "$2" "$base" 2>&1 | sort) || true
	if [ "$got" = "$(printf '%b' "$3" | sort)" ]; then echo "ok   $1"; else
		echo "FAIL $1: want:"; printf '%b\n' "$3"; echo "got:"; echo "$got"; fail=1
	fi
	git reset -q --hard "$base" && git clean -qfd
}
T='\t'
echo 'package a; func A() int { return 3 }' >a/a.go
check "a change selects a, its importer c and d (test import), not b" select ".${T}ex.test/m/a\n.${T}ex.test/m/c\n.${T}ex.test/m/d"
echo 'package b; func B() int { return 4 }' >b/b.go
check "b alone selects b" select ".${T}ex.test/m/b"
printf 'module ex.test/m\n\ngo 1.22\n' >go.mod
check "go.mod selects all" select full
echo y >a/testdata/in.txt
check "testdata selects all" select full
echo 'all: x' >Makefile
check "a Makefile selects all" select full
echo '# doc 2' >docs/x.md
check "Markdown outside a package selects nothing" select ""
echo 'package s; func S() { _ = 1 }' >sub/s/s.go
check "a nested module's change selects only it" select "sub${T}ex.test/sub/s"
echo 'package c; func New() {}' >c/new.go
check "an untracked file counts" select ".${T}ex.test/m/c"
printf 'package b\nimport "testing"\nfunc TestB(t *testing.T) { t.Log(1) }\nfunc TestNew(t *testing.T) {}\n' >b/b_test.go
check "changed and new tests are named" tests ".${T}ex.test/m/b${T}TestB\n.${T}ex.test/m/b${T}TestNew"
printf 'package c\nimport "testing"\nfunc TestC(t *testing.T) {}\n' >c/c_test.go
check "a new test file's tests are named" tests ".${T}ex.test/m/c${T}TestC"
if "$impact" select no-such-ref >/dev/null 2>&1; then echo "FAIL a bad BASE is refused"; fail=1; else echo "ok   a bad BASE is refused"; fi
# run: go test of the selection and the stress of the changed test.
printf 'package b\nimport "testing"\nfunc TestB(t *testing.T) { t.Log(1) }\n' >b/b_test.go
out=$(IMPACT_TEST="go test" COUNT=2 "$impact" run "$base" 2>&1) || { echo "FAIL run: $out"; fail=1; }
case $out in *"go test ex.test/m/b"*"-count=2 -run '^(TestB)\$' ex.test/m/b"*green*) echo "ok   run tests the selection, then stresses the changed test" ;;
*) echo "FAIL run: $out"; fail=1 ;; esac
exit $fail
