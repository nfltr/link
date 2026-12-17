#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# expected-red_test.sh: scripts/expected-red.sh against a fixture module:
# listed+red -> XFAIL; listed+green -> fail; unlisted red -> the test pass
# fails; expired -> fail; reliability name -> refused; a -race report ->
# never listable; a stale entry -> fail; empty -> only an empty list.
# The flaky list (scripts/flaky.txt): red or green -> a FLAKY line, never a
# failure; skipped in the test pass; more than 5, an expiry past or over 7
# days out, a missing test, a -race report, a name on both lists -> fail;
# empty refuses it.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
d="$(mktemp -d)"
trap 'rm -rf "$d"' EXIT
mkdir -p "$d/scripts" "$d/sub"
cp "$here/expected-red.sh" "$d/scripts/"
printf 'module xf\n\ngo 1.22\n' >"$d/go.mod"
cat >"$d/x_test.go" <<'G'
package xf

import "testing"

func TestRed(t *testing.T)   { t.Fatal("red") }
func TestGreen(t *testing.T) {}
func TestRace(t *testing.T) {
	n, done := 0, make(chan bool)
	go func() { n++; done <- true }()
	n++
	<-done
	_ = n
}
func TestAnonGate(t *testing.T) { t.Fatal("red") }
G
printf 'package sub\n\nimport "testing"\n\nfunc TestOther(t *testing.T) { t.Fatal("red") }\n' >"$d/sub/s_test.go"
x="$d/scripts/expected-red.sh"
fails=0
list() { printf '%s\n' "$@" >"$d/scripts/expected-red.txt"; }
expect() { # expect <what> <want rc> <got rc> <output> [grep pattern]
	if [ "$2" != "$3" ] || { [ -n "${5:-}" ] && ! grep -q -- "$5" <<<"$4"; }; then
		printf 'expected-red_test: FAIL %s: rc %s (want %s)\n%s\n' "$1" "$3" "$2" "$4"
		fails=1
	else
		echo "expected-red_test: ok $1"
	fi
}
run() { out="$(XFAIL_ROOT="$d" XFAIL_TODAY=2026-12-17 "$x" "$@" 2>&1)"; rc=$?; }
ok='owner1 2026-12-17 2026-12-19 the fix lands'

list ". TestRed $ok"
run check
expect "listed+red passes with XFAIL" 0 "$rc" "$out" '^XFAIL \. TestRed: red as expected'
run empty
expect "empty refuses a listed test" 1 "$rc" "$out" 'a round or tag needs it empty'
flags="$(XFAIL_ROOT="$d" "$x" goflags)"
out="$(cd "$d" && GOFLAGS="$flags" go test -count=1 -run 'TestRed|TestGreen' ./... 2>&1)"
expect "the test pass skips a listed red" 0 "$?" "$out"

list ". TestGreen $ok"
run check
expect "listed+green fails" 1 "$rc" "$out" 'passes: remove it from scripts/expected-red.txt'

list ". TestRed $ok"
out="$(cd "$d" && GOFLAGS="$(XFAIL_ROOT="$d" "$x" goflags)" go test -count=1 -run 'TestRed|TestOther' ./... 2>&1)"
expect "an unlisted red fails the test pass" 1 "$?" "$out" '--- FAIL: TestOther'

list ". TestRed owner1 2026-12-01 2026-12-16 the fix lands"
run check
expect "past its limit fails" 1 "$rc" "$out" 'past its limit 2026-12-16'

list ". TestAnonGate $ok"
run lint
expect "a reliability gate is refused" 1 "$rc" "$out" 'is a reliability gate'

list ". TestRace $ok"
run check -race
expect "a -race report is never listable" 1 "$rc" "$out" 'a -race report is never an expected red'

list ". TestGone $ok"
run check
expect "a stale entry fails" 1 "$rc" "$out" 'defined in \[\], listed in \.'

list "sub TestRed $ok"
run lint
expect "the wrong package dir fails" 1 "$rc" "$out" 'defined in \[.\], listed in sub'

list ". TestRed owner1 2026-12-17"
run lint
expect "a short line fails" 1 "$rc" "$out" 'fewer than 6 fields'

list "# only a comment" ""
run empty
expect "empty passes an empty list" 0 "$rc" "$out"
run check
expect "check passes an empty list" 0 "$rc" "$out" 'expected-red: ok, 0 listed'
[ -z "$(XFAIL_ROOT="$d" "$x" goflags)" ]
expect "no skip for an empty list" 0 "$?" ""

flaky() { printf '%s\n' "$@" >"$d/scripts/flaky.txt"; }
fk='LANEX 2026-12-20 red one run in ten'
list "# none"
flaky ". TestRed $fk" ". TestGreen $fk"
run check
expect "a flaky red is not a failure" 0 "$rc" "$out" '^FLAKY fail \. TestRed (owner LANEX, expiry 2026-12-20)'
expect "a flaky green is recorded" 0 "$rc" "$out" '^FLAKY pass \. TestGreen'
out="$(cd "$d" && GOFLAGS="$(XFAIL_ROOT="$d" "$x" goflags)" go test -count=1 -run 'TestRed|TestGreen' . 2>&1)"
expect "the test pass skips a flaky test" 0 "$?" "$out"
run empty
expect "empty refuses a flaky test" 1 "$rc" "$out" 'still on .*flaky.txt: a round or tag needs it empty'
flaky ". TestRed LANEX 2026-12-16 red"
run lint
expect "an expired flaky entry fails" 1 "$rc" "$out" 'expired 2026-12-16 (owner LANEX)'
flaky ". TestRed LANEX 2026-12-25 red"
run lint
expect "an expiry over 7 days out fails" 1 "$rc" "$out" 'more than 7 days out: set it to 2026-12-24 at most'
flaky ". TestRed LANEX 2026-12-24 red"
run lint
expect "an expiry 7 days out passes" 0 "$rc" "$out"
flaky ". TestGone $fk"
run lint
expect "a flaky entry naming no test fails" 1 "$rc" "$out" 'defined in \[\], listed in \.: name the one package'
flaky ". TestRace $fk"
run check -race
expect "a -race report fails a flaky test" 1 "$rc" "$out" 'a -race report is always real'
flaky ". TestRed $fk"
list ". TestRed $ok"
run lint
expect "a name on both lists fails" 1 "$rc" "$out" 'on expected-red.txt too'
list "# none"
flaky ". TestRed $fk" ". TestGreen $fk" ". TestRace $fk" ". TestAnonGate $fk" "sub TestOther $fk" ". TestRed2 $fk"
run lint
expect "more than 5 flaky entries fail" 1 "$rc" "$out" 'lists 6 tests, more than 5'
flaky ". TestRed LANEX"
run lint
expect "a short flaky line fails" 1 "$rc" "$out" 'want <package dir> <TestName> <owner> <expiry'

exit "$fails"
