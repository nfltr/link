// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"io"
	"testing"
	"testing/synctest"
	"time"
)

// TestPeerEnded: PeerEnded is false until the peer's
// END came, true after, and once it is, Close ends the session at once
// and Done follows (this end's ACK of that END and its FIN written).
func TestPeerEnded(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, 64<<10, false)
		if h.s.PeerEnded() || h.c.PeerEnded() {
			t.Fatal("PeerEnded before any END")
		}
		_ = h.c.CloseWrite()
		waitFor(t, h.s.PeerEnded)
		if h.c.PeerEnded() {
			t.Fatal("the client's PeerEnded with the server's direction open")
		}
		go func() { _, _ = io.ReadAll(h.c) }()
		done := make(chan struct{})
		go func() { _ = h.s.Close(); close(done) }()
		for _, ch := range []<-chan struct{}{done, h.s.Done()} {
			select {
			case <-ch:
			case <-time.After(2 * time.Second): // Detach is 5 s: well inside it
				t.Fatal("the server's Close or Done waited though its peer had ended")
			}
		}
	})
}
