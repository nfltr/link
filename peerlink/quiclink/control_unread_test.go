// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	quic "github.com/nfltr/quic-go"
)

// TestUnreadControlStreamHoldsNoSession: a peer that never reads the
// Node's control stream holds no session's Reset, and its connection ends
// once the control messages it left unread pass the Node's bound.
//
// The peer speaks QUIC as a Node requires, gives each stream a window of
// 64 bytes and reads nothing of the control stream, so after a few
// hundred bytes QUIC takes no more of it. It opens one session at a time
// and the Node resets each: the reset must reach the peer within a minute
// (a Reset that waited for the control stream never returned, and every
// later Reset, Close and end of a read on the connection waited behind
// it). Once more than the bound (256 bytes here, 1 MiB in a Node) waits,
// the Node closes the connection, CodeControlUnread.
func TestUnreadControlStreamHoldsNoSession(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		nw := &memNet{inbox: map[string]chan memPacket{}}
		pn, pp := nw.listen("node"), nw.listen("peer")
		tr := &quic.Transport{Conn: pp}
		ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
		defer cancel()
		n := mustNew(t, quiclink.Config{PacketConn: pn, TLS: simTLS(serverTLS("b"), wall)})
		const bound = 256
		quiclink.SetControlQueueForTest(n, bound)
		var started, returned atomic.Int32
		served := make(chan struct{})
		go func() {
			defer close(served)
			_ = n.Serve(func(_ string, _ []byte, s peerlink.Session) {
				started.Add(1)
				_ = s.Reset()
				returned.Add(1)
			})
		}()
		qc := &quic.Config{EnableStreamResetPartialDelivery: true, MaxIncomingUniStreams: 1,
			InitialStreamReceiveWindow: 64, MaxStreamReceiveWindow: 64,
			AckFrequency: &quic.AckFrequency{AckElicitingThreshold: 9, ReorderingThreshold: 10}}
		q, err := tr.Dial(ctx, pn.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
		if err != nil {
			t.Fatal(err)
		}
		// Each reset is an 'A' and a stream id, 2 to 3 bytes: the peer's
		// window and QUIC's own buffer hold the first few hundred, the
		// bound the next hundred.
		const streams = 2000
		open := append(make([]byte, 17), 0, 0) // chain, an empty header
		opened := 0
		for ; opened < streams && q.Context().Err() == nil; opened++ {
			st, err := q.OpenStreamSync(ctx)
			if err != nil {
				break
			}
			_, _ = st.Write(open)
			_ = st.SetReadDeadline(time.Now().Add(time.Minute))
			var b [1]byte
			_, err = st.Read(b[:])
			if ae := new(quic.ApplicationError); q.Context().Err() != nil || errors.As(err, &ae) {
				break // the connection's end, which a read may see before the context does
			}
			var se *quic.StreamError
			if !errors.As(err, &se) || !se.Remote {
				t.Fatalf("session %d: no reset from the Node a minute after its open (%v): its Reset waits for the control stream the peer does not read", opened, err)
			}
			st.CancelWrite(0)
		}
		synctest.Wait()
		var ae *quic.ApplicationError
		if err := context.Cause(q.Context()); !errors.As(err, &ae) || !ae.Remote || ae.ErrorCode != quiclink.CodeControlUnread {
			t.Errorf("after %d sessions reset with the control stream unread the connection: %v, want the Node's close, CodeControlUnread, past %d bytes waiting", opened, err, bound)
			_ = q.CloseWithError(0, "")
			synctest.Wait()
		} else {
			t.Logf("the Node closed the connection after %d sessions", opened)
		}
		if s, r := started.Load(), returned.Load(); s != r {
			t.Errorf("%d of %d Resets have not returned", s-r, s)
		}
		dctx, dcancel := context.WithTimeout(ctx, 5*time.Second)
		_ = n.Drain(dctx)
		dcancel()
		<-served
		_ = tr.Close()
		_ = pn.Close()
		_ = pp.Close()
		time.Sleep(time.Minute) // quic-go's timers end
	})
}

// TestResetsAtOnceDoNotWaitForEachOther: a thousand sessions of one
// connection reset at the same instant all end, and the connection goes
// on. Each Reset says so on the connection's control stream; a Reset that
// held a lock while QUIC took its bytes made the others wait for the lock,
// which under load is a queue of goroutines behind one write and in a
// synctest bubble stops the clock that write waits for (the test then
// hangs: a mutex wait is not durable).
func TestResetsAtOnceDoNotWaitForEachOther(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		const sessions = 2000
		nw := &memNet{inbox: map[string]chan memPacket{}}
		a, b, end := memPair(t, nw.listen("a"), nw.listen("b"), wall, quiclink.Config{}, quiclink.Config{MaxSessions: sessions})
		defer end()
		accepted := make(chan peerlink.Session, sessions+1)
		go func() {
			_ = b.Serve(func(_ string, _ []byte, s peerlink.Session) { accepted <- s })
		}()
		go func() { _ = a.Serve(func(_ string, _ []byte, s peerlink.Session) { _ = s.Close() }) }()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var ended atomic.Int32
		var first peerlink.Session
		for i := range sessions {
			s, err := a.Open(ctx, "b", nil)
			if err != nil {
				t.Fatalf("session %d: %v", i, err)
			}
			if first == nil {
				first = s
			}
			go func() {
				var buf [1]byte
				_, _ = s.Read(buf[:])
				_ = s.Close()
				ended.Add(1)
			}()
		}
		var wg sync.WaitGroup
		now := make(chan struct{})
		for range sessions {
			s := <-accepted
			wg.Go(func() {
				<-now
				_ = s.Reset()
			})
		}
		synctest.Wait()
		nw.setRate(20e3) // a slow path: QUIC takes the control stream's bytes as the path does
		close(now)
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("the Resets had not all returned after 10 s")
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if n := ended.Load(); n != sessions {
			t.Errorf("%d of %d sessions read their reset within 10 s", n, sessions)
		}
		s, err := a.Open(ctx, "b", nil)
		if err != nil {
			t.Fatalf("an open after the resets: %v", err)
		}
		if !quiclink.SameConnForTest(first.(*quiclink.Session), s.(*quiclink.Session)) {
			t.Error("the open after the resets went on another connection: the first one ended")
		}
		_ = s.Reset()
		_ = (<-accepted).Reset()
	})
}
