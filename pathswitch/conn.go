// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"sync"
	"time"
)

// Stream is one path stream (an epoch): a link session through the relay,
// or a QUIC stream on a direct connection. Its bytes arrive in order or
// not at all; the path layer needs nothing else of it.
type Stream interface {
	io.Reader
	io.Writer
	// CloseWrite ends the stream's send side after what was written (FIN).
	CloseWrite() error
	// Reset ends the stream both ways at once; what is in flight is lost.
	Reset() error
}

const (
	abNone  = iota
	abLocal // this end reset the session; it lingers until the peer has it
	abPeer  // the peer's ABORT taken
)

// clock: the time waitHeard and waitFor bound their waits by: the real
// one, or a test's that it steps (fakeClock), so that a test of a bound
// does not depend on how fast a loaded machine runs it.
type clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) (stop func() bool)
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }
func (realClock) AfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

// Conn is one end of a session's byte stream over a sequence of path
// streams (doc.go). Read, Write, CloseWrite, Close and Abort are safe for
// concurrent use; Move (client) and Attach (server) are the switch.
type Conn struct {
	cfg    Config
	clk    clock  // the time Close's and WaitAcked's bounds run on (waitHeard)
	w      uint64 // the window: Config.Window, grown to Config.MaxWindow (spec w)
	grow   growth
	client bool

	mu   sync.Mutex
	cond *sync.Cond
	cur  *pstream
	old  []*pstream // the client's streams it left, reset once both RESUMEs are in
	ep   uint64     // the newest epoch

	// send (spec S): buf holds the positions [acked, hi); END is position hi once closed.
	buf            ring
	acked, nxt, hi uint64
	closed, sWait  bool
	// receive (spec R)
	rbuf       ring
	rcvd, rAck uint64
	ackAt      time.Time // when the last ACK went (ackEvery)
	ackTimer   bool      // a timer runs for the ACK that ackEvery holds back
	rEnd       bool
	rEOF       bool   // this end's application read the END (Read's io.EOF): only then is it acknowledged
	rEndHere   bool   // the END was taken on the current stream, or the count that opened it (OPEN, RESUME) had it: only then may an ACK on it count the END (ackPos)
	rShut      bool   // this end's application closed its reading (CloseRead, Close)
	rLost      bool   // its reading closed with bytes unread, or bytes came after: the END is never acknowledged
	heard      uint64 // frames read from the peer (Config.Linger's silence)

	ab     int
	err    error         // set once: why Read and Write fail
	gone   bool          // the session's streams are released
	done   chan struct{} // closed with gone
	detach *time.Timer
	tr     traceState
}

type pstream struct {
	s      Stream
	r      *bufio.Reader
	epoch  uint64
	path   string
	ctrl   [][]byte // frames this stream sends first: OPEN, RESUME, ABORT
	abSent bool     // this end's ABORT went on it, after its bytes (spec SSendAbort)
	dead   bool     // its frames are ignored from now on (spec Kill)
	ended  bool     // released (streamEnded ran)
	fin    bool     // the peer ended it with FIN after its clean end (the client's: it sends its own after)
}

// Client starts the dialling end of a session on its first stream
// (epoch 1, relayed), framed from its first byte.
func Client(first Stream, path string, cfg Config) *Conn { return start(first, path, cfg, true) }

// Server starts the answering end of a session on its first stream.
func Server(first Stream, path string, cfg Config) *Conn { return start(first, path, cfg, false) }

func start(first Stream, path string, cfg Config, client bool) *Conn {
	if cfg.Window <= 0 {
		cfg.Window = 1 << 20
	}
	cfg.Window = min(cfg.Window, maxWindow)
	cfg.MaxWindow = min(max(cfg.MaxWindow, cfg.Window), maxWindow)
	if cfg.Detach <= 0 {
		cfg.Detach = 30 * time.Second
	}
	if cfg.Linger <= 0 {
		cfg.Linger = 5 * time.Second
	}
	c := &Conn{cfg: cfg, clk: realClock{}, w: uint64(cfg.Window), client: client, ep: 1, done: make(chan struct{})} // #nosec G115 -- Window > 0 above
	c.cond = sync.NewCond(&c.mu)
	c.buf.max = cfg.MaxWindow                 // hi - acked <= w <= MaxWindow
	c.rbuf.max = cfg.MaxWindow + cfg.Window/2 // an ACK goes out while it holds at most Window/2
	ps := &pstream{s: first, r: bufio.NewReaderSize(first, 32<<10), epoch: 1, path: path}
	c.cur = ps
	c.run(ps)
	return c
}

func (c *Conn) run(ps *pstream) {
	go c.readLoop(ps)
	go c.writeLoop(ps)
}

func (c *Conn) end(client bool) string {
	if client {
		return "client"
	}
	return "server"
}

// sendable: the positions S may send, its bytes and the END once closed.
func (c *Conn) sendable() uint64 {
	if c.closed {
		return c.hi + 1
	}
	return c.hi
}

// rpos: R's count, its bytes and the END once this end's application
// took it: read it (io.EOF), or closed its reading with every byte read
// (spec DirectPath.tla EndRead): a peer's clean Close says
// the application here had the whole stream, not only this end's buffer.
func (c *Conn) rpos() uint64 {
	if c.rEnd && (c.rEOF || c.rShut && !c.rLost) {
		return c.rcvd + 1
	}
	return c.rcvd
}

// clean: both directions ended and acknowledged, the peer's END taken by
// this end's application (rpos).
func (c *Conn) clean() bool { return c.closed && c.acked == c.hi+1 && c.ackPos() == c.rcvd+1 }

// ackPos: the count an ACK on the current stream carries: rpos, its END
// only once taken on this stream or counted by the OPEN or RESUME that
// opened it. A count without the END makes the peer send it again from
// there, and an ACK of it before that END came exceeds what the peer sent
// on the stream, its protocol error (spec DirectPath.tla AckPos, AckSent,
// mutant ack-end-unsent; TestEndReadAfterMove).
func (c *Conn) ackPos() uint64 {
	if c.rEndHere {
		return c.rpos()
	}
	return c.rcvd
}

// opened: the count that opens a new stream (OPEN, RESUME); an END it
// leaves out comes again on the stream (ackPos).
func (c *Conn) opened() uint64 {
	n := c.rpos()
	c.rEndHere = n > c.rcvd
	return n
}

// left: this end's Close ended the session cleanly (shutdown(true)).
func (c *Conn) left() bool { return c.gone && c.err == io.ErrClosedPipe }

// Epoch returns the session's newest epoch.
func (c *Conn) Epoch() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ep
}

// Done is closed once the session is over: both directions ended and
// acknowledged, reset (either end), or detached past Config.Detach. After
// a clean end it waits for this end's last ACK and FIN to be written (at
// most Config.Detach), so that a caller dropping the stream on Done does
// not leave the peer waiting for that ACK (guard TestDoneAfterTheLastAck).
// Written is not arrived: a server whose program exits next, closing a QUIC
// connection that still resends what was lost, waits for its stream's read
// to end first, the client's FIN (spec Exit, mutant exit-at-fin).
// The client's waits for the server's FIN first, which says the server
// has everything (it closed too): the client alone can open a stream, so
// it ends last, opening another (OnStreamEnd) if its stream ends before
// that FIN (spec LeaveLast, CloseEnds; guard
// TestCloseAfterReattachEndsBeforeTheBound).
func (c *Conn) Done() <-chan struct{} { return c.done }

// Path returns the path of the session's current stream.
func (c *Conn) Path() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur.path
}

// Current returns the session's current stream while the session runs;
// nil once it was reset (either end), detached or ended. A caller carrying
// something beside the stream on its path (a direct path's datagrams,
// quiclink's) checks it per item, so that
// nothing of the session is taken after a reset however late the streams'
// cleanup comes, nor on a stream the session left.
func (c *Conn) Current() Stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil || c.gone {
		return nil
	}
	return c.cur.s
}

// Write hands bytes to the session; it blocks while the window holds W
// bytes the peer has not acknowledged (spec Write).
func (c *Conn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for n < len(p) {
		for c.err == nil && !c.closed && c.hi-c.acked >= c.w {
			c.grow.waiting++
			c.cond.Wait()
			c.grow.waiting--
		}
		if c.err != nil {
			return n, c.err
		}
		if c.closed {
			return n, fmt.Errorf("pathswitch: write after CloseWrite")
		}
		k := min(uint64(len(p)-n), c.w-(c.hi-c.acked))
		c.buf.push(p[n : n+int(k)]) // #nosec G115 -- k <= len(p)-n
		c.hi += k
		n += int(k) // #nosec G115 -- k <= len(p)-n
		c.traceN("Write", c.end(c.client), 0, k)
		c.cond.Broadcast()
	}
	return n, nil
}

// Written is the count of bytes handed to Write so far: the position
// WaitAcked waits for to have the peer hold every one of them.
func (c *Conn) Written() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hi
}

// WaitAcked waits until the peer acknowledged every byte below n (ACK,
// RESUME: it holds them), at most d, at most Config.Linger with nothing
// heard, and at most Config.Detach with no acknowledgement advancing: a
// peer that keeps answering but acknowledges nothing holds it no longer
// than that, whatever d (the progress rule of link
// spec/RelayedClose.tla, mutant liveness-counts-as-progress; relay
// TestNF1DirectModelBindings held a Close 600 s); false
// when a bound passed or the session failed first. A client whose peer takes a Move only once it holds some
// of the session's first bytes (a TLS handshake, whose key makes the
// token) moves after WaitAcked of them, never before: a Move leaves the
// bytes not yet sent to the new stream (spec DirectPath.tla Proof, mutant
// move-before-proof; TestWaitAckedThenMove).
func (c *Conn) WaitAcked(n uint64, d time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.waitHeard(d, func() bool { return c.acked >= n || c.err != nil }, c.cfg.Detach)
	return c.acked >= n
}

// Read reads the peer's bytes; io.EOF after its END. Bytes this end took
// stay readable after a reset (the peer freed them on this end's ACK, so
// its application holds them delivered: spec DirectPath.tla TakenRead;
// relay PIPEMATRIX defect 1, TestResetKeepsACleanDirection), then the
// reset's error, or io.EOF if the peer's END came before it. After
// CloseRead or Close it returns net.ErrClosed, a Read already waiting
// too (spec CloseWakes, TestCloseWakesABlockedRead).
func (c *Conn) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.rbuf.len() == 0 && !c.rEnd && c.err == nil && !c.rShut {
		c.cond.Wait()
	}
	if c.rShut {
		return 0, net.ErrClosed
	}
	if c.rbuf.len() > 0 {
		a, b := c.rbuf.peek(0, min(len(p), c.rbuf.len()))
		n := copy(p, a) + copy(p[len(a):], b)
		c.rbuf.drop(n)
		c.traceN("Read", c.end(c.client), 0, uint64(n)) // #nosec G115 -- n >= 0
		c.wakeAck()
		return n, nil
	}
	if c.rEnd {
		if !c.rEOF {
			c.rEOF = true
			c.trace("ReadEOF", c.end(c.client), 0, 0, "") // spec AppEOF
			c.cond.Broadcast()                            // the END's ACK is due
		}
		return 0, io.EOF
	}
	return 0, c.err
}

// CloseRead ends this end's reading: a Read waiting returns
// net.ErrClosed at once, as every later one. The peer's bytes are still
// taken and acknowledged, then dropped; if any was dropped unread, its
// END is never acknowledged and the session ends reset (spec
// RCloseReset, Dropped), else its direction ends cleanly
// (spec RClose).
func (c *Conn) CloseRead() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeRead()
	return nil
}

// Dropped reports whether this end dropped bytes of the peer's unread
// (CloseRead or Close with bytes unread, or bytes that came after): the
// session can end only reset, and an Abort now sends that reset while
// the stream is up (relay's direct conn does, before its Close returns
// and the caller ends the transport).
func (c *Conn) Dropped() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rLost
}

// PeerEnded reports whether the peer's END came (this end took it): the
// peer's direction is over, so this end's Close ends the session without
// waiting on the peer. A caller that ends the transport after its Close
// waits for Done first, else its ACK of that END may not go out and the
// peer's Close fails (relay's direct conn).
func (c *Conn) PeerEnded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rEnd
}

func (c *Conn) closeRead() {
	if c.rShut {
		return
	}
	c.rShut = true
	c.rLost = c.rbuf.len() > 0
	c.rbuf = ring{max: c.rbuf.max} // nothing is kept for a reader that left
	c.trace("CloseRead", c.end(c.client), 0, 0, "")
	c.cond.Broadcast() // the Read waiting; an ACK may be due
}

// CloseWrite ends this end's direction: END after its last byte,
// retained and resent like data.
func (c *Conn) CloseWrite() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return c.err
	}
	c.closed = true
	c.cond.Broadcast()
	return nil
}

// Close ends the session: CloseRead (a Read waiting returns at once),
// CloseWrite, then it waits until the peer acknowledged every byte and
// the END and ended its own direction: with no total bound, at most
// Config.Detach with no acknowledgement advancing (a slow, live tail ends
// clean; frames heard, pings, are no progress: spec DirectPath.tla
// CloseKeepsLive, mutant total-bound, guard TestCloseSlowTailNotReset), and
// at most Config.Linger with nothing heard from the peer (it is gone: spec
// LingerOut). If the wait ran out, the session is reset (an ABORT, as
// TCP's RST); otherwise its streams end cleanly. After this end's Abort
// it returns at once and the reset lingers as Abort's. It returns nil
// only for a clean end, the peer holding every byte and the END; else
// why not (ErrReset, ErrDetached, ...): a nil Close after a reset told
// the writer its bytes arrived (TestCloseReportsAReset).
func (c *Conn) Close() (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeRead()
	defer func() {
		if !c.left() {
			err = c.err
		}
		c.trace("Close", c.end(c.client), 0, 0, closeWhy(err)) // spec TraceDirectPath.tla CloseTells
	}()
	if c.gone {
		return nil
	}
	if c.err == nil {
		c.closed = true
		c.cond.Broadcast()
		c.waitHeard(noBound, func() bool { return c.err != nil || c.acked == c.hi+1 && c.rEndHere }, c.cfg.Detach)
	}
	switch {
	case c.ab == abLocal:
		// this end reset the session: it lingers, answering the peer's
		// streams with the ABORT, until the peer has it or Config.Detach
		// (abort's timer; spec AbortBy, SAnswerAbort). A shutdown here
		// dropped an ABORT still in flight with its stream, and the peer
		// re-attached until its detach bound (TestAbortThenCloseLingers).
	case c.err != nil:
		c.shutdown(false)
	case c.clean():
		c.endClean()
	default:
		c.abort(ErrReset)
		c.waitFor(c.cfg.Linger, func() bool { return c.cur.ended || c.cur.abSent && len(c.cur.ctrl) == 0 })
		c.shutdown(false)
	}
	return nil
}

// closeWhy: the trace's x for what Close returned: "" (nil, the clean
// end), "reset" (ErrReset) or "error" (any other).
func closeWhy(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrReset):
		return "reset"
	}
	return "error"
}

// endClean ends a session clean at this end: both directions ended and
// acknowledged (shutdown(true)).
func (c *Conn) endClean() {
	c.err = io.ErrClosedPipe
	c.cond.Broadcast()
	c.shutdown(true)
}

// noBound is a waitHeard without a total bound (Close: only its stall
// and silence bounds).
const noBound = time.Duration(math.MaxInt64)

// waitHeard waits under c.mu until ok, at most d, at most Config.Linger
// with no frame heard from the peer, and (stall > 0) at most stall with
// no acknowledgement advancing; it reports ok().
func (c *Conn) waitHeard(d time.Duration, ok func() bool, stall time.Duration) bool {
	end := c.clk.Now().Add(d)
	a, since := c.acked, c.clk.Now()
	for !ok() {
		left := end.Sub(c.clk.Now())
		if c.acked != a {
			a, since = c.acked, c.clk.Now()
		}
		if stall > 0 {
			left = min(left, stall-c.clk.Now().Sub(since))
		}
		if left <= 0 {
			return false // d passed, or nothing acknowledged for stall
		}
		h := c.heard
		c.waitFor(min(c.cfg.Linger, left), func() bool { return ok() || c.heard != h || c.acked != a })
		if c.heard == h && c.acked == a && !ok() {
			return false // silent for Linger, or a bound passed
		}
	}
	return true
}

// waitFor waits under c.mu until ok or d passed. The timer's wake ends
// the wait itself (expired), never a clock read after the timer started:
// that deadline could still be ahead at the timer's one wake, and the
// wait then outlived d with nothing else to wake it
// (TestWaitAckedBoundHoldsOnAnIdleConn; link 9a31a62's test-race hang).
func (c *Conn) waitFor(d time.Duration, ok func() bool) {
	if ok() {
		return
	}
	expired := false // under c.mu
	stop := c.clk.AfterFunc(d, func() { c.mu.Lock(); expired = true; c.cond.Broadcast(); c.mu.Unlock() })
	defer stop()
	for !ok() && !expired {
		c.cond.Wait()
	}
}

// Abort resets the session (spec AbortBy): Write fails with ErrReset at
// both ends, this end's Read at once (once it returned the bytes taken)
// and the peer's once it returned every byte written here before Abort:
// this end still sends them, resent from the peer's count across any
// switch, then ABORT with their count (spec SSendAbort, ResetCounted;
// link's counted reset, WIRE.md section 5), so the peer reads them all,
// then ErrReset, never io.EOF. This end keeps answering every stream the
// session opens with the rest of its bytes and ABORT until the peer
// answered its ABORT or Config.Detach passed. A session clean at this
// end (both directions ended and acknowledged) is not reset: Abort ends
// it as Close does (spec AbortBy: no reset once Clean; a stop right after
// a clean Close, relay PIPEMATRIX defect 1, TestAbortAfterCleanKeepsTheTail).
func (c *Conn) Abort() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ab == abNone && !c.gone && c.clean() {
		c.endClean()
		return
	}
	c.abort(ErrReset)
}

func (c *Conn) abort(err error) {
	if c.gone || c.ab != abNone {
		return
	}
	if due, _ := c.ackIn(); due && !c.cur.dead { // what this end's program took, first: an END read, then a stop, leaves the peer's direction clean (spec Ack, then AbortBy)
		c.cur.ctrl = append(c.cur.ctrl, appendCount(nil, fAck, c.sentAck(c.cur)))
	}
	why := "" // the trace's: "unread", the reset of the peer's bytes or END this end's program never took (spec RCloseReset)
	if c.rLost || c.rEnd && c.rpos() == c.rcvd {
		why = "unread"
	}
	c.ab = abLocal
	c.fail(err)
	c.trace("Abort", c.end(c.client), 0, 0, why)
	time.AfterFunc(c.cfg.Detach, func() { c.mu.Lock(); c.shutdown(false); c.mu.Unlock() })
	c.cond.Broadcast()
}

func (c *Conn) fail(err error) {
	if c.err == nil {
		c.err = err
	}
	c.cond.Broadcast()
}

// shutdown releases the session's streams: cleanly (CloseWrite after the
// last frame) or reset.
func (c *Conn) shutdown(clean bool) {
	if c.gone {
		return
	}
	c.gone = true
	// Nothing is sent again: the timers below, and a caller, hold the session
	// for up to Config.Detach more, but not the up to MaxWindow of its bytes
	// (TestOverSessionHoldsNoBuffer).
	c.buf = ring{max: c.buf.max}
	if clean && (c.client || !c.cur.dead) { // the client may open another stream for the server's FIN
		time.AfterFunc(c.cfg.Detach, func() { c.mu.Lock(); c.closeDone(); c.mu.Unlock() })
	} else {
		c.closeDone()
	}
	c.fail(ErrReset)
	if c.detach != nil {
		c.detach.Stop()
	}
	for _, ps := range append(c.old, c.cur) {
		if clean && ps == c.cur && !ps.dead {
			continue // its writer sends FIN after its last frame
		}
		c.release(ps)
	}
	c.old = nil
	c.cond.Broadcast()
}

func (c *Conn) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// closeDone closes done once (under c.mu).
func (c *Conn) closeDone() {
	select {
	case <-c.done:
	default:
		close(c.done)
	}
}

// release ends ps and wakes its writer, which may wait for a frame or the
// server's FIN that ps no longer carries (TestCleanCloseThenStreamDiesEndsTheWriter).
func (c *Conn) release(ps *pstream) {
	if !ps.ended {
		ps.ended, ps.dead = true, true
		_ = ps.s.Reset()
		c.cond.Broadcast()
	}
}

// Move opens the session on a new stream (client only; spec Open:
// Fallback once the current stream ended, a Move while it lives): OPEN
// with the next epoch, this end's count of the peer's bytes and
// token(epoch), the peer's proof that the stream is this session's (the
// caller's: an exporter of the session's TLS bound to the epoch). The
// client reads only the new stream from now on and sends its data on it
// once the peer's RESUME came, then resets the streams it left.
func (c *Conn) Move(s Stream, path string, token func(epoch uint64) []byte) (uint64, error) {
	if !c.client {
		return 0, ErrNotClient
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gone && !(c.left() && c.cur.ended && !c.isDone()) || c.ab == abPeer {
		_ = s.Reset()
		return 0, c.err
	}
	e := c.ep + 1
	tok := token(e)
	if len(tok) > maxToken {
		_ = s.Reset()
		return 0, fmt.Errorf("pathswitch: token of %d bytes", len(tok))
	}
	ps := &pstream{s: s, r: bufio.NewReaderSize(s, 32<<10), epoch: e, path: path}
	n := c.opened()
	ps.ctrl = [][]byte{appendOpen(nil, e, n, tok)}
	c.ep = e
	c.rAck = n
	c.sWait = true // an aborting end too: the rest of its bytes go from the RESUME
	if !c.cur.ended {
		c.old = append(c.old, c.cur)
	}
	c.cur = ps
	c.stopDetach()
	c.trace("Open", "client", e, 0, path)
	c.run(ps)
	c.cond.Broadcast()
	return e, nil
}

// Open is the first frame of a stream the client opened (ReadOpen).
type Open struct {
	Epoch uint64 // the epoch Move opened the stream with (Attach refuses one not newer: ErrStaleEpoch)
	Token []byte // the Move's token(Epoch), for the caller to find and check its session
	rcvd  uint64
	s     Stream
	r     *bufio.Reader
}

// ReadOpen reads the OPEN a new stream starts with, so that the caller
// finds its session by the token and calls Attach (or Refuse).
func ReadOpen(s Stream) (Open, error) {
	r := bufio.NewReaderSize(s, 32<<10)
	var buf []byte
	f, err := readFrame(r, &buf)
	if err != nil {
		return Open{}, err
	}
	if f.t != fOpen {
		return Open{}, fmt.Errorf("%w: a stream starting with %q", ErrProtocol, f.t)
	}
	return Open{Epoch: f.epoch, Token: f.token, rcvd: f.n, s: s, r: r}, nil
}

// Refuse answers an OPEN for no session the caller knows with ABORT,
// counting what the client holds (the OPEN's count: the rest went with
// the session): the client's session is reset (its peer lost it) and an
// aborting client stops lingering. The ABORT goes with the stream's FIN,
// not a Reset, which loses what is in flight: the client, seeing only a
// dead stream, would open another (TestRefusedOpenEndsAtTheFirstStream).
func Refuse(o Open) {
	_, _ = o.s.Write(appendCount(nil, fAbort, o.rcvd))
	_ = o.s.CloseWrite()
}

// Attach takes the client's new stream (server only; spec TakeOpen, and
// Resume of the other direction): it answers RESUME with this end's count
// and sends its own bytes from the client's, reading only this stream
// from now on. An epoch not newer than the session's is refused
// (ErrStaleEpoch: a replayed OPEN), the stream left to the caller.
func (c *Conn) Attach(o Open, path string) error {
	if c.client {
		return ErrNotClient
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if o.Epoch <= c.ep {
		return ErrStaleEpoch
	}
	if c.left() {
		// this end left after its clean end: its count and FIN, so that a
		// client whose stream died before them ends cleanly too (spec
		// RLeftAnswer, SLeftAnswer; guard TestCloseLeftAnswersAReattach)
		c.ep = o.Epoch
		c.trace("Attach", "server", o.Epoch, o.rcvd, "left")
		go answerLeft(o, appendCount(nil, fResume, c.rpos()), c.cfg.Detach)
		return nil
	}
	if c.gone || c.ab == abPeer {
		Refuse(o)
		return c.err
	}
	if o.rcvd < c.acked || o.rcvd > c.sendable() {
		c.abort(fmt.Errorf("%w: OPEN resumes at %d, outside [%d, %d]", ErrProtocol, o.rcvd, c.acked, c.sendable()))
		Refuse(o)
		return c.err
	}
	ps := &pstream{s: o.s, r: o.r, epoch: o.Epoch, path: path}
	c.ep = o.Epoch
	// the stream this end leaves: nothing more is read from it or sent
	// on it (the peer reads only the new one)
	c.release(c.cur)
	c.cur = ps
	c.stopDetach()
	c.trace("Attach", "server", o.Epoch, o.rcvd, "")
	// an aborting end too: its count, then the rest of its bytes from the
	// client's and its ABORT (spec RAnswer, SSendAbort)
	c.rAck = c.opened()
	ps.ctrl = [][]byte{appendCount(nil, fResume, c.rAck)}
	c.nxt = o.rcvd
	c.free(o.rcvd)
	c.run(ps)
	c.cond.Broadcast()
	return nil
}

// answerLeft writes a left end's answer and FIN on o's stream, then reads
// it to the client's FIN (sent after it took this one's, so the reset
// after it drops nothing), at most d.
func answerLeft(o Open, resume []byte, d time.Duration) {
	t := time.AfterFunc(d, func() { _ = o.s.Reset() })
	defer t.Stop()
	if _, err := o.s.Write(resume); err == nil {
		_ = o.s.CloseWrite()
		_, _ = io.Copy(io.Discard, o.r)
	}
	_ = o.s.Reset()
}

// free drops the positions below n from the send buffer (spec: acked).
func (c *Conn) free(n uint64) {
	if n <= c.acked {
		return
	}
	k := min(n, c.hi) - c.acked
	c.buf.drop(int(k)) // #nosec G115 -- k <= hi-acked <= W, an int
	c.acked = n
	c.cond.Broadcast()
}

// armDetach starts the detach bound of ps, the current stream, which
// ended: the session gives up (ErrDetached) unless a new stream comes or
// Progress restarts the bound first. A timer stopped by Progress whose
// function already waits for c.mu finds itself replaced and does nothing.
func (c *Conn) armDetach(ps *pstream) {
	var t *time.Timer
	t = time.AfterFunc(c.cfg.Detach, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.cur == ps && c.detach == t {
			c.fail(ErrDetached)
			c.shutdown(false)
		}
	})
	c.detach = t
}

// Progress tells a session waiting for its next stream (its stream died:
// the detach bound runs) that the path bringing it still delivers: the
// caller calls it for each record or chunk of bytes that path brings for
// this session before the new stream's OPEN (a relay's backlog ahead of
// it). Progress is exactly such a call: it restarts the detach bound, so
// the session gives up (ErrDetached) only after Config.Detach with no
// progress, never a fixed time after its stream died (a slow handover
// completes, a dead one ends within Detach; TestHandoverProgressOutlivesDetach,
// TestHandoverNoProgressGivesUp). A no-op while the session has a live
// stream, or once it ended. Abort's and Close's waits keep their bounds.
func (c *Conn) Progress() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.detach != nil && !c.gone {
		c.detach.Stop()
		c.armDetach(c.cur)
	}
}

func (c *Conn) stopDetach() {
	if c.detach != nil {
		c.detach.Stop()
		c.detach = nil
	}
}

// streamEnded: ps failed (read or write error, a reset by the peer or
// the path).
func (c *Conn) streamEnded(ps *pstream, err error) {
	if ps.ended {
		return
	}
	cur := ps == c.cur
	if cur && c.client && c.clean() && c.ab == abNone && !c.isDone() {
		if errors.Is(err, io.EOF) { // the server's FIN: this end sends its own and is done
			ps.fin = true
			c.trace("TakeFin", "client", ps.epoch, 0, "")
			c.cond.Broadcast()
			return
		}
		c.release(ps)
		if c.cfg.OnStreamEnd != nil { // before the server's FIN: another stream gets it
			go c.cfg.OnStreamEnd(ps.epoch, err)
		}
		return
	}
	c.release(ps)
	if !cur || c.gone || c.clean() {
		return // a stream left, or the session's end (the peer's FIN)
	}
	if c.ab == abPeer {
		c.shutdown(false) // its answer's stream died first: nothing lingers here
		return
	}
	if c.ab == abNone || c.ab == abLocal {
		c.armDetach(ps)
		if c.client && c.cfg.OnStreamEnd != nil {
			go c.cfg.OnStreamEnd(ps.epoch, err)
		}
	}
}

func (c *Conn) readLoop(ps *pstream) {
	var buf []byte
	for {
		f, err := readFrame(ps.r, &buf)
		c.mu.Lock()
		if err == nil {
			c.heard++
		}
		if err != nil {
			if errors.Is(err, ErrProtocol) && ps == c.cur && !ps.dead {
				c.abort(err)
			}
			c.streamEnded(ps, err)
			c.mu.Unlock()
			return
		}
		if ps == c.cur && !ps.dead && c.client && c.left() {
			switch f.t {
			case fResume: // a stream it opened after it left: the server's count
				c.trace("Resume", "client", ps.epoch, f.n, "")
			case fAbort: // refused (a server that no longer holds the session): its end
				c.streamEnded(ps, io.EOF)
			}
			c.mu.Unlock()
			continue
		}
		if ps != c.cur || ps.dead || c.gone {
			c.mu.Unlock()
			continue // a stream left: read to its end, ignored
		}
		if err := c.take(ps, f); err != nil {
			c.abort(err)
		}
		c.mu.Unlock()
	}
}

// take applies one frame of the current stream (spec Recv, TakeAck,
// Resume, STakeAbort).
func (c *Conn) take(ps *pstream, f frame) error {
	if c.ab == abLocal {
		switch f.t {
		case fAbort: // the peer has the reset
			c.shutdown(false)
		case fResume: // where the rest of this end's bytes go from
			if err := c.resume(f.n); err != nil {
				return err
			}
			c.cond.Broadcast()
		}
		return nil
	}
	if c.ab == abPeer {
		return nil
	}
	switch f.t {
	case fData:
		if c.rEnd {
			return fmt.Errorf("%w: DATA after END", ErrProtocol)
		}
		if c.rcvd+uint64(len(f.data)) > c.rAck+maxWindow {
			return fmt.Errorf("%w: DATA %d bytes past this end's count", ErrProtocol, maxWindow)
		}
		if !c.rShut { // else dropped: its application no longer reads
			c.rbuf.push(f.data)
		} else if len(f.data) > 0 {
			c.rLost = true
		}
		c.rcvd += uint64(len(f.data))
		c.traceN("Recv", c.end(c.client), ps.epoch, uint64(len(f.data)))
		c.wakeAck() // dropped (rShut), it waits for no Read
	case fEnd:
		if c.rEnd && f.n == c.rcvd { // sent again: a RESUME (OPEN) left out an END not yet read (spec RecvOn)
			c.rEndHere = true
			c.trace("RecvEnd", c.end(c.client), ps.epoch, 0, "")
			break
		}
		if c.rEnd || f.n != c.rcvd {
			return fmt.Errorf("%w: END(%d) after %d bytes", ErrProtocol, f.n, c.rcvd)
		}
		c.rEnd, c.rEndHere = true, true
		c.trace("RecvEnd", c.end(c.client), ps.epoch, 0, "")
	case fAck:
		if c.sWait || f.n > c.nxt {
			return fmt.Errorf("%w: ACK(%d), sent %d", ErrProtocol, f.n, c.nxt)
		}
		c.trace("TakeAck", c.end(c.client), ps.epoch, f.n, "")
		if f.n > c.acked { // an ACK that frees bytes may grow the window (spec NewW)
			c.free(f.n)
			c.growOnAck(time.Now(), c.grow.waiting > 0)
		}
	case fResume:
		if err := c.resume(f.n); err != nil {
			return err
		}
	case fAbort:
		// counted: every byte the peer wrote before its reset is here (an
		// END taken too: a refusal counts the OPEN's position). Any other
		// count lost or invented bytes (spec ResetCounted).
		if f.n != c.rcvd && !(c.rEnd && f.n == c.rcvd+1) {
			return fmt.Errorf("%w: ABORT(%d) after %d bytes", ErrProtocol, f.n, c.rcvd)
		}
		c.takeAbort(ps)
	default:
		return fmt.Errorf("%w: %q on an open stream", ErrProtocol, f.t)
	}
	c.cond.Broadcast()
	return nil
}

// resume takes the server's RESUME(n) on the stream the client opened
// (spec Resume): it sends from n and frees what is below.
func (c *Conn) resume(n uint64) error {
	if !c.client || !c.sWait || n < c.acked || n > c.sendable() {
		return fmt.Errorf("%w: RESUME(%d) outside [%d, %d]", ErrProtocol, n, c.acked, c.sendable())
	}
	c.trace("Resume", "client", c.cur.epoch, n, "")
	c.nxt = n
	c.free(n)
	c.grow.path() // a new path's round trip: the window kept, its timing anew
	c.sWait = false
	for _, old := range c.old { // both RESUMEs are in: the old streams go
		c.release(old)
	}
	c.old = nil
	return nil
}

// takeAbort: the peer reset the session. This end answers ABORT (the
// aborter stops lingering) and releases the session once it went out.
func (c *Conn) takeAbort(ps *pstream) {
	c.ab = abPeer
	c.fail(ErrReset)
	c.trace("TakeAbort", c.end(c.client), ps.epoch, c.rcvd, "")
	ps.ctrl = append(ps.ctrl, appendCount(nil, fAbort, c.hi)) // the answer: the aborter only stops lingering
}

// ackEvery: the ACKs of a reader that keeps up are at least this far
// apart, unless a quarter window is due. Its reader empties the buffer
// after nearly every DATA frame, and an ACK each time was a stream Write,
// a packet and a wake of the writer per 16 KiB received
// (docs/performance.md "pathswitch: one ACK per 10 ms";
// TestAcksOfAReaderThatKeepsUp). The first ACK after a pause goes at once.
// In the spec an ACK held back is Ack enabled and not yet taken.
const ackEvery = 10 * time.Millisecond

// ackDue: an ACK goes now (spec Ack, AckGate).
func (c *Conn) ackDue() bool {
	due, wait := c.ackIn()
	return due && wait <= 0
}

// ackIn: whether an ACK is due with what the reader holds now, and how
// long ackEvery still holds it back.
func (c *Conn) ackIn() (due bool, wait time.Duration) {
	rp := c.ackPos()
	if rp <= c.rAck || c.ab != abNone {
		return false, 0
	}
	if c.rEnd {
		return true, 0
	}
	// The gate is this end's own Config.Window, not the window its sender
	// grew to (spec AckGate, mutant gate-at-cap).
	g := uint64(c.cfg.Window)    // #nosec G115 -- > 0
	held := uint64(c.rbuf.len()) // #nosec G115 -- a length, >= 0
	switch {
	case held > g/2:
		return false, 0
	case rp-c.rAck >= g/4:
		return true, 0
	case held > 0:
		return false, 0
	}
	return true, ackEvery - time.Since(c.ackAt)
}

// wakeAck wakes the writer for an ACK due, now or once ackEvery passed
// (under c.mu): after each DATA taken and each Read.
func (c *Conn) wakeAck() {
	due, wait := c.ackIn()
	if !due || wait > 0 && c.ackTimer {
		return
	}
	if wait <= 0 {
		c.cond.Broadcast()
		return
	}
	c.ackTimer = true
	time.AfterFunc(wait, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.ackTimer = false
		c.wakeAck()
	})
}

// sentAck counts the ACK of ackPos that goes on ps now.
func (c *Conn) sentAck(ps *pstream) uint64 {
	c.rAck, c.ackAt = c.ackPos(), time.Now()
	c.trace("Ack", c.end(c.client), ps.epoch, c.rAck, "")
	return c.rAck
}

// next picks ps's next frame (under c.mu), waiting until there is one;
// nil once ps sends nothing more.
func (c *Conn) next(ps *pstream, wbuf []byte) ([]byte, bool) {
	for {
		if ps.ended || ps.dead {
			return nil, false
		}
		if len(ps.ctrl) > 0 {
			f := ps.ctrl[0]
			ps.ctrl = ps.ctrl[1:]
			return append(wbuf[:0], f...), true
		}
		if c.gone || c.ab == abPeer {
			if c.ab == abPeer && !c.gone && ps == c.cur {
				// The answer to the peer's ABORT went out (ctrl first): a FIN
				// after it, never a reset, which could drop it unread and
				// leave the aborter lingering to open another stream
				// (spec-traces, TestResetReachesFromClient).
				c.shutdown(true)
				return nil, true
			}
			if ps == c.cur && c.left() {
				if c.ackPos() > c.rAck { // the peer's END acknowledged before the FIN
					return appendCount(wbuf[:0], fAck, c.sentAck(ps)), true
				}
				if c.client && !ps.fin { // the client's after the server's
					c.cond.Wait()
					continue
				}
				c.trace("Fin", c.end(c.client), ps.epoch, 0, "")
				return nil, true // a clean end: FIN
			}
			if c.ab == abPeer {
				c.shutdown(false)
			}
			return nil, false
		}
		if ps != c.cur {
			return nil, false
		}
		if f, ok := c.frame(ps, wbuf[:0]); ok {
			return f, true
		}
		c.cond.Wait()
	}
}

// writeBatch: the most bytes of frames a writer sends with one Write (and
// a frame more), and at most a quarter window, so that an ACK waits for
// no longer write than that.
const writeBatch = 256 << 10

// batches: the writers' batch buffers (more), each held only while its
// batch is written, so that an idle stream or one just opened holds none.
var batches = sync.Pool{New: func() any { b := make([]byte, 0, writeBatch+maxFrame+16); return &b }}

// more appends to b the frames ps may send now without waiting (under
// c.mu), so that its writer sends them with one Write: one wake of the
// writer and one stream Write per batch instead of per 16 KiB frame
// (docs/performance.md in this repository "pathswitch: a writer sends
// what it may in one Write"; guard TestWriterBatchesFrames).
func (c *Conn) more(ps *pstream, b []byte) []byte {
	lim := int(min(writeBatch, c.w/4)) // #nosec G115 -- at most writeBatch
	for len(b) < lim && ps == c.cur && !ps.ended && !ps.dead && len(ps.ctrl) == 0 && !c.gone && c.ab != abPeer {
		f, ok := c.frame(ps, b)
		if !ok {
			break
		}
		b = f
	}
	return b
}

// frame appends to b the END, ACK or DATA ps may send now, if any (spec
// SendEnd, Ack, Send). An END due goes before an ACK due: a Close
// (CloseWrite, then CloseRead) sends its END ahead of its ACK of the
// peer's END, so the peer has this end's END (PeerEnded) once its
// WaitAcked of its own END returns, and waits for Done before it drops the
// stream (relay's direct conn).
func (c *Conn) frame(ps *pstream, b []byte) ([]byte, bool) {
	if c.ab == abLocal {
		return c.abortFrame(ps, b)
	}
	if !c.sWait && c.closed && c.nxt == c.hi {
		c.nxt++
		c.trace("SendEnd", c.end(c.client), ps.epoch, 0, "")
		return appendCount(b, fEnd, c.hi), true
	}
	if c.ackDue() {
		return appendCount(b, fAck, c.sentAck(ps)), true
	}
	if c.sWait || c.nxt >= c.sendable() {
		return b, false
	}
	if c.nxt == c.hi {
		c.nxt++
		c.trace("SendEnd", c.end(c.client), ps.epoch, 0, "")
		return appendCount(b, fEnd, c.hi), true
	}
	return c.data(ps, b), true
}

// abortFrame appends to b what an end that reset the session sends on ps
// now, if anything (spec Send, SSendAbort): the bytes written before its
// reset (never the END), then once ABORT counting them. Mutant
// reset-drops-prefix sends the ABORT at once.
func (c *Conn) abortFrame(ps *pstream, b []byte) ([]byte, bool) {
	if c.sWait || ps.abSent {
		return b, false
	}
	if c.nxt < c.hi {
		return c.data(ps, b), true
	}
	ps.abSent = true
	c.trace("SendAbort", c.end(c.client), ps.epoch, c.hi, "")
	return appendCount(b, fAbort, c.hi), true
}

// data appends to b a DATA frame of the bytes from nxt (spec Send).
func (c *Conn) data(ps *pstream, b []byte) []byte {
	k := min(c.hi-c.nxt, dataMax())
	off := c.nxt - c.acked
	p1, p2 := c.buf.peek(int(off), int(k)) // #nosec G115 -- off+k <= hi-acked <= W, an int
	b = append(appendData(b, p1, len(p1)+len(p2)), p2...)
	c.nxt += k
	c.traceN("Send", c.end(c.client), ps.epoch, k)
	return b
}

func (c *Conn) writeLoop(ps *pstream) {
	wbuf := make([]byte, 0, maxFrame+16)
	c.mu.Lock()
	for {
		f, ok := c.next(ps, wbuf)
		if !ok {
			// a client that left is done only with the server's FIN, which
			// another stream may bring (streamEnded's OnStreamEnd)
			if c.gone && ps == c.cur && !(c.client && c.left() && !ps.fin) {
				c.closeDone()
			}
			c.mu.Unlock()
			return
		}
		var bp *[]byte
		if f != nil {
			bp = batches.Get().(*[]byte)
			f = c.more(ps, append((*bp)[:0], f...))
		}
		c.mu.Unlock()
		var err error
		if f == nil {
			err = ps.s.CloseWrite()
		} else {
			_, err = ps.s.Write(f)
			*bp = f[:0]
			batches.Put(bp)
		}
		c.mu.Lock()
		if f == nil {
			if err != nil {
				c.release(ps)
			}
			c.closeDone() // the last ACK and FIN are written
			if ps.fin {
				c.release(ps) // both FINs: the client's goes last
			} else {
				// the peer's FIN or a reset ends the reader; a peer that
				// never sends it is reset after the detach bound
				time.AfterFunc(c.cfg.Detach, func() { c.mu.Lock(); c.release(ps); c.mu.Unlock() })
			}
			c.mu.Unlock()
			return
		}
		if err != nil {
			c.streamEnded(ps, err)
		}
	}
}
