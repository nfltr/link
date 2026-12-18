// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"
)

// mutantWait is how long a test here waits for what should come at once.
const mutantWait = 5 * time.Second

// readTail has p write data and s Read k bytes of it: s keeps the rest
// as its unread tail (s.rest, in the slice s.cur).
func readTail(t *testing.T, s, p *Session, data []byte, k int) {
	t.Helper()
	if _, err := p.Write(data); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, k)
	if _, err := io.ReadFull(s, b); err != nil || !bytes.Equal(b, data[:k]) {
		t.Fatalf("Read: %q, %v", b, err)
	}
}

// TraceSessionRead.tla:Copy — a Read that leaves one byte of its slice
// unread keeps the slice (s.cur) until that byte is read: released early,
// the pool would hand the buffer under the tail to the next frame.
func TestReadCopyKeepsTheSliceUnderAOneByteTail(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	data := bytes.Repeat([]byte("x"), 8000)
	readTail(t, s, p, data, len(data)-1)
	s.rmu.Lock()
	rest, cur := len(s.rest), s.cur
	s.rmu.Unlock()
	if rest != 1 || cur == nil {
		t.Fatalf("TraceSessionRead.tla:Copy: a tail of %d byte(s) with its slice released (cur nil: %v)", rest, cur == nil)
	}
	b := make([]byte, 1)
	if _, err := io.ReadFull(s, b); err != nil {
		t.Fatal(err)
	}
	s.rmu.Lock()
	cur = s.cur
	s.rmu.Unlock()
	if cur != nil {
		t.Fatal("TraceSessionRead.tla:Copy: the slice kept once its last byte was read")
	}
}

// TraceSessionRead.tla:WWrite — WriteTo's total counts the tail a Read
// left as well as what it popped.
func TestReadWriteToCountsTheTail(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	readTail(t, s, p, []byte("abcdefghij"), 3)
	_ = p.CloseWrite()
	var got bytes.Buffer
	n, err := s.WriteTo(&got)
	if err != nil || n != 7 || got.String() != "defghij" {
		t.Fatalf("TraceSessionRead.tla:WWrite: WriteTo (%d, %v) wrote %q; want (7, nil) and %q", n, err, got.String(), "defghij")
	}
}

// TraceSessionRead.tla:WRel — WriteTo releases the tail's slice to its
// pool once written. GOMAXPROCS 1 and no GC: the pool hands back what was
// put in it.
// serial: sets GOMAXPROCS
func TestReadWriteToReleasesTheTail(t *testing.T) {
	if raceEnabled {
		t.Skip("sync.Pool drops items at random under -race")
	}
	s, p := openPair(t, v2cfg, v2cfg)
	readTail(t, s, p, bytes.Repeat([]byte("y"), 8000), 10)
	s.rmu.Lock()
	cur := s.cur
	s.rmu.Unlock()
	if cap(cur) != MaxChunk {
		t.Fatalf("the tail's slice has cap %d; want a pooled one (%d)", cap(cur), MaxChunk)
	}
	tail := unsafe.SliceData(cur)
	cur = nil
	_ = p.CloseWrite()
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	if n, err := s.WriteTo(io.Discard); err != nil || n != 7990 {
		t.Fatalf("WriteTo: (%d, %v)", n, err)
	}
	var got []*[MaxChunk]byte
	found := false
	for range 64 {
		b := dataBufs.Get().(*[MaxChunk]byte)
		got = append(got, b)
		if &b[0] == tail {
			found = true
			break
		}
	}
	for _, b := range got {
		dataBufs.Put(b)
	}
	if !found {
		t.Fatal("TraceSessionRead.tla:WRel: the tail's slice never went back to its pool")
	}
}

// TraceSessionRead.tla:WEnd — WriteTo lets its copy claim go as it
// returns: a Pump after it takes the session (not errCopied).
func TestReadWriteToEndFreesTheClaim(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	if _, err := p.Write([]byte("ab")); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if _, err := s.WriteTo(failWriter{boom}); !errors.Is(err, boom) {
		t.Fatalf("WriteTo: %v; want boom", err)
	}
	if c := s.copiers.Load(); c != 0 {
		t.Fatalf("TraceSessionRead.tla:WEnd: %d copy claim(s) held after WriteTo returned", c)
	}
	done := make(chan pumpResult, 1)
	s.startPump(io.Discard, func(n int64, err error) { done <- pumpResult{n, err} })
	_ = p.CloseWrite()
	select {
	case r := <-done:
		if errors.Is(r.err, errCopied) {
			t.Fatal("TraceSessionRead.tla:WEnd: Pump after a WriteTo returned refused (errCopied)")
		}
	case <-time.After(mutantWait):
		t.Fatal("TraceSessionRead.tla:WEnd: Pump after a WriteTo never ended")
	}
}

// TraceSessionRead.tla:Fire — a read deadline that passes ends a pending
// Read with os.ErrDeadlineExceeded.
func TestReadDeadlineFireEndsARead(t *testing.T) {
	s, _ := openPair(t, v2cfg, v2cfg)
	_ = s.SetReadDeadline(time.Now().Add(10 * time.Millisecond))
	errc := make(chan error, 1)
	go func() { _, err := s.Read(make([]byte, 1)); errc <- err }()
	select {
	case err := <-errc:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("TraceSessionRead.tla:Fire: Read: %v; want os.ErrDeadlineExceeded", err)
		}
	case <-time.After(mutantWait):
		_ = s.SetReadDeadline(time.Now()) // let the Read go
		t.Fatal("TraceSessionRead.tla:Fire: the deadline passed and the Read still waits")
	}
}

// chanWriter hands each write to a channel.
type chanWriter chan string

func (w chanWriter) Write(b []byte) (int, error) { w <- string(b); return len(b), nil }

// TraceSessionRead.tla:Pump — Pump starts its goroutine on bytes already
// queued: they go to its writer with nothing more arriving.
func TestReadPumpDrainsWhatIsQueued(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	if _, err := p.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return s.q.Ready() })
	w := make(chanWriter, 4)
	s.startPump(w, func(int64, error) {})
	select {
	case got := <-w:
		if got != "abc" {
			t.Fatalf("pumped %q; want %q", got, "abc")
		}
	case <-time.After(mutantWait):
		_ = p.Close()
		t.Fatal("TraceSessionRead.tla:Pump: the bytes queued before Pump never went to its writer")
	}
	_ = p.Close()
}

// TraceSessionRead.tla:WRefuse — a WriteTo once Pump took the session
// returns errPumped at once.
func TestReadWriteToRefusedBesidePump(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	s.startPump(io.Discard, func(int64, error) {})
	res := make(chan pumpResult, 1)
	go func() { n, err := s.WriteTo(io.Discard); res <- pumpResult{n, err} }()
	select {
	case r := <-res:
		if r.n != 0 || !errors.Is(r.err, errPumped) {
			t.Fatalf("TraceSessionRead.tla:WRefuse: WriteTo beside Pump: (%d, %v); want (0, errPumped)", r.n, r.err)
		}
	case <-time.After(mutantWait):
		_ = p.Close()
		t.Fatal("TraceSessionRead.tla:WRefuse: WriteTo beside Pump ran instead of being refused")
	}
}

// peerDial is a Pool's Dial to an in-process peer that keeps the sessions
// opened to it; quit: the peer closes the connection once its handshake
// is done.
func peerDial(quit bool) (net.Conn, error) {
	a, b := net.Pipe()
	go func() {
		c, _, err := Server(context.Background(), b, v2cfg)
		if err != nil || quit {
			_ = b.Close()
			return
		}
		_ = NewMux(c).Serve(func(_ []byte, s *Session) {
			go func() { _, _ = io.Copy(io.Discard, s); _ = s.Close() }()
		})
	}()
	return a, nil
}

// TracePool.tla:Pick — Open places a session on the connection with the
// fewest sessions.
func TestPoolPickTakesTheLeastLoaded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := mustPool(t, PoolConfig{Link: v2cfg, Min: 2, Max: 2, Dial: func(context.Context) (net.Conn, error) { return peerDial(false) }})
		defer p.Close() //nolint:errcheck
		synctest.Wait()
		if st := p.Stats(); st.Conns != 2 {
			t.Fatalf("%d connections; want Min (2)", st.Conns)
		}
		a, err := p.Open(context.Background(), []byte("a"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := p.Open(context.Background(), []byte("b"))
		if err != nil {
			t.Fatal(err)
		}
		if a.m == b.m {
			t.Fatal("TracePool.tla:Pick: the second session went on the loaded connection beside an idle one")
		}
		_, _ = a.Close(), b.Close()
	})
}

// TracePool.tla:Start — an Open whose picked connection went away before
// its OPEN (ErrGoAway) picks again: here it dials a connection that takes
// the session.
func TestPoolOpenRepicksPastGoAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var victim atomic.Pointer[Mux]
		p := mustPool(t, PoolConfig{
			Link: v2cfg, Max: 2,
			Dial: func(context.Context) (net.Conn, error) { return peerDial(false) },
			Grow: func(PoolStats) bool { // under pick: the picked one leaves after it
				if m := victim.Load(); m != nil {
					m.c.goingAway.Store(true)
				}
				return false
			},
		})
		defer p.Close() //nolint:errcheck
		a, err := p.Open(context.Background(), []byte("a"))
		if err != nil {
			t.Fatal(err)
		}
		victim.Store(a.m)
		b, err := p.Open(context.Background(), []byte("b"))
		if err != nil {
			t.Fatalf("TracePool.tla:Start: Open whose connection went away after pick: %v; want a session on another", err)
		}
		if b.m == a.m {
			t.Fatal("TracePool.tla:Start: the session went on the connection going away")
		}
		_, _ = a.Close(), b.Close()
	})
}

// TracePool.tla:Down — a connection that ends unused within its liveness
// interval counts as refused: maintain waits Backoff before it redials.
func TestPoolDownCountsAQuickEndRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dials atomic.Int32
		p := mustPool(t, PoolConfig{
			Link: v2cfg, Min: 1, Max: 1,
			Dial:    func(context.Context) (net.Conn, error) { return peerDial(dials.Add(1) == 1) },
			Backoff: func(int) time.Duration { return time.Minute },
		})
		defer p.Close() //nolint:errcheck
		synctest.Wait()
		if n := dials.Load(); n != 1 {
			t.Fatalf("TracePool.tla:Down: %d dials at once after the first connection ended unused; want 1 (a Backoff first)", n)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if n, st := dials.Load(), p.Stats(); n != 2 || st.Conns != 1 {
			t.Fatalf("%d dials, %d connections after the Backoff; want 2 and 1", n, st.Conns)
		}
	})
}

// TracePool.tla:MaintainWait — at Min (below Max), maintain waits for a
// change: it does not spin. Real time: a spinning goroutine never lets a
// synctest bubble wait.
func TestPoolMaintainWaitsAtMin(t *testing.T) {
	p := mustPool(t, PoolConfig{Link: v2cfg, Min: 1, Max: 2, Dial: func(context.Context) (net.Conn, error) { return peerDial(false) }})
	defer p.Close() //nolint:errcheck
	buf := make([]byte, 1<<20)
	for deadline := time.Now().Add(mutantWait); ; time.Sleep(5 * time.Millisecond) {
		if p.Stats().Conns == 1 {
			stack := string(buf[:runtime.Stack(buf, true)])
			for g := range strings.SplitSeq(stack, "\n\n") {
				if strings.Contains(g, ").maintain(") && strings.Contains(g, "[select") {
					return
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("TracePool.tla:MaintainWait: maintain at Min never waits (it spins)")
		}
	}
}

// TracePool.tla:MaintainDial — maintain, back from its Backoff, counts an
// Open's dial in flight toward Min: it dials none beside it.
func TestPoolMaintainDialCountsAnOpensDial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		gate := make(chan struct{})
		var dials atomic.Int32
		p := mustPool(t, PoolConfig{
			Link: v2cfg, Min: 1, Max: 2,
			Dial: func(context.Context) (net.Conn, error) {
				n := dials.Add(1)
				if n == 2 { // the Open's
					<-gate
				}
				return peerDial(n == 1) // the first ends at once: maintain backs off
			},
			Backoff: func(int) time.Duration { return time.Minute },
		})
		defer p.Close() //nolint:errcheck
		synctest.Wait() // maintain in its Backoff
		opened := make(chan error, 1)
		go func() {
			s, err := p.Open(context.Background(), []byte("x"))
			if err == nil {
				_ = s.Close()
			}
			opened <- err
		}()
		synctest.Wait() // the Open's dial in flight
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		n := dials.Load()
		close(gate)
		if err := <-opened; err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Fatalf("TracePool.tla:MaintainDial: %d dials; want 2 (maintain's first, the Open's): maintain dialled beside the Open's", n)
		}
	})
}

// TracePool.tla:GoAway — the Pool's GOAWAY on a connection wakes
// maintain: the connection no longer counts toward Min, and maintain
// dials its replacement at once, while its session runs on.
func TestPoolGoAwayWakesMaintain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dials atomic.Int32
		p := mustPool(t, PoolConfig{Link: v2cfg, Min: 1, Max: 1, Dial: func(context.Context) (net.Conn, error) {
			dials.Add(1)
			return peerDial(false)
		}})
		defer p.Close() //nolint:errcheck
		synctest.Wait()
		s, err := p.Open(context.Background(), []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		untracePool(p) // goAway called alone: only Drain sends the Pool's GOAWAY
		p.goAway([]*Mux{s.m}, time.Now().Add(time.Hour))
		synctest.Wait()
		if n, st := dials.Load(), p.Stats(); n != 2 || st.Conns != 1 {
			t.Fatalf("TracePool.tla:GoAway: %d dials, %d connections after the GOAWAY; want 2 and 1 (Min's replacement)", n, st.Conns)
		}
		_ = s.Close()
	})
}

// TracePool.tla:OpenErr — with Backoff set, an Open whose dial failed
// waits Backoff and dials again instead of failing.
func TestPoolOpenRetriesAfterBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var dials atomic.Int32
		p := mustPool(t, PoolConfig{
			Link: v2cfg, Max: 1,
			Dial: func(context.Context) (net.Conn, error) {
				if dials.Add(1) == 1 {
					return nil, errDialRefused
				}
				return peerDial(false)
			},
			Backoff: func(int) time.Duration { return time.Second },
		})
		defer p.Close() //nolint:errcheck
		s, err := p.Open(context.Background(), []byte("x"))
		if err != nil {
			t.Fatalf("TracePool.tla:OpenErr: Open with Backoff set: %v; want a session after a redial", err)
		}
		if n := dials.Load(); n != 2 {
			t.Fatalf("%d dials; want 2", n)
		}
		_ = s.Close()
	})
}
