// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
)

// relayWithAgent is a Node without Dial (a relay) that serves, and "agent",
// connected to it over an in-memory pipe.
func relayWithAgent(tb testing.TB) *Node {
	tb.Helper()
	l := &pipeListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	relay, err := New(Config{Listener: l, Link: link.Config{Auth: link.NameAuth("relay")}})
	if err != nil {
		tb.Fatal(err)
	}
	agent, err := New(Config{Link: link.Config{Auth: link.NameAuth("agent")}, Connect: []string{"relay"},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			a, b := net.Pipe()
			select {
			case l.conns <- b:
				return a, nil
			case <-l.closed:
				return nil, net.ErrClosed
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}})
	if err != nil {
		tb.Fatal(err)
	}
	done := make(chan struct{}, 2)
	go func() { _ = relay.Serve(func(string, []byte, Session) {}); done <- struct{}{} }()
	go func() { _ = agent.Serve(func(_ string, _ []byte, s Session) { _ = s.Close() }); done <- struct{}{} }()
	tb.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // no session to wait for
		_ = agent.Drain(ctx)
		_ = relay.Drain(ctx)
		<-done
		<-done
	})
	s, err := relay.Open(context.Background(), "agent", nil)
	if err != nil {
		tb.Fatal(err)
	}
	_ = s.Close()
	return relay
}

type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error   { close(l.closed); return nil }
func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// crowd has n more peers connected to node, each with one connection that
// carries nothing; the func it returns takes them away, before a Drain.
func crowd(node *Node, n int) (leave func()) {
	node.mu.Lock()
	defer node.mu.Unlock()
	for i := range n {
		node.served[fmt.Sprintf("peer-%05d", i)] = []*link.Mux{new(link.Mux)}
	}
	return func() {
		node.mu.Lock()
		defer node.mu.Unlock()
		for i := range n {
			delete(node.served, fmt.Sprintf("peer-%05d", i))
		}
	}
}

// TestPickLooksAtOnePeersConnections: with 50,000 other peers connected,
// choosing the connection of an open allocates nothing, and the fastest of
// 200 takes under 50 us: tens of nanoseconds when it looks at the one
// peer's connections, a millisecond when it looks at every peer's.
//
// serial: testing.AllocsPerRun refuses a parallel test
func TestPickLooksAtOnePeersConnections(t *testing.T) {
	relay := relayWithAgent(t)
	defer crowd(relay, 50_000)()
	var got *link.Mux
	fastest := time.Hour
	allocs := testing.AllocsPerRun(200, func() {
		start := time.Now()
		relay.mu.Lock()
		got = relay.pickLocked("agent", nil)
		relay.mu.Unlock()
		fastest = min(fastest, time.Since(start))
	})
	if got == nil || allocs != 0 {
		t.Errorf("picked %v with %v allocations, want the agent's connection with none", got, allocs)
	}
	if fastest > 50*time.Microsecond {
		t.Errorf("the fastest pick took %s", fastest)
	}
}

// TestUnreachablePeerNamesTheConnected: the error of an open to a peer that
// is not connected still names the peers that are.
func TestUnreachablePeerNamesTheConnected(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		relay := relayWithAgent(t)
		defer crowd(relay, 1)()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		_, err := relay.Open(ctx, "gone", nil)
		if !errors.Is(err, ErrPeerUnreachable) || !strings.Contains(err.Error(), `["agent" "peer-00000"]`) {
			t.Errorf("open to a peer not connected: %v", err)
		}
	})
}

// BenchmarkOpenServed: an open to one peer among many connected; its time
// does not grow with their number. pick is the choice of the connection,
// under the Node's lock, which every open waits for.
func BenchmarkOpenServed(b *testing.B) {
	for _, n := range []int{1_000, 10_000} {
		relay := relayWithAgent(b)
		leave := crowd(relay, n)
		b.Run(fmt.Sprintf("pick/peers=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				relay.mu.Lock()
				m := relay.pickLocked("agent", nil)
				relay.mu.Unlock()
				if m == nil {
					b.Fatal("no connection")
				}
			}
		})
		b.Run(fmt.Sprintf("open/peers=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				s, err := relay.Open(context.Background(), "agent", nil)
				if err != nil {
					b.Fatal(err)
				}
				_ = s.Close()
			}
		})
		leave()
	}
}
