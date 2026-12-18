// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"runtime/pprof"
	"strings"
	"sync"
	"testing"
	"time"
)

// lossyPC is a UDP socket on a lossy, slow network: each packet it sends
// is dropped with probability loss (a seeded draw) and otherwise leaves
// delay later.
type lossyPC struct {
	net.PacketConn
	loss  float64
	delay time.Duration
	mu    sync.Mutex
	r     *rand.Rand
}

func (l *lossyPC) WriteTo(b []byte, to net.Addr) (int, error) {
	l.mu.Lock()
	drop := l.r.Float64() < l.loss
	l.mu.Unlock()
	if drop {
		return len(b), nil
	}
	p := append([]byte(nil), b...)
	time.AfterFunc(l.delay, func() { _, _ = l.PacketConn.WriteTo(p, to) })
	return len(b), nil
}

// pathLossStall bounds a read's wait on real sockets, under the 30 s
// bounds a stall would wait out: the sim's hang bound (simPathStall)
// with room for a busy VM.
const pathLossStall = 20 * time.Second

// TestPathSwitchUnderLoss: a session moves between its paths mid-transfer
// while the direct path (QUIC) loses 0, 1 or 3 % of its packets each way
// at a 40 ms round trip: from the relay to the direct path, and from the
// direct path back to the relay when the direct connection dies. Every
// byte arrives, once, in order, both ways, and the session ends on the
// path it moved to, and no read waits pathLossStall for its next bytes.
// A cell stalled 15 s logs each end's state, the direct connection's
// statistics and every goroutine.
func TestPathSwitchUnderLoss(t *testing.T) {
	//realclock: real UDP sockets on the wall clock; TestSimPathLoss is the gate (make ci), this the smoke of the real thing (make smoke-pathloss on the VMs)
	if os.Getenv("LINK_REALCLOCK") == "" {
		t.Skip("real sockets on the wall clock: make smoke-pathloss (LINK_REALCLOCK=1)")
	}
	const n = 4 << 20
	for _, loss := range []float64{0, 0.01, 0.03} {
		for _, to := range []string{"direct", "relay"} {
			t.Run(fmt.Sprintf("to-%s/loss-%g", to, loss*100), func(t *testing.T) {
				seed := uint64(time.Now().UnixNano())
				var mu sync.Mutex
				k := uint64(0)
				p := newDirectPairNet(t, func(pc net.PacketConn) net.PacketConn {
					mu.Lock()
					defer mu.Unlock()
					k++
					return &lossyPC{PacketConn: pc, loss: loss, delay: 20 * time.Millisecond, r: rand.New(rand.NewPCG(seed, k))}
				})
				c, s := p.session(t, 1)
				mid := func() { p.direct(t, c, 1) }
				if to == "relay" {
					p.direct(t, c, 1) // the first half goes direct, over the lossy path
					mid = p.killDirect
				}
				t0 := time.Now()
				dog := time.AfterFunc(15*time.Second, func() { // a stalled cell's state
					p.mu.Lock()
					for _, e := range p.evs {
						t.Log("STALL", e)
					}
					for _, q := range p.conns {
						t.Logf("STALL direct conn: %+v ctx=%v", q.ConnectionStats(), q.Context().Err())
					}
					p.mu.Unlock()
					t.Logf("STALL a: %s; b: %s", state(c), state(s))
					var sb strings.Builder
					_ = pprof.Lookup("goroutine").WriteTo(&sb, 1)
					t.Log("STALL goroutines:\n" + sb.String())
				})
				defer dog.Stop()
				gap, err := exchangeErr(c, s, randBytes(n, seed), randBytes(n, seed+1), n/2, mid, nil)
				d := time.Since(t0)
				if err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				if gap > pathLossStall {
					t.Fatalf("a read waited %v for its next bytes, want under %v (seed %d)", gap, pathLossStall, seed)
				}
				if c.Path() != to {
					t.Fatalf("path %q at the end, want %q (seed %d)", c.Path(), to, seed)
				}
				t.Logf("PATHLOSS to=%s loss=%g%% bytes=%d secs=%.3f MB/s=%.2f seed=%d", to, loss*100, 2*n, d.Seconds(), 2*n/1e6/d.Seconds(), seed)
			})
		}
	}
}
