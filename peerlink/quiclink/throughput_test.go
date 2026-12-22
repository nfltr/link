// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"io"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	"github.com/nfltr/quic-go"
)

// TestThroughputReorderedPath: a session keeps its throughput on a path
// that reorders a few datagrams, as internet paths do. quic-go before
// its spurious-loss handling (v0.63.0) took each reordered packet for a
// loss and cut its congestion window for good: on this path a session
// fell to about 1 MB/s and kept falling, where TCP kept its rate.
//
// It runs in a synctest bubble over an in-memory network (memNet: 10 ms
// each way, every 100th datagram 2 ms late, a 10 MB/s bottleneck), so its
// rate is the path's, not the CPU a loaded host gave the flow: on real
// UDP it was judged against a clean path at the same time (a quarter of
// its rate), as a load burst during one run alone failed 4 of 20 runs
// under test-under-load. Here the session moves at least half the
// bottleneck's rate after a second of slow start, with BBR (a Node's
// default) and with Reno: the bug cuts a loss-based window, so only Reno
// shows it (1.4 MB/s with quic-go's spurious-loss detection removed; BBR
// keeps 19 MB/s).
func TestThroughputReorderedPath(t *testing.T) {
	t.Parallel()
	for _, cc := range []struct {
		name string
		cc   quiclink.Congestion
	}{{"bbr", quiclink.CongestionBBR}, {"reno", quiclink.CongestionReno}} {
		t.Run(cc.name, func(t *testing.T) {
			t.Parallel()
			throughputReorderedPath(t, cc.cc)
		})
	}
}

func throughputReorderedPath(t *testing.T, cc quiclink.Congestion) {
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		const rate = 10e6 // bytes per second each way
		nw := &memNet{inbox: map[string]chan memPacket{}, delay: 10 * time.Millisecond, rate: rate, nth: 100, late: 2 * time.Millisecond}
		const window = 16 << 20
		a, b, end := memPair(t, nw.listen("a"), nw.listen("b"), wall, quiclink.Config{Window: window, Congestion: cc}, quiclink.Config{Window: window, Congestion: cc})
		defer end()
		var got atomic.Int64
		go func() {
			_ = a.Serve(func(_ string, _ []byte, s peerlink.Session) {
				_, _ = io.Copy(io.Discard, readCounter{s, &got})
				_ = s.Close()
			})
		}()
		go func() { _ = b.Serve(func(string, []byte, peerlink.Session) {}) }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s, err := b.Open(ctx, "a", []byte("tput"))
		if err != nil {
			t.Fatal(err)
		}
		stop := make(chan struct{})
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			buf := make([]byte, 32<<10)
			for {
				select {
				case <-stop:
					_ = s.Close()
					return
				default:
				}
				if _, err := s.Write(buf); err != nil {
					return
				}
			}
		}()
		warm, d := time.Second, 2*time.Second // slow start: a few round trips
		if quiclink.TraceOnForTest {
			// Traced (-tags linktrace), each read is an autowin trace line:
			// 6 s of a path wrote too many for TLC to check in 300 s. The
			// bug cuts the window within the first round trips.
			warm, d = time.Second, time.Second
		}
		time.Sleep(warm)
		from := got.Load()
		time.Sleep(d)
		r := float64(got.Load()-from) / d.Seconds() / 1e6
		close(stop)
		<-sent
		t.Logf("%.1f MB/s at 20 ms RTT, every 100th datagram 2 ms late, bottleneck %.0f MB/s", r, rate/1e6)
		if r < rate/2/1e6 {
			t.Fatalf("%.2f MB/s, want at least half the bottleneck's %.0f", r, rate/1e6)
		}
	})
}

// memPair is a Node a (ca) on pa that dials Node b (cb) on pb, both in
// the caller's synctest bubble; wall is simWall's. end drains both and
// waits out quic-go's timers.
func memPair(t *testing.T, pa, pb *memPC, wall time.Time, ca, cb quiclink.Config) (a, b *quiclink.Node, end func()) {
	t.Helper()
	tr := &quic.Transport{Conn: pa}
	cb.PacketConn, cb.TLS = pb, simTLS(serverTLS("b"), wall)
	b = mustNew(t, cb)
	ca.Dial = func(ctx context.Context, _ string, c *quic.Config) (*quic.Conn, error) {
		return tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), c)
	}
	ca.Connect = []string{"b"}
	a = mustNew(t, ca)
	return a, b, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.Drain(ctx)
		_ = b.Drain(ctx)
		_ = tr.Close()
		_ = pa.Close()
		_ = pb.Close()
		time.Sleep(time.Minute) // quic-go's timers end
	}
}

// TestThroughputAfterBurstTheOtherWay: once b has sent a burst through a
// bottleneck, a's sessions toward b still get the path's rate: the burst
// leaves a's sender as a fresh connection's, and its window grows from
// there. a's RTT samples ride behind b's queue while a sends nothing but
// ACKs and flow control; quic-go before its fork's fix (HyStart only
// while the window is in use) took that queue for its own and left slow
// start at its initial window, then grew one packet per round trip:
// ~0.4 MB/s here. BBR that counted those app-limited samples toward full
// bandwidth leaves startup at their rate: an 8 KB window, 0.13 MB/s
// against 19.6 on a fresh path.
//
// It runs in a synctest bubble over an in-memory network (memNet, 50 ms
// each way, 20 MB/s each way with an unbounded queue), so its times and
// rates are the path's, not the CPU a loaded host gave each flow: on real
// UDP with a 30 s budget, loaded runners moved 0.2-0.9 MB/s and the 8 MiB
// burst once missed it. Every byte of the burst arrives, a's window after
// it is at least a fresh connection's, and a then moves at least half the
// bottleneck's rate after a second of slow start (ten round trips).
func TestThroughputAfterBurstTheOtherWay(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		const rate = 20e6 // bytes per second each way
		nw := &memNet{inbox: map[string]chan memPacket{}, delay: 50 * time.Millisecond, rate: rate}
		pa, pb := nw.listen("a"), nw.listen("b")
		tr := &quic.Transport{Conn: pa}
		const window = 16 << 20
		var qc atomic.Pointer[quic.Conn] // the one connection a dials (Conns 0: one)
		b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Window: window})
		a := mustNew(t, quiclink.Config{Dial: func(ctx context.Context, _ string, c *quic.Config) (*quic.Conn, error) {
			q, err := tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), c)
			if err == nil {
				qc.Store(q)
			}
			return q, err
		}, Connect: []string{"b"}, Window: window})
		var got atomic.Int64
		type result struct {
			n   int64
			err error
		}
		burst := make(chan result, 1)
		go func() {
			_ = a.Serve(func(_ string, _ []byte, s peerlink.Session) {
				n, err := io.Copy(io.Discard, s)
				_ = s.Close()
				burst <- result{n, err}
			})
		}()
		go func() {
			_ = b.Serve(func(_ string, _ []byte, s peerlink.Session) {
				_, _ = io.Copy(io.Discard, readCounter{s, &got})
				_ = s.Close()
			})
		}()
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
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		s, err := b.Open(ctx, "a", []byte("burst"))
		if err != nil {
			t.Fatal(err)
		}
		initial := qc.Load().ConnectionStats().CongestionWindow // a has sent nothing yet
		const burstBytes = 8 << 20
		start := time.Now()
		if _, err := s.Write(make([]byte, burstBytes)); err != nil {
			t.Fatal(err)
		}
		_ = s.Close()
		var r result
		select {
		case r = <-burst:
		case <-ctx.Done():
			t.Fatal("burst not received in 30 s of the path's time")
		}
		if r.err != nil || r.n != burstBytes {
			t.Fatalf("a read %d bytes of b's %d-byte burst, %v", r.n, burstBytes, r.err)
		}
		burstRate := burstBytes / time.Since(start).Seconds() / 1e6
		after := qc.Load().ConnectionStats().CongestionWindow

		up, err := a.Open(ctx, "b", []byte("up"))
		if err != nil {
			t.Fatal(err)
		}
		stop := make(chan struct{})
		sent := make(chan struct{})
		go func() {
			defer close(sent)
			buf := make([]byte, 32<<10)
			for {
				select {
				case <-stop:
					_ = up.Close()
					return
				default:
				}
				if _, err := up.Write(buf); err != nil {
					return
				}
			}
		}()
		const warm, d = time.Second, time.Second
		time.Sleep(warm)
		from := got.Load()
		time.Sleep(d)
		upRate := float64(got.Load()-from) / d.Seconds() / 1e6
		close(stop)
		<-sent
		grown := qc.Load().ConnectionStats().CongestionWindow
		t.Logf("a's window %d B fresh, %d after b's burst (%.1f MB/s), %d after sending %.1f MB/s a to b; 100 ms RTT, bottleneck %.0f MB/s", initial, after, burstRate, grown, upRate, rate/1e6)
		if after < initial {
			t.Fatalf("a's window %d B after b's burst, want at least a fresh connection's %d", after, initial)
		}
		if upRate < rate/2/1e6 {
			t.Fatalf("a moved %.2f MB/s toward b after b's burst, want at least half the bottleneck's %.0f", upRate, rate/1e6)
		}
	})
}

// readCounter adds each Read's bytes to n.
type readCounter struct {
	r io.Reader
	n *atomic.Int64
}

func (c readCounter) Read(b []byte) (int, error) {
	k, err := c.r.Read(b)
	c.n.Add(int64(k))
	return k, err
}
