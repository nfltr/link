// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// unreadConn is a peer's end of a connection that, once deaf, reads nothing
// more and still writes: what the other side sends stays unread.
type unreadConn struct {
	net.Conn
	deaf   atomic.Bool
	closed chan struct{}
	mux    *Mux // the peer's (deafPool)
}

func (c *unreadConn) Read(b []byte) (int, error) {
	if c.deaf.Load() {
		<-c.closed
		return 0, net.ErrClosed
	}
	n, err := c.Conn.Read(b)
	if err != nil && c.deaf.Load() { // the read under way when it went deaf (deafTLS)
		<-c.closed
	}
	return n, err
}

// deafMuxes is a Mux whose peer stops reading (deaf.deaf) and goes on
// answering for its own liveness (its pings), both in the caller's bubble.
// end ends the peer.
func deafMuxes(t *testing.T) (dm, lm *Mux, deaf *unreadConn, accepted <-chan *Session, end func()) {
	t.Helper()
	a, b := net.Pipe()
	deaf = &unreadConn{Conn: a, closed: make(chan struct{})}
	sc := make(chan *Conn, 1)
	go func() {
		c, _, err := Server(context.Background(), b, Config{Auth: testToken})
		if err != nil {
			t.Error(err)
		}
		sc <- c
	}()
	cc, err := Client(context.Background(), deaf, Config{Auth: testToken})
	if err != nil {
		t.Fatal(err)
	}
	s := <-sc
	if s == nil {
		t.FailNow()
	}
	dm, lm = NewMux(cc), NewMux(s)
	acc := make(chan *Session, 4)
	go func() { _ = lm.Serve(func(_ []byte, s *Session) { acc <- s }) }()
	go func() { _ = dm.Serve(nil) }()
	stop := make(chan struct{})
	go func() { // it is alive, whatever its own liveness makes of the silence
		for tick := time.NewTicker(time.Second); ; {
			select {
			case <-tick.C:
				cc.ping()
			case <-stop:
				tick.Stop()
				return
			}
		}
	}()
	return dm, lm, deaf, acc, func() { close(stop); close(deaf.closed); _ = dm.Close(); _ = lm.Close() }
}

// fill has the peer of lm open two sessions, ask for much and stop
// reading: lm's write buffer is full, its senders wait for room.
func fill(t *testing.T, dm *Mux, deaf *unreadConn, accepted <-chan *Session) []*Session {
	t.Helper()
	var ss []*Session
	for range 2 {
		if _, err := dm.Open(context.Background(), []byte("much")); err != nil {
			t.Fatal(err)
		}
		ss = append(ss, <-accepted)
	}
	synctest.Wait()
	deaf.deaf.Store(true)
	for _, s := range ss {
		go func() { _, _ = s.Write(make([]byte, 8<<20)) }()
	}
	synctest.Wait()
	return ss
}

// returnsWithin fails unless f returns within bound of the bubble's clock.
func returnsWithin(t *testing.T, bound time.Duration, what string, f func()) {
	t.Helper()
	done, start := make(chan struct{}), time.Now()
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(bound):
		t.Fatalf("%s still waits %v on", what, time.Since(start))
	}
}

// TestDrainEndsAPeerThatNeverReads: a peer that stops reading, and still
// sends pings, is cut at the drain's deadline and two seconds, though the
// GOAWAY itself found no room to be written.
func TestDrainEndsAPeerThatNeverReads(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		ctx  func() (context.Context, context.CancelFunc)
		want error
	}{
		{"deadline", func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), 5*time.Second)
		}, context.DeadlineExceeded},
		{"cancelled", func() (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(5*time.Second, cancel)
			return ctx, cancel
		}, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				dm, lm, deaf, accepted, end := deafMuxes(t)
				defer end()
				fill(t, dm, deaf, accepted)
				ctx, cancel := tc.ctx()
				defer cancel()
				returnsWithin(t, 7*time.Second+time.Millisecond, "the drain", func() {
					if err := lm.Drain(ctx); !errors.Is(err, tc.want) {
						t.Errorf("Drain: %v, want %v", err, tc.want)
					}
				})
				if !closed(lm.Conn().Done()) {
					t.Error("the connection outlived its drain")
				}
			})
		})
	}
}

// TestCutFollowsTheGoAway: a drain whose ctx is over already still tells a
// peer that reads why before it cuts: the peer reads the GOAWAY's reason,
// then its session's ABORT.
func TestCutFollowsTheGoAway(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		dm, lm, _, accepted, end := deafMuxes(t)
		defer end()
		s, err := dm.Open(context.Background(), []byte("held"))
		if err != nil {
			t.Fatal(err)
		}
		<-accepted
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = lm.DrainReason(ctx, GoAwayRevoked, "over")
		var a *Abort
		if _, err := s.Read(make([]byte, 1)); !errors.As(err, &a) || a.Code != CodeDrainDeadline {
			t.Errorf("the session ended with %v, want the drain deadline's abort", err)
		}
		if ga := dm.Conn().peerGA.Load(); ga == nil || ga.Reason != GoAwayRevoked {
			t.Errorf("the peer read GOAWAY %v, want reason revoked", ga)
		}
	})
}

// deafPool is a Pool of n connections to peers that stop reading.
func deafPool(t *testing.T, n int) (p *Pool, deafs []*unreadConn, sessions []*Session, end func()) {
	t.Helper()
	var ds []*unreadConn
	var peers []*Mux
	stop := make(chan struct{})
	p = mustPool(t, PoolConfig{Min: n, Link: Config{Auth: testToken}, Dial: func(context.Context) (net.Conn, error) {
		a, b := net.Pipe()
		d := &unreadConn{Conn: b, closed: make(chan struct{})}
		ds = append(ds, d)
		go func() {
			c, _, err := Server(context.Background(), d, Config{Auth: testToken, Liveness: Liveness{Interval: LivenessDatacenter.Interval, Timeout: time.Hour}}) // it never gives this side up
			if err != nil {
				return
			}
			m := NewMux(c)
			d.mux = m
			peers = append(peers, m)
			go func() {
				for tick := time.NewTicker(time.Second); ; {
					select {
					case <-tick.C:
						c.ping()
					case <-stop:
						tick.Stop()
						return
					}
				}
			}()
			_ = m.Serve(func(_ []byte, s *Session) { _ = s.Accept() })
		}()
		return a, nil
	}})
	synctest.Wait()
	for range n {
		s, err := p.Open(context.Background(), []byte("x"))
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, s)
	}
	synctest.Wait()
	return p, ds, sessions, func() {
		close(stop)
		for _, d := range ds {
			close(d.closed)
		}
		for _, m := range peers {
			_ = m.Close()
		}
		_ = p.Close()
	}
}

// TestPoolDrainEndsAPeerThatNeverReads: Pool.Drain sends its GOAWAYs to
// peers that read nothing, and still ends with its ctx.
func TestPoolDrainEndsAPeerThatNeverReads(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, deafs, ss, end := deafPool(t, 1)
		defer end()
		deafs[0].deaf.Store(true)
		go func() { _, _ = ss[0].Write(make([]byte, 8<<20)) }()
		synctest.Wait()
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(5*time.Second, cancel)
		returnsWithin(t, 7*time.Second+time.Millisecond, "the pool's drain", func() { _ = p.Drain(ctx) })
		if !closed(ss[0].m.Conn().Done()) {
			t.Error("the connection outlived its drain")
		}
	})
}

// TestPoolCloseEndsAPeerThatNeverReads: a Pool's Close of a connection
// that carries no session waits for its last frames only so long.
func TestPoolCloseEndsAPeerThatNeverReads(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p, deafs, ss, end := deafPool(t, 1)
		defer end()
		deafs[0].deaf.Store(true)
		go func() { _, _ = ss[0].Write(make([]byte, 8<<20)) }() // its write never ends
		synctest.Wait()
		m := ss[0].m
		if err := deafs[0].mux.c.sendAbort(ss[0].id, &Abort{Code: 1}); err != nil {
			t.Fatal(err)
		}
		_ = deafs[0].mux.c.flush()
		synctest.Wait()
		if n := m.Sessions(); n != 0 {
			t.Fatalf("the connection carries %d sessions, want none", n)
		}
		_ = p.Close()
		select {
		case <-m.Conn().Done():
		case <-time.After(2*m.c.live.Timeout + time.Millisecond):
			t.Error("the connection outlived its pool")
		}
	})
}
