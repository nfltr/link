#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# check-public-text_test.sh: scripts/pre-push refuses a push whose commit
# plants a private marker in a tracked file (scripts/check-public-text.sh)
# and takes the same push without it. In a temporary clone of this one.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
t=$(mktemp -d)
trap 'rm -rf "$t"' EXIT
unset "${!GIT_@}"
git clone -q "$root" "$t/r"
cd "$t/r"
export GIT_AUTHOR_NAME=nfltr GIT_AUTHOR_EMAIL=oss@nfltr.xyz GIT_COMMITTER_NAME=nfltr GIT_COMMITTER_EMAIL=oss@nfltr.xyz
cp "$root/scripts/pre-push" "$root/scripts/check-identity.sh" "$root/scripts/check-public-text.sh" scripts/
# No Makefile: the hook's make check-fast (which runs this test) is not
# under test here.
git rm -q Makefile
git add scripts && git commit -q --allow-empty -m "scripts under test"
base=$(git rev-parse HEAD)
fail=0
push() { # push <0|1> <what>: the hook's verdict on HEAD pushed to a wip branch
	if printf 'refs/heads/x %s refs/heads/x-wip %s\n' "$(git rev-parse HEAD)" "$base" | scripts/pre-push origin >"$t/out" 2>&1; then got=0; else got=1; fi
	[ "$got" = "$1" ] || { echo "FAIL: $2: exit $got, want $1: $(cat "$t/out")" >&2; fail=1; }
}
echo "plain text" >notes.md && git add notes.md && git commit -q -m clean
push 0 "a clean commit"
echo "found it (own""er 2026-01-02): fixed" >notes.md && git commit -q -am marker
push 1 "a planted marker"
grep -q 'check-public-text: .*: a private marker in a tracked file' "$t/out" || { echo "FAIL: no refusal line: $(cat "$t/out")" >&2; fail=1; }
grep -q 'notes.md:1: maintainer process' "$t/out" || { echo "FAIL: the hit is not named: $(cat "$t/out")" >&2; fail=1; }
[ "$fail" = 0 ] && echo "check-public-text_test: ok"
exit "$fail"
