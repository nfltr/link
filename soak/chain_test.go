// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package soak

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/peerlinktest"
	"github.com/nfltr/link/soak/chainsoak"
)

// The chain-3hop config: origin -> hop 1 -> hop 2 -> echo, peerlink.Nodes
// over TCP through a peerlinktest.Proxy per link, each hop a
// peerlink.Forward (chainsoak, as cmd/linkhop runs it across pods). Per
// epoch, at the points and of the kinds its seed draws (chainPlan): echo
// workers; the middle link cut, fined or stalled (hop 1 redials); a
// stalled far reader's bytes in flight measured against 3 windows +
// 2 x 256 KiB; then hop 2 killed, hop 2 drained (its joined sessions
// finish, new opens are refused CodeDraining), or the last link
// black-holed; then every Node drains.

// chainNode is a Node listening on loopback (and dialling next's proxy).
// chainWindowMax: the chain's windows stay at link.DefaultWindow, the
// in-flight bound's (3 windows + 2 x 256 KiB). With growth (FeatureGrow,
// v0.14; SOAKCHAINGROW=1) a stalled far reader held up to 5.0 MiB of that
// 3.5 MiB bound (TestChainSoakShort, SOAKSEED=1 or 5, at 7d12ebd): the hops
// read ahead while their onward sessions had credit, so the origin's and
// hop 1's windows grew. An open finding (SOAK.md "Findings"): the bound or
// the growth rule for a hop's sessions has to change, a design decision.
func chainWindowMax() int {
	if os.Getenv("SOAKCHAINGROW") != "" {
		return 0 // DefaultWindowMax: windows grow
	}
	return link.DefaultWindow
}

type chainNode struct {
	n  *peerlink.Node
	px *peerlinktest.Proxy // the proxy in front of its listener
}

func newChainNode(t *testing.T, name string, next *chainNode) *chainNode {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	c := &chainNode{px: peerlinktest.NewProxy(t, ln.Addr().String())}
	cfg := peerlink.Config{Listener: ln, Link: link.Config{Liveness: link.LivenessFast, WindowMax: chainWindowMax(), Auth: nameAuth(name)}}
	if next != nil {
		cfg.Link.Hop = true // a hop: ENDACK once the onward peer's came (spec/RelayedClose.tla)
		cfg.Dial = func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", next.px.Addr())
		}
		cfg.Pool = link.PoolConfig{Backoff: func(int) time.Duration { return 100 * time.Millisecond }}
	}
	c.n = mustPeer(t, cfg)
	return c
}

func runChainEpoch(t *testing.T, d time.Duration, st *stats, seed uint64, e, i int) {
	echo := newChainNode(t, "echo", nil)
	hop2 := newChainNode(t, "hop2", echo)
	hop1 := newChainNode(t, "hop1", hop2)
	origin := mustPeer(t, peerlink.Config{Link: link.Config{Liveness: link.LivenessFast, WindowMax: chainWindowMax(), Auth: nameAuth("origin")},
		Dial: func(ctx context.Context, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", hop1.px.Addr())
		},
		Pool: link.PoolConfig{Backoff: func(int) time.Duration { return 100 * time.Millisecond }}})
	served := make(chan error, 3)
	go func() { served <- echo.n.Serve(chainsoak.Echo) }()
	go func() { served <- hop2.n.Serve(chainsoak.Hop(hop2.n, "echo", link.ForwardConfig{})) }()
	go func() { served <- hop1.n.Serve(chainsoak.Hop(hop1.n, "hop2", link.ForwardConfig{})) }()
	deadAfter := origin.DeadAfter()
	faultPlan := chainPlan(epochRand(seed, e, i, 0), deadAfter)
	st.planned(e, faultPlan)
	st.mu.Lock()
	st.DeadAfterBound = deadAfter.Seconds()
	st.InFlightBound = 3*link.DefaultWindow + 2*256<<10
	st.mu.Unlock()

	start := time.Now()
	stop := make(chan struct{})
	faults := &windows{}
	var wg sync.WaitGroup
	once := func(n int) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		intact, err := chainsoak.EchoOnce(ctx, origin, "hop1", n)
		if err == nil {
			atomic.AddInt64(&st.Ops, 1)
			atomic.AddInt64(&st.Bytes, int64(n))
			if !intact {
				atomic.AddInt64(&st.IntegrityFailures, 1)
			}
		}
		return err
	}
	if err := once(1 << 10); err != nil {
		st.unexpected(fmt.Errorf("first echo: %w", err))
	}
	for w := range envInt("SOAKWORKERS", 6) {
		wg.Go(func() {
			r := epochRand(seed, e, i, uint64(1+w))
			for {
				select {
				case <-stop:
					return
				default:
				}
				began := time.Now()
				if err := once(size(r)); err != nil {
					if faults.covers(began, time.Now()) {
						atomic.AddInt64(&st.ErrorsExpected, 1)
						var a *link.Abort
						if errors.As(err, &a) {
							st.mu.Lock()
							if len(st.Aborts) < 20 {
								st.Aborts = append(st.Aborts, a.Error())
							}
							st.mu.Unlock()
						}
					} else {
						st.unexpected(err)
					}
					time.Sleep(100 * time.Millisecond)
				}
			}
		})
	}
	at := func(f float64) { time.Sleep(time.Until(start.Add(time.Duration(f * float64(d))))) }
	bound := deadAfter + slack

	mid, measure, end := faultPlan[0], faultPlan[1], faultPlan[2]
	at(mid.At) // the middle link: hop 1 aborts its joined sessions, then redials
	faults.add(time.Now(), time.Now().Add(mid.For+bound+10*time.Second))
	st.ran(mid.Kind)
	switch mid.Kind {
	case "cut":
		hop2.px.Cut()
	case "fin":
		hop2.px.Fin()
	case "stall":
		hop2.px.Stall(mid.For)
	}

	at(measure.At) // a stalled far reader holds at most the path's windows
	st.ran(measure.Kind)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	if b, err := chainsoak.InFlight(ctx, origin, "hop1", time.Second); err == nil {
		st.mu.Lock()
		st.InFlightMax = max(st.InFlightMax, b)
		st.mu.Unlock()
	} else {
		st.unexpected(fmt.Errorf("in flight: %w", err))
	}
	cancel()

	at(end.At)
	faults.add(time.Now(), start.Add(d).Add(time.Hour)) // the path does not come back this epoch
	st.ran(end.Kind)
	switch end.Kind {
	case "kill": // hop 2 dies
		dead, c := context.WithCancel(context.Background())
		c()
		_ = hop2.n.Drain(dead)
	case "drain": // hop 2 drains: what it joined finishes, new opens are refused
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = hop2.n.Drain(ctx)
		}()
	case "blackhole": // the last link goes silent
		echo.px.BlackHole()
	}
	at(1)
	close(stop)
	wg.Wait()
	ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
	for _, n := range []*peerlink.Node{origin, hop1.n, hop2.n, echo.n} {
		_ = n.Drain(ctx)
	}
	cancel()
	for range 3 {
		select {
		case <-served:
		case <-time.After(30 * time.Second):
			st.mu.Lock()
			st.DrainErrors++
			st.mu.Unlock()
		}
	}
}

// TestChainSoakShort: one short chain epoch as a smoke of the soak's
// chain (it runs in check-soak's vet only unless SOAKCHAIN is set).
func TestChainSoakShort(t *testing.T) {
	if testing.Short() {
		t.Skip("a 20 s epoch")
	}
	st := &stats{}
	seed := uint64(1)
	if v := os.Getenv("SOAKSEED"); v != "" {
		_, _ = fmt.Sscan(v, &seed)
	}
	runChainEpoch(t, 20*time.Second, st, seed, 1, 4)
	t.Logf("seed %d %v: %d echoes, %d MiB, expected errors %d, in flight %d (bound %d), aborts %v",
		seed, st.Plans, st.Ops, st.Bytes>>20, st.ErrorsExpected, st.InFlightMax, st.InFlightBound, st.Aborts)
	if st.ErrorsUnexpected > 0 || st.IntegrityFailures > 0 || st.DrainErrors > 0 || st.InFlightMax > st.InFlightBound || st.Ops == 0 {
		t.Fatalf("%+v", st)
	}
}
