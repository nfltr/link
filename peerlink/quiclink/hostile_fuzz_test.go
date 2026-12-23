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

// FuzzPeerStreams: a Node whose authenticated peer speaks QUIC but writes
// any bytes: on its control stream (GOAWAY, DONE, counts, the sessions'
// receipts and ends), on the streams it opens (chain, preamble, bytes) or,
// where the Node dialled, on its side of the session the Node opened (the
// answer, bytes), and in datagrams. The Node writes, reads and closes
// every session. No panic, no hang: each session's calls return, and once
// the peer hung up, Drain does. The input: the Node's side, then messages,
// each a kind, a length and its bytes.
func FuzzPeerStreams(f *testing.F) {
	const (
		control = iota
		stream
		datagram
	)
	in := func(side byte, msgs ...[]byte) []byte {
		b := []byte{side}
		for _, m := range msgs {
			b = append(append(b, m[0], byte(len(m)-1)), m[1:]...) // #nosec G115 -- short
		}
		return b
	}
	msg := func(kind byte, b ...byte) []byte { return append([]byte{kind}, b...) }
	open := append(make([]byte, 17), 0, 1, 'h', 'x', 'y') // chain, preamble, bytes
	for _, side := range []byte{0, 1} {
		f.Add(in(side))
		f.Add(in(side, msg(stream, open...), msg(control, 'R', 0, 'E', 0), msg(datagram, 0, 'd')))
		f.Add(in(side, msg(stream, 0, 0, 'o', 'k'), msg(control, 'C', 'A', 0, 'G', 'D')))
		f.Add(in(side, msg(stream, 1, 0, 0, 0, 0, 1, 0, 2, 'n', 'o')))
		f.Add(in(side, msg(control, append([]byte("N18446744073709551615;"), 'G', 'D')...)))
		f.Add(in(side, msg(control, 'N', '-', '1', ';'), msg(stream, 2, 0)))
		f.Add(in(side, msg(control, 'E', 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff), msg(datagram, 0xff, 0xff)))
		f.Add(in(side, msg(stream, 0xff), msg(stream, open[:19]...), msg(stream)))
	}
	wall := simWall()
	f.Fuzz(func(t *testing.T, in []byte) {
		if len(in) == 0 || len(in) > 1<<10 {
			return
		}
		dials, in := in[0]&1 == 1, in[1:] // dials: the Node dialled the peer
		var msgs [3][][]byte
		for n := 0; len(in) >= 2 && n < 16; n++ {
			k, b := in[0]%3, in[2:min(len(in), 2+int(in[1]))]
			msgs[k] = append(msgs[k], b)
			in = in[2+len(b):]
		}
		synctest.Test(t, func(t *testing.T) {
			nw := &memNet{inbox: map[string]chan memPacket{}}
			pn, pp := nw.listen("node"), nw.listen("peer")
			tr := &quic.Transport{Conn: pp}
			ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
			defer cancel()
			// what a Node requires of its peer's QUIC, and datagrams
			qc := &quic.Config{EnableDatagrams: true, EnableStreamResetPartialDelivery: true, MaxIncomingUniStreams: 1,
				AckFrequency: &quic.AckFrequency{AckElicitingThreshold: 9, ReorderingThreshold: 10}}
			cfg := quiclink.Config{PacketConn: pn, TLS: simTLS(serverTLS("b"), wall), Liveness: link.LivenessFast, Datagrams: true}
			var ln *quic.Listener
			if dials {
				tc := simTLS(serverTLS("b"), wall)
				tc.NextProtos = []string{quiclink.ALPNEndAck}
				var err error
				if ln, err = tr.Listen(tc, qc); err != nil {
					t.Fatal(err)
				}
				trn := &quic.Transport{Conn: pn}
				defer trn.Close() //nolint:errcheck
				cfg = quiclink.Config{Liveness: link.LivenessFast, Datagrams: true, Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
					return trn.Dial(ctx, pp.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
				}}
			}
			n := mustNew(t, cfg)
			use := func(s peerlink.Session) { // the application's: every call must return
				if d, ok := s.(interface{ OnDatagram(func([]byte)) }); ok {
					d.OnDatagram(func([]byte) {})
				}
				_, _ = s.Write([]byte("hello"))
				_, _ = io.Copy(io.Discard, s)
				_ = s.CloseWrite()
				_ = s.Close()
			}
			go func() {
				_ = n.Serve(func(_ string, _ []byte, s peerlink.Session) { go use(s) })
			}()
			opened := make(chan struct{})
			var q *quic.Conn
			var err error
			if dials {
				go func() {
					defer close(opened)
					if s, err := n.Open(ctx, "b", []byte("h")); err == nil {
						use(s)
					}
				}()
				q, err = ln.Accept(ctx)
			} else {
				close(opened)
				q, err = tr.Dial(ctx, pn.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
			}
			if err != nil {
				t.Fatal(err)
			}
			if u, err := q.OpenUniStream(); err == nil {
				for _, b := range msgs[control] {
					_, _ = u.Write(b)
				}
			}
			go func() {
				for { // the Node's own control stream and answers, read and dropped
					u, err := q.AcceptUniStream(ctx)
					if err != nil {
						return
					}
					go func() { _, _ = io.Copy(io.Discard, u) }()
				}
			}()
			for i, b := range msgs[stream] {
				var s *quic.Stream
				if dials && i == 0 {
					s, err = q.AcceptStream(ctx)
				} else {
					s, err = q.OpenStream()
				}
				if err != nil {
					break // the Node hung up, or takes no more streams
				}
				_, _ = s.Write(b)
				_ = s.Close()
				go func() { _, _ = io.Copy(io.Discard, s) }()
			}
			for _, b := range msgs[datagram] {
				_ = q.SendDatagram(b)
			}
			time.Sleep(5 * time.Minute) // every bound of a session passes
			_ = q.CloseWithError(0, "")
			drained := make(chan struct{})
			go func() { defer close(drained); _ = n.Drain(ctx) }()
			for what, done := range map[string]chan struct{}{"the opened session": opened, "Drain": drained} {
				select {
				case <-done:
				case <-time.After(5 * time.Minute):
					t.Fatalf("hang: %s had not ended 5 minutes after the peer hung up", what)
				}
			}
			if ln != nil {
				_ = ln.Close()
			}
			_ = tr.Close()
			_ = pn.Close()
			_ = pp.Close()
			time.Sleep(time.Minute) // quic-go's timers end
		})
	})
}
