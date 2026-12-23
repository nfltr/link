// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/internal/linkhook"
)

// ChainSession is a Session on a Link that answers opens: a Node's (a
// *link.Session: chaining is every link side's since v0.10.0), a quiclink
// session. Assert it; a
// Session without it is spliced like a net.Conn. The methods are
// *link.Session's (see there): Accept answers an open yes, Refuse no with
// a code and a message, AbortWith resets with them, Answered waits for the
// peer's answer, and the *Path / *With forms carry the path's hop counts
// (Forward).
type ChainSession interface {
	Session
	Accept() error
	AcceptPath(pathLen uint8) error
	Refuse(code uint32, msg string) error
	AbortWith(a *link.Abort) error
	Answered(ctx context.Context) error
	Chain() link.Chain
	PathLen() uint8
}

var (
	_ ChainSession = (*link.Session)(nil)
	_ ChainSession = (*session)(nil)
)

// Join splices a and b until both directions ended and closes both;
// it returns nil after a clean end, else the *link.Abort it sent on (or,
// toward a conn without answers, the error that ended the other side).
// Two *link.Session (a Node's sessions among them) go through link's own
// join.
// Otherwise it copies both ways, from a *link.Session with Pump (no
// goroutine while idle) and into one with WriteBuffers; it answers a
// ChainSession the peer opened (Accept) first. A clean end of one side's
// writes becomes CloseWrite on the other (Close when it has none, or
// when a *link.Session's peer closed it whole); an error on one side
// aborts the other: AbortWith on a ChainSession (an *link.Abort received
// goes on with Hops+1, a local cause with Hops 0), Reset on a Session,
// an RST on a *net.TCPConn (SetLinger(0)), else Close. A reset reaches
// the other side after exactly the bytes written before it: a write (or
// an end's sync) that failed onto a cut session leaves the abort to the
// direction still reading that session's last bytes, and between two
// link sessions a reset goes on at once, counting the bytes still to
// copy (link's join's rule).
//
// A clean end passed onto a *link.Session (SyncsEnd) ends its direction
// once the session's peer read it (link.Session.CloseWriteSync); a source conn
// with an EndDelivered method is then told (EndNotifier), else aborted
// when that failed: a relay SDK's accepted conn returns from Close only
// once its tail is safe (spec/RelayedClose.tla CloseTruth).
//
// A conn wrapping another (one that counts or budgets its bytes) with an
// Unwrap() net.Conn method returning it is, for these rules, the link
// session it wraps (followed through every Unwrap): its end onto a conn
// that syncs it is held while the other direction syncs, and its
// connection's end is watched; its bytes still go through the wrapper,
// and its end through the wrapper's own methods (CloseWrite,
// CloseWriteSync, EndAcker, ...), which a wrapper passes on. Without
// Unwrap a wrapped session is a plain conn.
func Join(a, b net.Conn) error {
	if la, lb := native(a), native(b); la != nil && lb != nil {
		err := linkhook.Join(la, lb)
		_ = a.Close() // a Node's wrapper: Drain stops waiting for it
		_ = b.Close()
		return err
	}
	for _, c := range []net.Conn{a, b} {
		if cs, ok := c.(ChainSession); ok {
			_ = cs.Accept()
		}
	}
	holdEnds(a, b)
	ch := make(chan error, 1)
	j := &joint{c: [2]net.Conn{a, b}, left: 2, done: func(err error) { ch <- err }}
	if traceOn {
		traceStart(j)
	}
	j.dir(0)
	j.dir(1)
	return <-ch
}

// EndNotifier is a conn Join tells that its clean end reached the peer
// of the session it was joined to (SyncsEnd): its CloseWriteSync
// returned nil. Join calls EndDelivered at most once, from its own
// goroutine; it must not block.
type EndNotifier interface {
	EndDelivered()
}

// SyncsEnd reports whether Join passes a clean end onto c by its
// CloseWriteSync() error (link.Session.CloseWriteSync: a *link.Session, a
// Node's or a quiclink session among them): the other conn, an
// EndNotifier, is then told once c's peer read it.
func SyncsEnd(c net.Conn) bool { return syncerOf(c) != nil }

// EndAcker is a session whose peer waits for its end's acknowledgement
// (link's end acknowledgements, WIRE.md section 13: *link.Session, a
// Node's, a quiclink session, or a conn passing their
// methods on): Join holds it (HoldEndAck) and acknowledges the end it
// read (AckEnd) once the other conn's peer acknowledged it in turn
// (CloseWriteSync returned nil), or, onto a conn that acknowledges
// nothing, once it was passed on (spec/RelayedClose.tla JAck).
type EndAcker interface {
	HoldEndAck()
	AckEnd()
}

// endSyncer is a conn whose half close returns once its peer took it
// (Session.CloseWriteSync; tlsend's, under TLS).
type endSyncer interface{ CloseWriteSync() error }

// receiptSyncer is an endSyncer that also reports the next hop's receipt
// before the far end's acknowledgement (link.Session's, quiclink's): a
// join's hold ends there (spec/HopHold.tla, mutant hold-until-ack).
type receiptSyncer interface {
	CloseWriteSyncReceived(received func()) error
}

// syncerOf is c's endSyncer: a link session, a Node's, or a conn that
// passes CloseWriteSync on; nil for any other.
func syncerOf(c net.Conn) endSyncer {
	if s := native(c); s != nil {
		return s
	}
	if s, ok := c.(endSyncer); ok {
		return s
	}
	return nil
}

// holdEnds holds the ENDACKs of a joint's conns: the joint acknowledges
// an end once it passed it on (before any read: a hop acknowledges
// nothing on receipt, link Config.Hop).
func holdEnds(cs ...net.Conn) {
	for _, c := range cs {
		if h, ok := c.(EndAcker); ok {
			h.HoldEndAck()
		}
	}
}

// ackEnd acknowledges the end c's peer sent, when c is an EndAcker.
func ackEnd(c net.Conn) {
	if a, ok := c.(EndAcker); ok {
		a.AckEnd()
	}
}

// linkOf is the *link.Session c is (native) or wraps, following Unwrap
// (Join's doc): whether c is a link session, its Done and Err. Its bytes
// and its end go through c itself (native: a wrapper's bytes are its own).
func linkOf(c net.Conn) *link.Session {
	for {
		if s := native(c); s != nil {
			return s
		}
		u, ok := c.(interface{ Unwrap() net.Conn })
		if !ok {
			return nil
		}
		c = u.Unwrap()
	}
}

// native is c's *link.Session, unwrapped from a Node's, or nil.
func native(c net.Conn) *link.Session {
	switch v := c.(type) {
	case *link.Session:
		return v
	case *session:
		return v.Session
	}
	return nil
}

// Route opens the session in continues on (on any Link, or a plain conn
// wrapped as a Session), or returns why not: a *link.Abort (its Code and
// Msg answer in), ErrDraining or link.ErrGoAway (CodeDraining), or any
// other error (CodeNoRoute). ctx carries in's link.Chain with Hops+1 (a
// Node's Open reads it: link.ChainFromContext) and ends when in ends (a
// session with Done), when AnswerTimeout passes, or once the onward
// answer came.
type Route func(ctx context.Context, peer string, header []byte, in Session) (Session, error)

// Forward is link.Forward for any Link: an accept function for Serve
// (node.Serve(peerlink.Forward(route, cfg))) that refuses an open past
// cfg.MaxHops, calls route, forwards the origin's bytes at once, answers
// in with the onward answer (when both are ChainSessions that answer;
// toward an onward session without answers it accepts in once route
// returned), then joins them (Join's rules) and returns. Between two
// *link.Session nothing holds a goroutine while idle; a side of another
// kind takes one per direction. cfg.Observer, when set, gets the Hop
// events.
func Forward(route Route, cfg link.ForwardConfig) func(peer string, header []byte, s Session) {
	maxHops := cfg.MaxHops
	if maxHops == 0 {
		maxHops = link.DefaultMaxHops
	}
	return func(peer string, header []byte, in Session) {
		cin, _ := in.(ChainSession)
		var c link.Chain
		if cin != nil {
			c = cin.Chain()
		}
		hop := func(e link.HopEvent) {
			if cfg.Observer != nil {
				e.Chain = c
				cfg.Observer.Hop(e)
			}
		}
		hop(link.HopEvent{Kind: link.HopOpened})
		t0 := time.Now()
		refuse := func(a *link.Abort) {
			r := *a
			r.Refused = true
			if cin != nil {
				_ = cin.AbortWith(&r)
			} else {
				_ = in.Reset()
			}
			hop(link.HopEvent{Kind: link.HopAnswered, Latency: time.Since(t0), Err: &r})
		}
		if c.Hops >= maxHops {
			refuse(&link.Abort{Code: link.CodeHopLimit, Msg: fmt.Sprintf("the path crossed %d hops (MaxHops %d)", c.Hops, maxHops)})
			return
		}
		ctx, cancel := context.WithCancel(link.ContextWithChain(context.Background(), link.Chain{Trace: c.Trace, Hops: c.Hops + 1}))
		defer cancel()
		if cfg.AnswerTimeout > 0 {
			var stop context.CancelFunc
			ctx, stop = context.WithTimeout(ctx, cfg.AnswerTimeout)
			defer stop()
		}
		inDone := doneOf(in)
		if inDone != nil {
			go func() {
				select {
				case <-inDone:
					cancel()
				case <-ctx.Done():
				}
			}()
		}
		ended := func() bool { return inDone != nil && isClosed(inDone) }
		out, err := route(ctx, peer, header, in)
		if err != nil {
			var ra *link.Abort
			switch {
			case ended():
				_ = in.Close() // its opener gave up: nothing to answer, but release it here
			case errors.As(err, &ra):
				refuse(&link.Abort{Code: ra.Code, Msg: ra.Msg})
			case errors.Is(err, ErrDraining) || errors.Is(err, link.ErrGoAway):
				refuse(&link.Abort{Code: link.CodeDraining, Msg: err.Error()})
			case errors.Is(ctx.Err(), context.DeadlineExceeded):
				refuse(&link.Abort{Code: link.CodeTimeout, Msg: "no route within the answer timeout"})
			default:
				refuse(&link.Abort{Code: link.CodeNoRoute, Msg: err.Error()})
			}
			return
		}
		holdEnds(in, out)
		j := &joint{c: [2]net.Conn{in, out}, left: 2, obs: cfg.Observer, chain: c, pending: true}
		if traceOn {
			traceStart(j)
		}
		j.dir(0)
		var pathLen uint8
		if cout, ok := out.(ChainSession); ok {
			err = cout.Answered(ctx)
			pathLen = cout.PathLen()
		}
		if err == nil {
			if cin != nil {
				_ = cin.AcceptPath(inc(pathLen))
			}
			hop(link.HopEvent{Kind: link.HopAnswered, Latency: time.Since(t0), Moved: j.movedBytes})
			j.answered(true)
			return
		}
		var a *link.Abort
		switch {
		case ended():
			_ = out.Close()
		case errors.As(err, &a):
			a = passed(a)
			refuse(a)
		case errors.Is(err, context.DeadlineExceeded):
			a = &link.Abort{Code: link.CodeTimeout, Msg: fmt.Sprintf("no answer within %v", cfg.AnswerTimeout)}
			j.abort(out, &link.Abort{Code: link.CodeTimeout, Msg: a.Msg})
			refuse(a)
		default:
			a = abortOf(err)
			j.abort(out, a)
			refuse(a)
		}
		if a != nil {
			j.fail(a)
		}
		j.answered(false)
	}
}

// doneOf is c's Done channel when it has one (link and quiclink sessions).
func doneOf(c net.Conn) <-chan struct{} {
	if d, ok := c.(interface{ Done() <-chan struct{} }); ok {
		return d.Done()
	}
	return nil
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func inc(h uint8) uint8 {
	if h < 255 {
		h++
	}
	return h
}

// passed is a one hop further.
func passed(a *link.Abort) *link.Abort {
	p := *a
	p.Hops = inc(p.Hops)
	return &p
}

// abortOf is the Abort a join sends on after err ended one side (as
// link's join): an *link.Abort one hop further, a plain reset as
// CodeUnspecified one hop further, a drain's deadline here as
// CodeDrainDeadline, a deadline as CodeTimeout, anything else as
// CodeConnLost.
func abortOf(err error) *link.Abort {
	var a *link.Abort
	switch {
	case errors.As(err, &a):
		return passed(a)
	case errors.Is(err, link.ErrReset):
		return &link.Abort{Code: link.CodeUnspecified, Hops: 1}
	case errors.Is(err, link.ErrDrainDeadline):
		return &link.Abort{Code: link.CodeDrainDeadline, Msg: "drain deadline"}
	case !errors.Is(err, link.ErrConnClosed) && errors.Is(err, os.ErrDeadlineExceeded):
		return &link.Abort{Code: link.CodeTimeout, Msg: "write deadline"}
	default:
		return &link.Abort{Code: link.CodeConnLost, Msg: err.Error()}
	}
}

// joint is two conns joined: [0] toward the origin, [1] onward.
type joint struct {
	c     [2]net.Conn
	obs   link.Observer
	chain link.Chain
	done  func(error)

	mu      sync.Mutex
	left    int
	n       [2]int64
	first   time.Time // the first byte [1]->[0] written (HopEvent.FirstOut)
	err     error
	pending bool // Forward waits for the onward answer: direction 0's failure waits (held)
	held    func()
	over    [2]bool         // direction i ended (ended took it)
	moved   [2]atomic.Int64 // bytes written [0]->[1] and [1]->[0] (HopEvent.Moved)
	// syncing: a direction's CloseWrite onto a link session waits for its
	// Sync; the other direction's clean end waits meanwhile (fin).
	syncing bool
	fin     func()
	cut     *link.Abort // the abort of a conn left to the direction writing it (cutLater)
	tr      traceState  // linktrace builds only (trace_on.go)
}

// movedBytes is link.HopEvent.Moved.
func (j *joint) movedBytes() (in, out int64) { return j.moved[0].Load(), j.moved[1].Load() }

// connWriter writes into a joined conn and keeps its write error; a
// *link.Session takes a batch with one flush. Toward the origin it notes
// the first byte written (j: nil after it, and in the other direction).
type connWriter struct {
	c     net.Conn
	err   error
	j     *joint
	moved *atomic.Int64
	tj    *joint // linktrace: the client's bytes onto the session, each write a Copy
	jc    *joint // linktrace: the session's bytes onto the client, each write a D1Copy
}

func (w *connWriter) Write(p []byte) (int, error) {
	logged := traceOn && w.tj != nil && traceCopy(w.tj)
	n, err := w.c.Write(p)
	if err != nil {
		w.err = err
	}
	w.wrote(int64(n), logged)
	if traceOn && w.jc != nil {
		traceJC(w.jc, "D1Copy", "ok", map[bool]int{true: 1, false: 0}[err == nil])
	}
	return n, err
}

// wrote counts n bytes written; logged: their Copy was logged before the
// write (traceCopy).
func (w *connWriter) wrote(n int64, logged bool) {
	if n > 0 {
		w.moved.Add(n)
		if traceOn && w.tj != nil && !logged {
			traceJoin(w.tj, "Copy", 0) // after the client's Lost: rejected
		}
	}
	if w.j != nil && n > 0 {
		w.j.mu.Lock()
		w.j.first = time.Now()
		w.j.mu.Unlock()
		w.j = nil
	}
}

func (w *connWriter) WriteBuffers(b [][]byte) (int64, error) {
	var n int64
	var err error
	logged := traceOn && w.tj != nil && traceCopy(w.tj)
	if s := native(w.c); s != nil {
		n, err = linkhook.WriteBuffers(s, b)
	} else {
		for _, p := range b {
			var k int
			k, err = w.c.Write(p)
			n += int64(k)
			if err != nil {
				break
			}
		}
	}
	if err != nil {
		w.err = err
	}
	w.wrote(n, logged)
	if traceOn && w.jc != nil {
		traceJC(w.jc, "D1Copy", "ok", map[bool]int{true: 1, false: 0}[err == nil])
	}
	return n, err
}

// dir starts direction i: c[i]'s bytes to c[1-i].
func (j *joint) dir(i int) {
	src := j.c[i]
	w := &connWriter{c: j.c[1-i], moved: &j.moved[i]}
	if i == 1 {
		w.j = j
	}
	if traceOn && traceClient(j, src) {
		w.tj = j
	}
	if traceOn && traceToClient(j, i) {
		w.jc = j
	}
	end := func(n int64, err error) { j.ended(i, n, err, w.err) }
	if s, ds := linkOf(src), linkOf(w.c); s != nil && ds != nil {
		// src's peer's reset goes on to dst at once, ahead of the bytes
		// still to copy, counting every byte dst gets, as link's own join
		// does: a far end that never reads learns of it (spec/RelayedClose.tla
		// JAhead, ResetTakesEffect, mutant stuck-reader-blocks-reset)
		linkhook.ResetAhead(s, ds, func(err error) { j.fail(abortOf(err)) })
	}
	if s := native(src); s != nil {
		linkhook.Pump(s, w, end)
		return
	}
	if ds := linkOf(w.c); ds != nil {
		go j.watch(i, src, ds)
	}
	go func() {
		buf := copyBufs.Get().(*[]byte)
		n, err := io.CopyBuffer(w, struct{ io.Reader }{src}, *buf) // no WriterTo: write errors stay w's
		copyBufs.Put(buf)
		end(n, err)
	}()
}

// copyBufs are the copy buffers of conns spliced without Pump: a link
// data chunk each (link.MaxChunk), so a read fills one data frame;
// io.Copy's 32 KiB took twice the frames, and its buffer per direction
// was garbage at each session's end.
var copyBufs = sync.Pool{New: func() any { b := make([]byte, link.MaxChunk); return &b }}

func (j *joint) answered(ok bool) {
	j.mu.Lock()
	j.pending = false
	held := j.held
	j.held = nil
	j.mu.Unlock()
	if ok {
		j.dir(1)
	} else {
		j.finish()
	}
	if held != nil {
		held()
	}
}

func (j *joint) fail(a *link.Abort) {
	j.mu.Lock()
	if j.err == nil {
		j.err = a
	}
	j.mu.Unlock()
}

func (j *joint) failed() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.err != nil
}

// abort ends c with a: AbortWith on a ChainSession, Reset on a Session,
// an RST on a TCP conn, else Close.
func (j *joint) abort(c net.Conn, a *link.Abort) {
	j.fail(a)
	if traceOn && traceClient(j, c) {
		traceJoin(j, "Lost", 0)
	}
	switch v := c.(type) {
	case ChainSession:
		_ = v.AbortWith(a)
	case Session:
		_ = v.Reset()
	case *net.TCPConn:
		_ = v.SetLinger(0)
		_ = v.Close()
	default:
		_ = c.Close()
	}
}

// cleanClose reports whether werr says only that dst was closed (by its
// peer whole, or here): no failure to pass on. net.ErrClosed is never
// one: quic-go's connection errors (idle timeout, a peer's or a drain's
// close, a stateless reset) are net.ErrClosed, and a cut taken for a
// close ends the session upstream cleanly with bytes missing.
func cleanClose(werr error) bool {
	return errors.Is(werr, io.ErrClosedPipe) && !errors.Is(werr, net.ErrClosed) &&
		!errors.Is(werr, link.ErrReset) && !errors.Is(werr, link.ErrConnClosed)
}

func (j *joint) ended(i int, n int64, err, werr error) {
	j.mu.Lock()
	j.n[i] = n
	if i == 0 && j.pending && (err != nil || werr != nil) {
		j.held = func() { j.ended(i, n, err, werr) }
		j.mu.Unlock()
		return
	}
	j.over[i] = true
	j.mu.Unlock()
	src, dst := j.c[i], j.c[1-i]
	if a := j.takeCut(); a != nil && err == nil && werr == nil {
		// the other direction's write or end onto src failed (src was
		// cut) and left dst's abort to this one: src's bytes went on,
		// then its end, then the failure (spec/RelayedClose.tla D1End
		// with d0 held)
		j.closeWrite(dst)
		j.abort(dst, a)
		j.finish()
		return
	}
	switch {
	case werr != nil:
		switch {
		case cleanClose(werr):
			// dst's peer closed it whole: src's close waits for the
			// other direction's last bytes to src (it ends src, and
			// finish closes both; spec/JoinClose.tla TailDelivered,
			// TestJoinWholeCloseDeliversTheTail, TestPeerWholeCloseDeliversTheTail)
			now := !j.failed() && j.otherOver(i)
			if traceOn {
				traceWholeClose(j)
			}
			if traceOn && traceToClient(j, 1-i) {
				traceJC(j, "D0Fail", "now", map[bool]int{true: 1, false: 0}[now])
			}
			if now {
				_ = src.Close()
			}
		case !errors.Is(werr, link.ErrConnClosed) && errors.Is(werr, os.ErrDeadlineExceeded):
			a := &link.Abort{Code: link.CodeTimeout, Msg: "write deadline"}
			j.abort(src, a)
			j.abort(dst, a)
		case readsEnd(dst) && j.cutLater(i, abortOf(werr)):
			// the session dst was cut while the direction from it still
			// runs (its reads end): that one ends src after the bytes dst
			// read (spec/RelayedClose.tla TailDelivered, D0Fail held,
			// mutant abort-at-write-fail), also behind a wrapper without
			// Unwrap (a relay's budgeted leg) and on a quiclink session
		default:
			j.abort(src, abortOf(werr))
		}
	case err != nil:
		j.abort(dst, abortOf(err))
	case j.failed():
	default:
		if traceOn && traceToClient(j, i) { // spec/TraceJoinClose.tla D1End
			traceJC(j, "D1End", "kind", map[bool]string{true: "close", false: "fin"}[linkOf(src) != nil && isClosed(linkOf(src).Done())])
		}
		s, ds := linkOf(src), syncerOf(dst)
		whole := s != nil && isClosed(s.Done())
		if whole || s != nil && ds != nil && linkOf(dst) == nil {
			// the peer closed it whole, or its FIN ended it after our
			// CloseWrite: held while that one syncs (review r2 finding 1).
			// Its end is still acknowledged only once dst's far end took
			// it (FeatureEndAck; relay-core TestConnIsANetConn/BasicIO hung
			// on the agent's Close when this closed dst without).
			// The session's FIN onto a conn that syncs it too (a quiclink
			// session: a QUIC far end) is such an end before the session
			// ended whole as well (our CloseWrite still to come): passed
			// with a sync of its own and no hold, the app read it while its
			// own FIN was on the wire (spec/HopHold.tla HopHoldConc.cfg,
			// mutant sync-no-hold; TestJoinHoldsAnEndOntoASyncingApp). The other way never holds: the app's end waits
			// for no end onto the app (mutant hold-app-fin).
			end := func() {
				if ds != nil {
					if err := ds.CloseWriteSync(); err != nil {
						if !readsEnd(dst) || !j.cutLater(i, abortOf(err)) { // as sync's
							j.abort(src, abortOf(err))
						}
					} else {
						ackEnd(src)
					}
				}
				switch {
				case whole && s.Err() != nil:
					// src was cut after its FIN (its peer's reset after
					// its end, its connection's end): the failure goes on
					// after the FIN, never as a clean whole close, which
					// dst's peer would read as its peer's close and so
					// as success (spec/RelayedClose.tla ResetIsAbort,
					// mutant reset-after-fin-closes; pipe
					// TestReceiverStopsEarly/relayed)
					if ds == nil {
						j.closeWrite(dst)
					}
					j.abort(dst, abortOf(s.Err()))
				case whole && !j.otherOver(i):
					if traceOn && traceClient(j, dst) {
						traceJoin(j, "Closed", 0) // spec/TraceHopHold.tla JointDone: a close before the app's end was acknowledged is rejected
					}
					_ = dst.Close() // src closed whole while the direction from dst still reads it: its reads end here
				case ds == nil:
					// the other direction ended (its sync passes on the ENDACK
					// of dst's own end, then finish closes dst): a close here,
					// before that ENDACK, is a reset to dst's peer when dst is
					// a session (link Session.Close's nack; spec/HopHold.tla
					// CloseAfterAck, mutant close-at-end)
					j.closeWrite(dst)
				}
				if ds == nil { // onto a conn that acknowledges nothing: passed on is acknowledged (spec/HopHold.tla, mutant held-end-no-ack)
					ackEnd(src)
				}
			}
			if j.hold(end, whole) {
				return
			}
			end()
		} else if ds != nil {
			j.sync(i, src, dst, ds)
			return
		} else if j.hold(func() { j.closeWrite(dst); ackEnd(src) }, false) {
			return
		} else {
			j.closeWrite(dst)
			ackEnd(src)
		}
	}
	j.finish()
}

// readsEnd reports whether c's reads end once it was cut: a link session
// (followed through Unwrap) or a session with Done (a quiclink one, a
// wrapper passing Done on); a plain conn's may wait for ever. Such a
// session's CloseWriteSync fails only once it was reset or its
// connection ended (its Done may close a moment later).
func readsEnd(c net.Conn) bool { return linkOf(c) != nil || doneOf(c) != nil }

// cutLater reports whether direction i, whose write or end onto its
// destination failed because that was cut, leaves the abort of its
// source (a) to the other direction, which still runs: that one aborts
// it after the bytes it reads from the cut destination, never before
// (spec/RelayedClose.tla D0Fail held; link's joint.cutLater).
func (j *joint) cutLater(i int, a *link.Abort) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.over[1-i] {
		return false
	}
	j.cut = a
	return true
}

// takeCut is the abort cutLater left, nil when none.
func (j *joint) takeCut() *link.Abort {
	j.mu.Lock()
	defer j.mu.Unlock()
	a := j.cut
	j.cut = nil
	return a
}

// otherOver reports whether the direction other than i ended.
func (j *joint) otherOver(i int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.over[1-i]
}

// watch aborts src once the connection of the session its bytes go to
// ended: src's copy may wait on src for ever, an idle client that already
// read the peer's FIN (spec/Join.tla Lost, LostEnds; review r2 Join 2).
// The peer's own end of the session (an answer, a refusal, a reset, its
// close) is not watch's: the direction reading the session ends src for
// it, or Forward answers it, and a second abort would reset what that
// sent (relay-core TestChainInbandEdges: an in-band refusal, then EOF).
// While the direction from ds to src (direction i's other) still runs, it
// ends src instead, after the bytes ds read: a session cut after its
// peer's FIN reads them, then io.EOF (spec/RelayedClose.tla).
// Once src's own end is being passed on (direction i ended), its sync says
// whether the far end took it: one that took it and left ends the
// connection before the sync passed its ENDACK on.
func (j *joint) watch(i int, src net.Conn, ds *link.Session) {
	<-ds.Done()
	if err := ds.Err(); errors.Is(err, link.ErrConnClosed) && j.otherOver(i) && !j.otherOver(1-i) {
		j.abort(src, abortOf(err))
	}
}

// closeWrite ends dst's writes: CloseWrite, else Close.
func (j *joint) closeWrite(dst net.Conn) {
	if cw, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	} else {
		_ = dst.Close()
	}
}

// sync closes ds's writes and ends the direction src -> ds once that
// CloseWrite reached the peer (Session.CloseWriteSync): a clean end at src only
// then; a connection that ends first aborts src (spec/Join.tla, relay-core finding 23). The other
// direction's clean end waits (hold) until the next hop's receipt, so src reads no EOF while
// its own tail may still be lost. A sync that fails because dst was cut
// while the direction from dst still runs leaves src's abort to that one
// (cutLater), after the bytes it reads.
func (j *joint) sync(i int, src, dst net.Conn, ds endSyncer) {
	j.mu.Lock()
	j.syncing = true // before the CloseWrite: the peer's FIN after it is held
	if traceOn {
		traceJoin(j, "CloseWrite", 0)
	}
	j.mu.Unlock()
	go func() {
		// the ping with the CLOSE: a drained connection closes once the
		// session ended, and a ping after that close never goes (spec/Join.tla
		// DrainNeverResets)
		// The hold ends at the next hop's receipt, never at the far end's
		// ENDACK: with FINs crossing, two joins each held the end the
		// other's ENDACK waits for (spec/HopHold.tla, mutant hold-until-ack).
		if h := linkhook.Joint.Load(); h != nil {
			(*h)("sync", src)
		}
		var err error
		if r, ok := ds.(receiptSyncer); ok { // a link session, a quiclink one (ALPNEndAck)
			err = r.CloseWriteSyncReceived(func() { j.unhold(true, true) })
		} else {
			err = ds.CloseWriteSync()
		}
		if err != nil {
			if !readsEnd(dst) || !j.cutLater(i, abortOf(err)) { // spec/RelayedClose.tla D0Fail held, mutant abort-at-sync-fail
				j.abort(src, abortOf(err))
			}
		} else {
			if traceOn {
				traceJoin(j, "Acked", 0) // spec/TraceHopHold.tla: the far end's ENDACK
			}
			ackEnd(src) // the far end took it: so did this hop (FeatureEndAck)
			if n, ok := src.(EndNotifier); ok {
				n.EndDelivered()
			}
			if s := linkOf(src); s != nil && isClosed(s.Done()) && s.Err() != nil {
				// src was cut after its FIN while it synced: the failure
				// goes on after it (spec/RelayedClose.tla JAck, ResetIsAbort)
				j.abort(dst, abortOf(s.Err()))
			}
		}
		j.unhold(err == nil, false)
		if h := linkhook.Joint.Load(); h != nil {
			(*h)("synced", src)
		}
		j.finish()
	}()
}

// unhold ends sync's hold, once: the held end runs when ok, else it only
// ends. From the sync's receipt callback (async) the held end runs on its
// own goroutine: it may wait for its app's read (a QUIC far end
// acknowledges there), and an app that reads only once its own
// CloseWriteSync returned waits for this sync to return and pass its
// ENDACK on (spec/HopHold.tla HopHoldSeq.cfg NoStuck, mutant
// hold-in-receipt; quiclink TestEndAckRelayedCloseSequentialApp).
func (j *joint) unhold(ok, async bool) {
	j.mu.Lock()
	if !j.syncing {
		j.mu.Unlock()
		return
	}
	j.syncing = false
	if traceOn && ok {
		n := 0
		if async {
			n = 1 // the next hop's receipt: the far end's ENDACK may still fail (spec/TraceJoin.tla AckLost)
		}
		traceJoin(j, "Synced", n)
	}
	fin := j.fin
	j.fin = nil
	j.mu.Unlock()
	if fin == nil {
		return
	}
	end := func() {
		if ok {
			fin()
		}
		j.finish()
	}
	if async {
		go end()
	} else {
		end()
	}
}

// hold keeps a clean end (end) while the other direction syncs: false
// when none does. whole: the session ended whole (the trace's Fin n 2 when
// nothing syncs: the client is closed, its direction ends with no FIN of
// its own, spec/TraceJoin.tla FinWhole).
func (j *joint) hold(end func(), whole bool) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if traceOn {
		n := 0
		if j.syncing {
			n = 1
		} else if whole {
			n = 2
		}
		traceJoin(j, "Fin", n)
	}
	if !j.syncing {
		return false
	}
	j.fin = end
	if h := linkhook.Joint.Load(); h != nil {
		(*h)("held", nil)
	}
	return true
}

func (j *joint) finish() {
	j.mu.Lock()
	j.left--
	last, err, n, first := j.left == 0, j.err, j.n, j.first
	if traceOn && last && err == nil {
		traceJoin(j, "Finish", 0)
		traceJoin(j, "Closed", 0) // spec/TraceHopHold.tla JointDone
	}
	j.mu.Unlock()
	if !last {
		return
	}
	_ = j.c[0].Close() // both directions ended: release them (a Node's Drain waits for its sessions' Close)
	_ = j.c[1].Close()
	if j.obs != nil {
		j.obs.Hop(link.HopEvent{Kind: link.HopEnded, Chain: j.chain, Err: err, In: n[0], Out: n[1], FirstOut: first})
	}
	if j.done != nil {
		j.done(err)
	}
}
