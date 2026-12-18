// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	quic "github.com/nfltr/quic-go"
)

// TestDroppedHandshakeResetsTheDialer: a dialer whose handshake finished
// on its side while every packet it sent from then on was lost (its
// Finished among them: a frozen process, a path down one way) past the
// listener's handshake timeout holds a connection the listening Node
// dropped silently. Its handshake never confirmed, the dialer sends only
// Handshake packets and a keep-alive PING; the Node's Transport answers
// the PING with a stateless reset (its key; the fork answers a packet that
// small with a reset one byte shorter, RFC 9000 section 10.3), so the
// dialer's connection ends at its PING after the path came back, not at
// its liveness bound (15 s at LivenessDefault).
func TestDroppedHandshakeResetsTheDialer(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l, la := link.LivenessFast, link.LivenessDefault // the listener's, the dialer's
		nw := &memNet{inbox: map[string]chan memPacket{}}
		pa, pb := nw.listen("a"), nw.listen("b")
		tr := &quic.Transport{Conn: pa}
		dialled := make(chan *quic.Conn, 1)
		b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
		a := mustNew(t, quiclink.Config{Liveness: la,
			Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
				q, err := tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
				if err == nil {
					nw.mute("a") // the Finished, still on the way, is lost too
					dialled <- q
				}
				return q, err
			}})
		go func() { _ = b.Serve(func(string, []byte, peerlink.Session) {}) }()
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = a.Drain(ctx)
			_ = b.Drain(ctx)
			_ = tr.Close()
			_ = pa.Close()
			_ = pb.Close()
			time.Sleep(time.Minute) // quic-go's timers end
		}()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if s, err := a.Open(ctx, "b", nil); err == nil {
				_ = s.Reset()
			}
		}()
		q := <-dialled
		freeze := l.Interval + l.Timeout + 100*time.Millisecond // past the listener's handshake timeout, before the dialer's PING
		time.Sleep(freeze)
		nw.mute("")
		back := time.Now()
		select {
		case <-q.Context().Done():
		case <-time.After(time.Minute):
		}
		var reset *quic.StatelessResetError
		bound := la.Interval + 10*time.Millisecond // its next keep-alive PING and the reset back
		if took := time.Since(back); !errors.As(context.Cause(q.Context()), &reset) || took > bound {
			t.Fatalf("the dialer's connection ended %v after the path came back with %v, want a stateless reset within %v", took, context.Cause(q.Context()), bound)
		}
	})
}
