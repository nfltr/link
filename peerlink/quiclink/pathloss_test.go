// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nfltr/link/peerlink/quiclink"
	"github.com/nfltr/quic-go"
	"github.com/nfltr/quic-go/qlog"
)

// lossyPC is a UDP socket on a lossy, slow network: each packet it sends
// is dropped with probability loss (a seeded draw) and otherwise leaves
// delay later.
type lossyPC struct {
	net.PacketConn
	loss  float64
	delay time.Duration
	mu    sync.Mutex
	r     *rand.Rand
}

func (l *lossyPC) WriteTo(b []byte, to net.Addr) (int, error) {
	l.mu.Lock()
	drop := l.r.Float64() < l.loss
	l.mu.Unlock()
	if drop {
		return len(b), nil
	}
	p := append([]byte(nil), b...)
	time.AfterFunc(l.delay, func() { _, _ = l.PacketConn.WriteTo(p, to) })
	return len(b), nil
}

// pathLossStall bounds a read's wait on real sockets, under the 30 s
// bounds a stall would wait out: the sim's hang bound (simPathStall)
// with room for a busy VM.
const pathLossStall = 20 * time.Second

// TestPathSwitchUnderLoss: a session moves between its paths mid-transfer
// while the direct path (QUIC) loses 0, 1 or 3 % of its packets each way
// at a 40 ms round trip: from the relay to the direct path, and from the
// direct path back to the relay when the direct connection dies. Every
// byte arrives, once, in order, both ways, and the session ends on the
// path it moved to, and no read waits pathLossStall for its next bytes
// beyond the time the process itself was stopped (processStops).
// A cell that wrote no byte either way for 15 s logs each end's state, the direct connection's
// statistics and every goroutine.
//
// make smoke-pathloss-starved hunts a stall on a starved machine with
// LINK_PATHLOSS_STALL (a stall bound: the dump then, and red past it),
// LINK_PATHLOSS_SOCKBUF (each UDP socket's buffers, in bytes) and
// LINK_PATHLOSS_QLOG=1 (each cell's qlog, printed base64 tar.gz between
// QLOG-BEGIN and QLOG-END when the cell fails).
//
// serial: real sockets on the wall clock; t.Setenv (QLOGDIR)
func TestPathSwitchUnderLoss(t *testing.T) {
	//realclock: real-socket: real UDP sockets on the wall clock; TestSimPathLoss is the gate (make ci), this the smoke of the real thing (make smoke-pathloss on the VMs)
	if os.Getenv("LINK_REALCLOCK") == "" {
		t.Skip("real sockets on the wall clock: make smoke-pathloss (LINK_REALCLOCK=1)")
	}
	const n = 4 << 20
	dump, bound := 15*time.Second, pathLossStall
	if v := os.Getenv("LINK_PATHLOSS_STALL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			t.Fatalf("LINK_PATHLOSS_STALL=%q: %v", v, err)
		}
		dump, bound = d, d
	}
	sockBuf, _ := strconv.Atoi(os.Getenv("LINK_PATHLOSS_SOCKBUF"))
	for _, loss := range []float64{0, 0.01, 0.03} {
		for _, to := range []string{"direct", "relay"} {
			t.Run(fmt.Sprintf("to-%s/loss-%g", to, loss*100), func(t *testing.T) {
				seed := uint64(time.Now().UnixNano())
				if os.Getenv("LINK_PATHLOSS_QLOG") != "" {
					qlogCell(t)
				}
				var mu sync.Mutex
				k := uint64(0)
				p := newDirectPairNet(t, func(pc net.PacketConn) net.PacketConn {
					mu.Lock()
					defer mu.Unlock()
					k++
					if u, ok := pc.(*net.UDPConn); ok && sockBuf > 0 {
						_ = u.SetReadBuffer(sockBuf)
						_ = u.SetWriteBuffer(sockBuf)
					}
					return &lossyPC{PacketConn: pc, loss: loss, delay: 20 * time.Millisecond, r: rand.New(rand.NewPCG(seed, k))}
				})
				c, s := p.session(t, 1)
				mid := func() { p.direct(t, c, 1) }
				if to == "relay" {
					p.direct(t, c, 1) // the first half goes direct, over the lossy path
					mid = p.killDirect
				}
				t0 := time.Now()
				stop, watched := make(chan struct{}), make(chan struct{})
				defer func() { close(stop); <-watched }()
				go func() { // a stalled cell's state: no byte written either way for dump
					defer close(watched)
					tk := time.NewTicker(dump / 20) //realclock: real-socket smoke's stall watch
					defer tk.Stop()
					last, since := uint64(0), time.Now()
					for {
						select {
						case <-stop:
							return
						case <-tk.C:
						}
						if w := c.Written() + s.Written(); w != last || w == 2*n {
							last, since = w, time.Now()
							continue
						}
						if time.Since(since) < dump {
							continue
						}
						p.mu.Lock()
						for _, e := range p.evs {
							t.Log("STALL", e)
						}
						for _, q := range p.conns {
							t.Logf("STALL direct conn: %+v ctx=%v", q.ConnectionStats(), q.Context().Err())
						}
						p.mu.Unlock()
						t.Logf("STALL a: %s; b: %s", state(c), state(s))
						var sb strings.Builder
						_ = pprof.Lookup("goroutine").WriteTo(&sb, 1)
						t.Log("STALL goroutines:\n" + sb.String())
						return
					}
				}()
				stopped := processStops(t)
				gap, err := exchangeErr(c, s, randBytes(n, seed), randBytes(n, seed+1), n/2, mid, nil)
				d, frozen := time.Since(t0), stopped()
				if err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				if gap-frozen > bound {
					t.Fatalf("a read waited %v for its next bytes, %v of it with the process stopped, want under %v (seed %d)", gap, frozen, bound, seed)
				}
				if c.Path() != to {
					t.Fatalf("path %q at the end, want %q (seed %d)", c.Path(), to, seed)
				}
				t.Logf("PATHLOSS to=%s loss=%g%% bytes=%d secs=%.3f MB/s=%.2f gap=%.3f stopped=%.3f seed=%d", to, loss*100, 2*n, d.Seconds(), 2*n/1e6/d.Seconds(), gap.Seconds(), frozen.Seconds(), seed)
			})
		}
	}
}

// processStops measures how long this process does not run: a ticker
// every 20 ms whose late ticks are time the OS did not schedule it (a
// background process on a loaded macOS: up to 15 s, both ends of every
// connection here silent at once, their timers late by as much). The
// returned func gives the longest stop so far. A read's wait less that is
// the connection's own (link's quiclink watch discounts a stop likewise).
func processStops(t *testing.T) func() time.Duration {
	const tick = 20 * time.Millisecond
	var mu sync.Mutex
	var longest time.Duration
	tk := time.NewTicker(tick) //realclock: real-socket smoke: the OS's scheduling of this process
	done := make(chan struct{})
	go func() {
		last := time.Now()
		for {
			select {
			case <-done:
				return
			case now := <-tk.C:
				mu.Lock()
				longest = max(longest, now.Sub(last)-tick)
				mu.Unlock()
				last = now
			}
		}
	}()
	t.Cleanup(func() { tk.Stop(); close(done) })
	return func() time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return longest
	}
}

// qlogCell records a qlog of each QUIC connection of t's pair in a
// directory of its own and, when t failed, logs them as a base64 tar.gz
// between QLOG-BEGIN and QLOG-END (scripts/stall-hunt.sh extracts it).
// Its cleanup runs after the pair's, which closes the connections.
func qlogCell(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("QLOGDIR", dir)
	quiclink.SetQUICConfigHook(func(c *quic.Config) { c.Tracer = qlog.DefaultConnectionTracer })
	t.Cleanup(func() {
		quiclink.SetQUICConfigHook(nil)
		if !t.Failed() {
			return
		}
		time.Sleep(500 * time.Millisecond) //realclock: quic-go's qlog writers of the closed connections flush
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		tw := tar.NewWriter(zw)
		files, _ := filepath.Glob(filepath.Join(dir, "*.sqlog"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Log(err)
				continue
			}
			_ = tw.WriteHeader(&tar.Header{Name: filepath.Base(f), Mode: 0o644, Size: int64(len(b))})
			_, _ = tw.Write(b)
		}
		_ = tw.Close()
		_ = zw.Close()
		t.Logf("QLOG-BEGIN %s %d files\n%s\nQLOG-END", t.Name(), len(files), base64.StdEncoding.EncodeToString(buf.Bytes()))
	})
}
