// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlinktest

import (
	"testing"

	"github.com/nfltr/link"
)

// TestLivenessByCase: only the cases whose bound is the Pair's DeadAfter
// get link.LivenessFast; the others (StuckReader's neighbours, a drain)
// get link.LivenessDefault, so a starved host does not end their
// connections by a dead-peer bound the case does not check (quiclink's
// StuckReader under -race at VM load 144 idle-timed out).
func TestLivenessByCase(t *testing.T) {
	t.Parallel()

	names := map[string]bool{}
	for _, c := range append(cases, chainCases...) {
		names[c.name] = true
		t.Run(c.name, func(t *testing.T) {
			want := link.LivenessDefault
			if c.name == "DeadPeer" || c.name == "Cut" || c.name == "Reconnect" {
				want = link.LivenessFast
			}
			if got := Liveness(t); got != want {
				t.Errorf("Liveness = %+v, want %+v", got, want)
			}
		})
	}
	for name := range timed {
		if !names[name] {
			t.Errorf("timed names %q, no case of the suite", name)
		}
	}
}
