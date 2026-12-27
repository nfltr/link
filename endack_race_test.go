// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"errors"
	"io"
	"runtime"
	"testing"
	"time"
)

// TestResetWhileTheSecondHalfCloseEndsTheSession (spec/EndAnswer.tla
// Answered): a join resets a session (its other side failed) at the moment
// the session's second half close ends it. The peer waits for its end's
// answer (CloseWriteSync) and must read a reset at once, never its idle
// bound: a relay's join left about one session in 2000 so, and the agent
// behind it kept each for 30 s. The two orders are forced, through the
// Mux's lock, which the end of a session and a reset both take.
//
// serial: sets the package variable testHookCloseWriteSent
func TestResetWhileTheSecondHalfCloseEndsTheSession(t *testing.T) {
	ends := map[string]func(*Session) error{
		"reset": (*Session).Reset,
		"abort": func(s *Session) error { return s.AbortWith(&Abort{Code: CodeConnLost}) },
	}
	for name, end := range ends {
		for _, noted := range []bool{true, false} {
			sub := name + "/close noted"
			if !noted {
				sub = name + "/close not noted yet"
			}
			t.Run(sub, func(t *testing.T) {
				cfg := v2cfg
				cfg.endAckIdle = 500 * time.Millisecond // what a wait nobody answers lasts
				accepted := make(chan *Session, 1)
				dm, _ := v2muxPair(t, func(_ []byte, s *Session) { s.HoldEndAck(); accepted <- s }, cfg, v2cfg)
				peer, err := dm.Open(t.Context(), []byte("a"))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := peer.Write([]byte("tail")); err != nil {
					t.Fatal(err)
				}
				waited := make(chan error, 1)
				go func() { waited <- peer.CloseWriteSync() }()
				s := <-accepted
				if _, err := io.ReadAll(s); err != nil { // the peer's half close is in
					t.Fatal(err)
				}
				for !peer.finSent.Load() { // the hook below is not for its CloseWrite
					runtime.Gosched()
				}

				sent, goOn := make(chan struct{}), make(chan struct{})
				h := func() { close(sent); <-goOn }
				testHookCloseWriteSent.Store(&h)
				t.Cleanup(func() { testHookCloseWriteSent.Store(nil) })
				closed, reset := make(chan struct{}), make(chan struct{})
				go func() { defer close(closed); _ = s.CloseWrite() }()
				<-sent // its CLOSE is buffered, not noted (finSent)
				s.m.mu.Lock()
				if noted { // both halves passed; the session's end waits for the lock
					close(goOn)
					for !s.peerClosed.Load() {
						runtime.Gosched()
					}
				}
				go func() { defer close(reset); _ = end(s) }()
				for s.err.Load() == nil { // it found the session not ended, and waits for the lock
					runtime.Gosched()
				}
				if !noted {
					close(goOn)
					for !s.peerClosed.Load() {
						runtime.Gosched()
					}
				}
				s.m.mu.Unlock()
				<-closed
				<-reset
				if err := <-waited; !errors.Is(err, ErrReset) {
					t.Fatalf("the peer's CloseWriteSync: %v, want a reset: its end was never answered", err)
				}
			})
		}
	}
}
