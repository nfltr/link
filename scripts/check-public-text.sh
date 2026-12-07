#!/usr/bin/env bash
# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0
#
# check-public-text.sh <object>: this repository is public; the tree of
# <object> (a commit or tag) passes TestPublicText (no private marker in a
# tracked file), run in a temporary worktree unless <object> is this clean
# checkout's HEAD. scripts/pre-push runs it on every ref pushed, so a
# marker is refused before it is published; scripts/check-public-text_test.sh
# tests it.
set -euo pipefail
[ $# -eq 1 ] || { echo "usage: $0 <object>" >&2; exit 2; }
pkg=./internal/publictext/
sha=$(git rev-parse "$1^{commit}")
dir=$(git rev-parse --show-toplevel)
if [ "$(git rev-parse HEAD)" != "$sha" ] || [ -n "$(git status --porcelain)" ]; then
	t=$(mktemp -d)
	trap 'git worktree remove --force "$t/w" 2>/dev/null; rm -rf "$t"' EXIT
	git worktree add -q --detach "$t/w" "$sha"
	dir=$t/w
fi
if ! out=$(cd "$dir" && go test -count=1 -run '^TestPublicText$' "$pkg" 2>&1); then
	printf '%s\n' "$out" | grep -E '^\s+publictext_test\.go:[0-9]+: ' >&2 || printf '%s\n' "$out" >&2
	echo "check-public-text: $(git rev-parse --short "$sha"): a private marker in a tracked file (above): state the reason in the text instead, commit, push again" >&2
	exit 1
fi
