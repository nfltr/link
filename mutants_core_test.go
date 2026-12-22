// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Tests that pin, each at its step, what the code mutants of
// spec/code-mutants.txt named below changed.

// rawFrame is one frame as written on the wire.
type rawFrame struct {
	typ  byte
	body []byte
}

// readRawFrames reads frames from r onto the returned channel until r
// fails.
func readRawFrames(r io.Reader) <-chan rawFrame {
	ch := make(chan rawFrame, 64)
	go func() {
		defer close(ch)
		var h [5]byte
		for {
			if _, err := io.ReadFull(r, h[:]); err != nil {
				return
			}
			b := make([]byte, binary.BigEndian.Uint32(h[:4]))
			if _, err := io.ReadFull(r, b); err != nil {
				return
			}
			ch <- rawFrame{h[4], b}
		}
	}()
	return ch
}

// nextRawFrame is the next frame from ch, failing the test as action's
// once none comes (the bubble's clock: a bounded wait).
func nextRawFrame(t *testing.T, ch <-chan rawFrame, action string) rawFrame {
	t.Helper()
	select {
	case f, ok := <-ch:
		if !ok {
			t.Fatalf("%s: the connection ended before the frame", action)
		}
		return f
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: no frame written in 10 s", action)
	}
	return rawFrame{}
}

// TestPingAfterGoAwayIsTimedPastIt: Trace.tla:Ping — a ping buffered
// after this side's GOAWAY carries a time past goAwayAt even on a clock
// that has not moved since (the bubble's), so its pong closes Drained
// (mutant ping-before-goaway-time).
func TestPingAfterGoAwayIsTimedPastIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		c := newTestConn(a, testWindow, testWindow)
		defer func() { _ = c.Close(); _ = b.Close() }()
		frames := readRawFrames(b)
		if err := c.goAway(0, GoAwayDrain, ""); err != nil {
			t.Fatal(err)
		}
		if f := nextRawFrame(t, frames, "Trace.tla:GoAway"); f.typ != typeGoAway {
			t.Fatalf("Trace.tla:GoAway: frame type %d written, want the GOAWAY", f.typ)
		}
		c.ping()
		f := nextRawFrame(t, frames, "Trace.tla:Ping")
		if f.typ != typePing {
			t.Fatalf("Trace.tla:Ping: frame type %d written, want a ping", f.typ)
		}
		at, sent := c.goAwayAt.Load(), int64(binary.BigEndian.Uint64(f.body)) // #nosec G115 -- our own time
		if sent <= at {
			t.Fatalf("Trace.tla:Ping: a ping after the GOAWAY (at %d) carries time %d, want past it: its pong would not close Drained", at, sent)
		}
		synctest.Wait()
		select {
		case <-c.drained:
			t.Fatal("Drained closed before any pong")
		default:
		}
	})
}

// TestDrainOnAClockThatHasNotMoved: Trace.tla:GoAway — a GOAWAY sent on a
// clock that has not moved since the connection began (a synctest
// bubble's) still has a time, so its ping's pong closes Drained and Drain
// returns after one round trip, not at its deadline (a time of 0 read as
// no GOAWAY sent: every bubbled drain waited its whole bound; mutant
// goaway-at-zero).
func TestDrainOnAClockThatHasNotMoved(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dm, lm, _, _ := bubbleMuxes(t, nil)
		defer func() { _ = dm.Close(); _ = lm.Close() }()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		start := time.Now()
		if err := dm.Drain(ctx); err != nil {
			t.Fatalf("Trace.tla:GoAway: Drain: %v, want nil", err)
		}
		if d := time.Since(start); d != 0 {
			t.Fatalf("Trace.tla:GoAway: Drain of an idle connection took %v of the bubble's clock, want 0 (the GOAWAY's pong ends it)", d)
		}
	})
}

// TestGoAwayIsTimedAtOrPastEveryPingBeforeIt: Trace.tla:GoAway — on a
// clock that has not moved, pings buffered before the GOAWAY carry times
// ahead of the clock; the GOAWAY's time is at or past the last of them,
// so none of their pongs closes Drained (mutant goaway-before-ping-time).
func TestGoAwayIsTimedAtOrPastEveryPingBeforeIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		c := newTestConn(a, testWindow, testWindow)
		defer func() { _ = c.Close(); _ = b.Close() }()
		frames := readRawFrames(b)
		var last int64
		for range 3 {
			c.ping()
			f := nextRawFrame(t, frames, "Trace.tla:Ping")
			if f.typ != typePing {
				t.Fatalf("Trace.tla:Ping: frame type %d written, want a ping", f.typ)
			}
			last = int64(binary.BigEndian.Uint64(f.body)) // #nosec G115 -- our own time
		}
		if err := c.goAway(0, GoAwayDrain, ""); err != nil {
			t.Fatal(err)
		}
		if at := c.goAwayAt.Load(); at < last {
			t.Fatalf("Trace.tla:GoAway: the GOAWAY is timed %d, before the ping buffered ahead of it (%d): that ping's pong would close Drained", at, last)
		}
	})
}

// TestPongCoalescesOnlyAsTheLastFrame: Trace.tla:Pong — a pong replaces
// the one buffered before it only while that one is the buffer's last
// frame: past a frame buffered after it, the new pong goes after that
// frame (it answers a ping the peer sent after it), never in the old
// one's place (mutant pong-coalesce-any).
func TestPongCoalescesOnlyAsTheLastFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		c := newTestConn(a, testWindow, testWindow)
		defer func() { _ = c.Close(); _ = b.Close() }()
		pong := func(n byte) []byte { return []byte{0, 0, 0, 0, 0, 0, 0, n} }
		c.control(typePong, pong(0))
		synctest.Wait() // its write in flight, held: nobody reads b yet
		c.control(typePong, pong(1))
		if err := c.sendMsg([]byte("m")); err != nil {
			t.Fatal(err)
		}
		c.control(typePong, pong(2)) // after the message: its own frame
		if err := c.sendMsg([]byte("end")); err != nil {
			t.Fatal(err)
		}
		frames := readRawFrames(b)
		var got []string
		for {
			f := nextRawFrame(t, frames, "Trace.tla:Pong")
			switch f.typ {
			case typePong:
				got = append(got, "pong"+string('0'+f.body[pingLen-1]))
			case typeMsg:
				got = append(got, string(f.body))
			}
			if f.typ == typeMsg && string(f.body) == "end" {
				break
			}
			if len(got) > 8 {
				t.Fatalf("Trace.tla:Pong: frames %v, no end", got)
			}
		}
		want := []string{"pong0", "pong1", "m", "pong2", "end"}
		if len(got) != len(want) {
			t.Fatalf("Trace.tla:Pong: frames %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("Trace.tla:Pong: frames %v, want %v (a pong past a later frame took the earlier pong's place)", got, want)
			}
		}
	})
}

// TestLiveStartsWithNoPingWaiting: TraceLive.tla:Live — keepAlive starts
// with no ping waiting for its answer (pingAt -1): its first fire finds
// none (mutant live-starts-pinged).
// serial: sets the package variable testHookLiveFire
func TestLiveStartsWithNoPingWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		c := newTestConn(a, testWindow, testWindow)
		c.live = Liveness{Interval: time.Second, Timeout: time.Second}
		defer func() { _ = c.Close(); _ = b.Close() }()
		go func() { _, _ = io.Copy(io.Discard, b) }()
		fired := make(chan time.Duration, 1)
		h := func(fc *Conn, pingAt time.Duration) {
			if fc == c {
				select {
				case fired <- pingAt:
				default:
				}
			}
		}
		testHookLiveFire.Store(&h)
		defer testHookLiveFire.Store(nil)
		go c.keepAlive()
		select {
		case pingAt := <-fired:
			if pingAt != -1 {
				t.Fatalf("TraceLive.tla:Live: the first fire finds a ping sent at %v waiting, want none (-1)", pingAt)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("TraceLive.tla:Live: keepAlive's timer did not fire in 10 s")
		}
	})
}

// TestOpenRefusedForgetsItsCredit: Trace.tla:OpenRefused — an OPEN that
// waited for room and found the peer's GOAWAY read meanwhile is not sent,
// and its credit is gone as SendOpen returns ErrGoAway: the peer never
// heard of it, so it neither counts against the peer's max sessions nor
// holds its id (mutant open-refused-keeps-credit).
func TestOpenRefusedForgetsItsCredit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		c := newTestConn(a, testWindow, testWindow)
		defer func() { _ = c.Close(); _ = b.Close() }()
		if err := c.sendMsg([]byte("x")); err != nil {
			t.Fatal(err)
		}
		go func() { _ = c.flush() }()
		synctest.Wait() // the write in flight, held: nobody reads b yet
		// The buffer full: no room for the OPEN.
		if err := c.sendMsg(make([]byte, writeBuf-5)); err != nil {
			t.Fatal(err)
		}
		opened := make(chan error, 1)
		go func() { opened <- c.sendOpenFrame("s", nil) }()
		synctest.Wait() // the OPEN waits for room
		c.wmu.Lock()
		parked := len(c.waiters)
		c.wmu.Unlock()
		if parked != 1 {
			t.Fatalf("%d senders wait for room, want the OPEN", parked)
		}
		c.goingAway.Store(true) // the peer's GOAWAY read (recvFrame)
		go func() { _, _ = io.Copy(io.Discard, b) }()
		select {
		case err := <-opened:
			if !errors.Is(err, ErrGoAway) {
				t.Fatalf("Trace.tla:OpenRefused: SendOpen parked past the peer's GOAWAY: %v, want ErrGoAway", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("Trace.tla:OpenRefused: SendOpen still waits after the write in flight ended")
		}
		if c.credit.inUse("s") || c.credit.count(byUs) != 0 {
			t.Fatalf("Trace.tla:OpenRefused: the refused OPEN's credit lives (in use %v, %d opened by this side), want it forgotten", c.credit.inUse("s"), c.credit.count(byUs))
		}
	})
}

// TestCloseForgetsItsCreditAtOnce: Trace.tla:Close — the Conn's whole
// CLOSE (and a reset's) ends the session's credit as it is buffered, under
// wmu: an OPEN at the peer's max sessions that comes next is not refused
// for it (mutant close-keeps-credit).
func TestCloseForgetsItsCreditAtOnce(t *testing.T) {
	t.Parallel()

	for _, reset := range []bool{false, true} {
		a, b := net.Pipe()
		c := newTestConn(a, testWindow, testWindow)
		c.peerMaxSessions = 1
		if err := c.sendOpenFrame("s", nil); err != nil {
			t.Fatal(err)
		}
		var err error
		if reset {
			err = c.sendResetFrame("s")
		} else {
			err = c.sendCloseFrame("s", false)
		}
		if err != nil {
			t.Fatal(err)
		}
		if c.credit.inUse("s") || c.credit.count(byUs) != 0 {
			t.Fatalf("Trace.tla:Close (reset %v): the closed session's credit lives (in use %v, %d opened by this side)", reset, c.credit.inUse("s"), c.credit.count(byUs))
		}
		if err := c.sendOpenFrame("t", nil); err != nil {
			t.Fatalf("Trace.tla:Close (reset %v): an OPEN after the CLOSE at the peer's max sessions: %v", reset, err)
		}
		_, _ = c.Close(), b.Close()
	}
}

// TestOpenFailingToFlushDropsItsCredit: Trace.tla:Drop — an Open whose
// OPEN was buffered but failed to go out drops its session, and with it
// the session's credit: nothing else forgets it (mutant drop-keeps-credit).
func TestOpenFailingToFlushDropsItsCredit(t *testing.T) {
	t.Parallel()

	a, b := net.Pipe()
	c := newTestConn(a, testWindow, testWindow)
	defer func() { _ = c.Close() }()
	m := NewMux(c)
	_ = b.Close() // the OPEN's write fails
	if s, err := m.Open(context.Background(), []byte("h")); err == nil {
		t.Fatalf("Open over a connection whose peer closed: %v, want an error", s)
	}
	if m.Sessions() != 0 {
		t.Fatalf("Trace.tla:Drop: %d sessions after the failed Open, want 0", m.Sessions())
	}
	c.credit.mu.Lock()
	n := len(c.credit.sessions)
	c.credit.mu.Unlock()
	if n != 0 || c.credit.count(byUs) != 0 {
		t.Fatalf("Trace.tla:Drop: %d sessions' credit (%d opened by this side) after the failed Open dropped its session, want none", n, c.credit.count(byUs))
	}
}

// gatePipe is a net.Pipe end whose writes, once armed, wait for release
// (on a channel: durably blocked in a synctest bubble).
type gatePipe struct {
	net.Conn
	armed   atomic.Bool
	release chan struct{}
}

func (g *gatePipe) Write(b []byte) (int, error) {
	if g.armed.Load() {
		<-g.release
	}
	return g.Conn.Write(b)
}

// bubbleMuxes is a dialer's and a listener's Mux over a net.Pipe, in the
// caller's synctest bubble (FeatureChain both), Serving: the listener's
// accepted sessions go to accepted and are held until hold closes. Its
// writes go through gate. The caller closes both.
func bubbleMuxes(t *testing.T, hold <-chan struct{}) (dm, lm *Mux, gate *gatePipe, accepted <-chan *Session) {
	t.Helper()
	a, b := net.Pipe()
	gate = &gatePipe{Conn: b, release: make(chan struct{})}
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), gate, Config{Auth: testToken})
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), a, Config{Auth: testToken})
	if err != nil {
		t.Fatal(err)
	}
	s := <-sc
	if s == nil {
		t.FailNow()
	}
	dm, lm = NewMux(cc), NewMux(s)
	acc := make(chan *Session, 4)
	go func() { _ = lm.Serve(func(_ []byte, s *Session) { acc <- s; <-hold }) }()
	go func() { _ = dm.Serve(nil) }()
	return dm, lm, gate, acc
}

// TestCutFailsSessionsBeforeTheirAbort: Trace.tla:Cut — a drain's cut
// fails each open session with ErrDrainDeadline before its ABORT ends the
// session's credit: a write the end of its credit wakes reads that, never
// a plain closed pipe (mutant cut-keeps-sessions).
// serial: sets the package variable testHookAbortForgot
func TestCutFailsSessionsBeforeTheirAbort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		dm, lm, _, accepted := bubbleMuxes(t, hold)
		defer func() { close(hold); _ = dm.Close(); _ = lm.Close() }()
		if _, err := dm.Open(context.Background(), []byte("held")); err != nil {
			t.Fatal(err)
		}
		s := <-accepted
		var aborts int
		var failed []error
		abortForgot := func() { // the ABORT's credit just forgotten, under wmu
			aborts++
			if e := s.err.Load(); e != nil {
				failed = append(failed, *e)
			} else {
				failed = append(failed, nil)
			}
		}
		testHookAbortForgot.Store(&abortForgot)
		defer func() { testHookAbortForgot.Store(nil) }()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := lm.Drain(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Drain past its ctx's end: %v, want context.Canceled", err)
		}
		testHookAbortForgot.Store(nil)
		if aborts != 1 {
			t.Fatalf("Trace.tla:Cut: %d ABORTs sent, want the open session's one", aborts)
		}
		if !errors.Is(failed[0], ErrDrainDeadline) {
			t.Fatalf("Trace.tla:Cut: the session's error as its ABORT ended its credit: %v, want ErrDrainDeadline", failed[0])
		}
	})
}

// TestSecondCutWaitsForTheFirst: Trace.tla:CutWait — a drain's deadline
// cuts once: the cut that comes second (the drain's timer and Drain's
// ctx) sends no ABORT of its own and returns only once the first one
// ended (its ABORTs written, the connection closed).
// serial: sets the package variable testHookAbortForgot
func TestSecondCutWaitsForTheFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		dm, lm, gate, accepted := bubbleMuxes(t, hold)
		defer func() { close(hold); _ = dm.Close(); _ = lm.Close() }()
		if _, err := dm.Open(context.Background(), []byte("held")); err != nil {
			t.Fatal(err)
		}
		<-accepted
		if err := lm.Conn().goAway(0, GoAwayDrain, ""); err != nil { // a cut follows a GOAWAY (spec/Link.tla CutBegin)
			t.Fatal(err)
		}
		synctest.Wait()
		var aborts atomic.Int32
		abortForgot := func() { aborts.Add(1) }
		testHookAbortForgot.Store(&abortForgot)
		defer func() { testHookAbortForgot.Store(nil) }()
		gate.armed.Store(true) // the first cut's ABORT is held in its write
		first, second := make(chan struct{}), make(chan struct{})
		go func() { lm.cut(); close(first) }()
		synctest.Wait()
		go func() { lm.cut(); close(second) }()
		synctest.Wait()
		select {
		case <-second:
			t.Fatal("Trace.tla:CutWait: the second cut returned while the first was still sending its ABORTs")
		default:
		}
		if n := aborts.Load(); n != 1 {
			t.Fatalf("Trace.tla:CutWait: %d ABORTs for the one session, want the first cut's only", n)
		}
		close(gate.release)
		for _, ch := range []chan struct{}{first, second} {
			select {
			case <-ch:
			case <-time.After(10 * time.Second):
				t.Fatal("Trace.tla:CutWait: a cut did not return in 10 s after its ABORT went out")
			}
		}
		select {
		case <-lm.Conn().Done():
		default:
			t.Fatal("Trace.tla:CutEnd: the cuts returned with the connection open")
		}
	})
}

// TestDrainAtItsDeadlineClosesTheConnection: Trace.tla:CutEnd — a cut
// whose ABORT cannot be written (the peer reads nothing) still closes the
// connection once its 2 s bound passed, and returns (mutant
// cutend-no-close).
func TestDrainAtItsDeadlineClosesTheConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		dm, lm, gate, accepted := bubbleMuxes(t, hold)
		defer func() { close(hold); _ = dm.Close(); _ = lm.Close() }()
		if _, err := dm.Open(context.Background(), []byte("held")); err != nil {
			t.Fatal(err)
		}
		<-accepted
		if err := lm.Conn().goAway(0, GoAwayDrain, ""); err != nil { // a cut follows a GOAWAY (spec/Link.tla CutBegin)
			t.Fatal(err)
		}
		synctest.Wait()
		gate.armed.Store(true) // the cut's ABORT is held in its write
		lm.cut()
		select {
		case <-lm.Conn().Done():
		default:
			t.Fatal("Trace.tla:CutEnd: the cut returned at its bound with the connection open")
		}
		close(gate.release)
	})
}
