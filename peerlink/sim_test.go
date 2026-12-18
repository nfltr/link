// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/internal/simnet"
	"github.com/nfltr/link/peerlink"
)

// TestSimRelayed (SIM.md): seeded runs of a relayed path, an agent A's
// session joined at the relay J to the client C's, over two simnet
// connections. A writes, ends its write side and may reset; the seed
// places each of those, the join, C's read pauses, the deliveries and
// faults on A's connection. spec/RelayedClose.tla: C reads a prefix of
// A's bytes, io.EOF only with all of them, and never a clean whole close
// after A's reset or its connection's cut (ResetIsAbort).
//
// Each seed runs as TestSimMux's do: a synctest bubble on one P, the
// driver waiting after each step until every goroutine of the run is
// blocked, its timers on the bubble's clock, so a seed replays its
// interleaving (TestSimRelayedReplay holds it).
// serial: sets GOMAXPROCS
func TestSimRelayed(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	simnet.Seeds(t, 20000, func(seed uint64, steps int) (err error) {
		synctest.Test(t, func(*testing.T) { _, err = simRelayed(seed, steps) })
		return err
	})
}

// TestSimRelayedReplay: two runs of each of 20 seeds from LINKSIM_SEED
// give the same schedule hash (each step's choice and what C read by
// then, the run's outcome): no wall clock or Go scheduling leaks into a
// run. Not under -race, whose runtime shuffles the run queue on purpose
// (TestSimRelayed still runs there).
// serial: sets GOMAXPROCS
func TestSimRelayedReplay(t *testing.T) {
	if raceEnabled {
		t.Skip("-race shuffles the scheduler's run queue: a seed's interleaving is not its own")
	}
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	first := uint64(1)
	if v, err := strconv.ParseUint(os.Getenv("LINKSIM_SEED"), 10, 64); err == nil {
		first = v
	}
	for seed := first; seed < first+20; seed++ {
		var hs [2]uint64
		for i := range hs {
			var err error
			synctest.Test(t, func(*testing.T) { hs[i], err = simRelayed(seed, 1000) })
			if err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
		}
		if hs[0] != hs[1] {
			t.Fatalf("seed %d: schedule hash %016x, then %016x on a replay: the run leaks nondeterminism", seed, hs[0], hs[1])
		}
	}
}

// simPair is a link connection's two Muxes over a simnet Net, both ends
// with cfg; the dialer's accepts with acc0, the listener's with acc1.
func simPair(ctx context.Context, rng *rand.Rand, name string, cfg link.Config, acc0, acc1 func([]byte, *link.Session)) (*simnet.Net, [2]*link.Mux, error) {
	return simPairSettled(ctx, rng, name, cfg, acc0, acc1, nil)
}

// simPairSettled is simPair whose handshake runs settle after each step
// (synctest.Wait in a bubble).
func simPairSettled(ctx context.Context, rng *rand.Rand, name string, cfg link.Config, acc0, acc1 func([]byte, *link.Session), settle func()) (*simnet.Net, [2]*link.Mux, error) {
	sn, a, b := simnet.Pair(rng, name, simnet.Faults{})
	sn.Settle = settle
	var conns [2]*link.Conn
	errs := sn.Until(func() (err error) {
		conns[0], err = link.Client(ctx, a, cfg)
		return err
	}, func() (err error) {
		lcfg := cfg
		lcfg.Auth = link.NoAuth
		conns[1], _, err = link.Server(ctx, b, lcfg)
		return err
	})
	var m [2]*link.Mux
	if err := errors.Join(errs...); err != nil {
		return nil, m, fmt.Errorf("handshake: %v", err)
	}
	for i, acc := range []func([]byte, *link.Session){acc0, acc1} {
		m[i] = link.NewMux(conns[i])
		go func() { _ = m[i].Serve(acc) }()
	}
	return sn, m, nil
}

// simRelayed runs one seed and returns its schedule hash.
func simRelayed(seed uint64, steps int) (uint64, error) {
	h := fnv.New64a()
	hash, err := simRelayedRun(seed, steps, h)
	if err != nil {
		err = fmt.Errorf("%w; schedule hash %016x", err, hash)
	}
	return hash, err
}

func simRelayedRun(seed uint64, steps int, h hash.Hash64) (uint64, error) {
	rng := rand.New(rand.NewPCG(seed, 0x72656c61796564))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	agent := make(chan *link.Session, 1)
	client := make(chan *link.Session, 1)
	keep := func(ch chan *link.Session) func([]byte, *link.Session) {
		return func(_ []byte, s *link.Session) { ch <- s; <-s.Done() }
	}
	// A dials J (A's Mux [0] accepts J's open); J dials C.
	na, ma, err := simPairSettled(ctx, rng, fmt.Sprintf("simA%d", seed), link.Config{}, keep(agent), nil, synctest.Wait)
	if err != nil {
		return 0, err
	}
	defer ma[0].Close() //nolint:errcheck
	defer ma[1].Close() //nolint:errcheck
	nc, mc, err := simPairSettled(ctx, rng, fmt.Sprintf("simC%d", seed), link.Config{}, nil, keep(client), synctest.Wait)
	if err != nil {
		return 0, err
	}
	defer mc[0].Close() //nolint:errcheck
	defer mc[1].Close() //nolint:errcheck
	nets := [2]*simnet.Net{na, nc}
	var jA, jC *link.Session
	var a, c *link.Session
	errs := na.Until(func() (err error) {
		jA, err = ma[1].Open(ctx, []byte("a"))
		if err == nil {
			a = <-agent
		}
		return err
	})
	if err := errors.Join(errs...); err != nil {
		return 0, fmt.Errorf("open to A: %v", err)
	}
	if err := errors.Join(nc.Until(func() (err error) {
		jC, err = mc[0].Open(ctx, []byte("c"))
		if err == nil {
			c = <-client
		}
		return err
	})...); err != nil {
		return 0, fmt.Errorf("open to C: %v", err)
	}
	if rng.IntN(2) == 0 {
		na.SetFaults(simnet.Faults{Every: 100 + rng.IntN(4*steps), Cut: true, Reset: true, Stall: true})
	} else {
		na.SetFaults(simnet.Faults{Every: 40, Stall: true})
	}
	nc.SetFaults(simnet.Faults{Every: 40, Stall: true})

	payload := make([]byte, rng.IntN(4096))
	for i := range payload {
		payload[i] = byte(rng.Uint32())
	}
	chunks := 1 + rng.IntN(4)
	finAt := rng.IntN(steps / 2)
	joinAt := rng.IntN(steps / 2)
	resetAt := -1
	if rng.IntN(3) > 0 {
		resetAt = finAt + rng.IntN(steps/2)
	}
	wrapped := rng.IntN(2) == 0 // J holds A's session behind a wrapper, as an agent's conns are

	// A's calls in order, each started at its step.
	var wfail atomic.Bool
	var wroteN atomic.Int64
	var reset atomic.Bool
	aq := make(chan func(), 8)
	var wg sync.WaitGroup
	wg.Go(func() {
		for f := range aq {
			f()
		}
	})
	// C reads, pausing when the seed says (its window then fills).
	var cmu sync.Mutex
	var cread []byte
	var cerr error
	var pmu sync.Mutex
	paused := false
	var resume chan struct{} // closed when C reads again (a channel: a durable block)
	setPaused := func(p bool) {
		pmu.Lock()
		defer pmu.Unlock()
		if p && !paused {
			resume = make(chan struct{})
		} else if !p && paused {
			close(resume)
		}
		paused = p
	}
	bufN := 1 + rng.IntN(512)
	wg.Go(func() {
		buf := make([]byte, bufN)
		for {
			pmu.Lock()
			for paused {
				ch := resume
				pmu.Unlock()
				<-ch
				pmu.Lock()
			}
			pmu.Unlock()
			n, err := c.Read(buf)
			cmu.Lock()
			cread = append(cread, buf[:n]...)
			cerr = err
			cmu.Unlock()
			if err != nil {
				return
			}
		}
	})
	joinDone := make(chan struct{})
	written := 0
	for k := 0; k < steps; k++ {
		if k == joinAt {
			var x net.Conn = jA
			if wrapped {
				x = simWrapped{jA}
			}
			go func() { defer close(joinDone); _ = peerlink.Join(jC, x) }()
		}
		if k < finAt && written < len(payload) && rng.IntN(finAt/chunks+1) == 0 {
			p := payload[written : written+1+rng.IntN(len(payload)-written)]
			written += len(p)
			aq <- func() {
				if wfail.Load() {
					return
				}
				if _, err := a.Write(p); err != nil {
					wfail.Store(true)
				} else {
					wroteN.Add(int64(len(p)))
				}
			}
		}
		if k == finAt {
			if written < len(payload) {
				p := payload[written:]
				written = len(payload)
				aq <- func() {
					if wfail.Load() {
						return
					}
					if _, err := a.Write(p); err != nil {
						wfail.Store(true)
					} else {
						wroteN.Add(int64(len(p)))
					}
				}
			}
			aq <- func() { _ = a.CloseWrite() }
		}
		if k == resetAt {
			reset.Store(true)
			aq <- func() { _ = a.Reset() }
		}
		if rng.IntN(50) == 0 {
			pmu.Lock()
			p := paused
			pmu.Unlock()
			setPaused(!p)
		}
		nets[rng.IntN(2)].Step()
		time.Sleep(simStep)
		synctest.Wait()
		cmu.Lock()
		fmt.Fprintln(h, k, len(cread), cerr)
		cmu.Unlock()
	}
	close(aq)
	setPaused(false)
	synctest.Wait()
	cutA := na.Ended()
	// The quiet end: every byte delivered, until C's session ended, or C
	// read A's clean end, or a bound.
	expectEnd := reset.Load() || na.Ended()
	for end := time.Now().Add(200 * time.Millisecond); time.Now().Before(end); {
		na.Flush()
		nc.Flush()
		cmu.Lock()
		eof := cerr == io.EOF
		cmu.Unlock()
		if isClosed(c.Done()) || (eof && !expectEnd) {
			break
		}
		time.Sleep(25 * time.Microsecond)
		synctest.Wait()
	}
	clean := isClosed(c.Done()) && c.Err() == nil
	cutC := nc.Ended()
	cutA = cutA || na.Ended()
	for _, m := range []*link.Mux{mc[0], mc[1], ma[0], ma[1]} {
		_ = m.Close()
		synctest.Wait() // each close's goroutines run out before the next
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		return 0, errors.New("a call never returned after every Mux closed")
	}
	cmu.Lock()
	defer cmu.Unlock()
	fmt.Fprintln(h, na.Log, nc.Log, len(cread), cerr, wfail.Load(), wroteN.Load(), reset.Load(), clean, cutA, cutC)
	sum := h.Sum64()
	switch {
	case !bytes.HasPrefix(payload, cread):
		return sum, fmt.Errorf("C read %d bytes, not a prefix of A's %d", len(cread), len(payload))
	case cerr == io.EOF && !cutC && len(cread) != len(payload) && !wfail.Load():
		return sum, fmt.Errorf("C read io.EOF after %d of A's %d bytes", len(cread), len(payload))
	case clean && (reset.Load() || cutA) && !cutC:
		// spec/RelayedClose.tla ResetIsAbort
		return sum, fmt.Errorf("C's session ended as a clean whole close after A's reset (%v) or its connection's end (%v): want an abort (join at %d, fin at %d, reset at %d, wrapped %v, net A %v)",
			reset.Load(), cutA, joinAt, finAt, resetAt, wrapped, na.Log)
	}
	return sum, nil
}

// simWrapped is a session behind a wrapper (an agent's conn).
type simWrapped struct{ *link.Session }

func (c simWrapped) Unwrap() net.Conn { return c.Session }

// simStep is the time each driver step takes on the bubble's clock.
const simStep = 10 * time.Microsecond

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
