// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"testing"
	"testing/cryptotest"
	"testing/synctest"
	"time"

	quic "github.com/nfltr/quic-go"

	"github.com/nfltr/link"
	"github.com/nfltr/link/pathswitch"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	"github.com/nfltr/link/simnet"
)

// TestSimPathLoss (SIM.md "Datagram paths"): seeded runs of a session
// moving between a relayed and a direct path, each a QUIC connection over
// its own simnet.Datagrams network losing 0, 1, 3 or 10 % of its packets
// (reordered by a jitter, some duplicated) at a 40 ms round trip, in a
// synctest bubble on one P with crypto/rand seeded too (cryptotest): from
// the relay to the direct path, and from the direct path back to the
// relay when the direct connection dies, both mid-transfer. Every byte
// arrives once and in order both ways, the session ends on the path it
// moved to, the move is taken within simMoveBound (from the Move, or the
// direct path's death, to the agent's Attach of the new stream: a move
// waits out no 30 s bound), and no read waits simPathStall for its next
// bytes. LINKSIM_SEED and LINKSIM_STEPS (seeds per
// cell, default 4) pick the seeds; a failure prints its replay command.
//
// serial: seeded replay needs process-wide rand and one CPU
func TestSimPathLoss(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	first, err := strconv.ParseUint(os.Getenv("LINKSIM_SEED"), 10, 64)
	if err != nil {
		first = 1
	}
	n, err := strconv.ParseUint(os.Getenv("LINKSIM_STEPS"), 10, 64)
	if err != nil {
		n = 4
		if testing.Short() {
			n = 1
		}
	}
	wall := simWall()
	cells := uint64(0)
	for _, loss := range []float64{0, 0.01, 0.03, 0.10} {
		for _, to := range []string{"direct", "relay"} {
			cell := fmt.Sprintf("to-%s/loss-%g", to, loss*100)
			cells++
			ci := cells
			t.Run(cell, func(t *testing.T) {
				var worst, slowest time.Duration
				for seed := first; seed < first+n; seed++ {
					var gap, move time.Duration
					ok := t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
						synctest.Test(t, func(t *testing.T) {
							// the cell's too: its connections' ids and keys name their trace files
							cryptotest.SetGlobalRandom(t, seed<<8|ci)
							gap, move = simPathLoss(t, seed, to, loss, wall)
						})
					})
					worst, slowest = max(worst, gap), max(slowest, move)
					if !ok && os.Getenv("LINKSIM_ALL") == "" {
						t.Fatalf("seed %d failed; replay: cd peerlink/quiclink && LINKSIM_SEED=%d LINKSIM_STEPS=1 go test -count=1 -run '^TestSimPathLoss$$/^%s$$' .", seed, seed, cell)
					}
				}
				t.Logf("SIMPATHLOSS %s seeds %d..%d: slowest move %v, longest read wait %v", cell, first, first+n-1, slowest, worst)
			})
		}
	}
}

// simMoveBound bounds a move: a stream's open and its OPEN frame, a few
// round trips, and a few probe timeouts where the new path's first
// packets are lost. simPathStall bounds a read's wait for its next bytes,
// a hang's bound: QUIC's own recovery at 10 % loss with 200 ms bursts and
// a starved receiver took up to 5.3 s in 54,400 runs.
const (
	simMoveBound = 3 * time.Second
	simPathStall = 15 * time.Second
)

// simPathLoss is one seed's run; it returns the longest read wait and how
// long the move took. The
// seed draws the payload (256 KiB to 4 MiB a direction), where in a's
// bytes the move comes, the jitter (none, 4 ms or 20 ms: reordering),
// bursts of drops (up to 200 ms) or none, a starved receiver (its
// socket read late, its buffer overflowing) or not, a reader on b that pauses after
// its reads or not, and the relayed leg: QUIC over the lossy network, or
// a lossless link connection (TestPathSwitchUnderLoss's).
func simPathLoss(t *testing.T, seed uint64, to string, loss float64, wall time.Time) (gap, move time.Duration) {
	rng := rand.New(rand.NewPCG(seed, 0x51b9a7))
	n := []int{256 << 10, 1 << 20, 4 << 20}[rng.IntN(3)]
	cut := rng.IntN(n + 1)
	f := simnet.DatagramFaults{Loss: loss, Delay: 20 * time.Millisecond, Dup: loss / 4,
		Jitter: []time.Duration{0, 4 * time.Millisecond, 20 * time.Millisecond}[rng.IntN(3)]}
	if rng.IntN(2) == 0 { // bursts: a starved receiver's full socket buffer drops every packet for a while
		f.Blackout, f.BlackoutMax = 0.002, 200*time.Millisecond
	}
	if rng.IntN(2) == 0 { // a loaded machine: a socket's reader late by up to 100 ms, its buffer 32 to 256 packets
		f.ReadStall, f.ReadStallMax, f.Buffer = 0.01, 100*time.Millisecond, 32<<rng.IntN(4)
	}
	var pace func()
	if rng.IntN(3) == 0 {
		prng := rand.New(rand.NewPCG(seed, 0x9ace))
		pace = func() { time.Sleep(time.Duration(prng.Int64N(int64(5 * time.Millisecond)))) }
	}
	relayLink := rng.IntN(3) == 0
	var hiccup func()
	if rng.IntN(2) == 0 { // a loaded machine: one call in 20 starts up to 100 ms late
		var mu sync.Mutex
		hrng := rand.New(rand.NewPCG(seed, 0x1a7e))
		hiccup = func() {
			mu.Lock()
			d := time.Duration(0)
			if hrng.IntN(20) == 0 {
				d = time.Duration(hrng.Int64N(int64(100 * time.Millisecond)))
			}
			mu.Unlock()
			time.Sleep(d)
		}
	}
	desc := fmt.Sprintf("payload %d, move after %d, faults %+v, slow reader %t, link relay %t, late calls %t", n, cut, f, pace != nil, relayLink, hiccup != nil)
	p := newSimPair(t, seed, f, relayLink, wall)
	p.hiccup = hiccup
	c, s := p.session(t, 1)
	var merr error
	var moved time.Time
	mid := func() { moved = time.Now(); merr = p.moveDirect(c, 1) }
	if to == "relay" {
		if err := p.moveDirect(c, 1); err != nil { // the first part goes direct
			t.Fatal(err)
		}
		mid = func() { moved = time.Now(); p.killDirect() }
	}
	type result struct {
		gap time.Duration
		err error
	}
	done := make(chan result, 1)
	go func() {
		gap, err := exchangeErr(c, s, randBytes(n, seed), randBytes(n, seed+1), cut, mid, pace)
		done <- result{gap, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-time.After(10 * time.Minute): // the bubble's clock: no wall time
		p.closeRelay()
		p.killDirect()
		r = <-done
		r.err = fmt.Errorf("hung 10 min: %v", r.err)
	}
	if merr != nil {
		t.Errorf("move: %v", merr)
	}
	if r.err != nil {
		t.Fatalf("seed %d (%s): %v", seed, desc, r.err)
	}
	if c.Path() != to {
		t.Fatalf("seed %d (%s): path %q at the end, want %q", seed, desc, c.Path(), to)
	}
	at := p.attachedAt(to)
	if moved.IsZero() || at.Before(moved) {
		t.Fatalf("seed %d (%s): the agent never attached the %s stream after the move", seed, desc, to)
	}
	move = at.Sub(moved)
	if move > simMoveBound {
		t.Fatalf("seed %d (%s): the move to %s took %v, want under %v", seed, desc, to, move, simMoveBound)
	}
	if r.gap > simPathStall {
		t.Fatalf("seed %d (%s): a read waited %v for its next bytes, want under %v (a stall)", seed, desc, r.gap, simPathStall)
	}
	return r.gap, move
}

// portSocket is a simnet.Socket whose address is a UDP address with a
// port of its own, one of simPorts: the trace recorders tell a
// connection's two ends apart by their ports.
type portSocket struct{ *simnet.Socket }

var simPorts = []string{1: "a", 2: "b", 3: "relay"} // the socket's name at each port

func listenPort(n *simnet.Datagrams, name string) portSocket { return portSocket{n.Listen(name)} }

func simUDP(name net.Addr) net.Addr {
	return &net.UDPAddr{IP: net.IPv6loopback, Port: slices.Index(simPorts, name.String())}
}

func (s portSocket) LocalAddr() net.Addr { return simUDP(s.Socket.LocalAddr()) }

func (s portSocket) ReadFrom(b []byte) (int, net.Addr, error) {
	n, from, err := s.Socket.ReadFrom(b)
	if err != nil {
		return n, nil, err
	}
	return n, simUDP(from), nil
}

func (s portSocket) WriteTo(b []byte, to net.Addr) (int, error) {
	return s.Socket.WriteTo(b, simName(simPorts[to.(*net.UDPAddr).Port]))
}

type simName string

func (simName) Network() string  { return "udp" }
func (n simName) String() string { return string(n) }

// newSimPair is a directPair whose relayed and direct paths are each a
// QUIC connection over a simnet.Datagrams network with faults f: four
// Nodes (the relay's pair and the direct pair) at LivenessFast, the TLS
// checked at the wall time wall. It ends with the bubble: the Nodes
// drain, the sockets close and every timer runs out.
func newSimPair(t *testing.T, seed uint64, f simnet.DatagramFaults, relayLink bool, wall time.Time) *directPair {
	p := &directPair{servers: map[byte]*pathswitch.Conn{}, attached: map[string]time.Time{}, ready: make(chan *pathswitch.Conn, 1), t0: time.Now()}
	dnet, rnet := simnet.NewDatagrams(seed, f), simnet.NewDatagrams(seed^0x5bd1e995, f)
	da, db := listenPort(dnet, "a"), listenPort(dnet, "b")
	ra, rb := listenPort(rnet, "a"), listenPort(rnet, "relay")
	l := link.LivenessFast
	dtr, rtr := &quic.Transport{Conn: da}, &quic.Transport{Conn: ra}
	p.b = mustNew(t, quiclink.Config{PacketConn: db, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
	p.a = mustNew(t, quiclink.Config{Liveness: l,
		Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
			p.punches.Add(1)
			p.note("client: dial")
			q, err := dtr.Dial(ctx, db.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
			p.note("client: dialled: %v", err)
			if err == nil {
				p.mu.Lock()
				p.conns = append(p.conns, q)
				p.mu.Unlock()
			}
			return q, err
		}})
	relayB := mustNew(t, quiclink.Config{PacketConn: rb, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
	relayA := mustNew(t, quiclink.Config{Liveness: l,
		Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
			return rtr.Dial(ctx, rb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
		}})
	go func() { _ = p.b.Serve(func(_ string, _ []byte, s peerlink.Session) { p.attach(s, "direct") }) }()
	go func() {
		_ = relayB.Serve(func(_ string, h []byte, s peerlink.Session) { p.relayed(h, s) })
	}()
	p.openRelay = func(ctx context.Context, hdr []byte) (pathswitch.Stream, error) {
		s, err := relayA.Open(ctx, "relay", hdr)
		if err != nil {
			return nil, err
		}
		return s, nil
	}
	p.closeRelay = func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = relayA.Drain(ctx)
		_ = relayB.Drain(ctx)
	}
	if relayLink {
		dc, lc := bindLink(t)
		ma, mb := link.NewMux(dc), link.NewMux(lc)
		go ma.Serve(nil)
		go mb.Serve(func(h []byte, s *link.Session) { p.relayed(h, linkStream{s}) })
		p.openRelay = func(ctx context.Context, hdr []byte) (pathswitch.Stream, error) {
			s, err := ma.Open(ctx, hdr)
			if err != nil {
				return nil, err
			}
			return linkStream{s}, nil
		}
		closeQ := p.closeRelay
		p.closeRelay = func() { closeQ(); _ = ma.Close(); _ = mb.Close() }
	}
	t.Cleanup(func() { // after p.cleanup's drains
		if t.Failed() {
			t.Logf("direct network %+v; relayed network %+v", dnet.Stats(), rnet.Stats())
		}
		_ = dtr.Close()
		_ = rtr.Close()
		for _, s := range []portSocket{da, db, ra, rb} {
			_ = s.Close()
		}
		time.Sleep(time.Minute) // every goroutine of the bubble ends (the detach bounds' timers, quic-go's)
	})
	p.cleanup(t)
	return p
}
