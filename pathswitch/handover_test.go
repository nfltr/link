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

// handover kills a session's stream and moves the client to a new one,
// whose OPEN the server takes only when the test calls attach: the
// relay's backlog ahead of the new stream's first frame.
func handover(t *testing.T) (c, s *Conn, attach func()) {
	cl, sv := memPair()
	s = Server(sv, "direct", Config{})
	c = Client(cl, "direct", Config{})
	cl.kill()
	synctest.Wait() // both ends saw their stream die: the server's detach bound runs
	cl2, sv2 := memPair()
	t.Cleanup(func() { c.Abort(); s.Abort(); cl2.kill() }) // the bubble's goroutines end with it
	if _, err := c.Move(cl2, "relay", token); err != nil {
		t.Fatal(err)
	}
	return c, s, func() {
		o, err := ReadOpen(sv2)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Attach(o, "relay"); err != nil {
			t.Fatalf("Attach after the backlog: %v", err)
		}
	}
}

func ended(c *Conn) bool {
	select {
	case <-c.Done():
		return true
	default:
		return false
	}
}

// A handover whose path keeps delivering (Progress every 20 s) outlives
// the detach bound: its OPEN, 100 s after the stream died, is attached and
// the session carries bytes (the anonymous share's direct-to-relay move at
// 20 % relay loss, the OPEN behind the relay's backlog).
func TestHandoverProgressOutlivesDetach(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		c, s, attach := handover(t)
		for range 5 {
			time.Sleep(20 * time.Second)
			s.Progress()
		}
		if ended(s) {
			t.Fatal("the server gave up a handover that kept progressing")
		}
		attach()
		if _, err := c.Write([]byte("hi")); err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 2)
		if _, err := io.ReadFull(s, b); err != nil || string(b) != "hi" {
			t.Fatalf("server read %q, %v", b, err)
		}
	})
}

// A handover with no progress gives up after the detach bound (30 s from
// the last progress), not before.
func TestHandoverNoProgressGivesUp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		_, s, _ := handover(t)
		time.Sleep(20 * time.Second)
		s.Progress()
		time.Sleep(30*time.Second - time.Millisecond)
		synctest.Wait()
		if ended(s) {
			t.Fatal("gave up within the detach bound of the last progress")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if !ended(s) {
			t.Fatal("still waiting past the detach bound with no progress")
		}
		if _, err := s.Read(make([]byte, 1)); !errors.Is(err, ErrDetached) {
			t.Fatalf("read: %v, want ErrDetached", err)
		}
	})
}
