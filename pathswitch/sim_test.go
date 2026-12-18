// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// TestSimPaths (SIM.md): seeded runs of a session over the harness's
// paths. Each run moves two payloads both ways; after each chunk the
// client writes, the seed picks the network's next event: the direct path
// verified or not, a move, a path's death or stall, the agent's rebind and
// repunch, the client's own network change and its re-check or expiry.
// Each end must read the other's whole payload, then its end, and the run
// must finish (spec/DirectPath.tla: no loss, the session lives while a
// path can be revived). LINKSIM_SEED, LINKSIM_STEPS (chunks in all) and
// LINKSIM_RUN (chunks per seed) as link's simulator.
//
// Each seed runs in a synctest bubble on one P, as TestSimMux: before
// each step the driver waits until every goroutine of the run is blocked,
// so the step's choice sees the session settled, and the stalls and the
// detach bound run on the bubble's clock. A seed replays its schedule
// (TestSimPathsReplay holds it).
// serial: sets GOMAXPROCS
func TestSimPaths(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	env := func(name string, def uint64) uint64 {
		if v, err := strconv.ParseUint(os.Getenv(name), 10, 64); err == nil {
			return v
		}
		return def
	}
	first, total, per := env("LINKSIM_SEED", 1), env("LINKSIM_STEPS", 4000), env("LINKSIM_RUN", 40)
	if testing.Short() && os.Getenv("LINKSIM_STEPS") == "" {
		total /= 4
	}
	if traced && os.Getenv("LINKSIM_STEPS") == "" {
		total = 4 * per // each seed's trace is TLC's 10-20 s a direction (make sim-traces sets its own)
	}
	start := time.Now()
	seed := first
	for done := uint64(0); done < total; done += per {
		ok := t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { simPaths(t, seed, int(per)) })
		})
		if !ok && os.Getenv("LINKSIM_ALL") == "" {
			t.Fatalf("seed %d failed; replay: cd pathswitch && LINKSIM_SEED=%d LINKSIM_STEPS=%d go test -run '^TestSimPaths$$' -count=1 .", seed, seed, per)
		}
		seed++
	}
	t.Logf("TestSimPaths: seeds %d..%d, %d chunks, in %v", first, seed-1, (seed-first)*per, time.Since(start).Round(time.Millisecond))
}

// TestSimPathsReplay: two runs of each of 20 seeds from LINKSIM_SEED
// log the same schedule hash (the events, the path and the bytes each end
// retained at each step, what each end read): no wall clock or Go scheduling leaks into a run.
// Not under -race, whose runtime shuffles the run queue on purpose
// (TestSimPaths still runs there).
// serial: sets GOMAXPROCS
func TestSimPathsReplay(t *testing.T) {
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
			synctest.Test(t, func(t *testing.T) { hs[i] = simPaths(t, seed, 40) })
		}
		if hs[0] != hs[1] {
			t.Fatalf("seed %d: schedule hash %016x, then %016x on a replay: the run leaks nondeterminism", seed, hs[0], hs[1])
		}
	}
}

// simPaths runs one seed and returns its schedule hash.
func simPaths(t *testing.T, seed uint64, chunks int) uint64 {
	rng := rand.New(rand.NewPCG(seed, 0x7061746873))
	h := newHarness(t, 64<<rng.IntN(6), true)
	chunk := 1 + rng.IntN(64)
	a, b := payload(chunks*chunk, seed), payload(rng.IntN(chunks*chunk+1), seed+1<<32)
	var log, paths []string // the events; the path and bytes retained each step saw
	// The model's view of the paths (spec/DirectPath.tla): an event is
	// taken only where the model allows it, so its trace is checkable.
	dir := "none" // the direct path: none, probing, up, down
	rebinds, repunched, changes := 0, 0, 0
	up := func(p string) bool { h.mu.Lock(); defer h.mu.Unlock(); return h.up[p] }
	last := (len(a)+chunk-1)/chunk - 1
	step := func(i int) {
		synctest.Wait() // the last step's moves, accepts and deliveries settled
		paths = append(paths, fmt.Sprint(h.c.Path(), retained(h.c), retained(h.s)))
		if i == last || rng.IntN(3) != 0 {
			return
		}
		switch k := rng.IntN(12); {
		case k < 2 && (dir == "none" || dir == "down"): // Offer, Verify
			log = append(log, "directUp")
			h.directUp()
			dir = "up"
		case k < 2 && dir == "probing": // the re-check's punch answered
			log = append(log, "verify")
			h.verify()
			dir = "up"
		case k < 5:
			p := "direct"
			if k == 4 || h.c.Path() == "direct" {
				p = "relay"
			}
			if p != h.c.Path() && up(p) && (p == "relay" || dir == "up") {
				log = append(log, "move "+p)
				h.move(p)
			}
		case k == 5 && dir == "up":
			log = append(log, "die direct")
			h.die("direct")
			dir = "down"
		case k == 6 && up("relay"):
			log = append(log, "die relay")
			h.die("relay")
		case k == 7:
			log = append(log, "rebind")
			h.rebind()
			rebinds++
			if dir == "up" || dir == "probing" {
				dir = "down"
			}
		case k == 8 && repunched < rebinds && (dir == "none" || dir == "down"):
			log = append(log, "repunch")
			h.repunch()
			repunched++
			dir = "up"
		case k == 9 && rebinds+changes == 0 && (dir == "none" || dir == "down"): // Offer, Refuse
			log = append(log, "punchFails")
			h.punchFails()
			dir = "down"
		case k == 10:
			// a stall the path recovers from on its own (a writer held by
			// it takes no further step)
			d := time.Duration(1+rng.IntN(50)) * time.Millisecond
			log = append(log, "stall relay "+d.String())
			h.stall("relay")
			time.AfterFunc(d, func() {
				h.mu.Lock()
				defer h.mu.Unlock()
				for _, st := range h.str {
					st.cl.stall(false)
				}
			})
		case k == 11 && h.c.Path() != "" && !h.c.isDone(): // a client that left has no stream to lose (the close phase)
			log = append(log, "netchange")
			h.netchange()
			changes++
			lost := dir == "up" || dir == "probing"
			if lost {
				dir = "down"
			}
			if rng.IntN(2) == 0 { // noticed at once: a writer held by it takes no further step
				log = append(log, "recheck")
				h.recheck()
				if lost {
					dir = "probing" // the re-check punches again
				}
			} else {
				log = append(log, "expire")
				h.expire()
			}
		}
	}
	type res struct {
		gs, gc []byte
		es, ec error
	}
	done := make(chan res, 1)
	go func() {
		var r res
		r.gs, r.gc, r.es, r.ec = h.transfer(a, b, chunk, step)
		done <- r
	}()
	var r res
	select {
	case r = <-done:
	case <-time.After(30 * time.Second):
		t.Fatalf("seed %d: the transfer never ended; events %v", seed, log)
	}
	sh := fnv.New64a()
	fmt.Fprintf(sh, "%q %q %d %v %d %v", log, paths, len(r.gs), r.es, len(r.gc), r.ec)
	if !bytes.Equal(r.gs, a) || r.es != nil || !bytes.Equal(r.gc, b) || r.ec != nil {
		t.Fatalf("seed %d: server read %d of %d bytes (%v, equal %v), client %d of %d (%v, equal %v); schedule hash %016x; events %v", seed,
			len(r.gs), len(a), r.es, bytes.HasPrefix(a, r.gs), len(r.gc), len(b), r.ec, bytes.HasPrefix(b, r.gc), sh.Sum64(), log)
	}
	// The share's clean end (relay-core core/anonshare Stripe.Close): each
	// end waits for the peer's acknowledgement of all it wrote, then Closes,
	// while the network still acts (spec DirectPath.tla SFin, RFin, TakeFin,
	// the LeftAnswers: CloseEnds, no end waits out the detach bound). Both
	// Closes must be clean, well inside Detach of the bubble's clock.
	// The current path is stalled first (most seeds), so the Closes'
	// frames are in flight when the network acts; on in-memory paths an
	// unstalled close ends before the next step.
	var cerr [2]error
	cdone := make(chan struct{})
	t0 := time.Now()
	stalled := rng.IntN(4) != 0
	if stalled {
		log = append(log, "stall "+h.c.Path())
		h.stall(h.c.Path())
	}
	go func() {
		defer close(cdone)
		var wg sync.WaitGroup
		for i, c := range []*Conn{h.c, h.s} {
			wg.Go(func() {
				if !c.WaitAcked(c.Written(), 5*time.Second) {
					cerr[i] = fmt.Errorf("WaitAcked(%d) ran out", c.Written())
					return
				}
				cerr[i] = c.Close()
			})
		}
		wg.Wait()
	}()
	for k := rng.IntN(4); k > 0; k-- {
		step(-1)
	}
	if stalled {
		synctest.Wait()
		h.mu.Lock()
		for _, st := range h.str {
			st.cl.stall(false)
		}
		h.mu.Unlock()
	}
	select {
	case <-cdone:
	case <-time.After(30 * time.Second):
		t.Fatalf("seed %d: the Closes never returned; events %v", seed, log)
	}
	took := time.Since(t0)
	fmt.Fprintf(sh, " %q %v %v", log[len(log)-min(len(log), 4):], cerr, took)
	if cerr[0] != nil || cerr[1] != nil || took >= 5*time.Second {
		t.Fatalf("seed %d: client Close %v, server Close %v, after %v (detach bound 5s); schedule hash %016x; events %v", seed, cerr[0], cerr[1], took, sh.Sum64(), log)
	}
	return sh.Sum64()
}
