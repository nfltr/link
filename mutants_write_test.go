// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

// closedStop is a stop channel already closed: an acquire that must wait
// gives up at once (stopped) instead of sleeping.
func closedStop() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}

// TraceCreditGrow.tla:Block and :Win — a waiting sender sends one BLOCKED
// until the peer's next window update, and one again after it.
func TestMutGrowBlockedOncePerUpdate(t *testing.T) {
	t.Parallel()

	c := NewCredit(100, 100, func(string, int) {})
	blocks := 0
	c.grows, c.winMax, c.budget = true, 400, 1000
	c.blocked = func(string) { blocks++ }
	c.Open("a")
	if !c.Acquire("a", 100) {
		t.Fatal("Acquire of the whole window failed")
	}
	for i := range 2 {
		if ok, stopped := c.acquire("a", 10, nil, closedStop(), false, writeStep{}); ok || !stopped {
			t.Fatalf("wait %d: acquire = %v, %v; want stopped", i, ok, stopped)
		}
	}
	if blocks != 1 {
		t.Fatalf("TraceCreditGrow.tla:Block: %d BLOCKEDs before the peer's update, want 1", blocks)
	}
	if err := c.Grant("a", 5); err != nil {
		t.Fatal(err)
	}
	if ok, stopped := c.acquire("a", 10, nil, closedStop(), false, writeStep{}); ok || !stopped {
		t.Fatalf("acquire after the update = %v, %v; want stopped", ok, stopped)
	}
	if blocks != 2 {
		t.Fatalf("TraceCreditGrow.tla:Win: %d BLOCKEDs after the peer's update, want 2 (the update clears bsent)", blocks)
	}
}

// TraceCreditGrow.tla:Read — the window update after a growth carries the
// growth (owed) with the bytes read.
func TestMutGrowReadGrantCarriesGrowth(t *testing.T) {
	t.Parallel()

	var grants []int
	c := NewCredit(100, 100, func(_ string, n int) { grants = append(grants, n) })
	c.grows, c.winMax, c.budget = true, 400, 1000
	c.Open("a")
	if err := c.Received("a", 100); err != nil {
		t.Fatal(err)
	}
	c.Consumed("a", 100)
	c.peerBlocked("a") // a whole window received, none unread: grows by 100
	if err := c.Received("a", 10); err != nil {
		t.Fatal(err)
	}
	c.Consumed("a", 10)
	if len(grants) != 2 || grants[0] != 100 || grants[1] != 110 {
		t.Fatalf("TraceCreditGrow.tla:Read: grants %v, want [100 110] (10 read plus 100 grown)", grants)
	}
}

// TraceCreditWaiters.tla:Grant — a window update's bytes become credit.
func TestMutWaitGrantAddsCredit(t *testing.T) {
	t.Parallel()

	c := NewCredit(100, 100, func(string, int) {})
	c.Open("a")
	if !c.Acquire("a", 100) {
		t.Fatal("Acquire of the whole window failed")
	}
	if err := c.Grant("a", 10); err != nil {
		t.Fatal(err)
	}
	if ok, stopped := c.acquire("a", 10, nil, closedStop(), false, writeStep{}); !ok {
		t.Fatalf("TraceCreditWaiters.tla:Grant: acquire of the 10 granted = %v, %v; want ok", ok, stopped)
	}
}

// waitingAcquire starts an Acquire of n bytes of sid that must wait, in a
// synctest bubble, and returns its result channel once it waits.
func waitingAcquire(t *testing.T, c *Credit, sid string, n int, action string) <-chan bool {
	t.Helper()
	done := make(chan bool, 1)
	go func() { done <- c.Acquire(sid, n) }()
	synctest.Wait()
	select {
	case ok := <-done:
		t.Fatalf("%s: Acquire returned %v before it waited", action, ok)
	default:
	}
	return done
}

// TraceSessionWrite.tla:Grant — a window update wakes the sender waiting
// for credit.
func TestMutWriteGrantWakesSender(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		c := NewCredit(100, 100, func(string, int) {})
		defer c.Close()
		c.Open("a")
		c.Acquire("a", 100)
		done := waitingAcquire(t, c, "a", 10, "TraceSessionWrite.tla:Grant")
		if err := c.Grant("a", 10); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case ok := <-done:
			if !ok {
				t.Fatal("TraceSessionWrite.tla:Grant: the woken Acquire failed")
			}
		default:
			t.Fatal("TraceSessionWrite.tla:Grant: the sender waiting for credit slept through the grant")
		}
	})
}

// TraceSessionWrite.tla:Open — opening an id again wakes the old
// session's waiting sender.
func TestMutWriteOpenReuseWakesSender(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		c := NewCredit(100, 100, func(string, int) {})
		defer c.Close()
		c.Open("a")
		c.Acquire("a", 100)
		done := waitingAcquire(t, c, "a", 10, "TraceSessionWrite.tla:Open")
		c.Open("a")
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("TraceSessionWrite.tla:Open: the reused id's old sender still waits")
		}
	})
}

// pipeSessions is openPair over net.Pipe, for a synctest bubble: s's
// peer never reads (it grants nothing).
func pipeSessions(t *testing.T) *Session {
	t.Helper()
	a, b := net.Pipe()
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), b, v2cfg)
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), a, v2cfg)
	if err != nil {
		t.Fatal(err)
	}
	lc := <-sc
	if lc == nil {
		t.FailNow()
	}
	t.Cleanup(func() { _ = cc.Close(); _ = lc.Close() })
	dm, lm := NewMux(cc), NewMux(lc)
	go func() { _ = dm.Serve(func([]byte, *Session) {}) }()
	go func() { _ = lm.Serve(func([]byte, *Session) {}) }()
	s, err := dm.Open(context.Background(), []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(make([]byte, testWindow)); err != nil { // the whole credit
		t.Fatal(err)
	}
	return s
}

// writeDone runs a 1-byte Write of s, which waits for credit, and returns
// its error channel once it waits.
func writeDone(t *testing.T, s *Session, action string) <-chan error {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := s.Write([]byte{1})
		done <- err
	}()
	synctest.Wait()
	select {
	case err := <-done:
		t.Fatalf("%s: Write returned %v before it waited for credit", action, err)
	default:
	}
	return done
}

// wantDeadline checks the Write ended with os.ErrDeadlineExceeded.
func wantDeadline(t *testing.T, done <-chan error, action string) {
	t.Helper()
	synctest.Wait()
	select {
	case err := <-done:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("%s: Write: %v, want os.ErrDeadlineExceeded", action, err)
		}
	default:
		t.Fatalf("%s: the Write waiting for credit still waits past its deadline", action)
	}
}

// TraceSessionWrite.tla:Fire and :Wake — a deadline passing while a Write
// waits for credit fails it with os.ErrDeadlineExceeded.
func TestMutWriteDeadlineFiresWhileWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := pipeSessions(t)
		_ = s.SetWriteDeadline(time.Now().Add(time.Second))
		done := writeDone(t, s, "TraceSessionWrite.tla:Fire")
		time.Sleep(2 * time.Second)
		wantDeadline(t, done, "TraceSessionWrite.tla:Fire")
	})
}

// TraceSessionWrite.tla:Past — a Write with its deadline already past
// fails at once when it has no credit.
func TestMutWritePastDeadlineNoCredit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := pipeSessions(t)
		_ = s.SetWriteDeadline(time.Unix(1, 0))
		done := make(chan error, 1)
		go func() {
			_, err := s.Write([]byte{1})
			done <- err
		}()
		wantDeadline(t, done, "TraceSessionWrite.tla:Past")
	})
}

// TraceSessionWrite.tla:Wake — a sender woken by its stop channel says so
// (stopped), not that the credit ended.
func TestMutWriteWakeIsStopped(t *testing.T) {
	t.Parallel()

	c := NewCredit(100, 100, func(string, int) {})
	c.Open("a")
	c.Acquire("a", 100)
	if ok, stopped := c.acquire("a", 10, nil, closedStop(), true, writeStep{}); ok || !stopped {
		t.Fatalf("TraceSessionWrite.tla:Wake: acquire woken by stop = %v, %v; want false, true", ok, stopped)
	}
}
