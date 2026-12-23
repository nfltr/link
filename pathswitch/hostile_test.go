// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"
)

// TestUnreadDataIsBounded: a peer that sends past every window while the
// application reads nothing resets the session as a protocol error; it
// held the bytes, whatever their count, until the process had no memory.
func TestUnreadDataIsBounded(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		near, far := memPair()
		c := Server(near, "relay", Config{Detach: time.Second})
		defer func() { near.kill(); time.Sleep(time.Minute) }() // its loops and bounds end
		b := appendData(nil, make([]byte, maxFrame), maxFrame)
		const over = 100 << 20 // more than any window and what a slow reader adds
		for n := 0; n < over; n += maxFrame {
			if _, err := far.Write(b); err != nil {
				break
			}
		}
		synctest.Wait()
		// Its last ACK counted the unread bytes too, half its window at most
		// (ackDue): the limit is past those.
		if n, most := held(c), maxWindow+c.cfg.Window/2; n > most {
			t.Errorf("%d unread bytes held, want at most %d", n, most)
		}
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		if !errors.Is(err, ErrProtocol) {
			t.Fatalf("the session goes on (%v) after %d bytes past the window", err, over)
		}
	})
}

// TestSlowReaderAcrossAMove: an application that reads nothing while its
// session moves holds a window of bytes from before the move and another
// from after it (a new stream's count takes in the unread ones): the
// session goes on, and it reads them all.
func TestSlowReaderAcrossAMove(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		cfg := Config{Window: maxWindow}
		cn, sn := memPair()
		c, s := Client(cn, "relay", cfg), Server(sn, "relay", cfg)
		defer func() { c.Abort(); s.Abort(); time.Sleep(time.Minute) }()
		part := bytes.Repeat([]byte("0123456789abcdef"), maxWindow/16)
		write := func() {
			if n, err := c.Write(part); err != nil {
				t.Fatalf("wrote %d: %v", n, err)
			}
			synctest.Wait()
		}
		write()
		cn2, sn2 := memPair()
		if _, err := c.Move(cn2, "direct", token); err != nil {
			t.Fatal(err)
		}
		o, err := ReadOpen(sn2)
		if err == nil {
			err = s.Attach(o, "direct")
		}
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		write()
		if n := held(s); n != 2*maxWindow {
			t.Fatalf("%d unread bytes held, want %d", n, 2*maxWindow)
		}
		got := make([]byte, maxWindow)
		for range 2 {
			if n, err := io.ReadFull(s, got); err != nil || !bytes.Equal(got, part) {
				t.Fatalf("read %d bytes, %v", n, err)
			}
		}
	})
}

// FuzzPeer: an end of a session whose peer sends any bytes on the first
// stream and on each one after it (a client's Moves; a server's streams,
// read by ReadOpen and attached), while the application writes, reads and
// closes: no panic; the session ends within its bounds on the bubble's
// clock (Close, Read and Done all return); Read gives only bytes of the
// peer's DATA. The input: the side, then streams, each a length (2 bytes)
// and its bytes, then FIN.
func FuzzPeer(f *testing.F) {
	in := func(side byte, streams ...[]byte) []byte {
		b := []byte{side}
		for _, s := range streams {
			b = append(append(b, byte(len(s)>>8), byte(len(s))), s...) // #nosec G115 -- short
		}
		return b
	}
	cat := func(bs ...[]byte) []byte { return bytes.Join(bs, nil) }
	data, end := appendData(nil, []byte("hello"), 5), appendCount(nil, fEnd, 5)
	for _, side := range []byte{0, 1} {
		f.Add(in(side, cat(data, end, appendCount(nil, fAck, 4))))
		f.Add(in(side, cat(data, end, appendCount(nil, fAck, 3)), cat(appendCount(nil, fResume, 3), appendCount(nil, fAck, 4))))
		f.Add(in(side, data, cat(appendOpen(nil, 2, 1, []byte{2}), end), cat(appendOpen(nil, 1<<63, 3, nil), end)))
		f.Add(in(side, cat(data, appendCount(nil, fAbort, 5))))
		f.Add(in(side, appendCount(nil, fAck, 1<<63), appendCount(nil, fResume, 1<<64-1)))
		f.Add(in(side, cat(end, end)))
		f.Add(in(side))
	}
	f.Add(in(0, nil, appendOpen(nil, 1<<64-1, 0, nil), appendOpen(nil, 1<<64-1, 0, nil)))
	f.Fuzz(func(t *testing.T, in []byte) {
		if len(in) == 0 || len(in) > 4<<10 {
			return
		}
		synctest.Test(t, func(t *testing.T) { fuzzPeer(t, in[0]&1 == 1, in[1:]) })
	})
}

func fuzzPeer(t *testing.T, client bool, in []byte) {
	next := func() []byte { // the next stream's bytes
		if len(in) < 2 {
			in = nil
			return nil
		}
		n := min(int(in[0])<<8|int(in[1]), len(in)-2)
		s := in[2 : 2+n]
		in = in[2+n:]
		return s
	}
	stream := func() *memStream { // a stream the peer wrote on, then ended
		near, far := memPair()
		_, _ = far.Write(next())
		_ = far.CloseWrite()
		return near
	}
	cfg := Config{Window: 64, Detach: 5 * time.Second}
	var c *Conn
	if client {
		c = Client(stream(), "relay", cfg)
	} else {
		c = Server(stream(), "relay", cfg)
	}
	const bound = time.Minute // well past Detach and Linger, each end's wait
	within := func(what string, done <-chan struct{}) {
		select {
		case <-done:
		case <-time.After(bound):
			t.Fatalf("hang: %s had not returned %v after the peer's last byte", what, bound)
		}
	}
	wrote, read := make(chan struct{}), make(chan struct{})
	total := len(in)
	go func() { defer close(wrote); _, _ = c.Write([]byte("abc")); _ = c.CloseWrite() }()
	go func() {
		defer close(read)
		if b, _ := io.ReadAll(c); len(b) > total+len(in)+4<<10 {
			t.Errorf("%d bytes read of a shorter input", len(b))
		}
	}()
	for i := 0; len(in) > 0 && i < 16; i++ {
		synctest.Wait()
		s := stream()
		if client {
			_, _ = c.Move(s, "relay", token)
			continue
		}
		o, err := ReadOpen(s)
		if err == nil {
			err = c.Attach(o, "relay")
		}
		if err != nil {
			_ = s.Reset()
		}
	}
	within("Write", wrote)
	closed := make(chan struct{})
	go func() { defer close(closed); _ = c.Close() }()
	within("Close", closed)
	within("Read", read)
	within("Done", c.Done())
	time.Sleep(bound) // a left end's answer, its timers
}
