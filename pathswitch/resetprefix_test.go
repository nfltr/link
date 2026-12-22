// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"errors"
	"fmt"
	"io"
	"testing"
	"testing/synctest"
)

// A session's reset is counted (spec/DirectPath.tla ResetCounted, link's
// counted reset, WIRE.md section 5): the peer reads every byte written
// before Abort, then ErrReset, never io.EOF, on any path and across a
// switch.

// readReset reads c to its end: every byte of want, then ErrReset.
func readReset(t *testing.T, side string, c *Conn, want []byte) {
	t.Helper()
	got, err := io.ReadAll(c)
	if !errors.Is(err, ErrReset) {
		t.Fatalf("%s read %d bytes, then %v; want %d bytes, then ErrReset", side, len(got), err, len(want))
	}
	checkBytes(t, side, got, want, nil)
}

// ResetCounted on the direct path: the client's writer waits on its
// stream (a full transport) with most of the bytes not yet sent when the
// application resets; the server still reads every one, then the reset
// (pathswitch before: the bytes not sent were dropped).
func TestResetDeliversThePrefixDirect(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, tracedSize(1<<20), true)
		h.directUp()
		h.move("direct")
		synctest.Wait()
		st := h.cur()
		st.cl.w.set(func(p *pipe) { p.held = true })
		data := payload(tracedSize(600<<10), 21)
		if _, err := h.c.Write(data); err != nil {
			t.Fatal(err)
		}
		synctest.Wait() // the writer waits in its first batch's Write
		h.c.Abort()
		st.cl.w.set(func(p *pipe) { p.held = false })
		readReset(t, "server", h.s, data)
		waitDone(t, h.c)
	})
}

// ResetCounted racing a switch: the aborter's bytes are in flight on a
// path that dies after the reset; the session moves (relayed to direct,
// direct to relayed) and the aborter resends them on the new stream from
// its peer's count, then the reset. Either end aborts.
func TestResetDeliversThePrefixAcrossASwitch(t *testing.T) {
	t.Parallel()

	for _, from := range []string{"relay", "direct"} {
		for _, aborter := range []string{"client", "server"} {
			t.Run(fmt.Sprintf("%s-%s", aborter, from), func(t *testing.T) {
				t.Parallel()
				synctest.Test(t, func(t *testing.T) {
					h := newHarness(t, tracedSize(1<<20), true)
					to := "direct"
					if from == "direct" {
						h.directUp()
						h.move("direct")
						synctest.Wait()
						to = "relay"
					}
					w, r := h.c, h.s
					if aborter == "server" {
						w, r = h.s, h.c
					}
					data, sent := payload(tracedSize(300<<10), 22), tracedSize(100<<10)
					if _, err := w.Write(data[:sent]); err != nil {
						t.Fatal(err)
					}
					if _, err := io.ReadFull(r, make([]byte, sent)); err != nil {
						t.Fatal(err)
					}
					h.stall(from) // the rest is in flight when the path dies
					if _, err := w.Write(data[sent:]); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					w.Abort()
					synctest.Wait()
					if to == "direct" {
						h.directUp()
					}
					h.die(from) // the client falls back on the other path
					readReset(t, "peer", r, data[sent:])
					waitDone(t, h.c)
					waitDone(t, h.s)
				})
			})
		}
	}
}

// ResetCounted under loss: after the client's reset each stream the
// session opens delivers 40 KiB (traced: 160 bytes) to the server, then
// its path dies with the rest in flight, six times, relayed and direct by
// turns; the client resends from each RESUME's count until every byte and
// the reset are through.
func TestResetDeliversThePrefixUnderLoss(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, tracedSize(1<<20), true)
		traceSmallFrames(t, 64)
		k := tracedSize(40 << 10)
		meter := func(sv *memStream) { sv.r.set(func(p *pipe) { p.metered, p.allow = true, k }) }
		h.mu.Lock()
		h.beforeAttach = meter
		h.mu.Unlock()
		meter(h.cur().sv)
		data := payload(tracedSize(300<<10), 23)
		if _, err := h.c.Write(data); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		h.c.Abort()
		got := make(chan []byte, 1)
		go func() { b, _ := io.ReadAll(h.s); got <- b }()
		for range 6 {
			synctest.Wait() // k bytes in, the rest held on the path
			p := h.cur().path
			if p == "relay" {
				h.directUp()
			}
			h.die(p) // the client falls back on the other path
		}
		synctest.Wait() // the last stream attached, metered too
		h.mu.Lock()
		h.beforeAttach = nil // the acceptor reads it under h.mu
		h.mu.Unlock()
		h.cur().sv.r.set(func(p *pipe) { p.metered = false })
		b := <-got
		checkBytes(t, "server", b, data, nil)
		if _, err := h.s.Read(make([]byte, 1)); !errors.Is(err, ErrReset) {
			t.Fatalf("server read after the bytes: %v, want ErrReset", err)
		}
		waitDone(t, h.c)
	})
}

// ResetCounted at the receiver: an ABORT counting more bytes than came
// (some lost) or fewer (some invented) is the peer's protocol error, never
// read as a reset whose bytes all arrived; the exact count is the reset.
func TestResetCountChecked(t *testing.T) {
	t.Parallel()

	for _, n := range []uint64{2, 3, 4} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				cl, sv := memPair()
				s := Server(sv, "relay", Config{})
				defer cl.kill() // after the Close: the bubble's goroutines end with it
				defer s.Close()
				_, _ = cl.Write(append(appendData(nil, []byte("abc"), 3), appendCount(nil, fAbort, n)...))
				got, err := io.ReadAll(s)
				want := ErrProtocol
				if n == 3 {
					want = ErrReset
				}
				if string(got) != "abc" || !errors.Is(err, want) {
					t.Fatalf("ABORT(%d) after 3 bytes: read %q, %v; want \"abc\", %v", n, got, err, want)
				}
			})
		})
	}
}
