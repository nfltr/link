// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nfltr/link/internal/linkhook"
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
//	Fire  n: now, credit: rxAt, tx: txAt, held: pingAt (-1: none), look: looked (0 or 1), as the timer fired
//	Dead  keepAlive ends the connection (ErrDeadPeer)
func traceLive(c *Conn, ev string, now, rx, tx, pingAt time.Duration, looked bool) {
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
		traceWrite(t.path+".live", map[string]any{"ev": ev, "side": t.side, "n": us(now), "credit": us(rx), "held": held, "look": look, "tx": us(tx)})
	}
}

// traceEvent is one line. Fields an event does not use are 0 or "".
//
//	Up        n: this side's window, credit: the peer's, held: 1 when resets carry a count (FeatureResetAt)
//	Open, Accept, Leave, ConnClose, Down
//	DrainAsk  a drain asked for: its GOAWAY follows once it has room, its deadline runs
//	GoAway    n: its reason code (a goaway Recv's n: the code read)
//	Acquire   n: taken, credit: the session's credit after
//	SendWait  a data frame checked waits for room or its turn (wmu let go)
//	SendData  n: bytes (one data frame)
//	OpenWait  an OPEN checked waits for its turn; OpenRefused: the GOAWAY came meanwhile
//	Close     n: close code (3: an ABORT)
//	Ahead     a hop's reset goes before bytes it counts (its Close 3 follows): n: the count, held: the bytes of it still to send
//	Read      n: bytes read, held: Credit.held after, grant: the window update decided (0 none)
//	Window    n: the update
//	Ping      n: 1 when its time is past goAwayAt
//	Pong      n: 1 when it replaced a pong still buffered
//	Recv      t: the frame (open, data, win, accept, close, goaway, ping, pong; ahead: a reset
//	          before bytes it counts), n: its size, update, code or (ahead) count; credit, held: after (credit -1: the session is unknown)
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
		name, ok := traceConnName(c.nc, c.dialer)
		if !ok {
			return // a test's recorded bytes: no peer, and no addresses to name the file by
		}
		path = filepath.Join(dir, name+".ndjson")
	}
	c.credit.tr = &traceConn{side: side, path: path}
	counts := 0
	if c.countsResets() {
		counts = 1
	}
	traceEv(c.credit.tr, traceEvent{ev: "Up", n: c.credit.window, credit: c.credit.peerWindow, held: counts})
}

// traceConnName names a connection's trace file, the same for its two
// sides: a net.Pipe's by tracePipeName, any other's by tracePair; false
// for a net.Conn with no addresses.
func traceConnName(nc net.Conn, dialer bool) (string, bool) {
	if name, ok := tracePipeName(nc); ok {
		return name, true
	}
	l, r := connAddrs(nc)
	if l == nil || r == nil {
		return "", false
	}
	return tracePair(l, r, dialer), true
}

var (
	tracePipeMu    sync.Mutex
	tracePipeNames = map[[2]uintptr]tracePipe{}
)

type tracePipe struct {
	name string
	nc   net.Conn // keeps the pipe's channels, the key, from being reused
}

// tracePipeName names a net.Pipe end's connection pipe-<n>, n counting
// the process's pipes: every pipe's two ends say "pipe" for both
// addresses, and one pipe-pipe file holding every pipe connection of a
// test is a trace none took (spec-traces 2026-12-06: 39 rejections). Its
// key is the pipe's two channels, the same set seen from either end: an
// end reads from the channel its peer writes to. nc may wrap the pipe
// (a test's net.Conn embedding it).
func tracePipeName(nc net.Conn) (string, bool) {
	v := reflect.ValueOf(nc)
	for v.Type() != tracePipeType {
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return "", false
			}
			v = v.Elem()
		case reflect.Struct:
			f, ok := v.Type().FieldByName("Conn") // an embedded net.Conn
			if !ok || f.Type != reflect.TypeFor[net.Conn]() {
				return "", false
			}
			v = v.FieldByIndex(f.Index)
		default:
			return "", false
		}
	}
	a, b := v.FieldByName("rdRx").Pointer(), v.FieldByName("wrTx").Pointer()
	if a > b {
		a, b = b, a
	}
	tracePipeMu.Lock()
	defer tracePipeMu.Unlock()
	p, ok := tracePipeNames[[2]uintptr{a, b}]
	if !ok {
		p = tracePipe{name: fmt.Sprintf("pipe-%d", len(tracePipeNames)+1), nc: nc}
		tracePipeNames[[2]uintptr{a, b}] = p
	}
	return p.name, true
}

var tracePipeType = func() reflect.Type {
	a, b := net.Pipe()
	_, _ = a.Close(), b.Close()
	return reflect.TypeOf(a).Elem()
}()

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
	return traceRelayPair(strings.NewReplacer(":", "_", "/", "_", "[", "", "]", "").Replace(pair))
}

// traceRelays maps the pair of a test relay's dialed connection to the
// pair of the one it relays (linkhook.TraceRelay), under traceMu: the
// listener's Conn behind a relay names its file by the dialer's pair.
var traceRelays = map[string]string{}

func init() {
	linkhook.TraceRelay = func(in, out net.Conn) {
		from := tracePair(out.RemoteAddr(), out.LocalAddr(), false)
		to := tracePair(in.LocalAddr(), in.RemoteAddr(), false)
		traceMu.Lock()
		defer traceMu.Unlock()
		traceRelays[from] = to
	}
}

// traceRelayPair is pair, or the pair a relay (several in a row) carries
// it for.
func traceRelayPair(pair string) string {
	traceMu.Lock()
	defer traceMu.Unlock()
	for n := 0; n < 8; n++ {
		to, ok := traceRelays[pair]
		if !ok {
			break
		}
		pair = to
	}
	return pair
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
