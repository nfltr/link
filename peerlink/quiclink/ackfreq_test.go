// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	"github.com/nfltr/quic-go"
)

// TestNodeAsksForAckFrequency: a Node's connections ask their peer for
// quiclink.DefaultAckPolicy (an ACK every 10 packets, none for reordering
// within 10: spec/AckFrequency.tla) or Config.Acks.
func TestNodeAsksForAckFrequency(t *testing.T) {
	t.Parallel()

	dial := func(context.Context, string, *quic.Config) (*quic.Conn, error) { return nil, nil }
	n := mustNew(t, quiclink.Config{Dial: dial})
	if got, want := quiclink.AckFrequency(n), (quic.AckFrequency{AckElicitingThreshold: 9, ReorderingThreshold: 10}); got == nil || *got != want {
		t.Fatalf("AckFrequency = %+v, want %+v", got, want)
	}
	acks := quiclink.AckPolicy{AckElicitingThreshold: 1, ReorderingThreshold: 3, MaxAckDelay: 2 * time.Millisecond}
	n = mustNew(t, quiclink.Config{Dial: dial, Acks: acks})
	if got, want := quiclink.AckFrequency(n), (quic.AckFrequency{AckElicitingThreshold: 1, ReorderingThreshold: 3, MaxAckDelay: 2 * time.Millisecond}); got == nil || *got != want {
		t.Fatalf("AckFrequency = %+v, want %+v", got, want)
	}
	for _, bad := range []quiclink.AckPolicy{
		{AckElicitingThreshold: 10, ReorderingThreshold: 10},
		{AckElicitingThreshold: -1, ReorderingThreshold: 3},
		{AckElicitingThreshold: 1, ReorderingThreshold: 3, MaxAckDelay: time.Second},
	} {
		if _, err := quiclink.New(quiclink.Config{Dial: dial, Acks: bad}); err == nil {
			t.Errorf("New accepted Acks %+v", bad)
		}
	}
}

// TestRefusesPeerWithoutAckFrequency: a peer that does not advertise
// min_ack_delay (quiclink before) is refused both ways:
// a hard cut, the peer reads CodeNoAckFrequency. ServedPeer still sees
// the connection first: it may answer another protocol on the socket
// (relay-core's QAD, whose dialler has no ACK frequency).
func TestRefusesPeerWithoutAckFrequency(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		nw := &memNet{inbox: map[string]chan memPacket{}}
		pa, pb := nw.listen("a"), nw.listen("b")
		tr := &quic.Transport{Conn: pa}
		var served atomic.Int32
		b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Liveness: link.LivenessFast,
			ServedPeer: func(*quic.Conn) (string, error) { served.Add(1); return "a", nil }})
		go func() { _ = b.Serve(func(_ string, _ []byte, s peerlink.Session) { _ = s.Close() }) }()
		var c *quiclink.Node
		closers := []io.Closer{tr, pa, pb}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if c != nil {
				_ = c.Drain(ctx)
			}
			_ = b.Drain(ctx)
			for _, c := range closers {
				_ = c.Close()
			}
			time.Sleep(time.Minute) // quic-go's timers end
		}()
		old := func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
			qc.AckFrequency = nil
			return tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// The old dialler sees the listener's min_ack_delay, but the listener
		// refuses it once its handshake is done: the connection fails with the
		// code, or the dial does when the refusal is in before the dial returns
		// (quic-go's dial then picks either at random).
		q, err := old(ctx, "b", b.QUICConfig())
		if err == nil {
			select {
			case <-q.Context().Done():
				err = context.Cause(q.Context())
			case <-ctx.Done():
				err = errors.New("the connection is not refused in 10 s")
			}
		}
		var ae *quic.ApplicationError
		if !errors.As(err, &ae) || ae.ErrorCode != quiclink.CodeNoAckFrequency {
			t.Fatalf("listener's refusal: %v, want CodeNoAckFrequency", err)
		}
		if served.Load() != 1 {
			t.Fatalf("ServedPeer ran %d times before the refusal, want 1", served.Load())
		}
		// A Node dialling a peer without it refuses the connection itself.
		pd, pc := nw.listen("d"), nw.listen("c")
		qc := b.QUICConfig()
		qc.AckFrequency = nil
		tc := simTLS(serverTLS("b"), wall)
		tc.NextProtos = []string{quiclink.ALPNEndAck}
		ln, err := quic.Listen(pd, tc, qc)
		if err != nil {
			t.Fatal(err)
		}
		trc := &quic.Transport{Conn: pc}
		closers = append(closers, ln, trc, pc, pd)
		go func() {
			for {
				if _, err := ln.Accept(context.Background()); err != nil {
					return
				}
			}
		}()
		c = mustNew(t, quiclink.Config{Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
			return trc.Dial(ctx, pd.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
		}, Liveness: link.LivenessFast})
		if _, err := c.Open(ctx, "b", nil); !errors.Is(err, quiclink.ErrNoAckFrequency) {
			t.Fatalf("Open toward a peer without min_ack_delay: %v, want ErrNoAckFrequency", err)
		}
	})
}

// TestAckFrequencyOnReorderingPath: 4 MiB in order over a 20 ms path whose
// every 20th datagram is 2 ms late, so ACKs go for the count, the alarm,
// a deep hole (the sender's skipped packet numbers) and packets late below
// the last ACK, at 20 MB/s. make spec-traces runs it with -tags quicacktrace: the
// fork's receivers trace each step, checked by spec/TraceAckFrequency.tla.
// It runs in a synctest bubble over an in-memory network (memNet).
func TestAckFrequencyOnReorderingPath(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		nw := &memNet{inbox: map[string]chan memPacket{}, delay: 10 * time.Millisecond, rate: 20e6, nth: 20, late: 2 * time.Millisecond}
		pa, pb := nw.listen("a"), nw.listen("b")
		a, b, end := memPair(t, pa, pb, wall, quiclink.Config{}, quiclink.Config{})
		defer end()
		if err := moveInOrder(a, b, 4<<20, "acks"); err != nil {
			t.Fatal(err)
		}
		// b asks a for an ACK every 10 packets (DefaultAckPolicy): a sent
		// 358 for b's 3362; ACKs every 2 packets (quic-go's default) 1697.
		if na, nb := pa.packets(), pb.packets(); na > nb/5 {
			t.Fatalf("a sent %d packets for b's %d, want at most a fifth: ACKs every 10 packets", na, nb)
		}
	})
}
