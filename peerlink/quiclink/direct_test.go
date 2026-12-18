// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	quic "github.com/nfltr/quic-go"

	"github.com/nfltr/link"
	"github.com/nfltr/link/pathswitch"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	"github.com/nfltr/link/simnet"
)

// linkStream is a relayed path stream: a link session (through the
// relay, here a pipe).
type linkStream struct{ *link.Session }

func (s linkStream) Reset() error { return s.AbortWith(&link.Abort{Code: 0, Msg: "reset"}) }

func addrPort(t *testing.T, pc net.PacketConn) netip.AddrPort {
	t.Helper()
	return pc.LocalAddr().(*net.UDPAddr).AddrPort()
}

// directPair is two machines, a (the client) and b (the agent): a
// relayed path (a link connection standing for the relay, or a QUIC
// connection: newSimPair) and b's Node on b's shared Transport, which
// a's Node reaches by Punch (newSimPair: Dial).
type directPair struct {
	openRelay  func(ctx context.Context, hdr []byte) (pathswitch.Stream, error) // a's relayed stream to b; b takes it with relayed
	closeRelay func()
	a, b       *quiclink.Node
	punches    atomic.Int32
	mu         sync.Mutex
	conns      []*quic.Conn              // the direct connections a punched
	servers    map[byte]*pathswitch.Conn // b's sessions, by token
	ready      chan *pathswitch.Conn
	t0         time.Time
	hiccup     func()               // a late goroutine (newSimPair's seeded pauses), before each stream call and fallback step; nil: none
	evs        []string             // the fallback's steps and errors, both ends (logged when the test fails)
	ended      bool                 // the test's cleanup began: a fallback does nothing (under mu)
	fallbacks  int                  // fallbacks running (under mu)
	idle       chan struct{}        // closed when the last fallback ends, once the cleanup waits (under mu)
	attached   map[string]time.Time // when b last attached a stream of each path (under mu)
}

// attachedAt is when b last attached a stream on path (zero: never).
func (p *directPair) attachedAt(path string) time.Time {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.attached[path]
}

// startFallback counts a fallback in, unless the test's cleanup began.
func (p *directPair) startFallback() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ended {
		return false
	}
	p.fallbacks++
	return true
}

func (p *directPair) endFallback() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fallbacks--; p.fallbacks == 0 && p.idle != nil {
		close(p.idle)
		p.idle = nil
	}
}

// late runs the pair's hiccup, if any.
func (p *directPair) late() {
	if p.hiccup != nil {
		p.hiccup()
	}
}

// wrap is s with a hiccup before each of its calls (none without one).
func (p *directPair) wrap(s pathswitch.Stream) pathswitch.Stream {
	if p.hiccup == nil {
		return s
	}
	return lateStream{s, p}
}

// lateStream is a stream whose calls start late, as a loaded machine's.
// Reset is not delayed: pathswitch calls it holding its lock, and in a
// synctest bubble a goroutine waiting on a mutex is not durably blocked,
// so the bubble's clock would never move to end the pause.
type lateStream struct {
	pathswitch.Stream
	p *directPair
}

func (l lateStream) Read(b []byte) (int, error)  { l.p.late(); return l.Stream.Read(b) }
func (l lateStream) Write(b []byte) (int, error) { l.p.late(); return l.Stream.Write(b) }
func (l lateStream) CloseWrite() error           { l.p.late(); return l.Stream.CloseWrite() }

// note records one step of a move or its error, for the failure's log.
func (p *directPair) note(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evs = append(p.evs, fmt.Sprintf("%8.3fs ", time.Since(p.t0).Seconds())+fmt.Sprintf(format, args...))
}

// state is a session end's state, for the failure's log.
func state(c *pathswitch.Conn) string {
	return fmt.Sprintf("path=%s epoch=%d written=%d dropped=%t peerEnded=%t", c.Path(), c.Epoch(), c.Written(), c.Dropped(), c.PeerEnded())
}

// newDirectPairNet: a directPair over real UDP whose direct path's two UDP sockets are
// each wrapped by wrap (nil: as they are), e.g. a lossy network.
func newDirectPairNet(t *testing.T, wrap func(net.PacketConn) net.PacketConn) *directPair {
	p := &directPair{servers: map[byte]*pathswitch.Conn{}, attached: map[string]time.Time{}, ready: make(chan *pathswitch.Conn, 1), t0: time.Now()}
	pa, pb := listenUDP(t), listenUDP(t)
	if wrap != nil {
		pa, pb = wrap(pa), wrap(pb)
	}
	trA, trB := &quic.Transport{Conn: pa}, &quic.Transport{Conn: pb}
	var err error
	p.b, err = quiclink.New(quiclink.Config{Transport: trB, TLS: serverTLS("b"), Liveness: link.LivenessFast})
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = p.b.Serve(func(_ string, _ []byte, s peerlink.Session) { p.attach(s, "direct") }) }()
	p.a, err = quiclink.New(quiclink.Config{Liveness: link.LivenessFast,
		Dial: func(ctx context.Context, peer string, qc *quic.Config) (*quic.Conn, error) {
			p.punches.Add(1)
			if err := quiclink.ProbeForTest(trB, []netip.AddrPort{addrPort(t, pa)}); err != nil { // b's half
				return nil, err
			}
			ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			q, err := quiclink.Punch(ctx, trA, []netip.AddrPort{addrPort(t, pb)}, clientTLS("a", "b"), qc)
			if err == nil {
				p.mu.Lock()
				p.conns = append(p.conns, q)
				p.mu.Unlock()
			}
			return q, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	dc, lc := bindLink(t)
	relayA, relayB := link.NewMux(dc), link.NewMux(lc)
	go relayA.Serve(nil)
	go relayB.Serve(func(h []byte, s *link.Session) { p.relayed(h, linkStream{s}) })
	p.openRelay = func(ctx context.Context, hdr []byte) (pathswitch.Stream, error) {
		s, err := relayA.Open(ctx, hdr)
		if err != nil {
			return nil, err
		}
		return linkStream{s}, nil
	}
	p.closeRelay = func() { _ = relayA.Close(); _ = relayB.Close() }
	p.cleanup(t)
	return p
}

// cleanup logs the pair's steps when t failed, then drains both Nodes and
// closes the relay.
func (p *directPair) cleanup(t *testing.T) {
	t.Cleanup(func() {
		if t.Failed() {
			p.mu.Lock()
			for _, e := range p.evs {
				t.Log(e)
			}
			for tok, srv := range p.servers {
				t.Logf("server %d: %s", tok, state(srv))
			}
			p.mu.Unlock()
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = p.a.Drain(ctx)
		_ = p.b.Drain(ctx)
		p.mu.Lock()
		p.ended = true
		var idle chan struct{}
		if p.fallbacks > 0 {
			idle = make(chan struct{})
			p.idle = idle
		}
		p.mu.Unlock()
		p.closeRelay()
		if idle != nil {
			// no fallback of this test runs on into the next (one opening a
			// stream read crypto/rand while TestSimPathLoss seeded it)
			<-idle
		}
	})
}

// relayed: b takes a relayed stream; header 'F', id starts session id.
func (p *directPair) relayed(h []byte, s pathswitch.Stream) {
	if len(h) == 2 && h[0] == 'F' { // a session's first stream: b's end starts
		srv := pathswitch.Server(p.wrap(s), "relay", pathswitch.Config{})
		p.mu.Lock()
		p.servers[h[1]] = srv
		p.mu.Unlock()
		p.ready <- srv
		return
	}
	p.attach(s, "relay")
}

func bindLink(t *testing.T) (*link.Conn, *link.Conn) {
	a, b := net.Pipe()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ch := make(chan *link.Conn, 1)
	go func() {
		c, _, err := link.Server(ctx, b, link.Config{Auth: link.NoAuth})
		if err != nil {
			t.Error(err)
		}
		ch <- c
	}()
	c, err := link.Client(ctx, a, link.Config{Auth: link.NoAuth})
	if err != nil {
		t.Fatal(err)
	}
	return c, <-ch
}

// attach: b takes a stream a opened (relayed or direct): the OPEN's
// token names the session (the relay client's check, here an index).
func (p *directPair) attach(s pathswitch.Stream, path string) {
	s = p.wrap(s)
	p.note("server: %s stream", path)
	o, err := pathswitch.ReadOpen(s)
	if err != nil {
		p.note("server: %s stream: no OPEN: %v", path, err)
		_ = s.Reset()
		return
	}
	p.mu.Lock()
	srv := p.servers[o.Token[0]]
	p.mu.Unlock()
	if srv == nil {
		p.note("server: %s OPEN epoch %d: no session %d, refused", path, o.Epoch, o.Token[0])
		pathswitch.Refuse(o)
		return
	}
	p.late()
	if err := srv.Attach(o, path); err != nil {
		p.note("server: %s OPEN epoch %d: attach: %v (%s)", path, o.Epoch, err, state(srv))
		_ = s.Reset()
		return
	}
	p.mu.Lock()
	p.attached[path] = time.Now()
	p.mu.Unlock()
	p.note("server: attached %s epoch %d", path, o.Epoch)
}

// session opens session id relayed (one at a time); the client falls
// back to the relay when its stream ends.
func (p *directPair) session(t *testing.T, id byte) (c, s *pathswitch.Conn) {
	first, err := p.openRelay(context.Background(), []byte{'F', id})
	if err != nil {
		t.Fatal(err)
	}
	tok := func(e uint64) []byte { return []byte{id, byte(e)} }
	// one fallback at a time, and none before c is set: a channel, not a
	// mutex, so that a fallback waiting for another is durably blocked in
	// a synctest bubble (newSimPair) and the bubble's clock moves on
	mu := make(chan struct{}, 1)
	mu <- struct{}{}
	c = pathswitch.Client(p.wrap(first), "relay", pathswitch.Config{OnStreamEnd: func(e uint64, err error) {
		if !p.startFallback() {
			return
		}
		defer p.endFallback()
		p.late()
		mu <- struct{}{}
		defer func() { <-mu }()
		p.note("client %d: stream epoch %d ended: %v (%s)", id, e, err, state(c))
		rs, err := p.openRelay(context.Background(), []byte("attach"))
		if err != nil {
			p.note("client %d: relay open: %v", id, err)
			return
		}
		ne, err := c.Move(p.wrap(rs), "relay", tok)
		p.note("client %d: moved to relay epoch %d: %v", id, ne, err)
	}})
	<-mu
	return c, <-p.ready
}

// direct moves c onto a direct stream (the pair's one connection).
func (p *directPair) direct(t *testing.T, c *pathswitch.Conn, id byte) {
	if err := p.moveDirect(c, id); err != nil {
		t.Fatal(err)
	}
}

func (p *directPair) moveDirect(c *pathswitch.Conn, id byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p.note("client %d: direct open", id)
	s, err := p.a.Open(ctx, "b", nil)
	if err != nil {
		p.note("client %d: direct open: %v", id, err)
		return err
	}
	p.note("client %d: direct opened", id)
	e, err := c.Move(p.wrap(s), "direct", func(e uint64) []byte { return []byte{id, byte(e)} })
	p.note("client %d: moved to direct epoch %d: %v", id, e, err)
	return err
}

// killDirect closes every direct connection a punched: the direct path dies.
func (p *directPair) killDirect() {
	p.note("the direct path dies")
	p.mu.Lock()
	conns := append([]*quic.Conn(nil), p.conns...)
	p.mu.Unlock()
	for _, q := range conns { // p.mu not held: a close waits for the connection's end
		_ = q.CloseWithError(0, "the direct path dies")
	}
}

func randBytes(n int, seed uint64) []byte {
	b := make([]byte, n)
	r := rand.New(rand.NewPCG(seed, 1))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// exchange writes a to c and b to s, a direction's end after each, and
// checks what each end reads; mid runs after the first half of a went.
func exchange(t *testing.T, c, s *pathswitch.Conn, a, b []byte, mid func()) {
	t.Helper()
	if _, err := exchangeErr(c, s, a, b, len(a)/2, mid, nil); err != nil {
		t.Fatal(err)
	}
}

// exchangeErr is exchange returning what failed, and the longest wait of
// either end's reads for its next bytes (a stall); mid runs after a[:cut]
// went, and pace (if not nil) after each of b's reads (a slow reader).
func exchangeErr(c, s *pathswitch.Conn, a, b []byte, cut int, mid, pace func()) (time.Duration, error) {
	var wg sync.WaitGroup
	var gotS, gotC []byte
	var errS, errC, errW error
	var gapS, gapC time.Duration
	wg.Add(3)
	go func() { defer wg.Done(); gotS, gapS, errS = readAllGap(s, pace) }()
	go func() { defer wg.Done(); gotC, gapC, errC = readAllGap(c, nil) }()
	go func() { defer wg.Done(); _, _ = s.Write(b); _ = s.CloseWrite() }()
	if _, err := c.Write(a[:cut]); err != nil {
		errW = fmt.Errorf("a's write of the first half: %w", err)
	}
	mid()
	if _, err := c.Write(a[cut:]); err != nil && errW == nil {
		errW = fmt.Errorf("a's write of the second half: %w", err)
	}
	_ = c.CloseWrite()
	wg.Wait()
	gap := max(gapS, gapC)
	if errS != nil || !bytes.Equal(gotS, a) {
		return gap, fmt.Errorf("b read %d of %d bytes: %v (a read %d: %v; %v; a: %s; b: %s)", len(gotS), len(a), errS, len(gotC), errC, errW, state(c), state(s))
	}
	if errC != nil || !bytes.Equal(gotC, b) {
		return gap, fmt.Errorf("a read %d of %d bytes: %v (%v; a: %s; b: %s)", len(gotC), len(b), errC, errW, state(c), state(s))
	}
	return gap, errW
}

// readAllGap is io.ReadAll that also returns the longest time a Read
// waited; pace (if not nil) runs after each Read.
func readAllGap(r io.Reader, pace func()) ([]byte, time.Duration, error) {
	var out []byte
	var gap time.Duration
	buf := make([]byte, 64<<10)
	for {
		t0 := time.Now()
		n, err := r.Read(buf)
		gap = max(gap, time.Since(t0))
		out = append(out, buf[:n]...)
		if pace != nil {
			pace()
		}
		if err == io.EOF {
			return out, gap, nil
		}
		if err != nil {
			return out, gap, err
		}
	}
}

// TestDirectPairSwitching: two sessions of one machine pair move from the
// relayed path to the direct one mid-transfer (on one direct QUIC
// connection, punched on b's shared Transport), then the direct
// connection dies and both fall back to the relay: every byte arrives,
// once, in order.
// In a synctest bubble over simnet (newSimPair), with no faults, on one P
// as TestSimPathLoss.
// serial: sets GOMAXPROCS (on more Ps the race detector's runtime crashed in this bubble 1 run in 5: SIGSEGV, SIGBUS or a TSan CHECK, go1.26.1 and go1.26.9 darwin/arm64)
func TestDirectPairSwitching(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		p := newSimPair(t, 1, simnet.DatagramFaults{}, false, wall)
		const n = 4 << 20
		type sess struct{ c, s *pathswitch.Conn }
		var ss []sess
		for id := range byte(2) {
			c, s := p.session(t, id)
			ss = append(ss, sess{c, s})
		}
		var wg sync.WaitGroup
		for id, x := range ss {
			wg.Add(1)
			go func() {
				defer wg.Done()
				exchange(t, x.c, x.s, randBytes(n, uint64(id)), randBytes(n, uint64(id)+10), func() {
					p.direct(t, x.c, byte(id))
				})
			}()
		}
		wg.Wait()
		if got := p.punches.Load(); got != 1 {
			t.Fatalf("%d punches for one machine pair, want 1 (one direct connection)", got)
		}
		for _, x := range ss {
			if x.c.Path() != "direct" {
				t.Fatalf("path %q, want direct", x.c.Path())
			}
		}

		// the direct path dies: new sessions' bytes fall back to the relay
		c, s := p.session(t, 7)
		exchange(t, c, s, randBytes(n, 70), randBytes(n, 71), func() {
			p.direct(t, c, 7)
			time.Sleep(10 * time.Millisecond)
			p.killDirect()
		})
		if c.Path() != "relay" {
			t.Fatalf("path %q after the direct path died, want relay", c.Path())
		}
	})
}
