// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Trace mode (go test -tags linktrace, LINKTRACE=<dir>) writes one JSON
// line per step of spec/Link.tla that a Conn takes, to
// <dir>/<pair>.ndjson, where pair is the dialer's local address and the
// listener's (tracePair): the two sides of one connection write the same
// file. Each event is written at
// the step's state change, under the lock that changed it, and under one
// process-wide lock, so a file's order is an order the two sides could
// have taken; spec/Trace.tla checks it against the model (make
// spec-traces). LINKTRACE_FILE instead puts every connection in that one
// file: for a process with one connection whose sides see different
// addresses (a proxy between them).
const traceOn = true

type traceState = *traceConn

type traceConn struct {
	side string // "d" (dialer) or "l"
	path string
}

// traceLive writes one step of spec/Liveness.tla that keepAlive takes, to
// the connection's file + ".live" (spec/TraceLive.tla checks it, times in
// microseconds since the Conn's t0):
//
//	Live  n: Interval, credit: Timeout
//	Fire  n: now, credit: rxAt, held: pingAt (-1: none), look: looked (0 or 1), as the timer fired
//	Dead  keepAlive ends the connection (ErrDeadPeer)
func traceLive(c *Conn, ev string, now, rx, pingAt time.Duration, looked bool) {
	if t := c.credit.tr; t != nil {
		us := func(d time.Duration) int { return int(d / time.Microsecond) }
		if ev == "Live" {
			now, rx = c.live.Interval, c.live.Timeout
		}
		held := -1
		if pingAt >= 0 {
			held = us(pingAt)
		}
		look := 0
		if looked {
			look = 1
		}
		traceWrite(t.path+".live", map[string]any{"ev": ev, "side": t.side, "n": us(now), "credit": us(rx), "held": held, "look": look})
	}
}

// traceEvent is one line. Fields an event does not use are 0 or "".
//
//	Up        n: this side's window, credit: the peer's, held: 1 with FeatureChain
//	Open, Accept, GoAway, Leave, ConnClose, Down
//	Acquire   n: taken, credit: the session's credit after
//	SendWait  a data frame checked waits for room or its turn (wmu let go)
//	SendData  n: bytes (one data frame)
//	OpenWait  an OPEN checked waits for its turn; OpenRefused: the GOAWAY came meanwhile
//	Close     n: close code (3: an ABORT)
//	Read      n: bytes read, held: Credit.held after, grant: the window update decided (0 none)
//	Window    n: the update
//	Ping      n: 1 when its time is past goAwayAt
//	Pong      n: 1 when it replaced a pong still buffered
//	Recv      t: the frame (open, data, win, accept, close, goaway, ping, pong),
//	          n: its size, update or code; credit, held: after (credit -1: the session is unknown)
type traceEvent struct {
	ev, sid, t      string
	n, credit, held int
	grant           int
}

var (
	traceMu    sync.Mutex
	traceFiles = map[string]*os.File{}
)

// traceMaxOpen bounds the trace files open at once: past it every one is
// closed, and each reopens (appending) at its next line.
const traceMaxOpen = 64

// traceUp starts c's trace when LINKTRACE names a directory.
func traceUp(c *Conn) {
	path, dir := os.Getenv("LINKTRACE_FILE"), os.Getenv("LINKTRACE")
	if path == "" && dir == "" {
		return
	}
	side := "l"
	if c.dialer {
		side = "d"
	}
	if path == "" {
		l, r := connAddrs(c.nc)
		if l == nil || r == nil {
			return // a test's recorded bytes: no peer, and no addresses to name the file by
		}
		path = filepath.Join(dir, tracePair(l, r, c.dialer)+".ndjson")
	}
	c.credit.tr = &traceConn{side: side, path: path}
	chain := 0
	if c.chain() {
		chain = 1
	}
	traceEv(c.credit.tr, traceEvent{ev: "Up", n: c.credit.window, credit: c.credit.peerWindow, held: chain})
}

// tracePair names a connection's trace file, the same for its two sides:
// the dialer's address, then the listener's. Not the dialer's address
// alone: Linux reuses an ephemeral port towards another destination, and
// one file holding two connections is a trace neither took.
// connAddrs is nc's two addresses, nil for a test's net.Conn that has
// none (one embedding a nil net.Conn panics when asked).
func connAddrs(nc net.Conn) (l, r net.Addr) {
	defer func() { _ = recover() }()
	return nc.LocalAddr(), nc.RemoteAddr()
}

func tracePair(local, remote net.Addr, dialer bool) string {
	pair := remote.String() + "-" + local.String()
	if dialer {
		pair = local.String() + "-" + remote.String()
	}
	return strings.NewReplacer(":", "_", "/", "_", "[", "", "]", "").Replace(pair)
}

// traceHold, set by a test, runs before each event's line is written, in
// the goroutine and under the locks that log it: a test holds a step
// there to see what else gets logged meanwhile.
var traceHold atomic.Pointer[func(side string, e traceEvent)]

func traceEv(t *traceConn, e traceEvent) {
	if t == nil {
		return
	}
	if h := traceHold.Load(); h != nil {
		(*h)(t.side, e)
	}
	traceWrite(t.path, map[string]any{
		"ev": e.ev, "side": t.side, "sid": hex.EncodeToString([]byte(e.sid)), "t": e.t,
		"n": e.n, "credit": e.credit, "held": e.held, "grant": e.grant,
	})
}

func traceWrite(path string, line map[string]any) {
	b, err := json.Marshal(line)
	if err != nil {
		panic(err)
	}
	traceMu.Lock()
	defer traceMu.Unlock()
	f := traceFiles[path]
	if f == nil && len(traceFiles) >= traceMaxOpen {
		for p, g := range traceFiles {
			_ = g.Close()
			delete(traceFiles, p)
		}
	}
	if f == nil {
		if f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil { // #nosec G304 -- the tester's LINKTRACE
			panic(err)
		}
		traceFiles[path] = f
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		panic(err)
	}
}
