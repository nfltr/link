// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
)

// chanListener is a net.Listener of the connections sent to it.
type chanListener struct {
	conns chan net.Conn
	done  chan struct{}
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *chanListener) Close() error   { close(l.done); return nil }
func (l *chanListener) Addr() net.Addr { return &net.TCPAddr{} }

// openOnly holds a peer's reads once deaf is closed.
type openOnly struct {
	net.Conn
	deaf, closed chan struct{}
}

func (c *openOnly) Read(b []byte) (int, error) {
	select {
	case <-c.deaf:
		<-c.closed
		return 0, net.ErrClosed
	default:
		return c.Conn.Read(b)
	}
}

// TestNodeDrainEndsPeersThatNeverRead: a Node's drain past its deadline
// gives its connections one bound together, and ends every one of them,
// also when none of their peers reads.
func TestNodeDrainEndsPeersThatNeverRead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const peers = 3
		ln := &chanListener{conns: make(chan net.Conn), done: make(chan struct{})}
		// The silence is the peers' choice, not a dead network: the drain ends well before either side's liveness.
		live := link.LivenessDatacenter
		n, err := New(Config{Listener: ln, Link: link.Config{Auth: link.NoAuth, Liveness: live}})
		if err != nil {
			t.Fatal(err)
		}
		served := make(chan error, 1)
		go func() {
			served <- n.Serve(func(_ string, _ []byte, s Session) { _, _ = s.Write(make([]byte, 8<<20)) })
		}()
		deaf, closed := make(chan struct{}), make(chan struct{})
		var ms []*link.Mux
		for range peers {
			a, b := net.Pipe()
			ln.conns <- b
			c, err := link.Client(context.Background(), &openOnly{Conn: a, deaf: deaf, closed: closed}, link.Config{Liveness: live})
			if err != nil {
				t.Fatal(err)
			}
			m := link.NewMux(c)
			ms = append(ms, m)
			go func() { _ = m.Serve(nil) }()
			if _, err := m.Open(context.Background(), []byte("much")); err != nil {
				t.Fatal(err)
			}
		}
		close(deaf)
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		done, start := make(chan error, 1), time.Now()
		go func() { done <- n.Drain(ctx) }()
		select {
		case err := <-done:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Drain: %v, want the deadline's error", err)
			}
		case <-time.After(7*time.Second + 100*time.Millisecond):
			t.Errorf("the drain still waits %v on", time.Since(start))
		}
		n.mu.Lock()
		var left []*link.Mux
		for _, s := range n.served {
			left = append(left, s...)
		}
		n.mu.Unlock()
		for _, m := range left { // what the drain left open: ended here, so the bubble ends
			select {
			case <-m.Conn().Done():
			default:
				t.Error("a connection outlived its Node's drain")
				_ = m.Close()
			}
		}
		close(closed)
		for _, m := range ms {
			_ = m.Close()
		}
		<-served
	})
}

// slowBye is a connection whose Close waits, as TLS's does for a peer that
// reads nothing, 5 s or until its writes fail.
type slowBye struct {
	net.Conn
	failed chan struct{}
	once   sync.Once
}

func (c *slowBye) SetWriteDeadline(at time.Time) error {
	if !at.IsZero() && !at.After(time.Now()) {
		c.once.Do(func() { close(c.failed) })
	}
	return c.Conn.SetWriteDeadline(at)
}

func (c *slowBye) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	select {
	case <-c.failed:
	case <-ctx.Done():
	}
	return c.Conn.Close()
}

// TestClosesDoNotAddUp: a Node's Drain and a Pool's Close close all their
// connections at once: one that is slow to close keeps none of the others.
func TestClosesDoNotAddUp(t *testing.T) {
	t.Parallel()
	const peers = 20
	within := func(t *testing.T, what string, f func()) {
		t.Helper()
		start := time.Now()
		f()
		if took := time.Since(start); took > 200*time.Millisecond {
			t.Errorf("%s of %d connections took %v", what, peers, took)
		}
	}
	t.Run("node", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			ln := &chanListener{conns: make(chan net.Conn), done: make(chan struct{})}
			n, err := New(Config{Listener: ln, Link: link.Config{Auth: link.NoAuth}})
			if err != nil {
				t.Fatal(err)
			}
			served := make(chan error, 1)
			go func() { served <- n.Serve(func(_ string, _ []byte, _ Session) {}) }()
			for range peers {
				a, b := net.Pipe()
				ln.conns <- &slowBye{Conn: b, failed: make(chan struct{})}
				c, err := link.Client(context.Background(), a, link.Config{})
				if err != nil {
					t.Fatal(err)
				}
				m := link.NewMux(c)
				go func() { _ = m.Serve(nil) }()
				defer m.Close() //nolint:errcheck
				if _, err := m.Open(context.Background(), []byte("x")); err != nil {
					t.Fatal(err)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			within(t, "the drain", func() { _ = n.Drain(ctx) })
			<-served
		})
	})
	t.Run("pool", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			p, err := link.NewPool(link.PoolConfig{Min: peers, Max: peers, Dial: func(context.Context) (net.Conn, error) {
				a, b := net.Pipe()
				go func() {
					c, _, err := link.Server(context.Background(), b, link.Config{Auth: link.NoAuth})
					if err != nil {
						return
					}
					_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) { _ = s.Accept() })
				}()
				return &slowBye{Conn: a, failed: make(chan struct{})}, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			for range peers { // a session on each: closed at once, not once idle
				if _, err := p.Open(context.Background(), []byte("x")); err != nil {
					t.Fatal(err)
				}
			}
			within(t, "the close", func() { _ = p.Close() })
			time.Sleep(6 * time.Second)
		})
	})
}
