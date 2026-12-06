// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink_test

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/internal/linkhook"
	"github.com/nfltr/link/peerlink"
)

// TestForwardCountsSingleByteWrites (spec/TraceJoin.tla Copy): a write
// of one byte each way is moved bytes too: Moved reads 1/1 once the join
// ended, as HopEnded's In and Out (mutant join-copy-skip-single-byte).
func TestForwardCountsSingleByteWrites(t *testing.T) {
	in, origin := net.Pipe()
	out, far := net.Pipe()
	obs := hopMoved{moved: make(chan func() (int64, int64), 1), ended: make(chan link.HopEvent, 1)}
	peerlink.Forward(func(context.Context, string, []byte, peerlink.Session) (peerlink.Session, error) {
		return pipeSession{out}, nil
	}, link.ForwardConfig{Observer: obs})("", nil, pipeSession{in})
	moved := <-obs.moved
	go func() { _, _ = origin.Write([]byte("a")) }()
	if _, err := io.ReadFull(far, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = far.Write([]byte("b")) }()
	if _, err := io.ReadFull(origin, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	_ = far.Close()
	_ = origin.Close()
	var e link.HopEvent
	select {
	case e = <-obs.ended:
	case <-time.After(10 * time.Second):
		t.Fatal("TraceJoin.tla:Copy: no HopEnded 10 s after both ends closed")
	}
	if a, b := moved(); a != 1 || b != 1 || e.In != 1 || e.Out != 1 {
		t.Fatalf("TraceJoin.tla:Copy: Moved %d/%d, HopEnded %d/%d after one byte each way, want 1/1", a, b, e.In, e.Out)
	}
}

// failingSync is a conn that syncs its end, and the sync fails (its
// connection ended before the peer took the FIN) once released; it
// records whether its end was acknowledged.
type failingSync struct {
	net.Conn
	release chan struct{}
	acked   atomic.Bool
}

func (c *failingSync) CloseWriteSync() error {
	<-c.release
	return errors.New("connection lost before the peer took the FIN")
}
func (c *failingSync) HoldEndAck() {}
func (c *failingSync) AckEnd()     { c.acked.Store(true) }

// callConn records the CloseWrite and Close calls it takes, in order.
type callConn struct {
	net.Conn
	mu    sync.Mutex
	calls []string
}

func (c *callConn) note(s string) {
	c.mu.Lock()
	c.calls = append(c.calls, s)
	c.mu.Unlock()
}

func (c *callConn) CloseWrite() error { c.note("CloseWrite"); return nil }
func (c *callConn) Close() error      { c.note("Close"); return c.Conn.Close() }

func (c *callConn) record() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

// TestHeldEndDroppedWhenTheSyncFails (spec/TraceJoin.tla Synced,
// spec/TraceHopHold.tla Fin):
// a joint's client half-closes, its end synced onto a conn whose sync
// then fails; the peer's end, read meanwhile, is held. The failed sync is
// no Synced: the held end never runs, so the aborted client gets no
// CloseWrite and the peer's end is not acknowledged (mutants
// join-synced-always-ok, hh-fin-runs-on-failure).
func TestHeldEndDroppedWhenTheSyncFails(t *testing.T) {
	syncing, held := make(chan struct{}), make(chan struct{})
	var once, hOnce sync.Once
	f := func(ev string, _ net.Conn) {
		switch ev {
		case "sync":
			once.Do(func() { close(syncing) })
		case "held":
			hOnce.Do(func() { close(held) })
		}
	}
	linkhook.Joint.Store(&f)
	t.Cleanup(func() { linkhook.Joint.Store(nil) })

	ac, aPeer := net.Pipe()
	bc, bPeer := net.Pipe()
	a := &callConn{Conn: ac}
	b := &failingSync{Conn: bc, release: make(chan struct{})}
	defer close(b.release)
	join := make(chan error, 1)
	go func() { join <- peerlink.Join(a, b) }()
	_ = aPeer.Close() // the client's end: synced onto b, which waits
	select {
	case <-syncing:
	case <-time.After(10 * time.Second):
		t.Fatal("TraceHopHold.tla:CloseWrite: the client's end not synced 10 s after it came")
	}
	_ = bPeer.Close() // the peer's end: held while b syncs
	select {
	case <-held:
	case <-time.After(10 * time.Second):
		t.Fatal("TraceHopHold.tla:Fin: the peer's end not held 10 s after it came")
	}
	b.release <- struct{}{}
	select {
	case err := <-join:
		if err == nil {
			t.Error("Join returned nil after the sync failed")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("TraceHopHold.tla:Synced: Join did not return 10 s after the sync failed")
	}
	for _, c := range a.record() {
		if c == "CloseWrite" {
			t.Errorf("TraceHopHold.tla:Fin: the held end ran after a failed sync: the client got %v, want no CloseWrite", a.record())
		}
	}
	if b.acked.Load() {
		t.Error("TraceHopHold.tla:Fin: the peer's end acknowledged though it was never passed on")
	}
}

// endAfterDone is a link session whose reads end (io.EOF) only once it
// ended whole: the joint sees its peer's whole close, not only its FIN.
type endAfterDone struct{ *link.Session }

func (s endAfterDone) Unwrap() net.Conn { return s.Session }

func (s endAfterDone) Read(p []byte) (int, error) {
	n, err := s.Session.Read(p)
	if err == io.EOF {
		select {
		case <-s.Done():
		case <-time.After(10 * time.Second):
			return n, errors.New("the session did not end whole 10 s after its EOF")
		}
	}
	return n, err
}

// TestWholeCloseAfterTheAppsEndHalfClosesTheApp (spec/TraceHopHold.tla
// Closed): the app conn half-closes first, its end synced onto the
// session; the session's peer reads it, then closes the session whole.
// The direction from the app is over, so the joint passes the whole close
// to the app as a CloseWrite (the app's end and the session's own then
// end it in finish), not a Close at once before it (mutant
// hh-closed-whole-ignores-other).
func TestWholeCloseAfterTheAppsEndHalfClosesTheApp(t *testing.T) {
	ln, rn := tcpPair(t)
	ctx := context.Background()
	go func() {
		c, _, err := link.Server(ctx, ln, link.Config{Auth: link.NoAuth})
		if err != nil {
			_ = ln.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) {
			_, _ = io.Copy(io.Discard, s) // the app's end read: its ENDACK goes
			_ = s.Close()
		})
	}()
	rc, err := link.Client(ctx, rn, link.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rc.Close() })
	rm := link.NewMux(rc)
	go func() { _ = rm.Serve(nil) }()
	s, err := rm.Open(ctx, []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	ac, aPeer := net.Pipe()
	app := &callConn{Conn: ac}
	join := make(chan error, 1)
	go func() { join <- peerlink.Join(app, endAfterDone{s}) }()
	_ = aPeer.Close() // the app's end
	select {
	case err := <-join:
		if err != nil {
			t.Fatalf("Join: %v, want nil (every end was taken)", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("TraceHopHold.tla:Closed: Join did not return 10 s after both ends")
	}
	if got := app.record(); len(got) == 0 || got[0] != "CloseWrite" {
		t.Fatalf("TraceHopHold.tla:Closed: the app got %v, want a CloseWrite first (its own end was over)", got)
	}
}
