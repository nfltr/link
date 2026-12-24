// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
)

// relayWithAgent is a Node without Dial (a relay) that serves, and an agent,
// "b", connected to it on the loopback.
func relayWithAgent(tb testing.TB) *quiclink.Node {
	tb.Helper()
	pc := listenUDP(tb)
	relay := mustNew(tb, quiclink.Config{PacketConn: pc, TLS: serverTLS("a")})
	agent := mustNew(tb, quiclink.Config{Dial: dialer("b", "a", pc.LocalAddr().String()), Connect: []string{"a"}})
	done := make(chan struct{}, 2)
	go func() {
		_ = relay.Serve(func(_ string, _ []byte, s peerlink.Session) { _ = s.Close() })
		done <- struct{}{}
	}()
	go func() {
		_ = agent.Serve(func(_ string, _ []byte, s peerlink.Session) { _ = s.Close() })
		done <- struct{}{}
	}()
	tb.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // no session to wait for
		_ = agent.Drain(ctx)
		_ = relay.Drain(ctx)
		<-done
		<-done
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := relay.Open(ctx, "b", nil)
	if err != nil {
		tb.Fatal(err)
	}
	_ = s.Close()
	return relay
}

// TestPickLooksAtOnePeersConnections: with 50,000 other peers connected,
// choosing the connection of an open allocates nothing, and the fastest of
// 200 takes under 50 us: tens of nanoseconds when it looks at the one
// peer's connections, a millisecond when it looks at every peer's.
//
// serial: testing.AllocsPerRun refuses a parallel test
// realclock: quic-go (its timers and real UDP; not shown to run in a synctest bubble)
func TestPickLooksAtOnePeersConnections(t *testing.T) {
	relay := relayWithAgent(t)
	defer quiclink.Crowd(relay, 50_000)()
	var err error
	fastest := time.Hour
	allocs := testing.AllocsPerRun(200, func() {
		start := time.Now()
		err = quiclink.PickServed(context.Background(), relay, "b")
		fastest = min(fastest, time.Since(start))
	})
	if err != nil || allocs != 0 {
		t.Errorf("picked with error %v and %v allocations, want the agent's connection with none", err, allocs)
	}
	if fastest > 50*time.Microsecond {
		t.Errorf("the fastest pick took %s", fastest)
	}
}

// BenchmarkOpenServed: an open to one peer among many connected; its time
// does not grow with their number. pick is the choice of the connection,
// under the Node's lock, which every open waits for.
func BenchmarkOpenServed(b *testing.B) {
	for _, n := range []int{1_000, 10_000} {
		relay := relayWithAgent(b)
		leave := quiclink.Crowd(relay, n)
		b.Run(fmt.Sprintf("pick/peers=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := quiclink.PickServed(context.Background(), relay, "b"); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("open/peers=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s, err := relay.Open(context.Background(), "b", nil)
				if err != nil {
					b.Fatal(err)
				}
				_ = s.Close()
			}
		})
		leave()
	}
}
