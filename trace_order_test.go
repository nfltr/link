// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// traceLines reads a trace file: each line's side and event, with the
// frame's type for a Recv.
func traceLines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path) // #nosec G304 -- the test's temp file
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck
	var out []string
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var e struct{ Side, Ev, Sid, T string }
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e.Side+" "+e.Ev+" "+e.T+" "+e.Sid)
	}
	return out
}

func traceIndex(lines []string, want string) int {
	for i, l := range lines {
		if l == want {
			return i
		}
	}
	return -1
}

// An OPEN buffered before this side read the peer's GOAWAY is logged
// before that GOAWAY's Recv: sendOpen checks the GOAWAY, buffers the OPEN
// and logs it under wmu, and the receive loop marks the GOAWAY and logs
// it under wmu too. The receive loop logged it without wmu before, so a
// GOAWAY read between an Open's buffering and its line came first in the
// trace: an Open after the GOAWAY, which spec/Trace.tla rejects (make
// sim-traces, 8 of 40 seeds).
// serial: sets the environment
func TestTraceOpenBeforePeersGoAway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.ndjson")
	t.Setenv("LINKTRACE_FILE", path)
	dm, lm := v2muxPair(t, nil, v2cfg, v2cfg)
	entered := make(chan struct{})
	var once sync.Once
	hold := func(side string, e traceEvent) {
		if side != "d" || e.ev != "Open" {
			return
		}
		once.Do(func() {
			close(entered)
			// The peer's GOAWAY arrives meanwhile: wait for its Recv line.
			for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
				if traceIndex(traceLines(t, path), "d Recv goaway ") >= 0 {
					return
				}
			}
		})
	}
	traceHold.Store(&hold)
	t.Cleanup(func() { traceHold.Store(nil) })
	opened := make(chan *Session, 1)
	go func() {
		s, err := dm.Open(context.Background(), []byte("a"))
		if err != nil {
			t.Error(err)
		}
		opened <- s
	}()
	<-entered
	if err := lm.Conn().goAway(0, GoAwayDrain, ""); err != nil {
		t.Fatal(err)
	}
	s := <-opened
	if s == nil {
		t.Fatal("Open failed")
	}
	sid := hex.EncodeToString([]byte(s.id))
	waitUntil(t, func() bool { return traceIndex(traceLines(t, path), "d Recv goaway ") >= 0 })
	lines := traceLines(t, path)
	if o, g := traceIndex(lines, "d Open  "+sid), traceIndex(lines, "d Recv goaway "); o > g {
		t.Fatalf("the Open buffered before the GOAWAY was read is logged after it (lines %d, %d):\n%v", o+1, g+1, lines)
	}
}

// failWrites is a connection whose writes fail once fail is set.
type failWrites struct {
	net.Conn
	mu   sync.Mutex
	fail bool
}

func (f *failWrites) Write(b []byte) (int, error) {
	f.mu.Lock()
	fail := f.fail
	f.mu.Unlock()
	if fail {
		return 0, errors.New("write failed")
	}
	return f.Conn.Write(b)
}

// An accepter's answer taken while the connection's writes already
// failed is logged (Accept): the answer is marked (Credit.answering), the
// frame fails as every later one does, as a frame buffered and then lost
// at the connection's close. Nothing was logged before, so the session's
// next Write logged an Acquire, and its Close a Forget, before any
// Accept: steps spec/Trace.tla rejects for a session not answered (make
// sim-traces).
// serial: sets the environment
func TestTraceAnswerOnFailedWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.ndjson")
	t.Setenv("LINKTRACE_FILE", path)
	a, b := tcpPair(t)
	fb := &failWrites{Conn: b}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cc := make(chan *Conn, 1)
	go func() {
		c, err := Client(ctx, a, v2cfg)
		if err != nil {
			t.Error(err)
		}
		cc <- c
	}()
	sc, _, err := Server(ctx, fb, v2cfg)
	if err != nil {
		t.Fatal(err)
	}
	dm, lm := NewMux(<-cc), NewMux(sc)
	t.Cleanup(func() { _ = dm.Close(); _ = lm.Close() })
	accepted := make(chan *Session, 2)
	go func() { _ = dm.Serve(nil) }()
	go func() { _ = lm.Serve(func(_ []byte, s *Session) { accepted <- s; <-s.done }) }()
	for range 2 {
		if _, err := dm.Open(ctx, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	s1, s2 := <-accepted, <-accepted
	fb.mu.Lock()
	fb.fail = true
	fb.mu.Unlock()
	_, _ = s1.Write([]byte("a")) // its write fails: every later frame fails
	_, _ = s2.Write([]byte("b")) // its answer is taken, its frame fails
	_ = s2.Close()
	sid := hex.EncodeToString([]byte(s2.id))
	lines := traceLines(t, path)
	acc, acq, fgt := -1, -1, -1
	for i, l := range lines {
		switch l {
		case "l Accept  " + sid:
			acc = i
		case "l Acquire  " + sid:
			acq = i
		case "l Forget  " + sid:
			fgt = i
		}
	}
	if acc < 0 || acq < acc || fgt < acc {
		t.Fatalf("session %s: Accept at line %d, Acquire at %d, Forget at %d: no step before the answer's\n%v", sid, acc+1, acq+1, fgt+1, lines)
	}
}

// A refusal's ABORT read for a session already gone here is logged
// (Recv, close 4) though the receive loop drops it: the frame left the
// wire. Before, it was dropped unlogged, and the trace's next frame from
// the peer was read with that ABORT still ahead of it in spec/Trace.tla's
// queue: TestChainMiddleHopFaultsMixed's "second ABORT after the cut"
// rejection (C18 k), whose drain cut aborted a session its peer had opened
// and then refused it.
// serial: sets the environment
func TestTraceRecvOfARefusalOfAGoneSession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trace.ndjson")
	t.Setenv("LINKTRACE_FILE", path)
	got := make(chan *Session, 1)
	dm, lm := v2muxPair(t, func(_ []byte, s *Session) { got <- s; <-s.Done() }, v2cfg, v2cfg)
	s, err := openV2(dm, "x")
	if err != nil {
		t.Fatal(err)
	}
	ls := <-got
	sid := hex.EncodeToString([]byte(s.id))
	_ = s.Reset()
	<-ls.Done() // the reset read there: the session is gone on both sides
	lm.refuse(ls.id, &Abort{Refused: true, Code: CodeApp, Msg: "late"})
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if traceIndex(traceLines(t, path), "d Recv close "+sid) >= 0 {
			return
		}
	}
	t.Fatalf("the refusal's ABORT read with no Recv line: %q", traceLines(t, path))
}
