// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlinktest_test

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/nfltr/link/peerlink/peerlinktest"
)

// TestProxyThrottleRate: a throttled Proxy relays at its rate, give or
// take (on Linux it once relayed a seventh of it: Throttle).
func TestProxyThrottleRate(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() //nolint:errcheck
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close() //nolint:errcheck
		buf := make([]byte, 32<<10)
		for {
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	}()
	p := peerlinktest.NewProxy(t, ln.Addr().String())
	const rate, size = 1 << 20, 2 << 20
	p.Throttle(rate)
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() //nolint:errcheck
	start := time.Now()
	if _, err := io.CopyN(io.Discard, c, size); err != nil {
		t.Fatal(err)
	}
	got := float64(size) / time.Since(start).Seconds()
	t.Logf("%.0f KiB/s at a rate of %d KiB/s", got/1024, rate>>10)
	if got < 0.6*rate || got > 1.5*rate {
		t.Fatalf("relayed %.0f KiB/s, rate %d KiB/s", got/1024, rate>>10)
	}
}

// echoServer accepts one connection on loopback and echoes it until EOF,
// then closes its writing half.
func echoServer(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close() //nolint:errcheck
		_, _ = io.Copy(c, c)
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	return ln.Addr().String()
}

// roundTrip writes one byte on c and returns how long its echo took.
func roundTrip(t *testing.T, c net.Conn) time.Duration {
	start := time.Now()
	if _, err := c.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(c, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	return time.Since(start)
}

// TestProxyStallDelayFin: Stall holds the bytes, then relays them; Delay
// adds latency each way; Fin makes the dialer read EOF.
func TestProxyStallDelayFin(t *testing.T) {
	p := peerlinktest.NewProxy(t, echoServer(t))
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() //nolint:errcheck
	if d := roundTrip(t, c); d > 200*time.Millisecond {
		t.Fatalf("an echo took %v unfaulted", d)
	}
	p.Stall(300 * time.Millisecond)
	if d := roundTrip(t, c); d < 250*time.Millisecond {
		t.Fatalf("an echo took %v in a 300 ms stall", d)
	}
	p.Delay(100 * time.Millisecond)
	if d := roundTrip(t, c); d < 200*time.Millisecond {
		t.Fatalf("an echo took %v with 100 ms each way", d)
	}
	p.Delay(0)
	p.Fin()
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := c.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("read after Fin: %d, %v, want EOF", n, err)
	}
}

// TestUDPProxyStallDelay: a stalled UDPProxy drops, then relays again;
// Delay adds latency each way.
func TestUDPProxyStallDelay(t *testing.T) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close() //nolint:errcheck
	go func() {
		buf := make([]byte, 64)
		for {
			n, a, err := pc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = pc.WriteToUDP(buf[:n], a)
		}
	}()
	p := peerlinktest.NewUDPProxy(t, pc.LocalAddr().String())
	c, err := net.Dial("udp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() //nolint:errcheck
	echoed := func(wait time.Duration) (time.Duration, bool) {
		start := time.Now()
		_, _ = c.Write([]byte{1})
		_ = c.SetReadDeadline(start.Add(wait))
		_, err := c.Read(make([]byte, 1))
		return time.Since(start), err == nil
	}
	if _, ok := echoed(time.Second); !ok {
		t.Fatal("no echo unfaulted")
	}
	p.Stall(time.Second)
	if _, ok := echoed(300 * time.Millisecond); ok {
		t.Fatal("an echo crossed a stall")
	}
	time.Sleep(800 * time.Millisecond)
	p.Delay(100 * time.Millisecond)
	if d, ok := echoed(time.Second); !ok || d < 200*time.Millisecond {
		t.Fatalf("echo %v after %v with 100 ms each way", ok, d)
	}
}

// TestProxyPipes: a target that stops reading shows in Pipes as the
// dialer's pipe writing since then, bytes held, its last write long ago;
// the other direction reads, and both end once the connection does.
func TestProxyPipes(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() //nolint:errcheck
	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := ln.Accept(); err == nil {
			accepted <- c // never read
		}
	}()
	p := peerlinktest.NewProxy(t, ln.Addr().String())
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = c.Write(make([]byte, 64<<20)) }() // more than every buffer on the way holds
	tc := <-accepted
	var up, down peerlinktest.PipeStats
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		// The proxy dials the target (tc above) before it adds the
		// connection's pipes: none yet is no answer.
		ps := p.Pipes()
		if len(ps) > 2 {
			t.Fatalf("pipes %+v, want both directions of one connection", ps)
		}
		if len(ps) == 2 {
			up, down = ps[0], ps[1]
			if up.State == "write" && time.Since(up.Since) > 300*time.Millisecond {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the dialer's pipe never stayed writing: %+v", up)
		}
	}
	if up.Conn != 1 || up.Dir != "dialer>target" || down.Dir != "target>dialer" {
		t.Fatalf("pipes %+v %+v", up, down)
	}
	if up.Read <= up.Written || up.Written == 0 || up.LastRead.IsZero() || time.Since(up.LastWrite) < 300*time.Millisecond {
		t.Fatalf("a stopped reader's pipe: %+v", up)
	}
	if down.State != "read" || down.Read != 0 || !down.LastRead.IsZero() {
		t.Fatalf("the quiet direction: %+v", down)
	}
	_ = c.Close()
	_ = tc.Close()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		ps := p.Pipes()
		if ps[0].State == "ended" && ps[1].State == "ended" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pipes did not end: %+v", ps)
		}
	}
}
