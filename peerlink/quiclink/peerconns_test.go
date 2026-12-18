// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
)

// TestPeerConnsMeasure is a measurement, not a check (make
// measure-peerconns runs it under netem; skipped unless PEERCONNS_MEASURE
// is set): P parallel transfers of PEERCONNS_BYTES each (default 1 GiB),
// stopped at PEERCONNS_CAP (default 60 s), over
//   - relayed-1conn: link over TLS on one TCP connection, the agent link
//     on main and after the one-connection cut-over alike (relay/client
//     agent_link.go: PoolConfig{Min: 1}, Max 0 is 1), the relay's 4 MiB
//     window (relay-core TCPDataWindow);
//   - relayed-Pconn: the same on P TCP connections, a session on each;
//   - relayed-quic: the agent link over QUIC where the relay offers it
//     (main; the cut-over's agent connection is TLS on TCP only):
//     quiclink on one connection at the relay's 4 MiB window, fixed;
//   - direct-1conn: quiclink on one QUIC connection, the direct path's
//     settings (relay/client direct_client.go: Window 16 MiB, MaxWindow
//     64 MiB, BBR);
//   - direct-Pconn: the same with Config.Conns P (nfltr-send's sessions).
//
// One JSON line per row goes to PEERCONNS_OUT (and the test log).
func TestPeerConnsMeasure(t *testing.T) {
	if os.Getenv("PEERCONNS_MEASURE") == "" {
		t.Skip("a measurement: make measure-peerconns")
	}
	size := envInt64(t, "PEERCONNS_BYTES", 1<<30)
	capD, err := time.ParseDuration(envOr("PEERCONNS_CAP", "60s"))
	if err != nil {
		t.Fatal(err)
	}
	var out *os.File
	if p := os.Getenv("PEERCONNS_OUT"); p != "" {
		if out, err = os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err != nil { // #nosec G304 -- the measurer names PEERCONNS_OUT
			t.Fatal(err)
		}
		defer func() { _ = out.Close() }()
	}
	rows := strings.Fields(envOr("PEERCONNS_ROWS", "relayed-1conn relayed-Pconn relayed-quic direct-1conn direct-Pconn"))
	for _, ps := range strings.Fields(envOr("PEERCONNS_PARALLEL", "1 4")) {
		p, err := strconv.Atoi(ps)
		if err != nil || p < 1 {
			t.Fatalf("PEERCONNS_PARALLEL %q", ps)
		}
		for _, row := range rows {
			if p == 1 && strings.HasSuffix(row, "-Pconn") {
				continue // the same as -1conn
			}
			pl := peerConnsPath(t, row, p)
			got, el, done := moveParallel(pl, p, size, capD)
			r := map[string]any{"netem": os.Getenv("PEERCONNS_NETEM"), "row": row, "parallel": p,
				"bytes": got, "seconds": el.Seconds(), "MBps": float64(got) / el.Seconds() / 1e6, "complete": done}
			b, _ := json.Marshal(r)
			t.Logf("%s", b)
			if out != nil {
				_, _ = fmt.Fprintf(out, "%s\n", b)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = pl.a.Drain(ctx)
			_ = pl.b.Drain(ctx)
			cancel()
		}
	}
}

// peerConnsPath is row's pair for p transfers: a opens and writes, b reads.
func peerConnsPath(t *testing.T, row string, p int) pathLink {
	t.Helper()
	conns := 1
	if strings.HasSuffix(row, "-Pconn") {
		conns = p
	}
	if row != "relayed-1conn" && row != "relayed-Pconn" {
		cfg := quiclink.Config{Window: 16 << 20, MaxWindow: 64 << 20}
		if row == "relayed-quic" {
			cfg = quiclink.Config{Window: 4 << 20}
		}
		pc := listenUDP(t)
		bc, ac := cfg, cfg
		bc.PacketConn, bc.TLS = pc, serverTLS("b")
		ac.Dial, ac.Conns = dialer("a", "b", pc.LocalAddr().String()), conns
		return pathLink{a: mustNew(t, ac), b: mustNew(t, bc)}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	lc := link.Config{Window: 4 << 20}
	bl, al := lc, lc
	bl.Auth, al.Auth = link.NameAuth("b"), link.NameAuth("a")
	b, err := peerlink.New(peerlink.Config{Listener: tls.NewListener(ln, serverTLS("b")), Link: bl})
	if err != nil {
		t.Fatal(err)
	}
	a, err := peerlink.New(peerlink.Config{Link: al, Connect: []string{"b"},
		Pool: link.PoolConfig{Min: 1, Max: conns, Grow: func(link.PoolStats) bool { return true }, GrowWait: 5 * time.Second},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			d := tls.Dialer{Config: clientTLS("a", "b", "link")}
			return d.DialContext(ctx, "tcp", ln.Addr().String())
		}})
	if err != nil {
		t.Fatal(err)
	}
	return pathLink{a: a, b: b}
}

// moveParallel writes size bytes on each of p sessions a opens to b and
// returns the bytes b read, the time until the last session ended (or
// capD), and whether every byte arrived.
// realclock: quic-go (its timers and real UDP; not shown to run in a synctest bubble)
func moveParallel(pl pathLink, p int, size int64, capD time.Duration) (int64, time.Duration, bool) {
	var got atomic.Int64
	var ended sync.WaitGroup
	ended.Add(p)
	go func() {
		_ = pl.b.Serve(func(_ string, _ []byte, s peerlink.Session) {
			defer ended.Done()
			buf := make([]byte, 256<<10)
			for {
				n, err := s.Read(buf)
				got.Add(int64(n))
				if err != nil {
					return
				}
			}
		})
	}()
	go func() { _ = pl.a.Serve(func(string, []byte, peerlink.Session) {}) }()
	ctx, cancel := context.WithTimeout(context.Background(), capD+30*time.Second)
	defer cancel()
	ss := make([]peerlink.Session, p)
	for i := range ss {
		s, err := pl.a.Open(ctx, "b", nil)
		if err != nil {
			return 0, time.Nanosecond, false
		}
		ss[i] = s
	}
	start := time.Now()
	stop := time.AfterFunc(capD, func() {
		for _, s := range ss {
			_ = s.Close()
		}
	})
	defer stop.Stop()
	buf := make([]byte, 256<<10)
	for _, s := range ss {
		go func() {
			for left := size; left > 0; {
				n, err := s.Write(buf[:min(int64(len(buf)), left)])
				left -= int64(n)
				if err != nil {
					return
				}
			}
			_ = s.CloseWrite()
		}()
	}
	waited := make(chan struct{})
	go func() { ended.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(capD + 10*time.Second):
	}
	el := time.Since(start)
	n := got.Load()
	return n, el, n == size*int64(p)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt64(t *testing.T, k string, def int64) int64 {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		t.Fatalf("%s %q", k, v)
	}
	return n
}
