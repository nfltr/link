// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"errors"
	"testing"
	"testing/synctest"
)

// TestOverSessionHoldsNoBuffer: a session that is over holds none of its
// bytes, however it ended, while its timers (up to Config.Detach) and its
// caller still hold the session: a sender's four sessions kept 91 MB for
// half a minute after a share. What the peer's reset leaves readable stays.
func TestOverSessionHoldsNoBuffer(t *testing.T) {
	t.Parallel()

	const size = 4 << 10 // a trace has some lines a byte: 256 KB was past what TLC checks in time
	held := func(c *Conn) (send, recv int) {
		c.mu.Lock()
		defer c.mu.Unlock()
		return cap(c.buf.b), cap(c.rbuf.b)
	}
	const clean, reset, unread = "clean", "reset, its bytes unread", "left unread"
	for _, name := range []string{clean, reset, unread} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, 1<<20, false)
				read := make(<-chan error)
				if name == clean {
					read = readAll(h.s)
				}
				if _, err := h.c.Write(payload(size, 1)); err != nil {
					t.Fatal(err)
				}
				switch name {
				case clean:
					_ = h.c.CloseWrite()
					if err := <-read; err != nil {
						t.Fatal(err)
					}
					closed := make(chan error, 1)
					go func() { closed <- h.s.Close() }()
					if err := errors.Join(h.c.Close(), <-closed); err != nil {
						t.Fatal(err)
					}
				case reset:
					synctest.Wait()
					h.c.Abort()
					synctest.Wait()
					if n, _ := held(h.c); n > 0 {
						t.Errorf("the client holds %d bytes after its reset", n)
					}
					b := make([]byte, size)
					for got := 0; got < size; {
						n, err := h.s.Read(b[got:])
						if err != nil {
							t.Fatalf("after %d bytes: %v", got, err)
						}
						got += n
					}
					_ = h.s.Close()
				case unread:
					synctest.Wait()
					_ = h.s.Close()
					_ = h.c.Close()
				}
				synctest.Wait()
				for _, c := range []*Conn{h.c, h.s} {
					if s, r := held(c); s > 0 || r > 0 {
						t.Errorf("the %s holds %d bytes to send and %d received", c.end(c.client), s, r)
					}
				}
			})
		})
	}
}
