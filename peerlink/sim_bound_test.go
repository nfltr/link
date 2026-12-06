// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/internal/chainbound"
	"github.com/nfltr/link/internal/simnet"
	"github.com/nfltr/link/peerlink"
)

// TestSimChainBound (SIM.md): seeded runs of a chain of 2 or 3 links over
// simnet, each hop a peerlink.Join, whose far reader never reads while
// the origin writes all it can. Windows grow (FeatureGrow) unless the
// seed fixes them. At every step and at the quiet end the origin wrote at
// most chainbound.InFlight (README.md "Chaining", the soak's chain check).
// It logs the run that came nearest its bound.
func TestSimChainBound(t *testing.T) {
	var near float64
	var nearSeed uint64
	simnet.Seeds(t, 20000, func(seed uint64, steps int) error {
		var limit int64
		n, err := simChain(seed, steps, func(links, window, windowMax int) int64 {
			limit = chainbound.InFlight(links, window, windowMax)
			return limit
		})
		if f := float64(n) / float64(limit); f > near {
			near, nearSeed = f, seed
		}
		return err
	})
	t.Logf("TestSimChainBound: nearest the bound: seed %d, %.0f%% of it", nearSeed, 100*near)
}

// TestSimChainBoundWitness: the invariant is not vacuous. With the bound
// stated before window growth (links x Window + hops x Batch, fixed
// windows) planted in its place, some seed of growing windows fails it.
func TestSimChainBoundWitness(t *testing.T) {
	fixed := func(links, window, _ int) int64 { return chainbound.InFlight(links, window, window) }
	var most int64
	for seed := uint64(1); seed <= 200; seed++ {
		n, err := simChain(seed, 1000, fixed)
		if err != nil {
			t.Logf("seed %d: %v", seed, err)
			return
		}
		most = max(most, n)
	}
	t.Fatalf("200 seeds: no run past the fixed-window bound (most %d bytes): TestSimChainBound checks nothing growth adds", most)
}

// simChain runs one seed with bound in place of chainbound.InFlight and
// returns the most the origin wrote.
func simChain(seed uint64, steps int, bound func(links, window, windowMax int) int64) (int64, error) {
	rng := rand.New(rand.NewPCG(seed, 0x636861696e))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	links := 2 + rng.IntN(2)
	window := link.MinWindow << rng.IntN(2)
	windowMax := []int{window, 4 * window, link.DefaultWindowMax}[rng.IntN(3)]
	cfg := link.Config{Window: window, WindowMax: windowMax}
	limit := bound(links, window, windowMax)

	// Link i's dialer is nearer the origin; its listener's Mux accepts
	// the session into in[i], hop i+1's inbound (the far end's for the last).
	nets := make([]*simnet.Net, links)
	muxes := make([][2]*link.Mux, links)
	in := make([]chan *link.Session, links)
	defer func() {
		for _, m := range muxes {
			for _, x := range m {
				if x != nil {
					_ = x.Close()
				}
			}
		}
	}()
	for i := range links {
		in[i] = make(chan *link.Session, 1)
		ch := in[i]
		acc := func(_ []byte, s *link.Session) { ch <- s; <-s.Done() }
		var err error
		nets[i], muxes[i], err = simPair(ctx, rng, fmt.Sprintf("simChain%d-%d", seed, i), cfg, nil, acc)
		if err != nil {
			return 0, fmt.Errorf("link %d: %v", i, err)
		}
	}
	out := make([]*link.Session, links)  // out[i]: link i's session at its dialer
	hops := make([]*link.Session, links) // hops[i]: at its listener
	for i := range links {
		if err := errors.Join(nets[i].Until(func() (err error) {
			out[i], err = muxes[i][0].Open(ctx, []byte("s"))
			if err == nil {
				hops[i] = <-in[i] // the last is the far end's: never read
			}
			return err
		})...); err != nil {
			return 0, fmt.Errorf("open on link %d: %v", i, err)
		}
	}
	for i := 0; i+1 < links; i++ {
		go func() { _ = peerlink.Join(out[i+1], hops[i]) }()
	}
	for _, n := range nets {
		n.SetFaults(simnet.Faults{Every: 40, Stall: true})
	}

	var wrote atomic.Int64
	go func() {
		buf := make([]byte, 4<<10)
		for {
			n, err := out[0].Write(buf)
			wrote.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	check := func() error {
		if w := wrote.Load(); w > limit {
			return fmt.Errorf("%d links, Window %d, WindowMax %d: the origin wrote %d bytes, its far reader read none: bound %d",
				links, window, windowMax, w, limit)
		}
		return nil
	}
	for k := 0; k < steps; k++ {
		nets[rng.IntN(links)].Step()
		runtime.Gosched()
		if err := check(); err != nil {
			return wrote.Load(), err
		}
	}
	// The quiet end: every byte delivered until the origin's writes stall.
	last, same := int64(-1), 0
	for end := time.Now().Add(2 * time.Second); same < 200 && time.Now().Before(end); {
		for _, n := range nets {
			n.Flush()
		}
		time.Sleep(25 * time.Microsecond)
		if w := wrote.Load(); w != last {
			last, same = w, 0
		} else {
			same++
		}
	}
	return wrote.Load(), check()
}
