// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"errors"
	"io"
	"runtime"
	"sync"
	"testing"
	"time"
)

// pumpResult is what a Pump's done reported.
type pumpResult struct {
	n   int64
	err error
}

// lockedBuffer is a bytes.Buffer safe from the pump's goroutine.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

// Pump delivers every byte in order, then done once with the total and a
// clean end; bytes queued before Pump are delivered too.
func TestSessionPump(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	want := bytes.Repeat([]byte("0123456789abcdef"), 3*testWindow/16+5)
	if _, err := p.Write(want[:100]); err != nil { // queued before the pump
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return s.q.Ready() })
	var got lockedBuffer
	done := make(chan pumpResult, 2)
	s.startPump(&got, func(n int64, err error) { done <- pumpResult{n, err} })
	go func() {
		for i := 100; i < len(want); i += 1000 { // many small frames: the pump stops and restarts
			if _, err := p.Write(want[i:min(i+1000, len(want))]); err != nil {
				t.Errorf("Write: %v", err)
				return
			}
		}
		_ = p.CloseWrite()
	}()
	select {
	case r := <-done:
		if r.err != nil || r.n != int64(len(want)) {
			t.Fatalf("done(%d, %v); want (%d, nil)", r.n, r.err, len(want))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("done not called")
	}
	got.mu.Lock()
	defer got.mu.Unlock()
	if !bytes.Equal(got.b.Bytes(), want) {
		t.Fatalf("pumped %d bytes, want %d intact", got.b.Len(), len(want))
	}
	select {
	case r := <-done:
		t.Fatalf("done called twice: %v", r)
	case <-time.After(20 * time.Millisecond):
	}
}

// An idle pumped session has no goroutine of its own.
// serial: counts the process's goroutines
func TestSessionPumpIdleHoldsNoGoroutine(t *testing.T) {
	const n = 50
	got := make(chan *Session, n)
	dm, _ := v2muxPair(t, func(_ []byte, s *Session) { got <- s }, v2cfg, v2cfg)
	before := runtime.NumGoroutine()
	for range n {
		s, err := openV2(dm, "h")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		p := <-got
		p.startPump(io.Discard, func(int64, error) {})
	}
	waitUntil(t, func() bool { return runtime.NumGoroutine() <= before+n/10 })
}

// A pump whose writer fails reports the error once; a session that was
// cut reads the cut's error.
func TestSessionPumpErrors(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	done := make(chan pumpResult, 2)
	boom := errors.New("boom")
	s.startPump(failWriter{boom}, func(n int64, err error) { done <- pumpResult{n, err} })
	if _, err := p.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if r := <-done; !errors.Is(r.err, boom) {
		t.Fatalf("done(%d, %v); want boom", r.n, r.err)
	}
	if _, err := p.Write([]byte("more")); err != nil { // queued, never pumped
		t.Fatal(err)
	}
	select {
	case r := <-done:
		t.Fatalf("done called twice: %v", r)
	case <-time.After(50 * time.Millisecond):
	}

	s, p = openPair(t, v2cfg, v2cfg)
	s.startPump(io.Discard, func(n int64, err error) { done <- pumpResult{n, err} })
	_ = p.Reset()
	if r := <-done; !errors.Is(r.err, ErrReset) {
		t.Fatalf("done(%d, %v) after a reset; want ErrReset", r.n, r.err)
	}
}

// A pump whose writer blocks stalls only its session: 8 other pumped
// sessions on the connection move 1 MiB each meanwhile (the receive loop
// never waits on a pump).
func TestSessionPumpStuckWriterIsolation(t *testing.T) {
	stuck := make(chan struct{})
	defer close(stuck)
	accept := func(h []byte, s *Session) {
		var w io.Writer = io.Discard
		if string(h) == "stuck" {
			w = blockWriter(stuck)
		}
		s.startPump(w, func(int64, error) { _ = s.Close() })
	}
	dm, _ := v2muxPair(t, accept, v2cfg, v2cfg)
	st, err := openV2(dm, "stuck")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = st.Write(make([]byte, 8*testWindow)) }() // stops at the window
	time.Sleep(50 * time.Millisecond)
	errs := make(chan error, 8)
	for range 8 {
		go func() {
			s, err := openV2(dm, "sink")
			if err == nil {
				_, err = s.Write(make([]byte, 1<<20))
				_ = s.Close()
			}
			errs <- err
		}()
	}
	for range 8 {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("sessions stalled beside a stuck pump")
		}
	}
}

type blockWriter chan struct{}

func (b blockWriter) Write([]byte) (int, error) {
	<-b
	return 0, io.ErrClosedPipe
}

type failWriter struct{ err error }

func (f failWriter) Write([]byte) (int, error) { return 0, f.err }

// A Read once Pump was called returns errPumped and takes nothing; the
// tail a Read left before Pump goes first to the pump's writer, then the
// rest, in order (spec/SessionRead.tla, SessionReadPump.cfg, mutant
// read-beside-pump: the code before let that Read leave a tail the
// drain's next run wrote after newer bytes).
func TestSessionReadAfterPumpRefused(t *testing.T) {
	s, p := openPair(t, v2cfg, v2cfg)
	if _, err := p.Write([]byte("abcdef")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 2)
	if _, err := io.ReadFull(s, b); err != nil || string(b) != "ab" {
		t.Fatalf("Read before Pump: %q, %v", b, err)
	}
	var got lockedBuffer
	done := make(chan pumpResult, 1)
	s.startPump(&got, func(n int64, err error) { done <- pumpResult{n, err} })
	if n, err := s.Read(b); n != 0 || !errors.Is(err, errPumped) {
		t.Fatalf("Read after Pump: (%d, %v); want (0, errPumped)", n, err)
	}
	if _, err := p.Write([]byte("gh")); err != nil {
		t.Fatal(err)
	}
	_ = p.CloseWrite()
	select {
	case r := <-done:
		if r.err != nil || r.n != 6 {
			t.Fatalf("done(%d, %v); want (6, nil)", r.n, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("done not called")
	}
	got.mu.Lock()
	defer got.mu.Unlock()
	if s := got.b.String(); s != "cdefgh" {
		t.Fatalf("pumped %q, want %q", s, "cdefgh")
	}
}

// A WriteTo once Pump was called returns errPumped and takes nothing; a
// Pump while a WriteTo runs, or a second Pump, ends at once with
// errCopied, the session's bytes all the first one's (spec/SessionRead.tla,
// SessionReadPumpWriteTo.cfg, mutant writeto-beside-pump: the code before
// let both pop the queue, the joined session missing bytes).
func TestSessionWriteToBesidePumpRefused(t *testing.T) {
	refused := func(t *testing.T, s *Session) {
		t.Helper()
		done := make(chan pumpResult, 1)
		s.startPump(io.Discard, func(n int64, err error) { done <- pumpResult{n, err} })
		select {
		case r := <-done:
			if r.n != 0 || !errors.Is(r.err, errCopied) {
				t.Fatalf("Pump beside a copy: done(%d, %v); want (0, errCopied)", r.n, r.err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Pump beside a copy not refused")
		}
	}
	t.Run("WriteToAfterPump", func(t *testing.T) {
		s, p := openPair(t, v2cfg, v2cfg)
		var got lockedBuffer
		done := make(chan pumpResult, 1)
		s.startPump(&got, func(n int64, err error) { done <- pumpResult{n, err} })
		var other lockedBuffer
		if n, err := s.WriteTo(&other); n != 0 || !errors.Is(err, errPumped) {
			t.Fatalf("WriteTo after Pump: (%d, %v); want (0, errPumped)", n, err)
		}
		refused(t, s) // a second Pump
		if _, err := p.Write([]byte("abcdef")); err != nil {
			t.Fatal(err)
		}
		_ = p.CloseWrite()
		if r := <-done; r.err != nil || r.n != 6 {
			t.Fatalf("done(%d, %v); want (6, nil)", r.n, r.err)
		}
	})
	t.Run("PumpWhileWriteToRuns", func(t *testing.T) {
		s, p := openPair(t, v2cfg, v2cfg)
		var got lockedBuffer
		res := make(chan pumpResult, 1)
		go func() { n, err := s.WriteTo(&got); res <- pumpResult{n, err} }()
		if _, err := p.Write([]byte("ab")); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool { got.mu.Lock(); defer got.mu.Unlock(); return got.b.Len() == 2 })
		refused(t, s)
		if _, err := p.Write([]byte("cdef")); err != nil {
			t.Fatal(err)
		}
		_ = p.CloseWrite()
		if r := <-res; r.err != nil || r.n != 6 {
			t.Fatalf("WriteTo: (%d, %v); want (6, nil)", r.n, r.err)
		}
	})
}
