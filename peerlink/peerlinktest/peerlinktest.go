// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

// Package peerlinktest is the conformance suite of the peerlink contract:
// Run checks an implementation of peerlink.Link against every rule of the
// contract, on pairs of Links the implementation's test makes.
//
//	func TestConformance(t *testing.T) {
//		peerlinktest.Run(t, func(t *testing.T) peerlinktest.Pair {
//			// B listens; A dials B through a Proxy, which injects the faults.
//			px := peerlinktest.NewProxy(t, bListener.Addr().String())
//			...
//			return peerlinktest.Pair{A: a, B: b, AName: "a", BName: "b",
//				DeadAfter: a.DeadAfter(),
//				BlackHole: px.BlackHole, Cut: px.Cut, Throttle: px.Throttle}
//		})
//	}
//
// Every time bound the suite checks comes from the Pair (DeadAfter) or is a
// generous bound for work that must finish at all; none is
// specific to a transport.
package peerlinktest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
)

// Pair is two connected Links: A opens sessions to B.
type Pair struct {
	A, B peerlink.Link
	// Reverse: B dials A, and A opens its sessions on the connections B
	// dialled (B behind NAT, say). The suite then calls Serve on A too
	// (to accept B's connections) and runs the cases of that direction.
	// false: A dials B.
	Reverse bool
	// BName is the peer name A opens sessions to B with; AName is the name
	// B's accept is given for A.
	AName, BName string
	// DeadAfter is the implementation's dead-peer bound: once the path
	// between A and B goes silent, every session between them reads an
	// error, on both ends, within it.
	DeadAfter time.Duration
	// Faults on the path between A and B (Proxy has them all).
	// BlackHole: nothing more crosses either way, and nothing is closed.
	BlackHole func()
	// Cut: every connection between A and B is reset.
	Cut func()
	// Throttle: the path carries at most bytesPerSecond each way.
	Throttle func(bytesPerSecond int)
}

// within bounds work that must finish at all (it would hang if the
// contract were broken): sessions beside a stuck one, a drain.
const within = time.Minute

// timed are the cases whose bound is the Pair's DeadAfter: the path goes
// silent or is cut, and liveness ends the sessions.
var timed = map[string]bool{"DeadPeer": true, "Cut": true, "Reconnect": true}

// Liveness is the liveness newPair should give the running case's Links:
// link.LivenessFast for a case whose bound is DeadAfter (DeadPeer, Cut,
// Reconnect: quick), link.LivenessDefault for the others, which check
// something else (a stuck reader's neighbours, a drain) and should not end
// on a dead-peer bound a starved host cannot keep (quiclink's StuckReader
// under -race at VM load 144: its connections idle-timed out after 18 s).
func Liveness(t testing.TB) link.Liveness {
	name := t.Name()
	if i := strings.LastIndexByte(name, '/'); i >= 0 {
		name = name[i+1:]
	}
	if timed[name] {
		return link.LivenessFast
	}
	return link.LivenessDefault
}

// Run runs every case of the suite, each on a Pair of its own from newPair
// (some cases make two). The suite calls Serve on B (and on A in a Reverse
// Pair) and Drain on both (when a case ends: with a done context); newPair
// must not.
func Run(t *testing.T, newPair func(t *testing.T) Pair) {
	RunIn(t, func(t *testing.T, f func(*testing.T)) { f(t) }, newPair)
}

// RunIn is Run with each case run by in, which calls f once, with t or a
// T made from it. With testing/synctest's Test as in, each case runs in a
// bubble of its own: for a newPair whose Links are on an in-memory network,
// so the suite's waits and bounds are on the bubble's clock, not a loaded
// host's.
//
//	peerlinktest.RunIn(t, synctest.Test, newPair)
func RunIn(t *testing.T, in func(t *testing.T, f func(*testing.T)), newPair func(t *testing.T) Pair) {
	for _, c := range append(cases, chainCases...) {
		t.Run(c.name, func(t *testing.T) { in(t, func(t *testing.T) { c.run(t, newPair) }) })
	}
	t.Run("Unreachable", func(t *testing.T) { in(t, func(t *testing.T) { testUnreachable(t, newPair) }) })
}

var cases = []struct {
	name string
	run  func(*testing.T, func(*testing.T) Pair)
}{
	{"Echo", testEcho},
	{"Header", testHeader},
	{"HalfCloseOpenerFirst", testHalfCloseOpenerFirst},
	{"HalfCloseAccepterFirst", testHalfCloseAccepterFirst},
	{"Large", testLarge},
	{"Concurrent", testConcurrent},
	{"StuckReader", testStuckReader},
	{"Fairness", testFairness},
	{"DeadPeer", testDeadPeer},
	{"Cut", testCut},
	{"Reset", testReset},
	{"DrainAccepter", testDrainAccepter},
	{"DrainOpener", testDrainOpener},
	{"DrainDeadlineOpener", func(t *testing.T, newPair func(*testing.T) Pair) { testDrainDeadline(t, newPair, "opener") }},
	{"DrainDeadlineAccepter", func(t *testing.T, newPair func(*testing.T) Pair) { testDrainDeadline(t, newPair, "accepter") }},
	{"Reconnect", testReconnect},
}

// --- helpers ---

func pair(t *testing.T, newPair func(*testing.T) Pair, accept func(peer string, header []byte, s peerlink.Session)) Pair {
	t.Helper()
	p := newPair(t)
	if p.A == nil || p.B == nil || p.DeadAfter <= 0 || p.BlackHole == nil || p.Cut == nil || p.Throttle == nil {
		t.Fatal("peerlinktest: a Pair needs A, B, DeadAfter, BlackHole, Cut and Throttle")
	}
	served := make(chan error, 2)
	go func() { served <- p.B.Serve(accept) }()
	serving := 1
	if p.Reverse {
		serving++
		go func() {
			served <- p.A.Serve(func(_ string, _ []byte, s peerlink.Session) {
				t.Error("A accepted a session: in this suite only A opens")
				_ = s.Close()
			})
		}()
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = p.A.Drain(ctx)
		_ = p.B.Drain(ctx)
		for range serving {
			select {
			case err := <-served:
				if err != nil {
					t.Errorf("Serve: %v, want nil after Drain", err)
				}
			case <-time.After(within):
				t.Error("Serve did not return after Drain")
			}
		}
	})
	return p
}

// open opens a session from A to B; the test's cleanup closes it. An open
// that fails while the host stopped is asked again, five times at most: an
// implementation may bound its handshake by a few seconds.
func open(t *testing.T, p Pair, header string) peerlink.Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), within)
	defer cancel()
	var s peerlink.Session
	var err error
	for range 5 {
		longest := watchStalls(t)
		s, err = p.A.Open(ctx, p.BName, []byte(header))
		if stall := longest(); err == nil || stall < stalled {
			break
		}
	}
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func closeWrite(t *testing.T, s peerlink.Session) {
	t.Helper()
	if err := s.CloseWrite(); err != nil {
		t.Errorf("CloseWrite: %v", err)
	}
}

// echo copies what the session reads back to it, then closes it.
func echo(_ string, _ []byte, s peerlink.Session) {
	defer s.Close()
	_, _ = io.Copy(s, s)
}

// readErr reads s until it ends and returns why (nil: io.EOF).
func readErr(s net.Conn) error {
	_, err := io.Copy(io.Discard, s)
	return err
}

// cutErr checks err is how a cut session ends: an error, not io.EOF.
func cutErr(t *testing.T, who string, err error) {
	t.Helper()
	if err == nil || errors.Is(err, io.EOF) {
		t.Errorf("%s: read ended with %v, want an error that is not io.EOF", who, err)
	}
}

// exchange writes n random bytes to s and closes its write side while it
// reads the echo, and checks the echo is what was written.
func exchange(s peerlink.Session, n int64) error {
	sent := sha256.New()
	werr := make(chan error, 1)
	go func() {
		_, err := io.Copy(s, io.TeeReader(io.LimitReader(rand.Reader, n), sent))
		if err == nil {
			err = s.CloseWrite()
		}
		werr <- err
	}()
	got := sha256.New()
	m, err := io.Copy(got, s)
	if err := <-werr; err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if err != nil {
		return fmt.Errorf("read after %d bytes: %w", m, err)
	}
	if m != n || !bytes.Equal(got.Sum(nil), sent.Sum(nil)) {
		return fmt.Errorf("echo of %d bytes: %d bytes back, checksum match %v", n, m, bytes.Equal(got.Sum(nil), sent.Sum(nil)))
	}
	return nil
}

// recvWithin waits for n values on ch, each within d of start, counting
// only the time this process ran on time: when the host runs its timers
// late (a loaded machine, a busy CI runner), the bound grows by how late
// its own ticks were, as the implementation's timers (its liveness) are
// late by as much. A host on time gets d, so a late implementation still
// fails; one that never delivers fails once the host is on time again.
func recvWithin[T any](t *testing.T, ch <-chan T, n int, start time.Time, d time.Duration, what string) []T {
	t.Helper()
	var got []T
	const tick = 50 * time.Millisecond
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	var late time.Duration
	last := time.Now()
	for len(got) < n {
		select {
		case v := <-ch:
			got = append(got, v)
		case <-ticker.C:
			now := time.Now()
			late += max(now.Sub(last)-tick, 0)
			last = now
			if now.Sub(start) > d+late {
				t.Fatalf("%s: %d of %d within %v (and %v the host ran late)", what, len(got), n, d, late.Round(time.Millisecond))
			}
		}
	}
	return got
}

// deadBound is how long the suite waits for a dead peer to surface: the
// implementation's bound and half again, plus scheduling slack.
func deadBound(p Pair) time.Duration { return p.DeadAfter + p.DeadAfter/2 + 2*time.Second }

// --- cases ---

// Echo: open, send, half-close, read the echo, close; the accept sees the
// opener's name and the header.
func testEcho(t *testing.T, newPair func(*testing.T) Pair) {
	type seen struct {
		peer, header string
	}
	got := make(chan seen, 1)
	p := pair(t, newPair, func(peer string, h []byte, s peerlink.Session) {
		got <- seen{peer, string(h)}
		echo(peer, h, s)
	})
	s := open(t, p, "echo")
	if _, err := io.WriteString(s, "hello"); err != nil {
		t.Fatal(err)
	}
	closeWrite(t, s)
	b, err := io.ReadAll(s)
	if err != nil || string(b) != "hello" {
		t.Fatalf("echo: %q, %v; want \"hello\", nil", b, err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if g := <-got; g != (seen{p.AName, "echo"}) {
		t.Errorf("accept got peer %q header %q, want %q %q", g.peer, g.header, p.AName, "echo")
	}
}

// Header: empty, one zero byte and 4 KiB of random bytes arrive as sent.
func testHeader(t *testing.T, newPair func(*testing.T) Pair) {
	got := make(chan []byte, 1)
	p := pair(t, newPair, func(_ string, h []byte, s peerlink.Session) {
		got <- bytes.Clone(h)
		_ = s.Close()
	})
	big := make([]byte, 4<<10)
	_, _ = rand.Read(big)
	for _, h := range [][]byte{nil, {0}, big} {
		s := open(t, p, string(h))
		select {
		case g := <-got:
			if !bytes.Equal(g, h) {
				t.Errorf("header of %d bytes arrived as %d bytes (equal: %v)", len(h), len(g), bytes.Equal(g, h))
			}
		case <-time.After(within):
			t.Fatal("accept not called")
		}
		_ = s.Close()
	}
}

// HalfCloseOpenerFirst: the opener ends its writes, can write no more, and
// still reads what the accepter writes after reading io.EOF.
func testHalfCloseOpenerFirst(t *testing.T, newPair func(*testing.T) Pair) {
	done := make(chan error, 1)
	p := pair(t, newPair, func(_ string, _ []byte, s peerlink.Session) {
		defer s.Close()
		b, err := io.ReadAll(s)
		if err == nil && string(b) != "ping" {
			err = fmt.Errorf("read %q, want \"ping\"", b)
		}
		if err == nil {
			_, err = io.WriteString(s, "pong")
		}
		done <- err
	})
	s := open(t, p, "x")
	if _, err := io.WriteString(s, "ping"); err != nil {
		t.Fatal(err)
	}
	closeWrite(t, s)
	if _, err := s.Write([]byte("more")); err == nil {
		t.Error("Write after CloseWrite succeeded")
	}
	b, err := io.ReadAll(s)
	if err != nil || string(b) != "pong" {
		t.Errorf("read %q, %v; want \"pong\", nil", b, err)
	}
	if err := <-done; err != nil {
		t.Errorf("accepter: %v", err)
	}
}

// HalfCloseAccepterFirst: the same with the roles swapped.
func testHalfCloseAccepterFirst(t *testing.T, newPair func(*testing.T) Pair) {
	done := make(chan error, 1)
	p := pair(t, newPair, func(_ string, _ []byte, s peerlink.Session) {
		defer s.Close()
		err := func() error {
			if _, err := io.WriteString(s, "first"); err != nil {
				return err
			}
			if err := s.CloseWrite(); err != nil {
				return err
			}
			if _, err := s.Write([]byte("more")); err == nil {
				return errors.New("Write after CloseWrite succeeded")
			}
			b, err := io.ReadAll(s)
			if err == nil && string(b) != "back" {
				err = fmt.Errorf("read %q, want \"back\"", b)
			}
			return err
		}()
		done <- err
	})
	s := open(t, p, "x")
	b, err := io.ReadAll(s)
	if err != nil || string(b) != "first" {
		t.Fatalf("read %q, %v; want \"first\", nil", b, err)
	}
	if _, err := io.WriteString(s, "back"); err != nil {
		t.Fatal(err)
	}
	closeWrite(t, s)
	if err := <-done; err != nil {
		t.Errorf("accepter: %v", err)
	}
}

// Large: 16 MiB each way at once, intact: many windows (link's default is
// 1 MiB) both ways, as large as a QUIC connection's whole window. More
// proves nothing more and costs minutes on a transport that pays a wakeup
// per datagram on a loaded host.
func testLarge(t *testing.T, newPair func(*testing.T) Pair) {
	p := pair(t, newPair, echo)
	if err := exchange(open(t, p, "echo"), 16<<20); err != nil {
		t.Fatal(err)
	}
}

// Concurrent: 32 sessions echo 512 KiB each at once, each intact.
func testConcurrent(t *testing.T, newPair func(*testing.T) Pair) {
	const n = 32
	p := pair(t, newPair, echo)
	var wg sync.WaitGroup
	for i := range n {
		s := open(t, p, "echo")
		wg.Go(func() {
			if err := exchange(s, 512<<10); err != nil {
				t.Errorf("session %d: %v", i, err)
			}
		})
	}
	wg.Wait()
}

// StuckReader: a session whose reader never reads, its writer blocked,
// does not keep 8 others from moving 2 MiB each, 16 MiB in all beside the
// stuck session's window (a QUIC connection's window): they never go
// Within without moving.
func testStuckReader(t *testing.T, newPair func(*testing.T) Pair) {
	const n = 8
	release := make(chan struct{})
	p := pair(t, newPair, func(peer string, h []byte, s peerlink.Session) {
		if string(h) == "stall" {
			<-release
			_ = s.Close()
			return
		}
		echo(peer, h, s)
	})
	defer close(release)
	stuck := open(t, p, "stall")
	var wrote atomic.Int64
	go func() {
		buf := make([]byte, 32<<10)
		for {
			k, err := stuck.Write(buf)
			wrote.Add(int64(k))
			if err != nil {
				return
			}
		}
	}()
	// Wait until the stuck session's writer is blocked: nothing moved for
	// 200 ms.
	for last, deadline := int64(-1), time.Now().Add(within); wrote.Load() != last; {
		if time.Now().After(deadline) {
			t.Fatalf("the stuck session's writer never blocked (%d bytes written)", wrote.Load())
		}
		last = wrote.Load()
		time.Sleep(200 * time.Millisecond)
	}
	start := time.Now()
	var wg sync.WaitGroup
	var moved atomic.Int64 // echoed bytes the sessions beside it read
	for i := range n {
		s := counting{open(t, p, "echo"), &moved}
		wg.Go(func() {
			if err := exchange(s, 2<<20); err != nil {
				t.Errorf("session %d: %v", i, err)
			}
		})
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	// A session held up behind the stuck one hangs: nothing moves for
	// Within. A slow path (a starved host, a userspace transport paying a
	// wakeup per datagram) still moves, so the bound is on progress, not
	// on the time 16 MiB each way takes.
	for last, at := int64(-1), time.Now(); ; {
		select {
		case <-finished:
		case <-time.After(time.Second):
			if m := moved.Load(); m != last {
				last, at = m, time.Now()
			} else if time.Since(at) > within {
				t.Fatalf("%d sessions beside a stuck one moved nothing for %v (%d bytes echoed in all)", n, within, m)
			}
			continue
		}
		break
	}
	t.Logf("stuck session blocked after %d bytes; %d sessions beside it moved 2 MiB each way in %v", wrote.Load(), n, time.Since(start).Round(time.Millisecond))
}

// counting counts what a Session reads into n.
type counting struct {
	peerlink.Session
	n *atomic.Int64
}

func (c counting) Read(b []byte) (int, error) {
	k, err := c.Session.Read(b)
	c.n.Add(int64(k))
	return k, err
}

// Fairness: on a path throttled to 4 MiB/s, 8 sessions the accepter writes
// to as fast as they take each get at least a quarter of a fair share and
// none waits long for its turn.
func testFairness(t *testing.T, newPair func(*testing.T) Pair) {
	f := steadyFairness(t, newPair)
	t.Logf("%v", f)
	if err := f.verdict(); err != nil {
		t.Fatal(err)
	}
}

// fairness is what measureFairness saw in its run: the KiB each session
// read, the bytes all read, and the longest wait for a turn, as the bytes
// the path moved for the other sessions while one read nothing.
type fairness struct {
	per          []int64
	total, worst int64
	stall        time.Duration // the longest time the host ran nothing in it
}

func (f fairness) String() string {
	return fmt.Sprintf("KiB per session: %v (fair share %d); longest wait for a turn: %d KiB the others moved (%d%% of the run)", f.per, f.total/int64(len(f.per))>>10, f.worst>>10, 100*f.worst/max(f.total, 1))
}

// verdict: every session got a quarter of a fair share, and while one
// waited for its turn the others moved at most half the run. A wait is
// counted in the path's bytes, not in time: on a loaded host the whole
// process (the path, the senders, the readers) runs late, and a time
// bound (2 s, half the run at the path's rate) failed a fair scheduler
// there. A turn comes every few writes of the path (link: 5-20% of the
// run, up to 38% seen with -count 6 at GOMAXPROCS=2 under a loop of go
// build -a); a scheduler that let one of 8 sessions wait while the others
// moved 2.4 s of a 1 MiB/s path (TestTurnsKeepTheirPlace in link) waited
// ~60%. TestFairnessCatchesAWait is the mutant.
//
// A path that buffers more than the sessions' windows in front of the
// throttle (a loaded Linux host's autotuned socket buffers) holds every
// session at its credit: each then moves a grant at a time in turn, and
// one waits while the others move theirs (link: 8 x a quarter of its 1 MiB
// window, about 2 MiB, whatever the rate). At 1 MiB/s that round was half
// the run, and the verdict failed a fair Link (KiB per session [512 x 8],
// waits 43-55%, once its run was in that phase; link fbc982501,
// 5f322678d). At 2 MiB/s a round is a quarter, but under load a session
// misses a round now and then: its waits reached 4.2 MiB, 56% (2 of 16
// runs failed at GOMAXPROCS=2 beside go build -a). A
// wait is bounded by the other sessions' credit, 7 x 1 MiB: what is ahead
// of a session's bytes on the path was sent within the others' windows.
// At fairRate half the run (8 MiB) is past that bound, so on any path the
// verdict fails only a Link whose wait credit cannot explain (seen at 4
// MiB/s: 15-27%; the mutant 81-94%). TestFairnessOnADeepPath is that path
// and checks the constants keep it so. That is the bound of fixed windows:
// grown ones put more of each session on the path (spec/CreditGrow.tla
// TurnBound), and on a deep path a wait then reached 9.2 MiB, past half
// the run, so that path with growth is held to the share
// alone (TestFairnessOnADeepPathGrowing).
func (f fairness) verdict() error {
	if err := f.share(); err != nil {
		return err
	}
	if f.worst > f.total/2 {
		return fmt.Errorf("a session fell behind: %v", f)
	}
	return nil
}

// share: every session got a quarter of a fair share (verdict without the
// wait; TestFairnessOnADeepPathGrowing).
func (f fairness) share() error {
	if f.total == 0 || slices.Min(f.per) < f.total>>10/int64(4*len(f.per)) {
		return fmt.Errorf("a session fell behind: %v", f)
	}
	return nil
}

// Fairness's run: fairSessions sessions on a path of fairRate bytes/s,
// measured for fairRun after a warm-up.
const (
	fairSessions = 8
	fairRate     = 4 << 20
	fairRun      = 4 * time.Second
)

// steadyFairness is measureFairness, again (a new pair each time) as long
// as the verdict fails a run in which the host stopped, five times at most:
// a stop takes most of the run's time, and a wait that the others' credit
// explains is past half of the little that moved. A run that fails with no
// stop in it is the answer.
func steadyFairness(t *testing.T, newPair func(*testing.T) Pair) fairness {
	for try := 1; ; try++ {
		f := measureFairness(t, newPair)
		if f.verdict() == nil || f.stall < stalled || try == 5 {
			return f
		}
		t.Logf("run %d is not judged, the host stopped for %v in it: %v", try, f.stall, f)
	}
}

// stalled is a time between two looks that a busy host does not show, only
// one that stopped.
const stalled = time.Second / 2

// watchStalls returns the longest time between two looks 20 ms apart, once
// it is called.
func watchStalls(t *testing.T) (longest func() time.Duration) {
	stop, got, over := make(chan struct{}), make(chan time.Duration, 1), t.Context().Done()
	go func() {
		var most time.Duration
		for last := time.Now(); ; {
			select {
			case <-stop:
				got <- max(most, time.Since(last))
				return
			case <-over: // a run that ended early
				return
			case <-time.After(20 * time.Millisecond):
			}
			now := time.Now()
			most, last = max(most, now.Sub(last)), now
		}
	}()
	return func() time.Duration { close(stop); return <-got }
}

func measureFairness(t *testing.T, newPair func(*testing.T) Pair) fairness {
	const n, rate, warm, run = fairSessions, fairRate, 2 * time.Second, fairRun
	longest := watchStalls(t)
	var accepted atomic.Int32
	start := make(chan struct{})
	p := pair(t, newPair, func(_ string, _ []byte, s peerlink.Session) {
		defer s.Close()
		if accepted.Add(1) == n {
			close(start)
		}
		<-start
		buf := make([]byte, 32<<10)
		for {
			if _, err := s.Write(buf); err != nil {
				return
			}
		}
	})
	p.Throttle(rate)
	// all: the bytes every session read; last[i]: all after session i's
	// last read.
	var all atomic.Int64
	var moved, last [n]atomic.Int64
	for i := range n {
		s := open(t, p, "src")
		go func() {
			buf := make([]byte, 32<<10)
			for {
				k, err := s.Read(buf)
				moved[i].Add(int64(k))
				last[i].Store(all.Add(int64(k)))
				if err != nil {
					return
				}
			}
		}()
	}
	select {
	case <-start:
	case <-time.After(within):
		t.Fatal("accept not called for every session")
	}
	time.Sleep(warm)
	var base [n]int64
	for i := range n {
		base[i] = moved[i].Load()
	}
	// A wait counts from the run's start: a session's first turn comes
	// after whatever the path took before it (on a loaded host, a writer
	// late by a few ms queues behind the others' first window in the
	// kernel buffers in front of the throttle), not after a turn of the
	// path.
	runStart := all.Load()
	var worst int64
	for end := time.Now().Add(run); time.Now().Before(end); {
		time.Sleep(100 * time.Millisecond)
		now := all.Load()
		for i := range n {
			worst = max(worst, now-max(last[i].Load(), runStart))
		}
	}
	f := fairness{total: all.Load() - runStart, worst: worst, stall: longest()}
	for i := range n {
		f.per = append(f.per, (moved[i].Load()-base[i])>>10)
	}
	return f
}

// DeadPeer: once the path goes silent, every session (two idle, one whose
// opener keeps writing) reads an error on both ends within the bound.
func testDeadPeer(t *testing.T, newPair func(*testing.T) Pair) {
	type end struct {
		who string
		err error
		at  time.Time
	}
	ends := make(chan end, 6)
	var accepted sync.WaitGroup
	accepted.Add(3)
	p := pair(t, newPair, func(_ string, h []byte, s peerlink.Session) {
		defer s.Close()
		accepted.Done()
		err := readErr(s)
		ends <- end{"accepter " + string(h), err, time.Now()}
	})
	for _, h := range []string{"idle-1", "idle-2", "busy"} {
		s := open(t, p, h)
		if h == "busy" {
			go func() {
				buf := make([]byte, 32<<10)
				for {
					if _, err := s.Write(buf); err != nil {
						return
					}
				}
			}()
		}
		go func() {
			err := readErr(s)
			ends <- end{"opener " + h, err, time.Now()}
		}()
	}
	accepted.Wait()
	time.Sleep(100 * time.Millisecond) // the busy session is moving
	start := time.Now()
	p.BlackHole()
	var slowest time.Duration
	var each []string
	for _, e := range recvWithin(t, ends, 6, start, deadBound(p), "sessions ended after the path went silent") {
		cutErr(t, e.who, e.err)
		slowest = max(slowest, e.at.Sub(start))
		each = append(each, fmt.Sprintf("%s %v", e.who, e.at.Sub(start).Round(time.Millisecond)))
	}
	t.Logf("dead peer surfaced on every session within %v (stated bound %v): %v", slowest.Round(time.Millisecond), p.DeadAfter, each)
}

// Cut: a reset path ends every session, both ends, with an error.
func testCut(t *testing.T, newPair func(*testing.T) Pair) {
	errs := make(chan error, 4)
	var accepted sync.WaitGroup
	accepted.Add(2)
	p := pair(t, newPair, func(_ string, _ []byte, s peerlink.Session) {
		defer s.Close()
		accepted.Done()
		errs <- readErr(s)
	})
	for _, h := range []string{"idle", "busy"} {
		s := open(t, p, h)
		if h == "busy" {
			go func() { _, _ = io.Copy(s, rand.Reader) }()
		}
		go func() { errs <- readErr(s) }()
	}
	accepted.Wait()
	start := time.Now()
	p.Cut()
	for _, err := range recvWithin(t, errs, 4, start, deadBound(p), "sessions ended after the cut") {
		cutErr(t, "cut session", err)
	}
}

// Reset: a session reset by either side reads an error on the other.
func testReset(t *testing.T, newPair func(*testing.T) Pair) {
	errs := make(chan error, 1)
	p := pair(t, newPair, func(_ string, h []byte, s peerlink.Session) {
		defer s.Close()
		_, _ = io.WriteString(s, "x") // accepted
		if string(h) == "accepter resets" {
			_ = s.Reset()
			return
		}
		errs <- readErr(s)
	})
	s := open(t, p, "opener resets")
	if _, err := io.ReadFull(s, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	_ = s.Reset()
	cutErr(t, "accepter of a reset session", recvWithin(t, errs, 1, time.Now(), within, "reset seen")[0])

	s = open(t, p, "accepter resets")
	done := make(chan error, 1)
	go func() { done <- readErr(s) }()
	cutErr(t, "opener of a reset session", recvWithin(t, done, 1, time.Now(), within, "reset seen")[0])
}

// openRefused opens sessions from A to B until one is refused (at Open or
// at its first read), within Within; opens that still go through must
// work. It returns the refusal.
func openRefused(t *testing.T, p Pair) error {
	t.Helper()
	deadline := time.Now().Add(within)
	for {
		err := func() error {
			ctx, cancel := context.WithTimeout(context.Background(), within)
			defer cancel()
			s, err := p.A.Open(ctx, p.BName, []byte("echo"))
			if err != nil {
				return err
			}
			defer s.Close()
			return exchange(s, 1)
		}()
		if err != nil {
			return err
		}
		if time.Now().After(deadline) {
			t.Fatalf("Opens still accepted %v after Drain began", within)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// half sends 1 MiB on s and reads its echo, to show s works.
func half(t *testing.T, s peerlink.Session) {
	t.Helper()
	buf := make([]byte, 1<<20)
	_, _ = rand.Read(buf)
	go func() { _, _ = s.Write(buf) }()
	got := make([]byte, len(buf))
	if _, err := io.ReadFull(s, got); err != nil || !bytes.Equal(got, buf) {
		t.Fatalf("echo before the drain: %v (intact: %v)", err, bytes.Equal(got, buf))
	}
}

// drain runs l.Drain in the background; the channel gets its result.
func drain(l peerlink.Link, d time.Duration) <-chan error {
	done := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), d)
		defer cancel()
		done <- l.Drain(ctx)
	}()
	return done
}

// DrainAccepter: B drains while A's session runs; A's new opens are
// refused, the session finishes intact, then Drain returns nil.
func testDrainAccepter(t *testing.T, newPair func(*testing.T) Pair) {
	p := pair(t, newPair, echo)
	s := open(t, p, "echo")
	half(t, s)
	drained := drain(p.B, within)
	t.Logf("open toward a draining peer: %v", openRefused(t, p))
	select {
	case err := <-drained:
		t.Fatalf("Drain returned %v while a session was open", err)
	default:
	}
	if err := exchange(s, 1<<20); err != nil {
		t.Fatalf("the open session across the drain: %v", err)
	}
	_ = s.Close()
	if err := recvWithin(t, drained, 1, time.Now(), within, "Drain returned")[0]; err != nil {
		t.Errorf("Drain: %v, want nil", err)
	}
}

// DrainOpener: A drains while its session runs; its new opens fail with
// ErrDraining, the session finishes intact, then Drain returns nil.
func testDrainOpener(t *testing.T, newPair func(*testing.T) Pair) {
	p := pair(t, newPair, echo)
	s := open(t, p, "echo")
	half(t, s)
	drained := drain(p.A, within)
	if err := openRefused(t, p); !errors.Is(err, peerlink.ErrDraining) {
		t.Errorf("Open on a draining Link: %v, want ErrDraining", err)
	}
	if err := exchange(s, 1<<20); err != nil {
		t.Fatalf("the open session across the drain: %v", err)
	}
	_ = s.Close()
	if err := recvWithin(t, drained, 1, time.Now(), within, "Drain returned")[0]; err != nil {
		t.Errorf("Drain: %v, want nil", err)
	}
	if _, err := p.A.Open(context.Background(), p.BName, nil); !errors.Is(err, peerlink.ErrDraining) {
		t.Errorf("Open after Drain: %v, want ErrDraining", err)
	}
}

// DrainDeadline: a Drain (of either end) whose context ends with a session
// still open cuts it: both ends read an error, Drain returns ctx's error.
func testDrainDeadline(t *testing.T, newPair func(*testing.T) Pair, side string) {
	errs := make(chan error, 2)
	accepted := make(chan struct{})
	p := pair(t, newPair, func(_ string, _ []byte, s peerlink.Session) {
		defer s.Close()
		close(accepted)
		errs <- readErr(s)
	})
	s := open(t, p, "x")
	go func() { errs <- readErr(s) }()
	<-accepted
	l := p.A
	if side == "accepter" {
		l = p.B
	}
	start := time.Now()
	err := recvWithin(t, drain(l, 300*time.Millisecond), 1, start, within, "Drain returned")[0]
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Drain: %v, want context.DeadlineExceeded", err)
	}
	for _, err := range recvWithin(t, errs, 2, start, within, "sessions cut by the drain") {
		cutErr(t, "session cut by a drain", err)
	}
}

// Reconnect: after a cut, opens work again within the dead-peer bound
// (the opener retrying the ones that fail; in a Reverse Pair once B dialled
// again), counting only the time this process ran on time (recvWithin): a
// starved process judges a peer dead that much later (link's
// spec/README.md "Starvation").
func testReconnect(t *testing.T, newPair func(*testing.T) Pair) {
	p := pair(t, newPair, echo)
	if err := exchange(open(t, p, "echo"), 1); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var last atomic.Pointer[error]
	t.Cleanup(func() {
		cancel()
		if e := last.Load(); t.Failed() && e != nil {
			t.Logf("the last open's error: %v", *e)
		}
	})
	start := time.Now()
	p.Cut()
	worked := make(chan time.Duration, 1)
	go func() {
		for ctx.Err() == nil {
			err := func() error {
				s, err := p.A.Open(ctx, p.BName, []byte("echo"))
				if err != nil {
					return err
				}
				defer s.Close()
				return exchange(s, 1<<10)
			}()
			if err == nil {
				worked <- time.Since(start)
				return
			}
			last.Store(&err)
			time.Sleep(20 * time.Millisecond)
		}
	}()
	d := recvWithin(t, worked, 1, start, deadBound(p), "an open after the cut")[0]
	t.Logf("opens worked again %v after the cut", d.Round(time.Millisecond))
}

// Unreachable (Reverse Pairs): Open toward a peer with no connection up
// waits until its ctx ends, then fails with ErrPeerUnreachable and ctx's
// error.
func testUnreachable(t *testing.T, newPair func(*testing.T) Pair) {
	p := pair(t, newPair, echo)
	if !p.Reverse {
		t.Skip("a Reverse Pair's case: A dials the peers it opens to")
	}
	const wait = 300 * time.Millisecond
	start := time.Now() // before the ctx: its deadline is at least wait after start
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	s, err := p.A.Open(ctx, "no such peer", nil)
	if err == nil {
		_ = s.Close()
		t.Fatal("Open toward a peer with no connection succeeded")
	}
	if !errors.Is(err, peerlink.ErrPeerUnreachable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Open: %v, want ErrPeerUnreachable and context.DeadlineExceeded", err)
	}
	if ctx.Err() == nil {
		t.Errorf("Open returned after %v, before its ctx ended (%v)", time.Since(start), wait)
	}
}
