// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink_test

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
//
// Each seed runs as TestSimMux's do: a synctest bubble on one P, the
// driver waiting after each step until every goroutine of the run is
// blocked, its timers on the bubble's clock, so a seed replays its
// interleaving (TestSimChainBoundReplay holds it).
// serial: sets GOMAXPROCS
func TestSimChainBound(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	var near float64
	var nearSeed uint64
	simnet.Seeds(t, 20000, func(seed uint64, steps int) (err error) {
		var limit, n int64
		synctest.Test(t, func(*testing.T) {
			n, _, err = simChain(seed, steps, func(links, window, windowMax int) int64 {
				limit = chainbound.InFlight(links, window, windowMax)
				return limit
			})
		})
		if f := float64(n) / float64(limit); f > near {
			near, nearSeed = f, seed
		}
		return err
	})
	t.Logf("TestSimChainBound: nearest the bound: seed %d, %.0f%% of it", nearSeed, 100*near)
}

// TestSimChainBoundReplay: two runs of each of 20 seeds from LINKSIM_SEED
// give the same schedule hash (what the origin wrote after each step, the
// run's outcome): no wall clock or Go scheduling leaks into a run. Not
// under -race, whose runtime shuffles the run queue on purpose (seed 7
// gave two hashes there).
// serial: sets GOMAXPROCS
func TestSimChainBoundReplay(t *testing.T) {
	if raceEnabled {
		t.Skip("-race shuffles the scheduler's run queue: a seed's interleaving is not its own")
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	first := uint64(1)
	if v, err := strconv.ParseUint(os.Getenv("LINKSIM_SEED"), 10, 64); err == nil {
		first = v
	}
	bound := func(links, window, windowMax int) int64 { return chainbound.InFlight(links, window, windowMax) }
	for seed := first; seed < first+20; seed++ {
		var hs [2]uint64
		for i := range hs {
			var err error
			synctest.Test(t, func(*testing.T) { _, hs[i], err = simChain(seed, 1000, bound) })
			if err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
		}
		if hs[0] != hs[1] {
			t.Fatalf("seed %d: schedule hash %016x, then %016x on a replay: the run leaks nondeterminism", seed, hs[0], hs[1])
		}
	}
}

// TestSimChainBoundWitness: the invariant is not vacuous. With the bound
// stated before window growth (links x Window + hops x Batch, fixed
// windows) planted in its place, some seed of growing windows fails it.
// serial: sets GOMAXPROCS
func TestSimChainBoundWitness(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	fixed := func(links, window, _ int) int64 { return chainbound.InFlight(links, window, window) }
	var most int64
	for seed := uint64(1); seed <= 200; seed++ {
		var n int64
		var err error
		synctest.Test(t, func(*testing.T) { n, _, err = simChain(seed, 1000, fixed) })
		if err != nil {
			t.Logf("seed %d: %v", seed, err)
			return
		}
		most = max(most, n)
	}
	t.Fatalf("200 seeds: no run past the fixed-window bound (most %d bytes): TestSimChainBound checks nothing growth adds", most)
}

// simChain runs one seed, in a synctest bubble, with bound in place of
// chainbound.InFlight and returns the most the origin wrote and the
// seed's schedule hash.
func simChain(seed uint64, steps int, bound func(links, window, windowMax int) int64) (int64, uint64, error) {
	h := fnv.New64a()
	n, err := simChainRun(seed, steps, bound, func(a ...any) { fmt.Fprintln(h, a...) })
	sum := h.Sum64()
	if err != nil {
		err = fmt.Errorf("%w; schedule hash %016x", err, sum)
	}
	return n, sum, err
}

func simChainRun(seed uint64, steps int, bound func(links, window, windowMax int) int64, log func(...any)) (int64, error) {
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
					synctest.Wait() // each close's goroutines run out before the next
				}
			}
		}
	}()
	for i := range links {
		in[i] = make(chan *link.Session, 1)
		ch := in[i]
		acc := func(_ []byte, s *link.Session) { ch <- s; <-s.Done() }
		var err error
		nets[i], muxes[i], err = simPairSettled(ctx, rng, fmt.Sprintf("simChain%d-%d", seed, i), cfg, nil, acc, synctest.Wait)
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
		time.Sleep(simStep)
		synctest.Wait()
		log(k, wrote.Load())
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
		synctest.Wait()
		if w := wrote.Load(); w != last {
			last, same = w, 0
		} else {
			same++
		}
	}
	for _, n := range nets {
		log(n.Log)
	}
	log(wrote.Load())
	return wrote.Load(), check()
}
