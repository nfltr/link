// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// The tests here run in a synctest bubble over net.Pipe: time is the
// bubble's, so the idle bounds pass at once and every wait is bounded by
// a minute of it (a mutant that hangs fails there, naming the action).

// pipeMuxes is a v2 Mux pair over net.Pipe: dm dialled with dial, lm
// listening with listen and accepting with accept. wrap, when not nil,
// wraps the listener's side of the pipe.
func pipeMuxes(t *testing.T, dial, listen Config, wrap func(net.Conn) net.Conn, accept func([]byte, *Session)) (dm, lm *Mux) {
	t.Helper()
	a, b := net.Pipe()
	if wrap != nil {
		b = wrap(b)
	}
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), b, listen)
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), a, dial)
	if err != nil {
		t.Fatal(err)
	}
	c := <-sc
	if c == nil {
		t.FailNow()
	}
	dm, lm = NewMux(cc), NewMux(c)
	go func() { _ = dm.Serve(nil) }()
	go func() { _ = lm.Serve(accept) }()
	t.Cleanup(func() { _ = dm.Close(); _ = lm.Close() })
	return dm, lm
}

// within is the value ch gives, failing the test with what when none
// comes within a minute (of the bubble's time).
func within[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(time.Minute):
		t.Fatalf("%s (nothing within a minute)", what)
	}
	var z T
	return z
}

// acceptTo is an accept function that hands each session to ch.
func acceptTo(ch chan<- *Session) func([]byte, *Session) {
	return func(_ []byte, s *Session) { ch <- s }
}

// pipePair is a Mux pair (cfgs dial, listen) and a session the dialler
// opened, with its accepted peer.
func pipePair(t *testing.T, dial, listen Config, wrap func(net.Conn) net.Conn) (s, peer *Session, dm, lm *Mux) {
	t.Helper()
	acc := make(chan *Session, 1)
	dm, lm = pipeMuxes(t, dial, listen, wrap, acceptTo(acc))
	s, err := dm.Open(context.Background(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	return s, within(t, acc, "the open was never accepted"), dm, lm
}

// relayRig is client -> relay (join) -> agent over pipes: c is the
// client's session, in and out the relay's, ag the agent's, agentMux the
// agent's Mux (Close: the agent's exit).
type relayRig struct {
	c, in, out, ag *Session
	agentMux       *Mux
}

func newRelayRig(t *testing.T) *relayRig {
	t.Helper()
	cfg := Config{Window: testWindow, Auth: testToken}
	agAcc := make(chan *Session, 1)
	ra, agentMux := pipeMuxes(t, cfg, cfg, nil, acceptTo(agAcc))
	joined := make(chan [2]*Session, 1)
	cm, _ := pipeMuxes(t, cfg, cfg, nil, func(_ []byte, in *Session) {
		out, err := ra.Open(context.Background(), []byte("agent"))
		if err != nil {
			t.Error(err)
			_ = in.Reset()
			return
		}
		joined <- [2]*Session{in, out}
		_ = join(in, out)
	})
	c, err := cm.Open(context.Background(), []byte("client"))
	if err != nil {
		t.Fatal(err)
	}
	j := within(t, joined, "the relay never joined")
	return &relayRig{c: c, in: j[0], out: j[1], ag: within(t, agAcc, "the agent never accepted"), agentMux: agentMux}
}

// readAll is io.ReadAll(s) within a minute.
func readAll(t *testing.T, s *Session, what string) ([]byte, error) {
	t.Helper()
	type res struct {
		b   []byte
		err error
	}
	ch := make(chan res, 1)
	go func() {
		b, err := io.ReadAll(s)
		ch <- res{b, err}
	}()
	r := within(t, ch, what)
	return r.b, r.err
}

// TestMutantsIdleCountsOnlyNewProgress: TraceRelayedClose.tla:AIdle — the
// far end (mute: it never acknowledges an end) reads the bytes within
// CloseWriteSync's first idle period, then nothing more comes: the wait
// gives up (ErrEndAckIdle) one period after that progress, not never
// (mutant rc-idle-ignores-progress: every later check took the first
// progress for new).
func TestMutantsIdleCountsOnlyNewProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		idle := time.Second
		s, peer, _, _ := pipePair(t,
			Config{Window: testWindow, Auth: testToken, endAckIdle: idle},
			Config{Window: testWindow, Auth: testToken, muteEndAck: true}, nil)
		data := make([]byte, testWindow/2)
		if _, err := s.Write(data); err != nil {
			t.Fatal(err)
		}
		ret := make(chan error, 1)
		go func() { ret <- s.CloseWriteSync() }()
		time.Sleep(idle / 2) // the bubble's time: the far end reads within the first period
		if b, err := readAll(t, peer, "the far end's read"); err != nil || len(b) != len(data) {
			t.Fatalf("the far end read %d bytes, %v", len(b), err)
		}
		err := within(t, ret, "TraceRelayedClose.tla:AIdle: CloseWriteSync never gave up once the far end's progress stopped")
		if !errors.Is(err, ErrEndAckIdle) {
			t.Fatalf("TraceRelayedClose.tla:AIdle: CloseWriteSync returned %v, want ErrEndAckIdle", err)
		}
	})
}

// TestMutantsIdleEndsEveryWait: TraceRelayedClose.tla:JIdle — a second
// CloseWriteSync waiting on the same end, started half a period later,
// reads the first one's ErrEndAckIdle (the wait's own end), not the reset
// that follows it (mutant rc-idle-no-ackdone: only the reset ended the
// wait).
func TestMutantsIdleEndsEveryWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		idle := time.Second
		s, _, _, _ := pipePair(t,
			Config{Window: testWindow, Auth: testToken, endAckIdle: idle},
			Config{Window: testWindow, Auth: testToken, muteEndAck: true}, nil)
		if _, err := s.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		first, second := make(chan error, 1), make(chan error, 1)
		go func() { first <- s.CloseWriteSync() }()
		time.Sleep(idle / 2)
		go func() { second <- s.CloseWriteSync() }()
		for i, ch := range []chan error{first, second} {
			err := within(t, ch, "TraceRelayedClose.tla:JIdle: a CloseWriteSync never returned")
			if !errors.Is(err, ErrEndAckIdle) {
				t.Fatalf("TraceRelayedClose.tla:JIdle: CloseWriteSync %d returned %v, want ErrEndAckIdle", i+1, err)
			}
		}
	})
}

// byteCountConn counts the bytes written.
type byteCountConn struct {
	net.Conn
	n *atomic.Int64
}

func (c byteCountConn) Write(b []byte) (int, error) {
	n, err := c.Conn.Write(b)
	c.n.Add(int64(n))
	return n, err
}

// TestMutantsResetAfterPeerCloseSendsNothing: TraceRelayedClose.tla:AReset
// — a Reset of a session the peer closed whole sends no frame: the peer
// forgot the session (mutant rc-reset-ignores-peer-closed).
func TestMutantsResetAfterPeerCloseSendsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int64
		cfg := Config{Window: testWindow, Auth: testToken}
		s, peer, _, _ := pipePair(t, cfg, cfg, func(c net.Conn) net.Conn { return byteCountConn{c, &sent} })
		_ = s.Close()
		within(t, peer.Done(), "the peer's whole close never arrived")
		synctest.Wait()
		n := sent.Load()
		_ = peer.Reset()
		synctest.Wait()
		if d := sent.Load() - n; d != 0 {
			t.Fatalf("TraceRelayedClose.tla:AReset: a Reset after the peer's whole close sent %d bytes", d)
		}
	})
}

// deafConn, once armed, hears nothing and its writes go nowhere: a path
// that died (the peer's pings and pongs never arrive).
type deafConn struct {
	net.Conn
	armed  *atomic.Bool
	closed chan struct{}
	once   *sync.Once
}

func (c deafConn) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	if c.armed.Load() { // a read already waiting when armed hears nothing either
		<-c.closed
		return 0, net.ErrClosed
	}
	return n, err
}

func (c deafConn) Write(b []byte) (int, error) {
	if c.armed.Load() {
		return len(b), nil
	}
	return c.Conn.Write(b)
}

func (c deafConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// TestMutantsConnEndIsThePeersClose: TraceRelayedClose.tla:JDown — once
// the connection ended (here its peer found dead), its session counts as
// closed by the peer: CloseWriteSync reads the session's cut,
// ErrConnClosed wrapping why (ErrDeadPeer), not the connection's bare
// error (mutant rc-conn-close-not-peerclosed: it synced on the ended
// connection).
func TestMutantsConnEndIsThePeersClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := Config{Window: testWindow, Auth: testToken}
		armed := new(atomic.Bool)
		_, s, _, _ := pipePair(t, cfg, cfg, func(c net.Conn) net.Conn {
			return deafConn{c, armed, make(chan struct{}), new(sync.Once)}
		})
		armed.Store(true)
		within(t, s.Done(), "the dead peer never ended the session")
		if err := s.CloseWriteSync(); !errors.Is(err, ErrConnClosed) || !errors.Is(err, ErrDeadPeer) {
			t.Fatalf("TraceRelayedClose.tla:JDown: CloseWriteSync after the connection's end returned %v, want ErrConnClosed wrapping ErrDeadPeer", err)
		}
	})
}

// TestMutantsCloseWriteSyncReceivedRuns: TraceRelayedClose.tla:ARet —
// CloseWriteSyncReceived runs received once the next hop read the CLOSE,
// then returns at the far end's ENDACK (mutant rc-closewrite-sync-no-wait:
// the CLOSE's ping was lost, received never ran).
func TestMutantsCloseWriteSyncReceivedRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := Config{Window: testWindow, Auth: testToken}
		s, peer, _, _ := pipePair(t, cfg, cfg, nil)
		go func() { _, _ = io.ReadAll(peer) }()
		if _, err := s.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		var received atomic.Bool
		ret := make(chan error, 1)
		go func() { ret <- s.CloseWriteSyncReceived(func() { received.Store(true) }) }()
		if err := within(t, ret, "TraceRelayedClose.tla:ARet: CloseWriteSyncReceived never returned"); err != nil {
			t.Fatalf("TraceRelayedClose.tla:ARet: CloseWriteSyncReceived returned %v", err)
		}
		if !received.Load() {
			t.Fatal("TraceRelayedClose.tla:ARet: CloseWriteSyncReceived returned nil, received never ran")
		}
	})
}

// TestMutantsPeerFinKeepsWritesAndBothEndsDrop: TraceRelayedClose.tla:CRecv
// — the peer's FIN before this side's own leaves its writes running
// (more than a window: the peer's grants still reach it); after both
// FINs, in either order, the session ends on both sides (mutant
// rc-fin-after-fin-sent-inverted: the first FIN dropped the session, the
// second never did).
func TestMutantsPeerFinKeepsWritesAndBothEndsDrop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := Config{Window: testWindow, Auth: testToken}
		s, peer, _, _ := pipePair(t, cfg, cfg, nil)
		if err := peer.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if b, err := readAll(t, s, "TraceRelayedClose.tla:CRecv: the peer's FIN never read"); err != nil || len(b) != 0 {
			t.Fatalf("read %q, %v", b, err)
		}
		data := bytes.Repeat([]byte("d"), 2*testWindow)
		got := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(peer); got <- b }()
		if _, err := s.Write(data); err != nil {
			t.Fatalf("TraceRelayedClose.tla:CRecv: a write after the peer's FIN failed: %v", err)
		}
		if err := s.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		if b := within(t, got, "TraceRelayedClose.tla:CRecv: the peer never read the bytes written after its FIN"); !bytes.Equal(b, data) {
			t.Fatalf("TraceRelayedClose.tla:CRecv: the peer read %d of %d bytes", len(b), len(data))
		}
		within(t, s.Done(), "TraceRelayedClose.tla:CRecv: the session never ended after both FINs (the peer's first)")
		within(t, peer.Done(), "TraceRelayedClose.tla:CRecv: the peer's session never ended after both FINs (its first)")
	})
}

// TestMutantsJoinPassesTheFinOnward: TraceRelayedClose.tla:D0CFail — the
// agent's FIN goes on to the client before the joint waits for the
// client's answer: the agent's CloseWriteSync waits for the client's
// reader, which then reads io.EOF (mutant rc-onward-peer-fin-skipped: the
// joint synced without the FIN, the agent's wait returned, the client
// never read an end).
func TestMutantsJoinPassesTheFinOnward(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelayRig(t)
		if _, err := r.ag.Write([]byte("tail")); err != nil {
			t.Fatal(err)
		}
		ret := make(chan error, 1)
		go func() { ret <- r.ag.CloseWriteSync() }()
		synctest.Wait()
		select {
		case err := <-ret:
			t.Fatalf("TraceRelayedClose.tla:D0CFail: the agent's CloseWriteSync returned %v before the client read the end", err)
		default:
		}
		b, err := readAll(t, r.c, "TraceRelayedClose.tla:D0CFail: the client never read the agent's end")
		if err != nil || string(b) != "tail" {
			t.Fatalf("the client read %q, %v", b, err)
		}
		if err := within(t, ret, "TraceRelayedClose.tla:D0CFail: the agent's CloseWriteSync never returned"); err != nil {
			t.Fatalf("TraceRelayedClose.tla:D0CFail: the agent's CloseWriteSync returned %v", err)
		}
	})
}

// TestMutantsJoinCutPassesTheWritesFailure: TraceRelayedClose.tla:D0Fail —
// the agent sends more than the client's window and its FIN, then exits;
// the client's write onward fails (the agent's session cut) while the
// tail still goes to the client: the joint holds that failure (cut) and
// passes it on after the tail, as it was (mutant rc-d0fail-always-held:
// held without it, the abort passed on was the session's error instead).
func TestMutantsJoinCutPassesTheWritesFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelayRig(t)
		tail := bytes.Repeat([]byte("agent"), 2*testWindow/5)
		sent := make(chan error, 1)
		go func() {
			_, err := r.ag.Write(tail)
			if err == nil {
				err = r.ag.CloseWrite()
			}
			if err == nil {
				err = r.ag.sync() // the relay holds the tail and the FIN
			}
			sent <- err
		}()
		if err := within(t, sent, "the agent's tail never went"); err != nil {
			t.Fatal(err)
		}
		_ = r.agentMux.Close()
		within(t, r.out.Done(), "the agent's exit never cut its session at the relay")
		if _, err := r.c.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // the joint tried the byte onward
		b, err := readAll(t, r.c, "the client never read the tail")
		if err != nil || !bytes.Equal(b, tail) {
			t.Fatalf("the client read %d of %d bytes, then %v", len(b), len(tail), err)
		}
		within(t, r.c.Done(), "TraceRelayedClose.tla:D0Fail: the client's session never ended")
		var a *Abort
		if !errors.As(r.c.Err(), &a) || a.Code != CodeConnLost || !strings.Contains(a.Msg, io.ErrClosedPipe.Error()) {
			t.Fatalf("TraceRelayedClose.tla:D0Fail: the client's Err %v: want the failed write's own abort (CodeConnLost, %q)", r.c.Err(), io.ErrClosedPipe)
		}
	})
}

// TestMutantsJoinFinThenWholeCloseClosesWhole: TraceJoinClose.tla:D0Fail,
// D1End — the agent sends more than the client's window, its FIN, then
// closes whole; the client's write onward fails meanwhile. The client
// reads every byte, then the joint closes it whole (the agent takes no
// more), not with a FIN only (mutants jc-d0fail-whole-lost: the failure
// lost the whole close; rc-d1end-ignores-whole: the FIN went on as a
// FIN; jc-d1end-half-close: the whole close went on as a FIN).
func TestMutantsJoinFinThenWholeCloseClosesWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRelayRig(t)
		tail := bytes.Repeat([]byte("alert"), 2*testWindow/5)
		sent := make(chan error, 1)
		go func() {
			_, err := r.ag.Write(tail)
			if err == nil {
				err = r.ag.CloseWrite()
			}
			_ = r.ag.Close()
			sent <- err
		}()
		if err := within(t, sent, "the agent's tail never went"); err != nil {
			t.Fatal(err)
		}
		within(t, r.out.Done(), "the agent's whole close never reached the relay")
		if _, err := r.c.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // the joint tried the byte onward
		b, err := readAll(t, r.c, "the client never read the tail")
		if err != nil || !bytes.Equal(b, tail) {
			t.Fatalf("the client read %d of %d bytes, then %v", len(b), len(tail), err)
		}
		within(t, r.c.Done(), "TraceJoinClose.tla:D1End: the agent's whole close never closed the client's session whole")
	})
}

// TestMutantsJoinTailWriteFailureClosesClean: TraceJoinClose.tla:D1Copy —
// a session read in part before the join: the tail of that read goes
// first, and its write onto a session its peer closed whole fails; the
// joint keeps that write error (the peer's whole close: a clean end), so
// join ends clean and closes the source whole (mutant
// jc-d1copy-error-dropped: taken for the source's failure, the joint
// aborted).
func TestMutantsJoinTailWriteFailureClosesClean(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := Config{Window: testWindow, Auth: testToken}
		x, in, _, _ := pipePair(t, cfg, cfg, nil)
		out, y, _, _ := pipePair(t, cfg, cfg, nil)
		if _, err := x.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		if n, err := in.Read(make([]byte, 1)); n != 1 || err != nil {
			t.Fatalf("read %d, %v", n, err)
		}
		_ = y.Close()
		within(t, out.Done(), "the peer's whole close never arrived")
		ret := make(chan error, 1)
		go func() { ret <- join(in, out) }()
		if err := within(t, ret, "TraceJoinClose.tla:D1Copy: join never returned"); err != nil {
			t.Fatalf("TraceJoinClose.tla:D1Copy: join returned %v, want a clean end (the onward peer closed whole)", err)
		}
		within(t, x.Done(), "TraceJoinClose.tla:D1Copy: the joint never closed the source whole")
	})
}
