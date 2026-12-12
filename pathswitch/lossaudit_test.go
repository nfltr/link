// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"errors"
	"io"
	"testing"
	"time"
)

// Close reports what it did: nil only when the session ended clean (the
// peer acknowledged every byte and the END), else why it did not. A nil
// Close after a reset tells the writer its bytes arrived when the peer
// never had them: the writer's loss is silent (link audit LOSSAUDIT L1).
func TestCloseReportsAReset(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		want  error // nil: a clean end
	}{
		{"clean", func(h *harness) {
			go func() { _, _ = io.Copy(io.Discard, h.s); _ = h.s.Close() }()
		}, nil},
		{"peer gone", func(h *harness) { h.gone() }, ErrReset},
		{"peer reader stalled", func(*harness) {}, ErrReset}, // the server reads nothing: no ACK past its gate
		{"peer aborted", func(h *harness) {
			h.s.Abort()
			select {
			case <-h.c.Done():
			case <-time.After(5 * time.Second):
				h.t.Fatal("the client never took the ABORT")
			}
		}, ErrReset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, 64<<10, false)
			h.c.cfg.Linger = 200 * time.Millisecond
			h.c.cfg.Detach = 300 * time.Millisecond
			if _, err := h.c.Write(payload(64<<10, 9)); err != nil {
				t.Fatal(err)
			}
			tc.setup(h)
			start := time.Now()
			err := h.c.Close()
			if d := time.Since(start); d > 3*time.Second {
				t.Fatalf("Close took %v", d)
			}
			if tc.want == nil && err != nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("Close: %v, want %v", err, tc.want)
			}
			if err2 := h.c.Close(); err2 != err && !errors.Is(err2, err) { // a second Close says the same
				t.Fatalf("second Close: %v, first %v", err2, err)
			}
		})
	}
}
