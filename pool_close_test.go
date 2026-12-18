// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
)

// TestPoolOpenRacingCloseFails (link audit L5): a Close that lands
// between Open's pick and its OPEN found the connection idle, so it shuts
// it once flushed; the Open still added its session there and returned it
// with no error, on a connection already going down. Open must fail
// net.ErrClosed as every Open after Close does (Pool's doc: Open fails
// from then on), never hand back a session that dies at its first use.
// serial: sets the package variable testHookOpenChecked
func TestPoolOpenRacingCloseFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := mustPool(t, PoolConfig{Link: v2cfg, Min: 1, Dial: func(context.Context) (net.Conn, error) { return peerDial(false) }})
		synctest.Wait() // Min's connection is up, idle
		hook := func() {
			testHookOpenChecked.Store(nil)
			_ = p.Close()
		}
		testHookOpenChecked.Store(&hook)
		defer testHookOpenChecked.Store(nil)
		s, err := p.Open(context.Background(), []byte("a"))
		if err == nil {
			_ = s.Reset()
			t.Fatal("Open racing Close returned a session on a closing connection, no error")
		}
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("Open racing Close: %v, want net.ErrClosed", err)
		}
		synctest.Wait()
	})
}

// TestPoolDialEndingAfterCloseLeaksNothing (link audit): a dial that ends
// once the Pool closed is closed, whoever made it (Open, Open's growth,
// maintain, Drain): no connection kept, no goroutine left on either end
// (synctest.Test fails on one left blocked in the bubble), and the Open or
// Drain that made it fails.
func TestPoolDialEndingAfterCloseLeaksNothing(t *testing.T) {
	for _, by := range []string{"open", "grow", "maintain", "drain"} {
		t.Run(by, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				dialing := make(chan struct{}, 8)
				gate := false
				cfg := PoolConfig{Link: v2cfg, Max: 2, Dial: func(context.Context) (net.Conn, error) {
					if gate {
						dialing <- struct{}{}
						<-release
					}
					return peerDial(false)
				}}
				switch by {
				case "maintain":
					cfg.Min, gate = 1, true
				case "grow":
					cfg.Grow = func(PoolStats) bool { return true }
				}
				p := mustPool(t, cfg)
				if by == "grow" || by == "drain" { // one connection up first
					s, err := p.Open(context.Background(), []byte("a"))
					if err != nil {
						t.Fatal(err)
					}
					defer s.Reset() //nolint:errcheck
					synctest.Wait()
					for len(dialing) > 0 {
						<-dialing
					}
					gate = true
				}
				errc := make(chan error, 1)
				switch by {
				case "open", "grow":
					if by == "open" {
						gate = true
					}
					go func() {
						s, err := p.Open(context.Background(), []byte("b"))
						if err == nil && by == "open" {
							_ = s.Reset()
						} else if err == nil {
							err = net.ErrClosed // grow: Open places beside its dial
							_ = s.Reset()
						}
						errc <- err
					}()
				case "drain":
					go func() { errc <- p.Drain(context.Background()) }()
				case "maintain":
					errc <- net.ErrClosed
				}
				<-dialing
				_ = p.Close()
				close(release)
				if err := <-errc; err == nil {
					t.Fatalf("%s whose dial ended after Close: no error", by)
				}
				synctest.Wait()
				p.mu.Lock()
				n := 0
				for _, m := range p.conns {
					if !ended(m) {
						n++
					}
				}
				p.mu.Unlock()
				if n != 0 {
					t.Fatalf("%d connections open after Close", n)
				}
			})
		})
	}
}

// TestPoolCloseEndsTheDialsInFlight (link audit, the Pool leak): Open's
// and Drain's dials ran on their caller's ctx, not the Pool's, so Close
// left them running: a dial or handshake the peer never finishes held its
// connection and kept the Open (or Drain) blocked past Close, forever on
// a ctx with no deadline. Close ends them: the Open and Drain fail, the
// half-made connection is closed (synctest.Test fails on a goroutine left
// blocked in the bubble).
func TestPoolCloseEndsTheDialsInFlight(t *testing.T) {
	for _, tc := range []struct{ by, stall string }{
		{"open", "dial"}, {"open", "handshake"}, {"drain", "dial"}, {"drain", "handshake"},
	} {
		t.Run(tc.by+"-"+tc.stall, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dialing := make(chan struct{}, 1)
				stall := false
				p := mustPool(t, PoolConfig{Link: v2cfg, Dial: func(ctx context.Context) (net.Conn, error) {
					if !stall {
						return peerDial(false)
					}
					dialing <- struct{}{}
					if tc.stall == "dial" {
						<-ctx.Done() // a dial that honours its ctx
						return nil, ctx.Err()
					}
					a, b := net.Pipe() // a peer that never answers the handshake
					go func() { <-ctx.Done(); _ = b.Close() }()
					return a, nil
				}})
				if tc.by == "drain" {
					s, err := p.Open(context.Background(), []byte("a"))
					if err != nil {
						t.Fatal(err)
					}
					defer s.Reset() //nolint:errcheck
				}
				stall = true
				errc := make(chan error, 1)
				go func() {
					if tc.by == "drain" {
						errc <- p.Drain(context.Background())
						return
					}
					s, err := p.Open(context.Background(), []byte("b"))
					if err == nil {
						_ = s.Reset()
					}
					errc <- err
				}()
				<-dialing
				_ = p.Close()
				if err := <-errc; err == nil {
					t.Fatalf("%s whose dial was in flight at Close: no error", tc.by)
				}
				synctest.Wait()
			})
		})
	}
}
