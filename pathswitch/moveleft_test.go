// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"io"
	"testing"
	"testing/synctest"
	"time"
)

// TestMoveAfterPeerLeftEndsClean: the client moves the session (its
// policy: relay-core core/anonshare's direct path verified while the share
// closes) after the server's Close returned and before the server's FIN
// reached it. The left server answers the new stream with its count and
// FIN, and the client's Close is clean at once, never the detach bound
// (spec DirectPath.tla Move with the peer left, RLeftAnswer, SLeftAnswer;
// TestSimPaths seed 20633011, which the model rejected before; code
// mutant left-no-answer).
func TestMoveAfterPeerLeftEndsClean(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 64, false)
		rs, rc := readAll(h.s), readAll(h.c)
		if _, err := h.c.Write(payload(100, 5)); err != nil {
			t.Fatal(err)
		}
		if _, err := h.s.Write(payload(100, 6)); err != nil {
			t.Fatal(err)
		}
		_ = h.c.CloseWrite()
		_ = h.s.CloseWrite()
		if err := <-rs; err != nil {
			t.Fatal(err)
		}
		if err := <-rc; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()                                      // both ENDs acknowledged
		h.cur().sv.w.set(func(p *pipe) { p.stalled = true }) // the server's FIN held
		if err := h.s.Close(); err != nil {
			t.Fatalf("the server's Close: %v", err)
		}
		h.directUp()
		if h.move("direct") == 0 {
			t.Fatal("the client did not move")
		}
		start := time.Now()
		if err := h.c.Close(); err != nil {
			t.Fatalf("the client's Close after a move to a server that left: %v, want a clean end", err)
		}
		select { // the client leaves once it took the server's FIN
		case <-h.c.Done():
		case <-time.After(time.Minute):
			t.Fatal("the client never left")
		}
		if d := time.Since(start); d >= time.Second {
			t.Fatalf("the client left after %v (the detach bound: 5s)", d)
		}
		h.c.mu.Lock()
		err := h.c.err
		h.c.mu.Unlock()
		if err != io.ErrClosedPipe {
			t.Fatalf("the client's end: %v, want a clean end", err)
		}
	})
}
