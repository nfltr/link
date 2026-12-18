// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

// Package simnet is a seeded in-memory stream network for link's
// simulator (sim_test.go, peerlink/sim_test.go; SIM.md). A Pair is both
// ends of one connection; nothing a side writes reaches the other until
// the driver calls Step, which, from the seeded source alone, delivers a
// prefix of one direction's bytes in flight, holds a direction (a delay
// or a stalled path) or, when faults are on, ends the connection the
// ways a TCP connection ends under a program: a cut (both ends fail at
// once, bytes in flight lost) or a reset from one end (the other end
// reads what arrived, then the reset). A stream never reorders or
// duplicates bytes, as TCP does not; those faults belong to a datagram
// path (pathswitch), not here.
//
// The fault schedule is a function of the seed. An end blocks only on
// channels, so a run inside a testing/synctest bubble can settle every
// goroutine after each step (Settle) and replay its interleaving too.
//
// Package simnet is test support, for link's tests and those of programs
// built on link. It is outside the v1 API promise: it may change in any
// release without a major version.
package simnet

import (
	"errors"
	"io"
	"math/rand/v2" // nosemgrep: math-random-used -- a seeded schedule a test replays, not a secret
	"net"
	"os"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// ErrCut is what an end reads and writes after a cut.
var ErrCut = &net.OpError{Op: "read", Net: "sim", Err: syscall.ECONNRESET}

// Faults weighs each step's fault against a delivery: one step in
// 1/Every is a fault when Every > 0.
type Faults struct {
	Every int  // 0: no faults
	Cut   bool // a cut of both ends
	Reset bool // a reset from one end
	Stall bool // one direction held for up to 64 steps
}

// Net is one simulated connection.
type Net struct {
	mu    sync.Mutex
	rng   *rand.Rand
	f     Faults
	d     [2]dir // d[i]: what end i wrote
	held  [2]int // steps direction i is held
	ended bool   // a fault ended the connection
	Log   []string
	// Settle, when set, runs after each of Until's steps (synctest.Wait
	// in a bubble); without it Until yields to the scheduler.
	Settle func()
}

type dir struct {
	flight []byte // written, not yet delivered
	avail  []byte // delivered, not yet read
	fin    bool   // the writer closed its write side
	err    error  // the reader's error after avail (a reset), or at once (a cut)
	cut    bool   // err comes before avail
	closed bool   // the writer closed whole
	wake   chan struct{}
}

// Pair returns ends 0 and 1 of a connection named name, its schedule
// drawn from rng.
func Pair(rng *rand.Rand, name string, f Faults) (*Net, net.Conn, net.Conn) {
	n := &Net{rng: rng, f: f}
	for i := range n.d {
		n.d[i].wake = make(chan struct{})
	}
	a := &End{n: n, i: 0, local: addr(name + ".0"), remote: addr(name + ".1")}
	b := &End{n: n, i: 1, local: addr(name + ".1"), remote: addr(name + ".0")}
	return n, a, b
}

func (n *Net) wakeLocked(i int) {
	close(n.d[i].wake)
	n.d[i].wake = make(chan struct{})
}

// SetFaults turns faults on (a run's handshake goes without).
func (n *Net) SetFaults(f Faults) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.f = f
}

// Until steps n while fs run (each in its own goroutine), until every
// one returned; it returns their errors in order.
func (n *Net) Until(fs ...func() error) []error {
	errs := make([]error, len(fs))
	done := make(chan struct{}, len(fs))
	for i, f := range fs {
		go func() { errs[i] = f(); done <- struct{}{} }()
	}
	for left := len(fs); left > 0; {
		select {
		case <-done:
			left--
		default:
			n.Step()
			if n.Settle != nil {
				n.Settle()
			} else {
				runtime.Gosched()
			}
		}
	}
	return errs
}

// Ended reports whether a fault ended the connection.
func (n *Net) Ended() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ended
}

// Step takes one step of the schedule and reports whether any bytes are
// in flight after it.
func (n *Net) Step() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.f.Every > 0 && !n.ended && n.rng.IntN(n.f.Every) == 0 {
		n.faultLocked()
	} else {
		i := n.rng.IntN(2)
		if n.held[i] > 0 {
			n.held[i]--
		} else if d := &n.d[i]; len(d.flight) > 0 {
			k := 1 + n.rng.IntN(len(d.flight))
			d.avail = append(d.avail, d.flight[:k]...)
			d.flight = d.flight[k:]
			n.wakeLocked(i)
		}
	}
	return len(n.d[0].flight)+len(n.d[1].flight) > 0
}

// Flush delivers everything in flight (a run's quiet end) and reports
// whether any bytes were in flight or still unread.
func (n *Net) Flush() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	busy := false
	for i := range n.d {
		busy = busy || len(n.d[i].flight) > 0 || len(n.d[i].avail) > 0
		n.held[i] = 0
		n.d[i].avail = append(n.d[i].avail, n.d[i].flight...)
		n.d[i].flight = nil
		n.wakeLocked(i)
	}
	return busy
}

func (n *Net) faultLocked() {
	switch k := n.rng.IntN(3); {
	case k == 0 && n.f.Cut:
		n.Log = append(n.Log, "cut")
		n.ended = true
		for i := range n.d {
			n.d[i].flight, n.d[i].avail = nil, nil
			n.d[i].err, n.d[i].cut = ErrCut, true
			n.wakeLocked(i)
		}
	case k == 1 && n.f.Reset:
		i := n.rng.IntN(2) // end i resets: its peer reads what arrived, then the reset
		n.Log = append(n.Log, "reset from "+strconv.Itoa(i))
		n.ended = true
		n.d[i].flight = nil
		n.d[i].err = ErrCut
		n.d[1-i].flight, n.d[1-i].avail = nil, nil
		n.d[1-i].err, n.d[1-i].cut = ErrCut, true
		n.wakeLocked(0)
		n.wakeLocked(1)
	case k == 2 && n.f.Stall:
		i := n.rng.IntN(2)
		n.held[i] = 1 + n.rng.IntN(64)
	}
}

// End is one end of a Net; it is a net.Conn with CloseWrite.
type End struct {
	n             *Net
	i             int
	local, remote addr
	dmu           sync.Mutex
	rd, wd        time.Time
	dwake         chan struct{} // closed when a deadline changes
}

var errClosed = net.ErrClosed

func (e *End) deadlineWake() (time.Time, time.Time, chan struct{}) {
	e.dmu.Lock()
	defer e.dmu.Unlock()
	if e.dwake == nil {
		e.dwake = make(chan struct{})
	}
	return e.rd, e.wd, e.dwake
}

// Read reads what the peer wrote and Step delivered.
func (e *End) Read(p []byte) (int, error) {
	n := e.n
	for {
		rd, _, dw := e.deadlineWake()
		n.mu.Lock()
		in := &n.d[1-e.i]
		me := &n.d[e.i]
		switch {
		case me.closed:
			n.mu.Unlock()
			return 0, errClosed
		case in.cut:
			n.mu.Unlock()
			return 0, in.err
		case len(in.avail) > 0:
			k := copy(p, in.avail)
			in.avail = in.avail[k:]
			n.mu.Unlock()
			return k, nil
		case in.err != nil:
			n.mu.Unlock()
			return 0, in.err
		case in.fin && len(in.flight) == 0:
			n.mu.Unlock()
			return 0, io.EOF
		}
		wake := in.wake
		mine := me.wake
		n.mu.Unlock()
		if !rd.IsZero() && !time.Now().Before(rd) {
			return 0, os.ErrDeadlineExceeded
		}
		var t *time.Timer
		var tc <-chan time.Time
		if !rd.IsZero() {
			t = time.NewTimer(time.Until(rd))
			tc = t.C
		}
		select {
		case <-wake:
		case <-mine:
		case <-dw:
		case <-tc:
		}
		if t != nil {
			t.Stop()
		}
	}
}

// Write puts p in flight; it never blocks (an unbounded send buffer).
func (e *End) Write(p []byte) (int, error) {
	_, wd, _ := e.deadlineWake()
	if !wd.IsZero() && !time.Now().Before(wd) {
		return 0, os.ErrDeadlineExceeded
	}
	n := e.n
	n.mu.Lock()
	defer n.mu.Unlock()
	me := &n.d[e.i]
	switch {
	case me.closed:
		return 0, errClosed
	case n.d[1-e.i].cut || me.err != nil:
		return 0, ErrCut
	case me.fin:
		return 0, errors.New("sim: write after CloseWrite")
	}
	me.flight = append(me.flight, p...)
	return len(p), nil
}

// CloseWrite sends a FIN after the bytes in flight.
func (e *End) CloseWrite() error {
	n := e.n
	n.mu.Lock()
	defer n.mu.Unlock()
	n.d[e.i].fin = true
	n.wakeLocked(e.i)
	return nil
}

// Close closes both directions: the peer reads its bytes in flight,
// then EOF; this end's reads and writes fail.
func (e *End) Close() error {
	n := e.n
	n.mu.Lock()
	defer n.mu.Unlock()
	me := &n.d[e.i]
	if me.closed {
		return errClosed
	}
	me.closed, me.fin = true, true
	n.wakeLocked(0)
	n.wakeLocked(1)
	return nil
}

func (e *End) LocalAddr() net.Addr  { return e.local }
func (e *End) RemoteAddr() net.Addr { return e.remote }

func (e *End) SetDeadline(t time.Time) error {
	_ = e.SetReadDeadline(t)
	return e.SetWriteDeadline(t)
}

func (e *End) SetReadDeadline(t time.Time) error {
	e.dmu.Lock()
	defer e.dmu.Unlock()
	e.rd = t
	if e.dwake != nil {
		close(e.dwake)
	}
	e.dwake = make(chan struct{})
	return nil
}

func (e *End) SetWriteDeadline(t time.Time) error {
	e.dmu.Lock()
	defer e.dmu.Unlock()
	e.wd = t
	return nil
}

type addr string

func (a addr) Network() string { return "sim" }
func (a addr) String() string  { return string(a) }
