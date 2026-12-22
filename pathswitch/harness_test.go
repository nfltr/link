// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bytes"
	"errors"
	"io"
	"math/rand/v2"
	"sync"
	"testing"
	"time"
)

var errKilled = errors.New("memstream: path died")

// pipe is one direction of an in-memory stream: FIFO bytes, a FIN, a
// break (the path died or the stream was reset), a stall (bytes held).
type pipe struct {
	mu      sync.Mutex
	cond    *sync.Cond
	buf     []byte
	fin     bool
	broken  bool
	stalled bool
	slow    time.Duration // each read takes at most 1 KiB (chunk, if set), then waits this long: a slow path
	chunk   int
	metered bool // the reader takes at most allow bytes more (a test steps the path)
	allow   int
	cutting bool // the reader takes cut bytes more, then the pipe breaks (FuzzPathswitch: a path cut mid-stream)
	cut     int
	held    bool // a write waits until it is let go: the writer blocked on a full transport
}

func newPipe() *pipe { p := &pipe{}; p.cond = sync.NewCond(&p.mu); return p }

func (p *pipe) read(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for !p.broken && (p.stalled || len(p.buf) == 0 || p.metered && p.allow == 0) && !(p.fin && len(p.buf) == 0) {
		p.cond.Wait()
	}
	if p.broken {
		return 0, errKilled
	}
	if len(p.buf) == 0 {
		return 0, io.EOF
	}
	if p.slow > 0 {
		c := 1 << 10
		if p.chunk > 0 {
			c = p.chunk
		}
		b = b[:min(len(b), c)]
		// the wait without the lock: a writer's CloseWrite or a kill
		// waits for none (synctest's clock moves only when every
		// goroutine is durably blocked, a Mutex.Lock is not)
		p.mu.Unlock()
		time.Sleep(p.slow)
		p.mu.Lock()
		if p.broken {
			return 0, errKilled
		}
	}
	if p.metered {
		b = b[:min(len(b), p.allow)]
	}
	if p.cutting {
		if p.cut == 0 {
			p.broken, p.buf = true, nil
			return 0, errKilled
		}
		b = b[:min(len(b), p.cut)]
	}
	n := copy(b, p.buf)
	p.buf = p.buf[n:]
	p.allow -= n
	p.cut -= n
	return n, nil
}

func (p *pipe) write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.held && !p.broken {
		p.cond.Wait()
	}
	if p.broken || p.fin {
		return 0, errKilled
	}
	p.buf = append(p.buf, b...)
	p.cond.Broadcast()
	return len(b), nil
}

func (p *pipe) set(f func(p *pipe)) { p.mu.Lock(); f(p); p.cond.Broadcast(); p.mu.Unlock() }

// memStream is one end of an in-memory Stream.
type memStream struct{ r, w *pipe }

func memPair() (*memStream, *memStream) {
	a, b := newPipe(), newPipe()
	return &memStream{r: a, w: b}, &memStream{r: b, w: a}
}

func (s *memStream) Read(b []byte) (int, error)  { return s.r.read(b) }
func (s *memStream) Write(b []byte) (int, error) { return s.w.write(b) }
func (s *memStream) CloseWrite() error           { s.w.set(func(p *pipe) { p.fin = true }); return nil }
func (s *memStream) Reset() error                { s.kill(); return nil }
func (s *memStream) kill() {
	for _, p := range []*pipe{s.r, s.w} {
		p.set(func(p *pipe) { p.broken, p.buf = true, nil })
	}
}
func (s *memStream) stall(on bool) {
	for _, p := range []*pipe{s.r, s.w} {
		p.set(func(p *pipe) { p.stalled = on })
	}
}
func (s *memStream) dead() bool { s.r.mu.Lock(); defer s.r.mu.Unlock(); return s.r.broken }

// harness is a session over in-memory paths, "relay" and "direct", that
// the test kills, stalls and revives (the network of spec/DirectPath.tla).
type harness struct {
	t    *testing.T
	mu   sync.Mutex // the network's: a kill against a Move or an Attach
	c, s *Conn
	str  []hstream
	up   map[string]bool
	auto bool // the client falls back on its own (OnStreamEnd)
	// refuse: the server's acceptor knows no session (Refuse)
	refuse bool
	// forget: the server's acceptor forgets the session once it is Done
	// and resets a stream that names it, as a stranger's (relay's
	// client/agent directServer)
	forget bool
	// held: the client's own address changed and it does not know yet
	// (spec NetChange): a stream end waits in pending until its monitor
	// re-checks (ReCheck) or its timers fire (Expire)
	held, pending bool
	// beforeAttach, if set, runs in the acceptor after it read an OPEN,
	// before Attach, under mu (FuzzPathswitch: a carrier lost mid-Move)
	beforeAttach func(sv *memStream)
	lastOpen     *Open // the newest OPEN the acceptor attached (FuzzPathswitch replays it)
	// maxMoves, if set, bounds the session's moves: one more is a storm
	// (a fallback that never takes, at no cost of the bubble's time)
	maxMoves, moves int
}

type hstream struct {
	cl, sv *memStream
	path   string
}

func newHarness(t *testing.T, w int, auto bool) *harness {
	h := &harness{t: t, up: map[string]bool{"relay": true}, auto: auto}
	cl, sv := memPair()
	h.str = []hstream{{cl, sv, "relay"}}
	cfg := Config{Window: w, Detach: 5 * time.Second}
	h.s = Server(sv, "relay", cfg)
	cfg.OnStreamEnd = h.onStreamEnd
	h.c = Client(cl, "relay", cfg)
	tracePair(t.Name(), h.c, h.s)
	t.Cleanup(func() {
		traceEnd(h.c) // the trace ends with the test, before its cleanup
		h.c.Abort()
		h.s.Abort()
		h.c.Close()
		h.s.Close()
		// every stream ends: a synctest bubble's goroutines must exit
		// before the test does, and no timer of the Conns' fires then
		h.mu.Lock()
		for _, st := range h.str {
			st.cl.kill()
		}
		h.mu.Unlock()
	})
	return h
}

func token(e uint64) []byte { return []byte{byte(e)} }

// onStreamEnd: the client's stream ended: a working path, the relay
// revived if it must (spec Fallback).
func (h *harness) onStreamEnd(uint64, error) {
	if !h.auto {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held {
		h.pending = true
		return
	}
	p := "direct"
	if !h.up["direct"] {
		p = "relay"
		if !h.up["relay"] {
			h.up["relay"] = true
			traceEnv(h.c, "Revive", "")
		}
	}
	// the pick and the move under one hold: a path that died between
	// them left the session with no stream (TestSimPaths seed 20793000409)
	h.moveLocked(p)
}

// move opens the session on a new stream of path p (spec Open) and lets
// the server's acceptor take it.
func (h *harness) move(p string) uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.moveLocked(p)
}

func (h *harness) moveLocked(p string) uint64 {
	if !h.up[p] {
		return 0
	}
	if h.moves++; h.maxMoves > 0 && h.moves > h.maxMoves {
		if h.moves == h.maxMoves+1 {
			h.t.Errorf("a move storm: %d moves, the last to %s", h.maxMoves, p)
		}
		return 0
	}
	cl, sv := memPair()
	e, err := h.c.Move(cl, p, token)
	if err != nil {
		return 0
	}
	h.str = append(h.str, hstream{cl, sv, p})
	go h.accept(sv, p)
	return e
}

func (h *harness) accept(sv *memStream, p string) {
	o, err := ReadOpen(sv)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.beforeAttach != nil {
		h.beforeAttach(sv)
	}
	if sv.dead() {
		return
	}
	if h.refuse {
		h.s.trace("Attach", "server", o.Epoch, o.rcvd, "refused") // the server's answer: its end is gone (lose)
		Refuse(o)
		return
	}
	if h.forget && h.s.isDone() {
		_ = sv.Reset()
		return
	}
	if !bytes.Equal(o.Token, token(o.Epoch)) {
		h.t.Errorf("OPEN %d: token %x", o.Epoch, o.Token)
	}
	if h.s.Attach(o, p) == nil {
		h.lastOpen = &o
	}
}

// lose: the server loses the session (its process restarted): its
// acceptor refuses the client's streams (Refuse) from now on (spec
// TraceDirectPath.tla Lost: its end's reset).
func (h *harness) lose() {
	h.mu.Lock()
	defer h.mu.Unlock()
	traceEnv(h.c, "Lost", "")
	h.refuse = true
}

// directUp: a candidate of the peer's, verified (spec Offer, Verify).
func (h *harness) directUp() {
	h.mu.Lock()
	defer h.mu.Unlock()
	traceEnv(h.c, "Offer", "peer")
	traceEnv(h.c, "Verify", "")
	h.up["direct"] = true
}

// punchFails: a candidate that never answers, or answers as someone
// else (spec Offer, Refuse): the path stays down.
func (h *harness) punchFails() {
	h.mu.Lock()
	defer h.mu.Unlock()
	traceEnv(h.c, "Offer", "peer")
	traceEnv(h.c, "Refuse", "")
}

// die kills every stream of path p at both ends at once: what is in
// flight on it is lost (spec Die).
func (h *harness) die(p string) { h.kill(p, "Die", p) }

// rebind: the agent's address changes; its direct connection dies as a
// QUIC server's does not migrate (spec Rebind).
func (h *harness) rebind() { h.kill("direct", "Rebind", "") }

// repunch: the client's punch at once after the change, on a fresh
// exchange: the agent's new address, verified (spec RePunch, Verify).
func (h *harness) repunch() {
	h.mu.Lock()
	defer h.mu.Unlock()
	traceEnv(h.c, "RePunch", "")
	traceEnv(h.c, "Verify", "")
	h.up["direct"] = true
}

// netchange: the client's own address changes: both paths die at once
// and the client does not know (spec NetChange).
func (h *harness) netchange() {
	h.mu.Lock()
	h.held = true
	h.mu.Unlock()
	h.kill("", "NetChange", "")
}

// recheck: the client's monitor saw the change: the relay redialled, a
// punch from the new address started (spec ReCheck); a stream end that
// waited falls back now.
func (h *harness) recheck() { h.notice("ReCheck", true) }

// expire: no monitor: the client's liveness timers noticed (spec Expire);
// the fallback revives the relay itself.
func (h *harness) expire() { h.notice("Expire", false) }

func (h *harness) notice(ev string, relay bool) {
	h.waitPending()
	h.mu.Lock()
	traceEnv(h.c, ev, "")
	if relay {
		h.up["relay"] = true
	}
	h.held, h.pending = false, false
	h.mu.Unlock()
	h.onStreamEnd(0, nil)
}

// waitPending waits until the client's stream end is held (its
// OnStreamEnd ran after the change).
func (h *harness) waitPending() {
	for i := 0; ; i++ {
		h.mu.Lock()
		p := h.pending
		h.mu.Unlock()
		if p {
			return
		}
		if i == 2000 {
			h.t.Fatal("no stream end after the change")
		}
		time.Sleep(time.Millisecond)
	}
}

// verify: the re-check's punch answered, verified (spec Verify).
func (h *harness) verify() {
	h.mu.Lock()
	defer h.mu.Unlock()
	traceEnv(h.c, "Verify", "")
	h.up["direct"] = true
}

// kill kills every stream of path p ("": of both) and traces ev.
func (h *harness) kill(p, ev, x string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.c.mu.Lock()
	h.s.mu.Lock()
	for _, st := range h.str {
		if p != "" && st.path != p {
			continue
		}
		for _, c := range []*Conn{h.c, h.s} {
			for _, ps := range append([]*pstream{c.cur}, c.old...) {
				if ps.s == Stream(st.cl) || ps.s == Stream(st.sv) {
					ps.dead = true
				}
			}
		}
		st.cl.kill()
	}
	if p == "" {
		h.up["relay"], h.up["direct"] = false, false
	} else {
		h.up[p] = false
	}
	traceEnv(h.c, ev, x)
	h.s.mu.Unlock()
	h.c.mu.Unlock()
}

// stall holds every byte on path p's live streams until die.
func (h *harness) stall(p string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.str {
		if st.path == p {
			st.cl.stall(true)
		}
	}
}

// retained: the bytes c keeps for its peer (spec BufferBound).
func retained(c *Conn) uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.acked > c.hi {
		return 0
	}
	return c.hi - c.acked
}

func payload(n int, seed uint64) []byte {
	b := make([]byte, n)
	r := rand.New(rand.NewPCG(seed, seed))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// transfer writes a to c and b to s concurrently, ends both directions,
// and returns what each end read (until EOF) and the read errors. step,
// if set, runs once per chunk the client wrote (the test's network).
func (h *harness) transfer(a, b []byte, chunk int, step func(i int)) (gotS, gotC []byte, errS, errC error) {
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		gotS, errS = io.ReadAll(h.s)
	}()
	go func() {
		defer wg.Done()
		gotC, errC = io.ReadAll(h.c)
	}()
	go func() {
		defer wg.Done()
		if _, err := h.s.Write(b); err == nil {
			_ = h.s.CloseWrite()
		}
	}()
	for i := 0; i*chunk < len(a); i++ {
		if _, err := h.c.Write(a[i*chunk : min(len(a), (i+1)*chunk)]); err != nil {
			break
		}
		if step != nil {
			step(i)
		}
	}
	_ = h.c.CloseWrite()
	wg.Wait()
	return
}
