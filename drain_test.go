// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// pattern is n bytes of a session's stream: byte i is i mod 251 + seed.
func pattern(n int, seed byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i%251) + seed
	}
	return b
}

// TestGoAwayDrainKeepsTails: sessions open on a connection that goes
// away finish intact, the last one too: the connection closes only after
// their tails and CLOSE frames went out.
func TestGoAwayDrainKeepsTails(t *testing.T) {
	const n, sessions = 2 << 20, 8
	release := make(chan struct{})
	accept := func(h []byte, s *Session) {
		<-release
		_, _ = s.Write(pattern(n, h[0]))
		_ = s.Close()
	}
	dm, lm := v2muxPair(t, accept, Config{Auth: testToken}, Config{Auth: testToken})
	var ss []*Session
	for i := range sessions {
		s, err := openV2(dm, string(rune('a'+i)))
		if err != nil {
			t.Fatal(err)
		}
		ss = append(ss, s)
	}
	waitUntil(t, func() bool { return lm.Sessions() == sessions })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	drained := make(chan error, 1)
	go func() { drained <- lm.Drain(ctx) }()
	waitUntil(t, lm.c.isGoingAway)
	close(release)
	var wg sync.WaitGroup
	var intact atomic.Int32
	for i, s := range ss {
		wg.Go(func() {
			b, err := io.ReadAll(s)
			if err == nil && bytes.Equal(b, pattern(n, byte('a'+i))) {
				intact.Add(1)
			} else {
				t.Logf("session %d: %d bytes, %v", i, len(b), err)
			}
		})
	}
	wg.Wait()
	if intact.Load() != sessions {
		t.Fatalf("%d of %d sessions intact", intact.Load(), sessions)
	}
	select {
	case err := <-drained:
		if err != nil {
			t.Fatalf("Drain: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the leaving connection did not close")
	}
}

// TestCrossedOpenRunsOnTheLeavingConnection: an OPEN the peer sent before
// it read this side's GOAWAY is a session like the others (never refused):
// it runs, and the connection closes once it ended.
func TestCrossedOpenRunsOnTheLeavingConnection(t *testing.T) {
	c, s := v2pair(t, v2cfg, v2cfg)
	dm, lm := NewMux(c), NewMux(s)
	go func() { _ = dm.Serve(nil) }()
	sess, err := openV2(dm, "x") // waits unread at the listener
	if err != nil {
		t.Fatal(err)
	}
	if err := lm.goAway(time.Now().Add(30*time.Second), GoAwayDrain, ""); err != nil {
		t.Fatal(err)
	}
	go func() { _ = lm.Serve(v2echo) }()
	if _, err := sess.Write([]byte("hi")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 2)
	if _, err := io.ReadFull(sess, b); err != nil || string(b) != "hi" {
		t.Fatalf("crossed session: %q %v", b, err)
	}
	if _, err := openV2(dm, "y"); !errors.Is(err, ErrGoAway) {
		t.Fatalf("open after GOAWAY: %v", err)
	}
	_ = sess.Close()
	select {
	case <-lm.c.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the leaving connection did not close after its last session")
	}
}

// echoListener serves v2echo on a TCP listener and records each Mux.
func echoListener(t *testing.T) (addr string, muxes func() []*Mux, accepted *atomic.Int32) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var mu sync.Mutex
	var ms []*Mux
	accepted = new(atomic.Int32)
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				c, _, err := Server(context.Background(), nc, v2cfg)
				if err != nil {
					_ = nc.Close()
					return
				}
				accepted.Add(1)
				m := NewMux(c)
				mu.Lock()
				ms = append(ms, m)
				mu.Unlock()
				t.Cleanup(func() { _ = m.Close() })
				_ = m.Serve(v2echo)
			}()
		}
	}()
	return ln.Addr().String(), func() []*Mux {
		mu.Lock()
		defer mu.Unlock()
		return append([]*Mux(nil), ms...)
	}, accepted
}

func echoOK(t *testing.T, s *Session) {
	t.Helper()
	if _, err := s.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(s, b); err != nil || string(b) != "ping" {
		t.Fatalf("echo %q %v", b, err)
	}
}

// TestPoolReplacesConnectionsGoingAway: a Pool at Max whose every
// connection is going away opens new sessions on new connections (going
// away ones do not count against Max), while the old sessions run on.
//
// The listener counts a connection once it sent its reply, before the
// dialer read it: the last dial is held there (replyHeldConn) until the
// listener counted it, as a slow dialer would be, so the Pool has yet
// to add it when accepted reaches 4.
func TestPoolReplacesConnectionsGoingAway(t *testing.T) {
	addr, muxes, accepted := echoListener(t)
	var dials atomic.Int32
	release := make(chan struct{})
	unhold := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unhold)
	p := mustPool(t, PoolConfig{
		Link: v2cfg,
		Dial: func(ctx context.Context) (net.Conn, error) {
			nc, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
			if err != nil || dials.Add(1) != 4 {
				return nc, err
			}
			return &replyHeldConn{TCPConn: nc.(*net.TCPConn), release: release}, nil
		},
		Max:  2,
		Grow: func(st PoolStats) bool { return st.Sessions >= 2*st.Conns },
	})
	defer p.Close() //nolint:errcheck
	ctx := context.Background()
	var old []*Session
	for range 4 {
		s, err := p.Open(ctx, []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		echoOK(t, s)
		old = append(old, s)
	}
	waitUntil(t, func() bool { return accepted.Load() == 2 })
	for _, m := range muxes() {
		_ = m.goAway(time.Now().Add(30*time.Second), GoAwayDrain, "")
	}
	waitUntil(t, func() bool { return p.Stats().Conns == 0 })
	for range 4 {
		s, err := p.Open(ctx, []byte("x"))
		if err != nil {
			t.Fatalf("open with every connection going away: %v", err)
		}
		echoOK(t, s)
		defer s.Close() //nolint:errcheck
	}
	for _, s := range old {
		echoOK(t, s)
		_ = s.Close()
	}
	// the second new one is a growth dial in the background (GrowWait):
	// the sessions above may all have gone on the first
	waitUntil(t, func() bool { return accepted.Load() == 4 })
	unhold()
	waitUntil(t, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.dials == 0 && !p.growing })
	if n := p.Stats().Conns; n != 2 {
		t.Fatalf("%d connections, want 2 new ones", n)
	}
	if n := accepted.Load(); n != 4 {
		t.Fatalf("%d connections accepted, want 4", n)
	}
}

// replyHeldConn holds its first read (the listener's reply) until
// released.
type replyHeldConn struct {
	*net.TCPConn
	release chan struct{}
	once    sync.Once
}

func (c *replyHeldConn) Read(b []byte) (int, error) {
	c.once.Do(func() { <-c.release })
	return c.TCPConn.Read(b)
}

// TestPoolGrowsInTheBackground: a growth dial holds up the Open that
// started it for GrowWait at most, which then takes a connection that is
// up; the new connection takes the next sessions once up.
func TestPoolGrowsInTheBackground(t *testing.T) {
	addr, _, accepted := echoListener(t)
	var dials atomic.Int32
	hold := make(chan struct{})
	p := mustPool(t, PoolConfig{
		Link: v2cfg,
		Dial: func(ctx context.Context) (net.Conn, error) {
			if dials.Add(1) == 2 {
				select {
				case <-hold:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
		Max:      2,
		Grow:     func(st PoolStats) bool { return st.Sessions >= st.Conns },
		GrowWait: 200 * time.Millisecond,
	})
	defer p.Close() //nolint:errcheck
	s1, err := p.Open(context.Background(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	echoOK(t, s1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	s2, err := p.Open(ctx, []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Open waited %v for a growth dial", d)
	}
	echoOK(t, s2)
	if dials.Load() != 2 {
		t.Fatalf("%d dials, want the growth dial started", dials.Load())
	}
	close(hold)
	waitUntil(t, func() bool { return accepted.Load() == 2 && p.Stats().Conns == 2 })
	s3, err := p.Open(context.Background(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	echoOK(t, s3)
	if st := p.Stats(); st.Conns != 2 || st.Sessions != 3 {
		t.Fatalf("stats %+v", st)
	}
}

// gatedConn holds its writes once armed, until released: the frames
// written meanwhile wait in the link's buffer.
type gatedConn struct {
	*net.TCPConn
	armed   atomic.Bool
	entered chan struct{} // a write is held
	release chan struct{}
	once    sync.Once
}

func (c *gatedConn) Write(b []byte) (int, error) {
	if c.armed.Load() {
		c.once.Do(func() { close(c.entered) })
		<-c.release
	}
	return c.TCPConn.Write(b)
}

// TestPoolCloseKeepsEndedSessionsTails: Pool.Close after a session's
// Write and Close returned, its bytes still in the link's buffer, does
// not cut them: the peer reads every byte, then io.EOF.
func TestPoolCloseKeepsEndedSessionsTails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	type result struct {
		b   []byte
		err error
	}
	got := make(chan result, 1)
	go func() {
		nc, err := ln.Accept()
		if err != nil {
			return
		}
		c, _, err := Server(context.Background(), nc, v2cfg)
		if err != nil {
			return
		}
		m := NewMux(c)
		defer m.Close()
		_ = m.Serve(func(_ []byte, s *Session) {
			b, err := io.ReadAll(s)
			got <- result{b, err}
		})
	}()
	gc := &gatedConn{entered: make(chan struct{}), release: make(chan struct{})}
	p := mustPool(t, PoolConfig{Link: v2cfg, Dial: func(ctx context.Context) (net.Conn, error) {
		nc, err := (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
		if err != nil {
			return nil, err
		}
		gc.TCPConn = nc.(*net.TCPConn)
		return gc, nil
	}})
	s, err := p.Open(context.Background(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	head, tail := pattern(1000, 1), pattern(1000, 2)
	gc.armed.Store(true)
	go func() { _, _ = s.Write(head) }() // writes inline: held
	<-gc.entered
	if _, err := s.Write(tail); err != nil { // buffered behind the held write
		t.Fatal(err)
	}
	_ = s.Close()
	_ = p.Close()
	close(gc.release)
	r := <-got
	if r.err != nil || !bytes.Equal(r.b, append(head, tail...)) {
		t.Fatalf("peer read %d of %d bytes (intact: %v), then %v; want every byte, then io.EOF",
			len(r.b), len(head)+len(tail), bytes.Equal(r.b, append(head, tail...)), r.err)
	}
}

// TestDrainDeadlineAbortsReachABusyPeer: the ABORTs a drain's deadline
// sends reach the peer although the peer keeps writing on the leaving
// connection: the connection closes gracefully (its write side first),
// never with bytes unread, whose reset would drop the ABORTs before the
// peer read them.
func TestDrainDeadlineAbortsReachABusyPeer(t *testing.T) {
	for i := range 20 {
		hold := make(chan struct{})
		accept := func(h []byte, s *Session) {
			if string(h) == "sink" {
				_, _ = io.Copy(io.Discard, s)
				return
			}
			<-hold
		}
		dm, lm := v2muxPair(t, accept, Config{Auth: testToken}, Config{Auth: testToken})
		held, err := openV2(dm, "held")
		if err != nil {
			t.Fatal(err)
		}
		sink, err := openV2(dm, "sink")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			b := make([]byte, 16<<10)
			for {
				if _, err := sink.Write(b); err != nil {
					return
				}
			}
		}()
		waitUntil(t, func() bool { return lm.Sessions() == 2 })
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_ = lm.Drain(ctx)
		cancel()
		_ = held.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, err = held.Read(make([]byte, 1))
		var a *Abort
		if !errors.As(err, &a) || a.Code != CodeDrainDeadline {
			t.Fatalf("run %d: the held session at the drain's deadline: %v, want aborted drain deadline", i, err)
		}
		close(hold)
	}
}

// A ping buffered before the GOAWAY is not the drain barrier's, even with
// the GOAWAY's clock reading (a coarse clock); the next one is (spec/README.md
// "Design of the fixes", finding 5).
func TestPingBeforeGoAwayIsNotTheBarrier(t *testing.T) {
	a, raw := net.Pipe()
	c := newTestConn(a, testWindow, testWindow)
	t.Cleanup(func() { _ = c.Close(); _ = raw.Close() })
	recv := make(chan rxFrame)
	go func() {
		for {
			f, err := c.recvFrame()
			if err != nil {
				return
			}
			recv <- f
		}
	}()
	// readPing reads c's next frame, a ping, and returns its time.
	readPing := func() []byte {
		b := make([]byte, 5+pingLen)
		if _, err := io.ReadFull(raw, b); err != nil || b[4] != typePing {
			t.Fatalf("ping: %x, %v", b, err)
		}
		return b[5:]
	}
	// pong answers at, then a message after it: once Recv returns the
	// message, c applied the pong.
	pong := func(at []byte) {
		if _, err := raw.Write(append(frame(pingLen, typePong, at...), frame(1, typeMsg, 'm')...)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-recv:
		case <-time.After(10 * time.Second): // a hang's bound
			t.Fatal("the message after the pong never came")
		}
	}

	c.ping()
	at := readPing()
	c.goAwayAt.Store(int64(binary.BigEndian.Uint64(at))) // GoAway read the clock as the ping did
	errc := make(chan error, 1)
	go func() { errc <- c.goAway(time.Second, GoAwayDrain, "") }()
	if _, err := io.ReadFull(raw, make([]byte, 5+6)); err != nil { // drain_ms, mark, code
		t.Fatal(err)
	}
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	pong(at)
	if closed(c.drained) {
		t.Fatal("the pong of a ping buffered before the GOAWAY closed Drained")
	}
	c.ping()
	pong(readPing())
	if !closed(c.drained) {
		t.Fatal("the pong of a ping buffered after the GOAWAY left Drained open")
	}
}

// TestCloseWriteSyncOnALeavingConnection: the peer's FIN came first, so
// the CLOSE ends the session and the draining connection then closes
// (Mux.leave); CloseWriteSync still returns nil: its ping went with the
// CLOSE (spec/Join.tla DrainNeverResets). CloseWrite then
// Sync failed: Sync's ping came after the connection's write side shut.
func TestCloseWriteSyncOnALeavingConnection(t *testing.T) {
	for i := range 50 {
		accepted := make(chan *Session, 1)
		dm, lm := v2muxPair(t, func(_ []byte, s *Session) { accepted <- s }, v2cfg, v2cfg)
		o, err := openV2(dm, "x")
		if err != nil {
			t.Fatal(err)
		}
		if err := o.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		s := <-accepted
		if b, err := io.ReadAll(s); err != nil || len(b) != 0 { // the peer's FIN read
			t.Fatalf("read %q, %v", b, err)
		}
		drained := make(chan error, 1)
		go func() { drained <- lm.Drain(context.Background()) }()
		waitUntil(t, func() bool { return closed(lm.c.drained) }) // the peer read the GOAWAY
		read := make(chan error, 1)
		go func() { // the opener's reader takes the end: its ENDACK goes
			b, err := io.ReadAll(o)
			if err == nil && len(b) != 0 {
				err = errors.New("the opener read bytes")
			}
			read <- err
		}()
		if err := s.CloseWriteSync(); err != nil {
			t.Fatalf("round %d: CloseWriteSync on a leaving connection: %v", i, err)
		}
		if err := <-read; err != nil {
			t.Fatalf("the opener's read: %v", err)
		}
		if err := <-drained; err != nil {
			t.Fatalf("Drain: %v", err)
		}
		_ = dm.Close()
	}
}

// TestDrainDeadlineAbortsAHeldSession: the smallest cut that aborts a
// session (spec/Link.tla CutForget, CutSend), for make spec-traces: the
// busy-peer test above is too long to trace each night.
func TestDrainDeadlineAbortsAHeldSession(t *testing.T) {
	hold := make(chan struct{})
	defer close(hold)
	dm, lm := v2muxPair(t, func(_ []byte, _ *Session) { <-hold }, Config{Auth: testToken}, Config{Auth: testToken})
	held, err := openV2(dm, "held")
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return lm.Sessions() == 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	_ = lm.Drain(ctx)
	cancel()
	_ = held.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, err = held.Read(make([]byte, 1))
	var a *Abort
	if !errors.As(err, &a) || a.Code != CodeDrainDeadline {
		t.Fatalf("the held session at the drain's deadline: %v, want aborted drain deadline", err)
	}
}

// TestOpenReadAfterTheCutsSnapshotIsRefused: an OPEN that crossed the
// GOAWAY and is read once a drain deadline's cut took its snapshot (its
// ABORTs going out) is refused before the write side shuts: its opener
// reads the refusal (CodeDraining), not the connection's end (spec/Link.tla
// OpensAnswered, mutants open-after-goaway-unanswered and
// shut-before-refusal).
// serial: sets the package variable testHookAbortForgot
func TestOpenReadAfterTheCutsSnapshotIsRefused(t *testing.T) {
	c, s := v2pair(t, v2cfg, v2cfg)
	dm, lm := NewMux(c), NewMux(s)
	hold := make(chan struct{})
	defer close(hold)
	go func() { _ = lm.Serve(func(_ []byte, _ *Session) { <-hold }) }()
	// dm's receive loop waits: it reads no GOAWAY, so it opens again later.
	if _, err := openV2(dm, "held"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return lm.Sessions() == 1 })
	var once sync.Once
	crossed := make(chan *Session, 1)
	abortForgot := func() {
		once.Do(func() { // the cut's ABORT of "held": its snapshot is taken
			s, err := openV2(dm, "crossed")
			if err != nil {
				t.Error(err)
			}
			// lm's receive loop read the OPEN: refused, or a session (the code before)
			for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
				lm.mu.Lock()
				read := lm.refusing || len(lm.sess) == 2
				lm.mu.Unlock()
				if read {
					break
				}
			}
			crossed <- s
		})
	}
	testHookAbortForgot.Store(&abortForgot)
	t.Cleanup(func() { testHookAbortForgot.Store(nil) })
	if err := lm.goAway(time.Now().Add(20*time.Millisecond), GoAwayDrain, ""); err != nil {
		t.Fatal(err)
	}
	sess := <-crossed
	go func() { _ = dm.Serve(nil) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var a *Abort
	if err := sess.Answered(ctx); !errors.As(err, &a) || !a.Refused || a.Code != CodeDraining {
		t.Fatalf("an OPEN read after the cut's snapshot: %v, want refused (draining)", err)
	}
	<-lm.c.Done()
}

// TestDrainReturnsAfterTheCutItRaced: a drain's deadline fires twice (its
// timer and Drain's ctx); the cut that comes second returns only once
// the first one's ABORTs went out and the connection closed. A Drain
// that returned before let its caller close what the session was joined
// to first (a relay letting its agents go once its clients drained), so
// the peer read that end, not the drain's deadline.
func TestDrainReturnsAfterTheCutItRaced(t *testing.T) {
	a, b := tcpPair(t)
	gc := &gatedConn{TCPConn: b.(*net.TCPConn), entered: make(chan struct{}), release: make(chan struct{})}
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), gc, Config{Auth: testToken})
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), a, Config{Auth: testToken})
	if err != nil {
		t.Fatal(err)
	}
	lm, dm := NewMux(<-sc), NewMux(cc)
	t.Cleanup(func() { _ = dm.Close(); _ = lm.Close() })
	hold := make(chan struct{})
	defer close(hold)
	go func() { _ = lm.Serve(func(_ []byte, _ *Session) { <-hold }) }()
	go func() { _ = dm.Serve(nil) }()
	if _, err := dm.Open(context.Background(), []byte("held")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return lm.Sessions() == 1 })
	if err := lm.Conn().goAway(0, GoAwayDrain, ""); err != nil { // a cut follows a GOAWAY (spec/Link.tla CutBegin)
		t.Fatal(err)
	}
	gc.armed.Store(true) // the first cut's ABORT waits here
	go lm.cut()
	<-gc.entered
	time.AfterFunc(200*time.Millisecond, func() { close(gc.release) })
	lm.cut()
	// The first cut's ABORT was let go before this one returned. Not
	// "the first cut returned": its goroutine notes that after the cut's
	// end wakes this one, so under -race this one could look first.
	select {
	case <-gc.release:
	default:
		t.Fatal("the second cut returned while the first was still sending its ABORTs")
	}
}

// TestDrainDeadlineKeepsAnEndedSessionsClose: a drain's deadline that
// finds no session open still writes what is buffered before it closes
// (closeFlushed): the CLOSE of a session that ended just before, its
// write held behind another, reaches the peer, which reads io.EOF, not
// the connection's end (spec/README.md "The drain's cut", finding F2).
func TestDrainDeadlineKeepsAnEndedSessionsClose(t *testing.T) {
	a, b := tcpPair(t)
	gc := &gatedConn{TCPConn: b.(*net.TCPConn), entered: make(chan struct{}), release: make(chan struct{})}
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), gc, Config{Auth: testToken})
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), a, Config{Auth: testToken})
	if err != nil {
		t.Fatal(err)
	}
	lm, dm := NewMux(<-sc), NewMux(cc)
	t.Cleanup(func() { _ = dm.Close(); _ = lm.Close() })
	accepted := make(chan *Session, 1)
	go func() { _ = lm.Serve(func(_ []byte, s *Session) { accepted <- s }) }()
	go func() { _ = dm.Serve(nil) }()
	ds, err := dm.Open(context.Background(), []byte("ends"))
	if err != nil {
		t.Fatal(err)
	}
	ls := <-accepted
	if err := lm.Conn().goAway(0, GoAwayDrain, ""); err != nil { // a cut follows a GOAWAY
		t.Fatal(err)
	}
	gc.armed.Store(true)
	go lm.Conn().ping() // the write in flight, held: what follows is buffered behind it
	<-gc.entered
	_ = ls.Close() // its CLOSE buffered, the session dropped
	waitUntil(t, func() bool { return lm.Sessions() == 0 })
	time.AfterFunc(200*time.Millisecond, func() { close(gc.release) })
	lm.cut()
	_ = ds.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := ds.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("the session closed before the drain's deadline: the peer read %v, want io.EOF", err)
	}
}

// An Open racing the peer's drain of an idle connection fails ErrGoAway,
// as one after it does (Drain's doc: the peer's Open fails ErrGoAway), so
// its caller opens elsewhere: the GOAWAY read and the connection's close
// land between Open's GOAWAY check and its session's add. The code before
// returned the closed Mux's net.ErrClosed ("use of closed network
// connection": a relay restart's client read a cut on a connection the
// old process took and drained).
// serial: sets the package variable testHookOpenChecked
func TestOpenRacingThePeersDrainFailsGoAway(t *testing.T) {
	dm, lm := v2muxPair(t, v2echo, v2cfg, v2cfg)
	hook := func() {
		testHookOpenChecked.Store(nil)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := lm.Drain(ctx); err != nil { // returns once this side read the GOAWAY (its pong) and the close
			t.Errorf("drain: %v", err)
		}
		<-dm.c.Done()
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			dm.mu.Lock()
			done := dm.done
			dm.mu.Unlock()
			if done { // Serve ended
				return
			}
		}
		t.Error("Serve did not end")
	}
	testHookOpenChecked.Store(&hook)
	t.Cleanup(func() { testHookOpenChecked.Store(nil) })
	if _, err := dm.Open(context.Background(), []byte("a")); !errors.Is(err, ErrGoAway) {
		t.Fatalf("Open racing the peer's drain: %v, want ErrGoAway", err)
	}
}

// TestLeavingConnectionWaitsForAHeldEndAck: a join (HoldEndAck) passes
// the far end's END on before the far end's ENDACK of the opener's END
// comes back; the opener takes that END and acknowledges it, so the
// session ended here and no ENDACK of this side's is awaited. A leaving
// connection closed then lost the held ENDACK: the opener's
// CloseWriteSync failed though every byte arrived (a relayed pipe
// across a replica's drain exited as reset with the whole stream back). It closes
// once the held ENDACK went (mutant leave-ignores-held-ack).
func TestLeavingConnectionWaitsForAHeldEndAck(t *testing.T) {
	for i := range 50 {
		accepted := make(chan *Session, 1)
		dm, lm := v2muxPair(t, func(_ []byte, s *Session) { s.HoldEndAck(); accepted <- s }, v2cfg, v2cfg)
		o, err := openV2(dm, "x")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := o.Write([]byte("tail")); err != nil {
			t.Fatal(err)
		}
		synced := make(chan error, 1)
		go func() { synced <- o.CloseWriteSync() }()
		s := <-accepted
		if b, err := io.ReadAll(s); err != nil || string(b) != "tail" { // the opener's END taken, its ENDACK held
			t.Fatalf("read %q, %v", b, err)
		}
		drained := make(chan error, 1)
		go func() { drained <- lm.Drain(context.Background()) }()
		waitUntil(t, func() bool { return closed(lm.c.drained) }) // the peer read the GOAWAY
		if err := s.CloseWrite(); err != nil {                    // the far end's END passed on: the session ended here
			t.Fatal(err)
		}
		if b, err := io.ReadAll(o); err != nil || len(b) != 0 { // the opener's ENDACK of it goes
			t.Fatalf("the opener's read: %q, %v", b, err)
		}
		waitUntil(t, func() bool { return lm.Sessions() == 0 })
		select {
		case <-lm.c.Done():
			t.Fatalf("round %d: the leaving connection closed with a held ENDACK owed", i)
		case err := <-synced:
			t.Fatalf("round %d: CloseWriteSync returned %v before the held ENDACK went", i, err)
		case <-time.After(100 * time.Millisecond):
		}
		s.AckEnd() // the far end's ENDACK came back: the join passes it on
		if err := <-synced; err != nil {
			t.Fatalf("round %d: CloseWriteSync: %v", i, err)
		}
		if err := <-drained; err != nil {
			t.Fatalf("Drain: %v", err)
		}
		_ = dm.Close()
	}
}

// TestPoolDrainEndKeepsEndedSessionsTails: Pool.Drain whose ctx ends
// while an old connection still carries an ended session's tail and
// CLOSE in its buffer (its write held behind another) ends that
// connection as Mux.Drain does (the cut: what is buffered goes out
// first), so the peer reads every byte, then io.EOF. The code before
// closed it at once: the peer read the connection's end, though the
// session's Write and Close had returned nil.
func TestPoolDrainEndKeepsEndedSessionsTails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	type result struct {
		b   []byte
		err error
	}
	got := make(chan result, 1)
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				c, _, err := Server(context.Background(), nc, v2cfg)
				if err != nil {
					return
				}
				m := NewMux(c)
				defer m.Close()
				_ = m.Serve(func(_ []byte, s *Session) {
					b, err := io.ReadAll(s)
					got <- result{b, err}
				})
			}()
		}
	}()
	gc := &gatedConn{entered: make(chan struct{}), release: make(chan struct{})}
	var dials atomic.Int32
	p := mustPool(t, PoolConfig{Link: v2cfg, Dial: func(ctx context.Context) (net.Conn, error) {
		nc, err := (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
		if err != nil || dials.Add(1) > 1 {
			return nc, err
		}
		gc.TCPConn = nc.(*net.TCPConn)
		return gc, nil
	}})
	defer p.Close() //nolint:errcheck
	s, err := p.Open(context.Background(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	old := p.Stats()
	if old.Conns != 1 {
		t.Fatalf("%d connections, want 1", old.Conns)
	}
	p.mu.Lock()
	om := p.conns[0]
	p.mu.Unlock()
	head, tail := pattern(1000, 1), pattern(1000, 2)
	gc.armed.Store(true)
	go func() { _, _ = s.Write(head) }() // writes inline: held
	<-gc.entered
	if _, err := s.Write(tail); err != nil { // buffered behind the held write
		t.Fatal(err)
	}
	_ = s.Close()
	ctx, cancel := context.WithCancel(context.Background())
	drained := make(chan error, 1)
	go func() { drained <- p.Drain(ctx) }()
	waitUntil(t, func() bool { return om.c.isGoingAway() && dials.Load() == 2 })
	time.AfterFunc(200*time.Millisecond, func() { close(gc.release) })
	cancel()
	if err := <-drained; !errors.Is(err, context.Canceled) {
		t.Fatalf("Drain: %v, want context.Canceled", err)
	}
	var r result
	select {
	case r = <-got:
	case <-time.After(10 * time.Second):
		t.Fatal("the peer's session never ended")
	}
	if r.err != nil || !bytes.Equal(r.b, append(head, tail...)) {
		t.Fatalf("peer read %d of %d bytes, then %v; want every byte, then io.EOF",
			len(r.b), len(head)+len(tail), r.err)
	}
}
