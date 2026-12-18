// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestTraceFileNamesTheConnection: both sides of one connection write one
// file, and two connections from one local port (Linux reuses an ephemeral
// port towards another destination) write two: one file holding two
// connections' steps is a trace no single connection took (the nightly
// spec-traces rejection of 2026-11-17, a keepAlive Fire with another
// connection's state).
func TestTraceFileNamesTheConnection(t *testing.T) {
	t.Parallel()

	a := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 57564}
	l1 := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40001}
	l2 := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40002}
	if d, l := tracePair(a, l1, true), tracePair(l1, a, false); d != l {
		t.Fatalf("one connection's sides name %q and %q", d, l)
	}
	if one, two := tracePair(a, l1, true), tracePair(a, l2, true); one == two {
		t.Fatalf("two connections from %v both name %q", a, one)
	}
}

// TestTraceFileNamesEachPipe: a net.Pipe's two ends, one of them wrapped
// by a test's net.Conn, write one file, and two pipes write two; before,
// every pipe's ends named the file by the addresses "pipe" and "pipe",
// one pipe-pipe file held every pipe connection of a test, and
// spec-traces rejected it (ExampleForward, the Pool's tests).
// serial: sets the environment
func TestTraceFileNamesEachPipe(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE", dir)
	t.Setenv("LINKTRACE_FILE", "")
	path := func(nc net.Conn, dialer bool) string {
		c := &Conn{nc: nc, dialer: dialer, credit: &Credit{}}
		traceUp(c)
		if c.credit.tr == nil {
			t.Fatalf("%T not traced", nc)
		}
		return c.credit.tr.path
	}
	a1, b1 := net.Pipe()
	a2, b2 := net.Pipe()
	defer func() { _, _, _, _ = a1.Close(), b1.Close(), a2.Close(), b2.Close() }()
	d1, l1 := path(a1, true), path(bufConn{Conn: b1}, false)
	d2, l2 := path(a2, true), path(b2, false)
	if d1 != l1 || d2 != l2 {
		t.Fatalf("one pipe's ends name %q and %q, %q and %q", d1, l1, d2, l2)
	}
	if d1 == d2 {
		t.Fatalf("two pipes both name %q", d1)
	}
}

// TestTraceFileThroughARelay: a test's relay (partition, peerlinktest's
// Proxy) puts two TCP connections between the dialer's Conn and the
// listener's; both sides write the dialer's pair's file (TraceRelay).
// Before, each side wrote a file of its own, half a trace, which
// Trace.tla rejects (TestDeadPeerWorstCaseIdle, peerlink's
// TestConformance).
// serial: sets the environment
func TestTraceFileThroughARelay(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE", dir)
	t.Setenv("LINKTRACE_GROW", dir)
	c, s, _ := livePair(t, LivenessFast, nil, nil)
	if c.credit.tr.path != s.credit.tr.path {
		t.Fatalf("the two sides behind a relay write %q and %q", c.credit.tr.path, s.credit.tr.path)
	}
	if c.credit.gt.send != s.credit.gt.recv || c.credit.gt.recv != s.credit.gt.send {
		t.Fatalf("the grow traces behind a relay: %+v and %+v", c.credit.gt, s.credit.gt)
	}
}

// TestTraceUpWithoutAddresses: a connection over a net.Conn with no
// addresses (a test's recorded bytes) is not traced in LINKTRACE's
// or LINKTRACE_GROW directory, whose file names are the two addresses;
// before, traceUp and traceGrowUp panicked on the nil address.
// serial: sets the environment
func TestTraceUpWithoutAddresses(t *testing.T) {
	t.Setenv("LINKTRACE", t.TempDir())
	t.Setenv("LINKTRACE_GROW", t.TempDir())
	c := &Conn{nc: bufConn{}, dialer: true, credit: &Credit{}}
	traceUp(c)
	traceGrowUp(c)
	if c.credit.tr != nil || c.credit.gt.recv != "" {
		t.Fatal("a connection with no addresses is traced")
	}
}

// TestTraceKeepsFewFilesOpen: a test with more sessions than the process
// may open files (TestPoolMaxHoldsUnderConcurrentOpens: a read trace per
// session) is traced whole; before, the recorder kept every trace file
// open and failed with too many open files.
// serial: sets the package variable traceFiles
func TestTraceKeepsFewFilesOpen(t *testing.T) {
	dir := t.TempDir()
	for i := range 3 * traceMaxOpen {
		traceWrite(filepath.Join(dir, strconv.Itoa(i%(2*traceMaxOpen))), map[string]any{"i": i})
	}
	traceMu.Lock()
	open := len(traceFiles)
	traceMu.Unlock()
	if open > traceMaxOpen {
		t.Fatalf("%d trace files open, want at most %d", open, traceMaxOpen)
	}
	b, err := os.ReadFile(filepath.Join(dir, "0"))
	if err != nil || string(b) != "{\"i\":0}\n{\"i\":"+strconv.Itoa(2*traceMaxOpen)+"}\n" {
		t.Fatalf("file 0 holds %q, %v: a line lost or out of order", b, err)
	}
}

// TestTraceLiveLoggedByUp: a connection's first keepAlive line (Live) is
// in its .live file once Client and Server return. Before, keepAlive's
// goroutine wrote it whenever it first ran: once after the test had
// closed both Conns and removed its LINKTRACE directory, and the
// recorder's open panicked (make ci, TestTraceFileThroughARelay).
// serial: sets the environment
func TestTraceLiveLoggedByUp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE", dir)
	c, s, _ := livePair(t, LivenessFast, nil, nil)
	for _, x := range []*Conn{c, s} {
		b, err := os.ReadFile(x.credit.tr.path + ".live")
		if err != nil || !strings.Contains(string(b), `"ev":"Live","held":-1,"look":0,"n":1500000,"side":"`+x.credit.tr.side+`"`) {
			t.Fatalf("side %s: no Live line once up returned: %q, %v", x.credit.tr.side, b, err)
		}
	}
}
