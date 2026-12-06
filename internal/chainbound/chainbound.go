// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

// Package chainbound states the bytes a chain of links holds for one
// session whose far reader never reads: the bound README.md ("Chaining")
// and SOAK.md state, the simulator (TestSimChainBound) and the soak's
// chain check.
package chainbound

// Batch is a hop's write batch (link's writeBuf; TestChainBoundBatch).
const Batch = 256 << 10

// InFlight is the most an origin writes into a session over links links
// (links-1 hops, each a peerlink.Join) while its far reader never reads,
// every link with Config.Window window and Config.WindowMax windowMax
// (at most window: fixed windows).
//
// From the far end back, with c the bytes the link's reader took (0 at
// the far reader): a link's window starts at window and doubles, up to
// windowMax, only on a BLOCKED read with less than half of it unread and
// a whole window received since it last grew (spec/CreditGrow.tla
// NoGrowthAhead, link's Credit.peerBlocked). So it grows past its j-th
// size only if c > S - w/2, S the sum of its sizes so far, w the current
// one: the bytes received to get there less what may still be unread.
// The link then holds at most w unread, and the hop before it took at
// most c + w + Batch. The origin wrote at most the first link's c + w.
//
// Fixed windows: links x window + hops x Batch (3.5 MiB over 3 links of
// 1 MiB). With growth at the defaults (1 MiB, 16 MiB) the far link stays
// at 1 MiB, the middle one grows to 2 MiB and the first to 4 MiB: 7.5 MiB.
// The connection's WindowBudget only lowers it; it is not counted.
func InFlight(links, window, windowMax int) int64 {
	var c int64 // bytes the current link's reader took
	w0, max := int64(window), int64(max(windowMax, window))
	for k := links; k >= 1; k-- {
		w, s := w0, w0
		for w < max && 2*c > 2*s-w {
			w = min(2*w, max)
			s += w
		}
		c += w
		if k > 1 {
			c += Batch
		}
	}
	return c
}
