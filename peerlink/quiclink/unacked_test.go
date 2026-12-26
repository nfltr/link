// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	quic "github.com/nfltr/quic-go"
)

// TestPathThatCarriesOnlySmallPackets: in the middle of a transfer the path
// loses every packet over 600 bytes from one side, and carries all others.
// Neither side goes silent, so both watches heard from a live peer and the
// transfer stood still for ever; its session must end, within the watch's
// bound (spec/QuicWatch.tla DetectBound, QuicWatchAcks.cfg), so that its
// owner takes another path. A session that sends nothing in that time, or
// starts to after a long silence, is not closed for it.
func TestPathThatCarriesOnlySmallPackets(t *testing.T) {
	t.Parallel()

	wall := simWall()
	for _, c := range []struct {
		name    string
		sending bool // the transfer goes on when the path changes
	}{{"in a transfer", true}, {"idle", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				l := link.LivenessFast
				nw := &memNet{inbox: map[string]chan memPacket{}, rate: 5e6}
				pa, pb := nw.listen("a"), nw.listen("b")
				tr := &quic.Transport{Conn: pa}
				b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
				a := mustNew(t, quiclink.Config{Liveness: l,
					Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
						return tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
					}})
				go func() {
					_ = b.Serve(func(_ string, _ []byte, s peerlink.Session) {
						_, _ = io.Copy(io.Discard, s)
						_ = s.Close()
					})
				}()
				defer func() {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					_ = a.Drain(ctx)
					_ = b.Drain(ctx)
					_ = tr.Close()
					_ = pa.Close()
					_ = pb.Close()
					time.Sleep(time.Minute)
				}()
				s, err := a.Open(t.Context(), "b", nil)
				if err != nil {
					t.Fatal(err)
				}
				defer s.Reset() //nolint:errcheck // before the Drains
				ended := make(chan time.Time, 1)
				go func() {
					if _, err := io.Copy(io.Discard, s); err != nil {
						ended <- time.Now()
					}
				}()
				buf := make([]byte, 64<<10)
				write := func(d time.Duration) {
					for end := time.Now().Add(d); time.Now().Before(end); {
						if _, err := s.Write(buf); err != nil {
							return
						}
					}
				}
				write(2 * time.Second)
				if !c.sending {
					time.Sleep(time.Second)
				}
				nw.loseOver(pa.addr, 600)
				from := time.Now()
				if !c.sending {
					select {
					case at := <-ended:
						t.Fatalf("an idle session ended after %v", at.Sub(from))
					case <-time.After(30 * time.Second):
					}
					nw.loseOver(pa.addr, 0)
					write(10 * time.Second) // and one that sends again after a silence goes on
					select {
					case at := <-ended:
						t.Fatalf("the session ended %v into sending again", at.Sub(from)-30*time.Second)
					default:
					}
					return
				}
				go write(5 * time.Minute)
				bound := a.DeadAfter() + 500*time.Millisecond
				select {
				case at := <-ended:
					t.Logf("the session ended %v after the path stopped carrying its data", at.Sub(from))
					if at.Sub(from) > bound {
						t.Errorf("the session ended %v after the path stopped carrying its data, want within %v", at.Sub(from), bound)
					}
				case <-time.After(4 * time.Minute):
					t.Errorf("the session still stands 4 min after the path stopped carrying its data")
				}
			})
		})
	}
}

// TestPathThatCarriesOnlyReplies: a transfer from a to b over a path that
// loses every packet of b's but those sent just after one of a's arrived, as
// a NAT that keeps one destination for each socket does. b's answers to a's
// keep-alives go through, so a hears a live peer; b's window updates, sent
// again after ever longer waits, do not, and a's writes stood still for
// minutes. b must give the connection up for what a never acknowledged, and
// a learn of it at its next packet.
func TestPathThatCarriesOnlyReplies(t *testing.T) {
	t.Parallel()

	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := link.LivenessFast
		nw := &memNet{inbox: map[string]chan memPacket{}, rate: 5e6}
		pa, pb := nw.listen("a"), nw.listen("b")
		tr := &quic.Transport{Conn: pa}
		b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
		a := mustNew(t, quiclink.Config{Liveness: l,
			Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
				return tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
			}})
		more := make(chan struct{})
		go func() {
			_ = b.Serve(func(_ string, _ []byte, s peerlink.Session) {
				<-more // the window is full by now
				_, _ = io.Copy(io.Discard, s)
				_ = s.Close()
			})
		}()
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = a.Drain(ctx)
			_ = b.Drain(ctx)
			_ = tr.Close()
			_ = pa.Close()
			_ = pb.Close()
			time.Sleep(time.Minute)
		}()
		s, err := a.Open(t.Context(), "b", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Reset() //nolint:errcheck // before the Drains
		ended := make(chan time.Time, 1)
		go func() {
			buf := make([]byte, 64<<10)
			for {
				if _, err := s.Write(buf); err != nil {
					ended <- time.Now()
					return
				}
			}
		}()
		time.Sleep(2 * time.Second)
		nw.onlyReplies(pb.addr)
		from := time.Now()
		close(more)
		bound := b.DeadAfter() + a.DeadAfter() // b's verdict, then a's next packet, answered with a reset
		select {
		case at := <-ended:
			t.Logf("a's write ended after %v", at.Sub(from))
			if at.Sub(from) > bound {
				t.Errorf("a's write ended after %v, want within %v", at.Sub(from), bound)
			}
		case <-time.After(4 * time.Minute):
			t.Error("a's write still waits after 4 min")
		}
	})
}

// TestOpenOnPathThatCarriesOnlyReplies: on the same path, the side whose
// packets are lost opens a session: the open reaches nobody, and the peer's
// answered keep-alives hid it. The opener must hear that the session is gone.
func TestOpenOnPathThatCarriesOnlyReplies(t *testing.T) {
	t.Parallel()

	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := link.LivenessFast
		nw := &memNet{inbox: map[string]chan memPacket{}}
		pa, pb := nw.listen("a"), nw.listen("b")
		tr := &quic.Transport{Conn: pa}
		b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
		a := mustNew(t, quiclink.Config{Liveness: l,
			Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
				return tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
			}})
		answer := func(_ string, _ []byte, s peerlink.Session) {
			_, _ = s.Write([]byte{1})
			_, _ = io.Copy(io.Discard, s)
			_ = s.Close()
		}
		go func() { _ = a.Serve(answer) }()
		go func() { _ = b.Serve(answer) }()
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = a.Drain(ctx)
			_ = b.Drain(ctx)
			_ = tr.Close()
			_ = pa.Close()
			_ = pb.Close()
			time.Sleep(time.Minute)
		}()
		s, err := a.Open(t.Context(), "b", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Reset() //nolint:errcheck // before the Drains
		if _, err := io.ReadFull(s, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		nw.onlyReplies(pb.addr)
		time.Sleep(100 * time.Millisecond) // past replyFor
		from := time.Now()
		ended := make(chan time.Time, 1)
		go func() {
			if s, err := b.Open(t.Context(), "a", nil); err == nil {
				_, err = io.ReadFull(s, make([]byte, 1))
				if err == nil {
					t.Error("the open was answered: the path is not cut")
				}
				_ = s.Reset()
			}
			ended <- time.Now()
		}()
		select {
		case at := <-ended:
			t.Logf("b's open ended after %v", at.Sub(from))
			if at.Sub(from) > b.DeadAfter() {
				t.Errorf("b's open ended after %v, want within %v", at.Sub(from), b.DeadAfter())
			}
		case <-time.After(4 * time.Minute):
			t.Error("b's open still waits after 4 min")
		}
	})
}
