// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
)

// TestPeerWholeCloseDeliversTheTail (not TestJoin*: spec-traces checks
// those against TraceJoin.tla, which leaves the whole close to
// JoinClose.tla; spec-traces checks this one's against TraceJoinClose.tla,
// LINKTRACE_JOIN): the agent writes its tail and closes
// the session whole (a TLS server's alert, then its close); the client,
// not reading yet, writes a byte whose write onto the session fails. The
// client then reads the whole tail, then EOF: the failed write does not
// close the client before the other direction wrote the tail to it
// (spec/JoinClose.tla TailDelivered, mutant close-at-write-fail: a refused client read EOF without the alert).
func TestPeerWholeCloseDeliversTheTail(t *testing.T) {
	tail := bytes.Repeat([]byte("alert"), 1000)
	ln, rn := tcpPair(t)
	ctx := context.Background()
	agentClosed := make(chan struct{})
	go func() {
		c, _, err := link.Server(ctx, ln, link.Config{Auth: link.NoAuth})
		if err != nil {
			_ = ln.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) {
			_, _ = s.Write(tail)
			_ = s.Close()
			close(agentClosed)
		})
	}()
	rc, err := link.Client(ctx, rn, link.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rm := link.NewMux(rc)
	go func() { _ = rm.Serve(nil) }()
	s, err := rm.Open(context.Background(), []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	client, relay := net.Pipe() // the joint's write to the client waits for its read
	t.Cleanup(func() { _ = client.Close() })
	go func() { _ = peerlink.Join(relay, s) }()
	<-agentClosed
	select { // the agent's whole close reached the joint
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the agent's close never reached the joint")
	}
	if _, err := client.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // the joint's write onto the session fails meanwhile (makes the race certain)
	_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
	got, err := io.ReadAll(client)
	if err != nil || !bytes.Equal(got, tail) {
		t.Fatalf("read %d of the agent's %d bytes, then %v: want all, then EOF", len(got), len(tail), err)
	}
}

// TestPeerFailureAfterFinDeliversTheTail (not TestJoin*, as above): the
// agent writes its tail, half-closes (synced: the relay holds it) and its
// program exits; the client, not reading yet, writes a byte whose write
// onto the session fails. The client then reads the whole tail, then
// EOF: neither the failed write nor the watch of the session's
// connection cuts the client before the other direction wrote the tail
// to it (spec/RelayedClose.tla TailDelivered, mutant abort-at-write-fail).
func TestPeerFailureAfterFinDeliversTheTail(t *testing.T) {
	tail := bytes.Repeat([]byte("agent"), 1000)
	ln, rn := tcpPair(t)
	ctx := context.Background()
	agentSent := make(chan struct{})
	go func() {
		c, _, err := link.Server(ctx, ln, link.Config{Auth: link.NoAuth})
		if err != nil {
			_ = ln.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) {
			_, _ = s.Write(tail)
			_ = s.CloseWriteSync()
			close(agentSent)
		})
	}()
	rc, err := link.Client(ctx, rn, link.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rm := link.NewMux(rc)
	go func() { _ = rm.Serve(nil) }()
	s, err := rm.Open(context.Background(), []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	client, relay := net.Pipe() // the joint's write to the client waits for its read
	t.Cleanup(func() { _ = client.Close() })
	go func() { _ = peerlink.Join(relay, s) }()
	<-agentSent
	_ = ln.Close() // the agent exits
	select {       // its connection's end reached the joint
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the agent's exit never reached the joint")
	}
	if _, err := client.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // the joint's write onto the session fails meanwhile (makes the race certain)
	_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
	got, err := io.ReadAll(client)
	if err != nil || !bytes.Equal(got, tail) {
		t.Fatalf("read %d of the agent's %d bytes, then %v: want all, then EOF", len(got), len(tail), err)
	}
}

// endConn is a conn that records EndDelivered.
type endConn struct {
	net.Conn
	delivered chan struct{}
}

func (c endConn) EndDelivered() { close(c.delivered) }

// TestPeerEndDelivered: Join tells a source conn (an EndNotifier) once
// its clean end, passed onto a link session, was read by the session's
// peer (CloseWriteSync): the relay SDK's accepted conn waits for it in
// Close (spec/RelayedClose.tla CloseTruth).
func TestPeerEndDelivered(t *testing.T) {
	ln, rn := tcpPair(t)
	ctx := context.Background()
	got := make(chan []byte, 1)
	go func() {
		c, _, err := link.Server(ctx, ln, link.Config{Auth: link.NoAuth})
		if err != nil {
			_ = ln.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) {
			b, _ := io.ReadAll(s)
			got <- b
		})
	}()
	rc, err := link.Client(ctx, rn, link.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rm := link.NewMux(rc)
	go func() { _ = rm.Serve(nil) }()
	s, err := rm.Open(context.Background(), []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	if !peerlink.SyncsEnd(s) {
		t.Fatal("SyncsEnd(*link.Session) is false")
	}
	target, user := net.Pipe()
	ec := endConn{Conn: target, delivered: make(chan struct{})}
	go func() { _ = peerlink.Join(ec, s) }()
	go func() { _, _ = user.Write([]byte("tail")); _ = user.Close() }()
	select {
	case <-ec.delivered:
	case <-time.After(10 * time.Second):
		t.Fatal("Join never told the source its end was delivered")
	}
	select {
	case b := <-got:
		if string(b) != "tail" {
			t.Fatalf("the session's peer read %q", b)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the session's peer never read the end")
	}
}

// TestPeerResetAfterFinAbortsTheOtherEnd (not TestJoin*, as above): the
// agent half-closes its session and then resets it (pipe's dialler, whose
// stdout broke, ends its stdin's copy, then stops); its session at the
// relay is wrapped as an agent wraps its conns (two sessions join
// natively). The FIN and the reset reach the joint before it reads the
// session (first), or the reset comes while the joint's onward end waits
// for the client's ENDACK (synced). Either way the joint passes the FIN
// on to the client's session, then the failure: an abort, never a clean
// whole close (the code before: the client's next write failed
// io.ErrClosedPipe, the peer's whole close, and pipe's listener exited 0
// with its bytes untaken: pipe TestReceiverStopsEarly/relayed;
// spec/RelayedClose.tla ResetIsAbort, mutant reset-after-fin-closes).
func TestPeerResetAfterFinAbortsTheOtherEnd(t *testing.T) {
	for _, synced := range []bool{false, true} {
		name := map[bool]string{false: "first", true: "synced"}[synced]
		t.Run(name, func(t *testing.T) { resetAfterFin(t, synced) })
	}
}

func resetAfterFin(t *testing.T, synced bool) {
	ctx := context.Background()
	resetNow := make(chan struct{})
	// the agent's link to the relay
	ln, rn := tcpPair(t)
	go func() {
		c, _, err := link.Server(ctx, ln, link.Config{Auth: link.NoAuth})
		if err != nil {
			_ = ln.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) {
			_ = s.CloseWrite()
			<-resetNow
			_ = s.Reset()
		})
	}()
	rc, err := link.Client(ctx, rn, link.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rm := link.NewMux(rc)
	go func() { _ = rm.Serve(nil) }()
	s, err := rm.Open(ctx, []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	// the client's link to the relay
	cn, rn2 := tcpPair(t)
	accepted := make(chan *link.Session, 1)
	go func() {
		c, _, err := link.Server(ctx, cn, link.Config{Auth: link.NoAuth})
		if err != nil {
			_ = cn.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) { accepted <- s })
	}()
	rc2, err := link.Client(ctx, rn2, link.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rm2 := link.NewMux(rc2)
	go func() { _ = rm2.Serve(nil) }()
	onward, err := rm2.Open(ctx, []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	var client *link.Session
	select {
	case client = <-accepted:
	case <-time.After(10 * time.Second):
		t.Fatal("the client's session never opened")
	}
	t.Cleanup(func() { _ = client.Close() })
	join := func() { go func() { _ = peerlink.Join(onward, unwrapConn{s}) }() }
	if synced {
		join()
		time.Sleep(100 * time.Millisecond) // the joint passed the FIN; the client, not reading, holds its ENDACK
	}
	close(resetNow)
	select { // the agent's reset reached the relay
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the agent's reset never reached the relay")
	}
	if !synced {
		join()
	}
	_ = client.SetReadDeadline(time.Now().Add(10 * time.Second))
	if got, err := io.ReadAll(client); err != nil || len(got) != 0 {
		t.Fatalf("the client read %d bytes, then %v: want the agent's FIN (io.EOF)", len(got), err)
	}
	select {
	case <-client.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the client's session never ended")
	}
	if client.Err() == nil {
		t.Fatal("the agent's reset reached the client as a clean whole close: want an abort")
	}
	var a *link.Abort
	if _, err := client.Write([]byte("x")); !errors.As(err, &a) {
		t.Fatalf("the client's write after the agent's reset: %v, want the abort", err)
	}
}

// unwrapConn is a session behind a wrapper (an agent's conn).
type unwrapConn struct{ *link.Session }

func (c unwrapConn) Unwrap() net.Conn { return c.Session }
