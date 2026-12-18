// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

// Close reports what it did: nil only when the session ended clean (the
// peer acknowledged every byte and the END), else why it did not. A nil
// Close after a reset tells the writer its bytes arrived when the peer
// never had them: the writer's loss is silent (link audit LOSSAUDIT L1).
func TestCloseReportsAReset(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		want  error
	}{
		{"peer gone", func(h *harness) { h.gone() }, ErrReset},
		{"peer reader stalled", func(*harness) {}, ErrReset}, // the server reads nothing: no ACK past its gate
		{"peer aborted", func(h *harness) { h.s.Abort() }, ErrReset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, tracedSize(64<<10), false)
				h.c.cfg.Linger = 200 * time.Millisecond
				h.c.cfg.Detach = 300 * time.Millisecond
				if _, err := h.c.Write(payload(tracedSize(64<<10), 9)); err != nil {
					t.Fatal(err)
				}
				tc.setup(h)
				if tc.name == "peer aborted" {
					select {
					case <-h.c.Done():
					case <-time.After(5 * time.Second):
						t.Fatal("the client never took the ABORT")
					}
				}
				start := time.Now()
				err := h.c.Close()
				if d := time.Since(start); d > 3*time.Second {
					t.Fatalf("Close took %v", d)
				}
				if !errors.Is(err, tc.want) {
					t.Fatalf("Close: %v, want %v", err, tc.want)
				}
				if err2 := h.c.Close(); err2 != err && !errors.Is(err2, err) { // a second Close says the same
					t.Fatalf("second Close: %v, first %v", err2, err)
				}
			})
		})
	}
}

// A clean end whose peer acknowledges just inside Config.Detach is clean:
// Close returns nil. On the fake clock (TestCloseSlowTailNotReset's), so
// that a starved machine's late reader cannot read as the peer missing
// Detach; on a wall clock a reset after Detach is what the spec requires.
func TestCloseCleanAckedWithinDetach(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, tracedSize(64<<10), false)
		h.c.cfg.Detach = 300 * time.Millisecond
		h.c.cfg.Linger = 2 * h.c.cfg.Detach // nothing heard until Detach: not the silence bound
		clk := fakeClockOn(t, h.c)
		path := h.str[0].sv.r
		buffered := func() int { path.mu.Lock(); defer path.mu.Unlock(); return len(path.buf) }
		until(t, func() bool { return buffered() == 0 }) // the client's OPEN, if any, taken
		path.set(func(p *pipe) { p.metered = true })     // the peer gets nothing, acknowledges nothing
		if _, err := h.c.Write(payload(tracedSize(64<<10), 9)); err != nil {
			t.Fatal(err)
		}
		go func() { _, _ = io.Copy(io.Discard, h.s); _ = h.s.Close() }()
		errc := make(chan error, 1)
		go func() { errc <- h.c.Close() }()
		until(t, func() bool { h.c.mu.Lock(); defer h.c.mu.Unlock(); return h.c.closed }) // Close waiting
		clk.advance(h.c.cfg.Detach - time.Nanosecond)
		if len(errc) > 0 {
			t.Fatalf("Close returned (%v) before Detach", <-errc)
		}
		path.set(func(p *pipe) { p.metered = false }) // the peer acknowledges, one tick inside Detach
		err := <-errc
		if err != nil {
			t.Fatalf("Close: %v, want the clean end (acknowledged within Detach)", err)
		}
		if err2 := h.c.Close(); err2 != err && !errors.Is(err2, err) { // a second Close says the same
			t.Fatalf("second Close: %v, first %v", err2, err)
		}
	})
}
