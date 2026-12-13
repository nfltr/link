// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

// FuzzPathswitch (PSFUZZ): a session over the harness's paths (as
// TestSimPaths) under a fault schedule the fuzzer writes. The input's
// first three bytes pick the window, the chunk and the server's payload;
// each later pair (op, arg) is the network's or an application's event
// after one chunk the client wrote: a direct path verified, a move, a
// path's death, a cut after arg bytes on the current stream (one
// direction, the bytes past it lost, the ends left to notice), a stall
// (blackout) of arg ms, a slow path, the fake clock run arg*100 ms, the
// current stream reset, a move whose carrier is lost (before the OPEN is
// read, between OPEN and Attach, after Attach), a rebind and repunch, the
// client's network change (noticed by a re-check, by its timers, or not
// at all), an Abort at either end, the newest OPEN replayed (refused:
// ErrStaleEpoch), the server losing the session (it refuses every stream).
// At each step neither end keeps more than the window (spec BufferBound). A stream only delivers in order or is
// cut (doc.go: each Stream is an authenticated channel), so reordering is
// across legs: a stalled leg's bytes behind a newer leg's.
//
// The oracle: each end reads the other's bytes in order and its end, and
// both Closes return nil; or, where the schedule may end the session (an
// Abort, a network change never noticed, a lost server), that, or the
// session ends loud: each direction read whole with its end or a prefix
// and an error (never a short read ending in EOF), a Close nil only where
// the peer read every byte and the END, never at an end whose Read saw
// the reset (a nil Close after a reset told the writer its bytes arrived:
// TraceDirectPath CloseTells), and at least one Close loud. Never a
// hang: the run ends within the schedule's delays plus twice Detach and
// Linger on the bubble's clock.
func FuzzPathswitch(f *testing.F) {
	for _, s := range fuzzPathSeeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		if len(in) < 3 || len(in) > 3+2*64 {
			return
		}
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
		synctest.Test(t, func(t *testing.T) { fuzzPath(t, in) })
	})
}

// fuzzPathSeeds: each event at least once, and the schedules a past run
// found (the corpus go test runs). Pairs are (op, arg); ops in fuzzPath.
var fuzzPathSeeds = [][]byte{
	{0, 8, 40},
	{2, 16, 200, 0, 0, 2, 1, 3, 0, 2, 0, 4, 0},             // direct up, move, die direct, move relay, die relay
	{1, 4, 64, 0, 0, 2, 1, 5, 7, 5, 200, 2, 0},             // cuts mid-stream both ways
	{3, 32, 10, 0, 0, 2, 1, 6, 50, 2, 0, 6, 250, 7, 30},    // blackouts, a slow path
	{0, 1, 0, 8, 80, 9, 0, 8, 255, 0, 0, 2, 1, 9, 1},       // the fake clock past Detach; stream resets
	{4, 8, 99, 0, 0, 10, 0, 0, 0, 10, 1, 0, 0, 10, 2},      // carrier lost at each point of a Move
	{2, 8, 33, 0, 0, 2, 1, 11, 0, 12, 0, 2, 1, 13, 0},      // rebind, repunch, netchange re-checked
	{2, 8, 33, 13, 1, 8, 40},                               // netchange, the client's timers notice
	{2, 8, 33, 13, 2, 8, 100},                              // netchange never noticed: both ends Detach
	{1, 8, 70, 0, 0, 2, 1, 14, 0},                          // the client Aborts mid-transfer
	{1, 8, 70, 6, 100, 14, 1},                              // the server Aborts behind a stall
	{5, 2, 255, 5, 3, 5, 4, 5, 5, 5, 6, 5, 7, 5, 8, 5, 9},  // a cut on every stream
	{0, 3, 120, 0, 0, 2, 1, 6, 255, 2, 0, 6, 255, 2, 1, 1}, // moves behind stalled legs
	{1, 8, 50, 15, 0, 0, 0, 2, 1, 15, 0, 3, 0, 15, 0},      // replays after each move
	{1, 8, 50, 16, 0, 4, 0, 8, 100},                        // the server loses the session
}

const (
	psDirectUp = iota
	psVerify
	psMove
	psDie
	psDieRelay
	psCut
	psStall
	psSlow
	psSleep
	psReset
	psMoveLoss
	psRebind
	psRepunch
	psNetChange
	psAbort
	psReplay
	psLose
	psOps
)

func fuzzPath(t *testing.T, in []byte) {
	w, chunk := 64<<(in[0]%6), 1+int(in[1]%64)
	ops := in[3:]
	steps := len(ops) / 2
	a, b := payload((steps+1)*chunk, uint64(in[2])), payload(int(in[2])*7, uint64(in[2])+1<<32)
	h := newHarness(t, w, true)
	h.maxMoves = 1000
	defer func() { // every stream killed and every slow read woken before the bubble ends
		h.c.Abort()
		h.s.Abort()
		h.mu.Lock()
		for _, st := range h.str {
			st.cl.kill()
		}
		h.mu.Unlock()
		time.Sleep(time.Second)
	}()
	var log []string
	dir := "none" // the direct path as TestSimPaths: none, up, down
	up := func(p string) bool { h.mu.Lock(); defer h.mu.Unlock(); return h.up[p] }
	cur := func() *hstream {
		h.mu.Lock()
		defer h.mu.Unlock()
		cs := h.c.Current()
		for i := range h.str {
			if Stream(h.str[i].cl) == cs {
				return &h.str[i]
			}
		}
		return nil
	}
	mayEnd := false         // the schedule may end the session: an Abort, a change never noticed
	var delay time.Duration // stalls and sleeps the schedule adds
	step := func(i int) {
		synctest.Wait()
		if rc, rs := retained(h.c), retained(h.s); rc > uint64(w) || rs > uint64(w) {
			t.Fatalf("retained %d (client), %d (server) over the window %d (spec BufferBound); events %v", rc, rs, w, log)
		}
		if 2*i+1 >= len(ops) {
			return
		}
		op, arg := int(ops[2*i])%psOps, int(ops[2*i+1])
		if h.c.isDone() && op != psSleep {
			return
		}
		switch op {
		case psDirectUp:
			if dir != "up" {
				log = append(log, "directUp")
				h.directUp()
				dir = "up"
			}
		case psVerify:
			if dir == "down" {
				log = append(log, "verify")
				h.verify()
				dir = "up"
			}
		case psMove, psMoveLoss:
			p := "relay"
			if arg%2 == 1 && op == psMove || op == psMoveLoss && h.c.Path() == "relay" && dir == "up" {
				p = "direct"
			}
			if p == "direct" && dir != "up" || !up(p) || p == h.c.Path() && op == psMove {
				return
			}
			if op == psMove {
				log = append(log, "move "+p)
				h.move(p)
				return
			}
			at := arg % 3
			log = append(log, fmt.Sprintf("moveLoss %s %d", p, at))
			if at == 1 {
				h.beforeAttach = func(sv *memStream) { sv.kill(); h.beforeAttach = nil }
			}
			h.move(p)
			if at == 0 || at == 2 {
				if at == 2 {
					synctest.Wait()
				}
				h.mu.Lock()
				st := h.str[len(h.str)-1]
				h.mu.Unlock()
				st.cl.kill()
			}
		case psDie:
			if dir == "up" {
				log = append(log, "die direct")
				h.die("direct")
				dir = "down"
			}
		case psDieRelay:
			if up("relay") {
				log = append(log, "die relay")
				h.die("relay")
			}
		case psCut:
			if st := cur(); st != nil {
				p := st.cl.r // toward the client
				if arg%2 == 1 {
					p = st.sv.r
				}
				log = append(log, fmt.Sprintf("cut %d %d", arg%2, arg/2))
				p.set(func(p *pipe) { p.cutting, p.cut = true, arg/2 })
			}
		case psStall:
			p := "relay"
			if arg%2 == 1 {
				p = "direct"
			}
			d := time.Duration(1+arg) * time.Millisecond
			delay += d
			log = append(log, fmt.Sprintf("stall %s %v", p, d))
			h.mu.Lock()
			var held []*memStream
			for _, st := range h.str {
				if st.path == p {
					st.cl.stall(true)
					held = append(held, st.cl)
				}
			}
			h.mu.Unlock()
			time.AfterFunc(d, func() {
				for _, s := range held {
					s.stall(false)
				}
			})
		case psSlow:
			if st := cur(); st != nil {
				d := time.Duration(arg%16) * time.Millisecond
				delay += d * time.Duration(len(a)+len(b)) // a read of a byte at worst
				log = append(log, fmt.Sprintf("slow %v %d", d, arg/16))
				for _, p := range []*pipe{st.cl.r, st.cl.w} {
					p.set(func(p *pipe) { p.slow, p.chunk = d, 1+arg/16 })
				}
			}
		case psSleep:
			d := time.Duration(arg) * 100 * time.Millisecond
			delay += d
			log = append(log, fmt.Sprintf("sleep %v", d))
			time.Sleep(d)
		case psReset:
			if st := cur(); st != nil {
				log = append(log, "reset")
				st.cl.kill()
			}
		case psRebind:
			log = append(log, "rebind")
			h.rebind()
			if dir == "up" {
				dir = "down"
			}
		case psRepunch:
			if dir != "up" {
				log = append(log, "repunch")
				h.repunch()
				dir = "up"
			}
		case psNetChange:
			h.mu.Lock()
			held := h.held
			h.mu.Unlock()
			if h.c.Path() == "" || held {
				return
			}
			log = append(log, fmt.Sprintf("netchange %d", arg%3))
			h.netchange()
			dir = "down"
			switch arg % 3 {
			case 0:
				h.recheck()
			case 1:
				h.expire()
			default:
				mayEnd = true // never noticed
			}
		case psReplay: // the newest OPEN again (a replay): refused, the session untouched
			h.mu.Lock()
			o := h.lastOpen
			h.mu.Unlock()
			if o != nil {
				log = append(log, fmt.Sprintf("replay %d", o.Epoch))
				if err := h.s.Attach(*o, "relay"); !errors.Is(err, ErrStaleEpoch) {
					t.Fatalf("a replayed OPEN %d: Attach %v, want ErrStaleEpoch; events %v", o.Epoch, err, log)
				}
			}
		case psLose: // the server's process restarted: it refuses every stream from now on
			log = append(log, "lose")
			mayEnd = true
			h.lose()
		case psAbort:
			log = append(log, fmt.Sprintf("abort %d", arg%2))
			mayEnd = true
			if arg%2 == 0 {
				h.c.Abort()
			} else {
				h.s.Abort()
			}
		}
	}
	type res struct {
		gs, gc []byte
		es, ec error
		cc, cs error
	}
	done, stepped := make(chan res, 1), make(chan struct{})
	go func() {
		var r res
		r.gs, r.gc, r.es, r.ec = h.transfer(a, b, chunk, func(i int) {
			step(i)
			if i == steps {
				close(stepped)
			}
		})
		select {
		case <-stepped:
		default:
			close(stepped) // the writes stopped early (a reset)
		}
		cs := make(chan error, 1)
		go func() { cs <- h.s.Close() }()
		r.cc = h.c.Close()
		r.cs = <-cs
		done <- r
	}()
	var r res
	select { // the schedule's events: a writer may wait on a stall or a dead path a while
	case <-stepped:
	case <-time.After(time.Duration(steps+1) * time.Minute):
		t.Fatalf("hang: the client's writes stopped short of the last event; events %v", log)
	}
	bound := 2*(5*time.Second+5*time.Second) + delay + time.Second // Detach and Linger: newHarness's 5 s, the default
	select {
	case r = <-done:
	case <-time.After(bound):
		t.Fatalf("hang: the run had not ended %v after its last event; events %v", bound, log)
	}
	ok := bytes.Equal(r.gs, a) && r.es == nil && bytes.Equal(r.gc, b) && r.ec == nil && r.cc == nil && r.cs == nil
	// a session the schedule may end: each direction whole with its end,
	// or a prefix and an error (never a short read ending in EOF); a nil
	// Close only where the peer read every byte and the END (Close's
	// doc), never at an end whose Read saw the reset (CloseTells); a
	// loud Close where all arrived is an end that could not learn it
	// (a lost server never acknowledges the client's END)
	dirOK := func(got, want []byte, err error) bool {
		return bytes.Equal(got, want) && err == nil || bytes.HasPrefix(want, got) && err != nil
	}
	closeOK := func(cl error, peerGot, sent []byte, peerErr, readErr error) bool {
		return cl != nil || bytes.Equal(peerGot, sent) && peerErr == nil && readErr == nil
	}
	reset := dirOK(r.gs, a, r.es) && dirOK(r.gc, b, r.ec) &&
		closeOK(r.cc, r.gs, a, r.es, r.ec) && closeOK(r.cs, r.gc, b, r.ec, r.es) && (r.cc != nil || r.cs != nil)
	if !ok && !(mayEnd && reset) {
		t.Fatalf("server read %d of %d bytes (%v, prefix %v), client %d of %d (%v, prefix %v), Close client %v server %v; may end %v; events %v",
			len(r.gs), len(a), r.es, bytes.HasPrefix(a, r.gs), len(r.gc), len(b), r.ec, bytes.HasPrefix(b, r.gc), r.cc, r.cs, mayEnd, log)
	}
}
