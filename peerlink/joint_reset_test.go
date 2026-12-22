// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
)

// A relay's joint of C's session and A's, where A's side is a session
// behind a wrapper (a relay's budgeted leg): A writes its reply, then
// resets. Every byte A wrote before the reset reaches C before the
// reset does (spec/RelayedClose.tla ResetDeliversPrefix).

// endLeg is every method a joint uses of a link session (a relay's
// budgeted leg passes them on).
type endLeg interface {
	peerlink.ChainSession
	peerlink.EndAcker
	CloseWriteSync() error
	CloseWriteSyncReceived(received func()) error
	Done() <-chan struct{}
}

// hiddenLeg is A's session behind a wrapper without Unwrap: the joint
// copies through it and sees no link session. Its reads wait for gate;
// with lateDone its Done closes only once gate opened (a session whose
// CloseWriteSync failed a moment before its Done closed).
type hiddenLeg struct {
	endLeg
	gate     chan struct{}
	lateDone bool
}

func (l *hiddenLeg) Done() <-chan struct{} {
	if !l.lateDone {
		return l.endLeg.Done()
	}
	d := make(chan struct{})
	go func() {
		<-l.gate
		<-l.endLeg.Done()
		close(d)
	}()
	return d
}

func (l *hiddenLeg) Read(p []byte) (int, error) {
	<-l.gate
	return l.endLeg.Read(p)
}

// unwrapLeg is A's session behind a wrapper with Unwrap: the joint
// reaches the link session. Its reads wait for gate, when set.
type unwrapLeg struct {
	endLeg
	gate chan struct{}
}

func (l unwrapLeg) Unwrap() net.Conn { return l.endLeg.(net.Conn) }

func (l unwrapLeg) Read(p []byte) (int, error) {
	if l.gate != nil {
		<-l.gate
	}
	return l.endLeg.Read(p)
}

// memConn is a link connection over net.Pipe: the dialer's Mux, the
// listener's sessions as they open, and its stop.
func memConn(t *testing.T, cfg link.Config) (*link.Mux, <-chan *link.Session, func()) {
	t.Helper()
	x, y := net.Pipe()
	acc := make(chan *link.Session, 1)
	go func() {
		lcfg := cfg
		lcfg.Auth = link.NoAuth
		c, _, err := link.Server(context.Background(), y, lcfg)
		if err != nil {
			_ = y.Close()
			return
		}
		_ = link.NewMux(c).Serve(func(_ []byte, s *link.Session) { acc <- s })
	}()
	c, err := link.Client(context.Background(), x, cfg)
	if err != nil {
		t.Fatal(err)
	}
	m := link.NewMux(c)
	go func() { _ = m.Serve(nil) }()
	return m, acc, func() { _ = x.Close(); _ = y.Close() }
}

// resetPath is A -> relay -> C: the relay joins C's session (it
// accepted it) and its own to A, wrapped.
type resetPath struct {
	a, c *link.Session
	stop func()
}

func newResetPath(t *testing.T, cCfg link.Config, wrap func(endLeg) net.Conn) *resetPath {
	t.Helper()
	p, join := newUnjoinedResetPath(t, cCfg, wrap)
	join()
	return p
}

// newUnjoinedResetPath is newResetPath before the relay joined its two
// sessions: join starts the joint and returns once C's open was
// answered (the joint may not have started its two directions yet).
func newUnjoinedResetPath(t *testing.T, cCfg link.Config, wrap func(endLeg) net.Conn) (*resetPath, func()) {
	t.Helper()
	rm, aAcc, stopA := memConn(t, link.Config{}) // relay -> A
	cm, rAcc, stopC := memConn(t, cCfg)          // C -> relay
	c, err := cm.Open(context.Background(), []byte("c"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(nil); err != nil {
		t.Fatal(err)
	}
	rc := <-rAcc
	ra, err := rm.Open(context.Background(), []byte("a"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ra.Write(nil); err != nil {
		t.Fatal(err)
	}
	a := <-aAcc
	if err := a.Accept(); err != nil {
		t.Fatal(err)
	}
	if err := ra.Answered(context.Background()); err != nil {
		t.Fatal(err)
	}
	joined := make(chan struct{})
	join := func() {
		t.Helper()
		go func() { _ = peerlink.Join(rc, wrap(ra)); close(joined) }()
		if err := c.Answered(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	return &resetPath{a: a, c: c, stop: func() {
		_ = a.Close()
		_ = c.Close()
		<-joined
		stopA()
		stopC()
	}}, join
}

// The joint's direction from C fails onto A's reset session (C's byte
// written, or C's end synced) while the other direction still holds A's
// reply: that one passes the reply, then the reset (after A's FIN: the
// reply, the FIN, then the reset), also when the sync failed before A's
// session's Done closed. Before, the failed direction reset C
// at once (peerlink chain.go's abort of its source): C read the reset
// and none of the reply (spec/RelayedClose.tla mutants
// abort-at-write-fail, abort-at-sync-fail; pipe TestStreamVersionByte
// relayed lost the version byte about once in 1,200 runs).
func TestRelayedResetAfterTheFailedDirection(t *testing.T) {
	t.Parallel()
	write := func(c *link.Session) error { _, err := c.Write([]byte("x")); return err }
	end := func(c *link.Session) error { return c.CloseWrite() }
	hidden := func(gate chan struct{}) func(endLeg) net.Conn {
		return func(s endLeg) net.Conn { return &hiddenLeg{endLeg: s, gate: gate} }
	}
	lateDone := func(gate chan struct{}) func(endLeg) net.Conn {
		return func(s endLeg) net.Conn { return &hiddenLeg{endLeg: s, gate: gate, lateDone: true} }
	}
	unwrapped := func(gate chan struct{}) func(endLeg) net.Conn {
		return func(s endLeg) net.Conn { return unwrapLeg{endLeg: s, gate: gate} }
	}
	for _, tc := range []struct {
		name     string
		wrap     func(chan struct{}) func(endLeg) net.Conn
		fromC    func(*link.Session) error
		finFirst bool // A ends its writes before its reset
		cWrote   bool // C wrote a byte A never took
	}{
		{"write", hidden, write, false, true},
		{"end", hidden, end, false, false},
		{"end/unwrapped", unwrapped, end, false, false},
		{"end/late-done", lateDone, end, false, false},
		{"write/after-fin", hidden, write, true, true},
		{"end/unwrapped/after-fin", unwrapped, end, true, false}, // no reset ahead after a FIN: the joint's sync onto A's session fails
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				p := newResetPath(t, link.Config{}, tc.wrap(gate))
				defer p.stop()
				if _, err := p.a.Write([]byte("v")); err != nil {
					t.Fatal(err)
				}
				if tc.finFirst {
					if err := p.a.CloseWrite(); err != nil {
						t.Fatal(err)
					}
				}
				_ = p.a.Reset()
				synctest.Wait() // the reset reached the relay; its copy of A's side waits at the gate
				if err := tc.fromC(p.c); err != nil {
					t.Fatal(err)
				}
				synctest.Wait() // the joint's direction from C failed onto A's session
				close(gate)
				got, err := io.ReadAll(p.c)
				if tc.finFirst {
					if string(got) != "v" || err != nil {
						t.Fatalf("C read %q, then %v: want A's reply \"v\", then io.EOF", got, err)
					}
					if !tc.cWrote {
						return // C's session ended both ways clean: A's reset after its FIN has nothing of C's to fail
					}
					select {
					case <-p.c.Done():
					case <-time.After(30 * time.Second):
						t.Fatal("C's session still runs after A's reset: want it failed")
					}
					if p.c.Err() == nil {
						t.Fatal("C's session ended clean after A's reset, its byte never taken: want the reset")
					}
					return
				}
				if string(got) != "v" || err == nil {
					t.Fatalf("C read %q, then %v: want A's reply \"v\", then the reset", got, err)
				}
			})
		})
	}
}

// A far end that never reads learns of a reset through a joint whose
// sides are link sessions behind wrappers, as through link's own join:
// A writes more than C's window and resets; C's session fails at once,
// and C still reads every byte, then the reset. Before, the joint passed
// the reset only after its copy of the remaining bytes, which waited for
// C's window for ever (spec/RelayedClose.tla ResetTakesEffect, mutant
// stuck-reader-blocks-reset).
func TestRelayedResetReachesAStuckReader(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		cfg := link.Config{Window: link.MinWindow, WindowMax: link.MinWindow}
		p := newResetPath(t, cfg, func(s endLeg) net.Conn { return unwrapLeg{endLeg: s} })
		defer p.stop()
		data := bytes.Repeat([]byte("stuck"), (link.MinWindow+link.MinWindow/2)/5)
		go func() {
			_, _ = p.a.Write(data)
			_ = p.a.Reset()
		}()
		select {
		case <-p.c.Done():
		case <-time.After(30 * time.Second):
			t.Fatal("C, which never reads, never learned of the reset (its session still runs)")
		}
		if !errors.Is(p.c.Err(), link.ErrReset) {
			t.Fatalf("C's Err %v: want the reset", p.c.Err())
		}
		got, err := io.ReadAll(p.c)
		if !bytes.Equal(got, data) || !errors.Is(err, link.ErrReset) {
			t.Fatalf("C read %d of %d bytes, then %v: want every byte, then the reset", len(got), len(data), err)
		}
	})
}

// A reset that reached the relay's session before its joint started (Join
// answers a session, then starts its two directions; here A resets before
// the relay joins at all) still goes on at once: A writes more than C's
// window and resets, then the relay joins. C, which never reads, learns
// of the reset, and still reads every byte, then the reset, between two
// link sessions (link's own join) and with A's behind a wrapper with
// Unwrap. Before, a joint took only a reset its session read after the
// direction started: this one went on after the bytes still to copy,
// which waited for C's window for ever (spec/RelayedClose.tla JStart,
// ResetTakesEffect, mutant join-misses-early-reset).
func TestRelayedResetBeforeTheJoinReachesAStuckReader(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(endLeg) net.Conn{
		"link":   func(s endLeg) net.Conn { return s.(net.Conn) },
		"unwrap": func(s endLeg) net.Conn { return unwrapLeg{endLeg: s} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				cfg := link.Config{Window: link.MinWindow, WindowMax: link.MinWindow}
				p, join := newUnjoinedResetPath(t, cfg, wrap)
				defer p.stop()
				data := bytes.Repeat([]byte("early"), (link.MinWindow+link.MinWindow/2)/5)
				if _, err := p.a.Write(data); err != nil { // the relay's window holds them all
					t.Fatal(err)
				}
				_ = p.a.Reset()
				synctest.Wait() // the relay's session read the reset: no joint yet
				join()
				select {
				case <-p.c.Done():
				case <-time.After(30 * time.Second):
					t.Fatal("C, which never reads, never learned of the reset that came before the join (its session still runs)")
				}
				if !errors.Is(p.c.Err(), link.ErrReset) {
					t.Fatalf("C's Err %v: want the reset", p.c.Err())
				}
				got, err := io.ReadAll(p.c)
				if !bytes.Equal(got, data) || !errors.Is(err, link.ErrReset) {
					t.Fatalf("C read %d of %d bytes, then %v: want every byte, then the reset", len(got), len(data), err)
				}
			})
		})
	}
}
