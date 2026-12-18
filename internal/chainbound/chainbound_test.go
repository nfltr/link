// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package chainbound

import "testing"

// TestInFlight pins the bound at link's defaults (DefaultWindow 1 MiB,
// DefaultWindowMax 16 MiB; link's TestChainBoundDefaults keeps them) and
// the fixed-window bound it was before window growth.
func TestInFlight(t *testing.T) {
	t.Parallel()

	const mib = 1 << 20
	for _, c := range []struct {
		links, window, max int
		want               int64
	}{
		{3, mib, 16 * mib, 7*mib + 2*Batch},      // 7.5 MiB: 4 + 2 + 1 MiB windows, 2 batches
		{3, mib, mib, 3*mib + 2*Batch},           // fixed: 3.5 MiB, the bound before growth (v0.13)
		{3, mib, 0, 3*mib + 2*Batch},             // WindowMax under Window: fixed
		{2, mib, 16 * mib, 3*mib + Batch},        // 2 + 1 MiB
		{1, mib, 16 * mib, mib},                  // a never-read session never grows
		{3, mib, 2 * mib, 5*mib + 2*Batch},       // the first link capped at 2 MiB
		{3, 128 << 10, 16 * mib, 17 * 128 << 10}, // 8 + 4 + 1 windows, batches of 2 windows
	} {
		if got := InFlight(c.links, c.window, c.max); got != c.want {
			t.Errorf("InFlight(%d, %d, %d) = %d, want %d", c.links, c.window, c.max, got, c.want)
		}
	}
}
