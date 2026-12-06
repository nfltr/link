// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"testing"
	"time"
)

// Tests the code mutants (spec/code-mutants.txt) found missing: each
// mutant named survived the package's tests before.

// TestResetWakesAWriteWaitingForCredit: a Write waiting for credit
// returns once the peer resets the session (spec/CreditWaiters.tla: the
// session's end wakes its waiters; mutant forget-no-wake).
func TestResetWakesAWriteWaitingForCredit(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	done := make(chan error, 1)
	go func() { _, err := s.Write(make([]byte, 4*testWindow)); done <- err }() // past the window: p reads nothing
	waitUntil(t, func() bool {
		s.m.c.credit.mu.Lock()
		defer s.m.c.credit.mu.Unlock()
		c := s.m.c.credit.sessions[s.id]
		return c != nil && c.n == 0
	})
	if err := p.Reset(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the write waiting for credit returned no error after the peer's reset")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a write waiting for credit still waits after the peer's reset")
	}
}
