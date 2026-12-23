// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"fmt"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link/peerlink/peerlinktest"
	"github.com/nfltr/link/peerlink/quiclink"
	quic "github.com/nfltr/quic-go"
)

// TestConformance and TestConformanceReverse run each case of the suite in
// a synctest bubble over an in-memory network (memNet), so a case's time
// is the path's and its liveness's, not the CPU a loaded host gave the
// test. On real UDP a starved run failed on the suite's and QUIC's real
// time limits: ChainDrainMiddle once in 300 runs under load (67 s for a
// case of 0.2 s: its Drain's minute ended first), and a handshake that
// idled out ("Open: timeout: no recent network activity").
func TestConformance(t *testing.T) {
	t.Parallel()
	wall := simWall()
	peerlinktest.RunIn(t, caseInBubble, func(t *testing.T) peerlinktest.Pair { return memConformance(t, wall, false) })
}

// TestConformanceReverse: A listens and opens its sessions on the
// connection B dialled (Config.Connect).
func TestConformanceReverse(t *testing.T) {
	t.Parallel()
	wall := simWall()
	peerlinktest.RunIn(t, caseInBubble, func(t *testing.T) peerlinktest.Pair { return memConformance(t, wall, true) })
}

// conformanceCaseBound is the bubble's time a case may take: the longest
// take 6 s (Fairness's warm-up and run) and 4 s (a dead peer at
// LivenessFast), ChainDrainMiddle 0.2 s. A case that only ends when a
// timeout ends it (a handshake's 15 s idle, the suite's minute against a
// hang) is past it.
const conformanceCaseBound = 10 * time.Second

// caseInBubble runs one case of the suite in a synctest bubble and fails
// it past conformanceCaseBound.
func caseInBubble(t *testing.T, f func(*testing.T)) {
	synctest.Test(t, func(t *testing.T) {
		t.Cleanup(func() { time.Sleep(time.Minute) }) // last, the sockets closed: quic-go's timers end
		start := time.Now()
		f(t)
		if d := time.Since(start); d > conformanceCaseBound {
			t.Errorf("the case took %v of the path's time, want at most %v: something in it waited for a timeout", d, conformanceCaseBound)
		}
	})
}

// memConformance is a Pair of Nodes on a memNet of its own, in the
// caller's bubble: one listens, the other dials it from a new socket each
// time (as quic.DialAddr does: after a Cut the next dial has a new
// address); reverse: A listens and B dials (Config.Connect). The test's
// cleanup closes the sockets (caseInBubble then waits for quic-go's
// timers).
func memConformance(t *testing.T, wall time.Time, reverse bool) peerlinktest.Pair {
	nw := &memNet{inbox: map[string]chan memPacket{}}
	l := peerlinktest.Liveness(t)
	lpc := nw.listen("listener")
	var (
		mu     sync.Mutex
		pcs    []*memPC
		trs    []*quic.Transport
		closed bool // the cleanup ran: a redial after it fails, since nothing would close its transport
	)
	dial := func(name, peer string) func(context.Context, string, *quic.Config) (*quic.Conn, error) {
		return func(ctx context.Context, p string, qc *quic.Config) (*quic.Conn, error) {
			if p != peer {
				return nil, fmt.Errorf("no peer %q", p)
			}
			mu.Lock()
			if closed {
				mu.Unlock()
				return nil, net.ErrClosed
			}
			pc := nw.listen(name)
			tr := &quic.Transport{Conn: pc}
			pcs, trs = append(pcs, pc), append(trs, tr)
			mu.Unlock()
			return tr.Dial(ctx, lpc.LocalAddr(), simTLS(clientTLS(name, peer), wall), qc)
		}
	}
	var a, b *quiclink.Node
	if reverse {
		a = mustNew(t, quiclink.Config{PacketConn: lpc, TLS: simTLS(serverTLS("a"), wall), Liveness: l})
		b = mustNew(t, quiclink.Config{Dial: dial("b", "a"), Connect: []string{"a"}, Liveness: l})
	} else {
		b = mustNew(t, quiclink.Config{PacketConn: lpc, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
		a = mustNew(t, quiclink.Config{Dial: dial("a", "b"), Liveness: l})
	}
	t.Cleanup(func() { // after the suite's drains
		mu.Lock()
		defer mu.Unlock()
		closed = true
		for i := range trs {
			_ = trs[i].Close()
			_ = pcs[i].Close()
		}
		_ = lpc.Close()
	})
	return peerlinktest.Pair{
		A: a, B: b, AName: "a", BName: "b", Reverse: reverse,
		DeadAfter: a.DeadAfter(),
		BlackHole: func() { nw.setDown(true) },
		Cut: func() {
			mu.Lock()
			defer mu.Unlock()
			for _, pc := range pcs {
				nw.cut(pc)
			}
		},
		Throttle: func(bps int) { nw.setRate(float64(bps)) },
	}
}
