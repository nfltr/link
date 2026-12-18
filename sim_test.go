// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash"
	"hash/fnv"
	"io"
	"math"
	"math/rand/v2"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/internal/simnet"
)

// The simulator (SIM.md): seeded runs of two Muxes over a simnet
// connection, each step a delivery, an application's call or a fault
// chosen by the seed; at the run's end the invariants below must hold.
// make sim SEED=<first> STEPS=<all runs' steps> replays a failure.
//
// Each run is a synctest bubble on one P: after each step the driver
// waits until every goroutine of the run is blocked, then advances the
// bubble's clock by simStep, so a seed replays the run's interleaving
// and its timers (Drain's deadline, keepAlive) as well as its schedule.

// simStep is the time each driver step takes on the bubble's clock.
const simStep = 10 * time.Microsecond

// serial: sets GOMAXPROCS
func TestSimMux(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	h := fnv.New64a()
	simnet.Seeds(t, 20000, func(seed uint64, steps int) (err error) {
		synctest.Test(t, func(*testing.T) { err = simMux(seed, steps, h) })
		return err
	})
	t.Logf("TestSimMux: outcome hash %016x", h.Sum64()) // equal on every replay of the same seeds
}

// simSess is one session's two ends, [0] the opener's, [1] the acceptor's.
type simSess struct {
	id  int
	end [2]*simEnd
}

type simEnd struct {
	mu       sync.Mutex
	s        *link.Session
	wmu      chan struct{} // one call that writes at a time (a channel: a durable block)
	wrote    []byte        // every byte a Write was given, in order
	wroteOK  int           // the bytes of the Writes that succeeded, before a failed one
	wfail    bool          // a Write failed
	fin      bool          // CloseWrite or Close was called
	reset    bool          // Reset was called
	whole    bool          // Close was called: a pending Read returns io.EOF
	read     []byte
	readErr  error
	errFinal bool // readErr came after the run closed both Muxes
	errNet   bool // readErr came after a fault ended the connection
	paused   bool
	resume   chan struct{}
	readDone chan struct{}
}

type simRun struct {
	t       *rand.Rand
	net     *simnet.Net
	mux     [2]*link.Mux
	mu      sync.Mutex
	sess    map[int]*simSess
	next    int
	closing [2]bool      // Drain or Close called on side i
	drainBy [2]time.Time // side i's Drain cuts the connection after this
	drained [2]bool      // side i's Drain returned
	final   atomic.Bool  // the run closed both Muxes
	steps   atomic.Int64 // the steps the driver took
	seed    uint64
	pmu     sync.Mutex
	points  map[string]uint64 // each sim point's count
	holds   []simHold         // goroutines held at a sim point
	wg      sync.WaitGroup
	errs    []string
	log     []string
}

type simHold struct {
	until   int64
	release chan struct{}
}

func (r *simRun) failf(format string, a ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.errs = append(r.errs, fmt.Sprintf(format, a...))
}

func (r *simRun) logf(format string, a ...any) {
	r.log = append(r.log, fmt.Sprintf(format, a...))
}

func (r *simRun) start(e *simEnd) {
	e.wmu = make(chan struct{}, 1)
	e.resume = make(chan struct{})
	e.readDone = make(chan struct{})
	r.wg.Go(func() {
		defer close(e.readDone)
		buf := make([]byte, 7) // small reads: credit returns often
		for {
			e.mu.Lock()
			p, ch := e.paused, e.resume
			e.mu.Unlock()
			if p {
				<-ch
			}
			n, err := e.s.Read(buf)
			e.mu.Lock()
			e.read = append(e.read, buf[:n]...)
			if err != nil {
				e.readErr = err
				e.errFinal = r.final.Load()
				e.errNet = r.net.Ended()
			}
			e.mu.Unlock()
			if err != nil {
				return
			}
		}
	})
}

func (r *simRun) accept(side int) func([]byte, *link.Session) {
	return func(h []byte, s *link.Session) {
		id, err := strconv.Atoi(string(h))
		r.mu.Lock()
		ss := r.sess[id]
		r.mu.Unlock()
		if err != nil || ss == nil {
			r.failf("side %d accepted an unknown header %q", side, h)
			_ = s.Close()
			return
		}
		e := &simEnd{s: s}
		r.start(e)
		r.mu.Lock()
		ss.end[1] = e
		r.mu.Unlock()
		<-e.readDone // Serve's accept returns once the session is over
	}
}

func simMux(seed uint64, steps int, h hash.Hash64) error {
	rng := rand.New(rand.NewPCG(seed, 0x6c696e6b73696d))
	f := simnet.Faults{}
	if rng.IntN(2) == 0 {
		f = simnet.Faults{Every: 200 + rng.IntN(steps+1), Cut: true, Reset: true, Stall: true}
	} else if rng.IntN(2) == 0 {
		f = simnet.Faults{Every: 50, Stall: true}
	}
	sn, a, b := simnet.Pair(rng, fmt.Sprintf("sim%d", seed), simnet.Faults{})
	sn.Settle = synctest.Wait
	r := &simRun{t: rng, net: sn, sess: map[int]*simSess{}, seed: seed}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var conns [2]*link.Conn
	errs := sn.Until(func() (err error) {
		conns[0], err = link.Client(ctx, a, link.Config{})
		return err
	}, func() (err error) {
		conns[1], _, err = link.Server(ctx, b, link.Config{Auth: link.NoAuth})
		return err
	})
	if err := errors.Join(errs...); err != nil {
		return fmt.Errorf("handshake: %v", err)
	}
	sn.SetFaults(f)
	link.SimPoints(r.point)
	defer link.SimPoints(nil)
	for i := range r.mux {
		r.mux[i] = link.NewMux(conns[i])
		m, acc := r.mux[i], r.accept(i)
		r.wg.Go(func() { _ = m.Serve(acc) })
	}
	// One run in four drains one side early while the other opens: an
	// Open racing the peer's drain of an idle connection.
	drainRace := rng.IntN(4) == 0
	for k := 0; k < steps; k++ {
		r.setStep(int64(k))
		if drainRace && k == steps/8 {
			r.drain(1)
		}
		if drainRace && k > steps/8 && k < steps/8+64 && k%8 == 0 {
			r.open(0)
			continue
		}
		if rng.IntN(100) < 70 {
			sn.Step()
		} else {
			r.op()
		}
		time.Sleep(simStep)
		synctest.Wait()
	}
	// The quiet end: no more faults, every byte delivered, every reader on.
	r.setStep(math.MaxInt64)
	sn.Flush()
	r.mu.Lock()
	for id := range r.next { // in id order, not the map's: the run replays
		for _, e := range r.sess[id].end {
			if e != nil {
				r.unpause(e)
			}
		}
	}
	r.mu.Unlock()
	for quiet, i := 0, 0; quiet < 5 && i < 200; i++ { // until five flushes in a row move nothing
		if sn.Flush() {
			quiet = 0
		} else {
			quiet++
		}
		time.Sleep(5 * simStep)
		synctest.Wait()
	}
	r.mu.Lock()
	r.closing[0], r.closing[1] = true, true
	r.mu.Unlock()
	r.final.Store(true)
	for _, c := range []io.Closer{r.mux[0], r.mux[1], a, b} {
		_ = c.Close()
		synctest.Wait() // each close's goroutines run out before the next: the trace's end replays too
	}
	done := make(chan struct{})
	go func() { r.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		return fmt.Errorf("a call never returned after both Muxes closed\nlog: %v %v", sn.Log, r.log)
	}
	r.check()
	r.outcome(h)
	if len(r.errs) > 0 {
		return fmt.Errorf("%v\nnet: %v\nlast ops: %v", r.errs, sn.Log, tail(r.log, 30))
	}
	return nil
}

// point holds a goroutine at a race window (link.SimPoints) for a
// number of the driver's steps drawn from the seed and the window's
// count: the other events of the run cross it there. The driver
// releases it at that step (setStep), or at the quiet end.
func (r *simRun) point(name string) {
	r.pmu.Lock()
	if r.points == nil {
		r.points = map[string]uint64{}
	}
	r.points[name]++
	k := r.points[name]<<8 | uint64(len(name))
	s := r.steps.Load()
	if rand.New(rand.NewPCG(r.seed, k)).IntN(4) != 0 || s == math.MaxInt64 {
		r.pmu.Unlock()
		return
	}
	ho := simHold{until: s + 1 + int64(rand.New(rand.NewPCG(k, r.seed)).IntN(40)), release: make(chan struct{})}
	r.holds = append(r.holds, ho)
	r.pmu.Unlock()
	<-ho.release
}

// setStep is the driver's step k: it releases the holds that end there.
func (r *simRun) setStep(k int64) {
	r.pmu.Lock()
	defer r.pmu.Unlock()
	r.steps.Store(k)
	held := r.holds[:0]
	for _, ho := range r.holds {
		if ho.until <= k {
			close(ho.release)
		} else {
			held = append(held, ho)
		}
	}
	r.holds = held
}

// outcome adds what the run's goroutines did to h: equal on a replay.
func (r *simRun) outcome(h hash.Hash64) {
	fmt.Fprintln(h, r.seed, r.net.Log, r.log, r.points, r.drained, r.errs)
	for id := range r.next {
		for _, e := range r.sess[id].end {
			if e != nil {
				fmt.Fprintln(h, id, len(e.wrote), e.wroteOK, e.wfail, len(e.read), e.readErr, e.errFinal, e.errNet)
			}
		}
	}
}

func tail(s []string, n int) []string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func (r *simRun) unpause(e *simEnd) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.paused {
		e.paused = false
		close(e.resume)
		e.resume = make(chan struct{})
	}
}

// some returns a session end chosen by the seed, or nil.
func (r *simRun) some() *simEnd {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.next == 0 {
		return nil
	}
	ss := r.sess[r.t.IntN(r.next)]
	return ss.end[r.t.IntN(2)]
}

func (r *simRun) op() {
	switch k := r.t.IntN(20); {
	case k < 3:
		r.open(r.t.IntN(2))
	case k < 12:
		if e := r.some(); e != nil {
			p := make([]byte, 1+r.t.IntN(300))
			for i := range p {
				p[i] = byte(r.t.Uint32())
			}
			r.logf("write %d", len(p))
			r.wg.Go(func() {
				e.wmu <- struct{}{}
				defer func() { <-e.wmu }()
				e.mu.Lock()
				skip := e.fin || e.wfail
				if !skip {
					e.wrote = append(e.wrote, p...)
				}
				e.mu.Unlock()
				if skip {
					return
				}
				_, err := e.s.Write(p)
				e.mu.Lock()
				if err != nil {
					e.wfail = true
				} else {
					e.wroteOK += len(p)
				}
				e.mu.Unlock()
			})
		}
	case k < 14:
		if e := r.some(); e != nil {
			whole := r.t.IntN(3) == 0
			r.logf("closewrite whole=%v", whole)
			r.wg.Go(func() {
				e.wmu <- struct{}{}
				defer func() { <-e.wmu }()
				e.mu.Lock()
				e.fin = true
				e.whole = e.whole || whole
				e.mu.Unlock()
				if whole {
					_ = e.s.Close()
				} else {
					_ = e.s.CloseWrite()
				}
			})
		}
	case k < 15:
		if e := r.some(); e != nil {
			r.logf("reset")
			e.mu.Lock()
			e.reset = true
			e.mu.Unlock()
			_ = e.s.Reset()
		}
	case k < 18:
		if e := r.some(); e != nil {
			e.mu.Lock()
			if !e.paused {
				e.paused = true
				e.mu.Unlock()
				r.logf("pause")
			} else {
				e.mu.Unlock()
				r.unpause(e)
				r.logf("resume")
			}
		}
	case k < 19:
		if r.t.IntN(20) == 0 {
			r.drain(r.t.IntN(2))
		}
	}
}

func (r *simRun) drain(side int) {
	r.mu.Lock()
	if r.closing[side] {
		r.mu.Unlock()
		return
	}
	r.closing[side] = true
	r.mu.Unlock()
	d := time.Duration(r.t.IntN(20)) * time.Millisecond
	r.mu.Lock()
	r.drainBy[side] = time.Now().Add(d)
	r.mu.Unlock()
	r.logf("drain %d within %v", side, d)
	m := r.mux[side]
	r.wg.Go(func() {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		_ = m.Drain(ctx)
		r.mu.Lock()
		r.drained[side] = true
		r.mu.Unlock()
	})
}

func (r *simRun) open(side int) {
	r.mu.Lock()
	if r.next >= 16 {
		r.mu.Unlock()
		return
	}
	id := r.next
	r.next++
	ss := &simSess{id: id}
	r.sess[id] = ss
	peerClosing := r.closing[1-side]
	r.mu.Unlock()
	r.logf("open %d on %d", id, side)
	m := r.mux[side]
	r.wg.Go(func() {
		s, err := m.Open(context.Background(), []byte(strconv.Itoa(id)))
		if err != nil {
			r.mu.Lock()
			mine := r.closing[side]
			peer := r.closing[1-side] || peerClosing
			cut := !r.drainBy[1-side].IsZero() && time.Now().After(r.drainBy[1-side])
			r.mu.Unlock()
			// spec/Link.tla: an Open the peer's drain refuses fails
			// ErrGoAway (Drain's doc); only a cut (the network's, or the
			// drain's at its deadline: an OPEN already written may have
			// run there) or this side's own close may end it otherwise.
			if peer && !mine && !cut && !r.net.Ended() && !errors.Is(err, link.ErrGoAway) {
				r.failf("open %d on side %d while the peer drained: %v, want ErrGoAway", id, side, err)
			}
			return
		}
		e := &simEnd{s: s}
		r.start(e)
		r.mu.Lock()
		ss.end[0] = e
		r.mu.Unlock()
	})
}

// check holds each session's invariants (spec/LinkSession.tla): a side
// reads a prefix of what its peer wrote, and reads a clean end (io.EOF)
// only after its peer's CloseWrite or Close, with every byte of the
// peer's Writes that succeeded.
func (r *simRun) check() {
	for id, ss := range r.sess {
		for i, w := range ss.end {
			rd := ss.end[1-i]
			if w == nil || rd == nil {
				continue
			}
			if !bytes.HasPrefix(w.wrote, rd.read) {
				r.failf("session %d: side %d read %d bytes not a prefix of the %d its peer wrote", id, 1-i, len(rd.read), len(w.wrote))
			}
			if rd.readErr == io.EOF && !rd.whole && !rd.errFinal {
				if !w.fin {
					r.failf("session %d: side %d read a clean end its peer never sent (reset=%v, after the final close=%v, after a fault=%v)", id, 1-i, w.reset, rd.errFinal, rd.errNet)
				} else if !w.wfail && len(rd.read) != w.wroteOK {
					r.failf("session %d: side %d read a clean end after %d bytes, its peer's Writes took %d", id, 1-i, len(rd.read), w.wroteOK)
				}
			}
		}
	}
}
