// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"cmp"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// MaxChunk is the most data a sender acquires credit for at once: larger
// writes are split.
const MaxChunk = 64 << 10

// MaxSID is the longest session id.
const MaxSID = 255

const (
	typeData   = 0
	typeMsg    = 1
	typeWindow = 2
	// Version 2 only.
	typeOpen   = 3 // retired with the opens of connections without FeatureChain: a frame error
	typeClose  = 4
	typePing   = 5
	typePong   = 6
	typeGoAway = 7
	// FeatureChain only.
	typeAccept    = 8
	typeAbort     = 9
	typeChainOpen = 10
	// FeatureEndAck only.
	typeEndAck = 11

	// MaxData is the largest payload of one data frame (WIRE.md section
	// 10); a sender splits larger.
	MaxData = 1 << 20
	// MaxFrame bounds a frame's body (WIRE.md section 4).
	MaxFrame = 1 + MaxSID + MaxData
	// MaxHeader bounds an open's header (Mux.Open, WIRE.md section 4).
	MaxHeader = 64 << 10
	// MaxReason bounds a goaway's reason (WIRE.md section 4).
	MaxReason = 1024
	// pingLen is a PING's and a PONG's body.
	pingLen = 8

	// writeBuf is the write batch: over TLS one write syscall. Pooled,
	// held only while frames wait for Flush.
	writeBuf = 256 << 10
)

// CLOSE frame codes.
const (
	closeFull  = 0 // the sender neither sends nor takes more of the session
	closeHalf  = 1 // the sender sends no more; it still takes the peer's
	closeReset = 2 // as closeFull, and the session failed (feature bit 0); with its count (bit 4)
)

// countLen is the size of a reset's count: the bytes of the session its
// sender buffered before it (close code 2, abort; featureResetAt).
const countLen = 8

// countsResets reports whether both sides announced featureResetAt: a
// reset's frame carries its count only then (WIRE.md section 6).
func (c *Conn) countsResets() bool {
	return c.features&c.peerFeatures&featureResetAt != 0
}

// appendCount appends a reset's count to b when the frame carries one
// (countsResets).
func (c *Conn) appendCount(b []byte, count uint64) []byte {
	if !c.countsResets() {
		return b
	}
	return binary.BigEndian.AppendUint64(b, count)
}

// countLen is the size of the count a reset's frame carries: none from a
// peer without featureResetAt.
func (c *Conn) countLen() int {
	if !c.countsResets() {
		return 0
	}
	return countLen
}

// Feature bits a side announces in its hello or reply.
const (
	// featureReset: the side reads CLOSE code 2 (a reset). A side sends
	// code 2 only to a peer that announced it, else code 0.
	featureReset uint32 = 1 << 0

	// featureGrow: the side grows its sessions' windows with the path and
	// accepts window updates past the peer's hello window, up to MaxWindow;
	// a window update of 0 bytes is a BLOCKED (WIRE.md section 7,
	// spec/CreditGrow.tla).
	featureGrow uint32 = 1 << 3

	// featureResetAt: a reset (close code 2, abort) carries the count of
	// the session's bytes its sender buffered before it, and the receiver
	// reads exactly those, then the reset (WIRE.md sections 5 and 12;
	// QUIC's RESET_STREAM_AT).
	featureResetAt uint32 = 1 << 4

	features = featureReset | featureChain | featureEndAck | featureGrow | featureResetAt // what this package announces
	// required: a peer that does not announce these is refused at the
	// handshake (a link before v0.14.0; WIRE.md section 6). A peer without
	// featureResetAt is served as before it: its resets carry no count and
	// drop what was not yet delivered (Conn.countsResets).
	required = featureChain | featureEndAck | featureGrow
)

// traceLen is a CHAIN-OPEN's trace.
const traceLen = 16

// dataBufs holds data frames' buffers of MaxChunk bytes: a Mux session
// returns one once its bytes were read or written on (Read, WriteTo), so a
// busy session reuses them instead of allocating and zeroing one per
// frame. A buffer handed elsewhere (Recv's caller, an OwnedWriter) is
// never returned: it is the garbage collector's.
// The pool holds array pointers: a slice's own (b[:MaxChunk]) goes back
// without the allocation that a pointer to a slice header costs
// (docs/performance.md, P1: keep it so).
var dataBufs = sync.Pool{New: func() any { return new([MaxChunk]byte) }}

func newData(n int) []byte {
	if n > MaxChunk || n < MaxChunk/16 {
		return make([]byte, n)
	}
	return dataBufs.Get().(*[MaxChunk]byte)[:n]
}

// smallBufs holds the buffers that short payloads, read ahead (read.go),
// are copied into: a session's queue appends the next ones onto it
// (bytequeue.Append), so a session whose reader is behind holds them
// packed, at most twice their bytes (docs/performance.md, P3).
const smallChunk = MaxChunk / 16

var smallBufs = sync.Pool{New: func() any { return new([smallChunk]byte) }}

// newChunk is a buffer for n (< smallChunk) bytes of short payloads.
func newChunk(n int) []byte { return smallBufs.Get().(*[smallChunk]byte)[:n] }

// releaseData returns b, a data frame's buffer nothing references any
// more, to its pool.
func releaseData(b []byte) {
	switch cap(b) {
	case MaxChunk:
		dataBufs.Put((*[MaxChunk]byte)(b[:MaxChunk]))
	case smallChunk:
		smallBufs.Put((*[smallChunk]byte)(b[:smallChunk]))
	}
}

var writeBufs = sync.Pool{New: func() any { b := make([]byte, 0, writeBuf); return &b }}

// ErrFrame reports bytes that break the wire format (WIRE.md): a frame, or
// a hello or reply with a field out of its bounds.
var ErrFrame = errors.New("link: malformed frame")

var (
	// errSID is a send for a session id longer than MaxSID.
	errSID = errors.New("link: session id longer than 255 bytes")
	// errEmpty is a send of an empty message (a frame body is never empty).
	errEmpty = errors.New("link: empty message")
	// errHeader is an OPEN header longer than the format allows.
	errHeader = errors.New("link: session header too long")
)

// rxFrame is a received frame: a session's data (SID, Data), a message
// (Msg, the caller's bytes), a session's open (SID, Open,
// Header: the opener's bytes) or close (SID, Close; Half when the peer
// only stopped sending). Window, ping, pong and goaway frames never
// surface: Recv applies them.
type rxFrame struct {
	SID    string
	Data   []byte
	Msg    []byte
	Open   bool
	Header []byte
	Close  bool
	Half   bool
	Reset  bool // a close that says the session failed (code 2, or an ABORT)
	// FeatureChain connections only. Chain: an open's (CHAIN-OPEN); an
	// accept's hops in Hops. Accept: the accepter's answer (ACCEPT).
	// Abort: an ABORT, which also sets Close and Reset.
	Chain  Chain
	Accept bool
	Abort  *Abort
	// EndAck (FeatureEndAck connections): the peer's reader took this
	// side's half close of the session (ENDACK).
	EndAck bool

	// A reset's (Reset): count, the session's bytes its sender buffered
	// before it; ahead, fewer of them arrived yet (a hop's reset goes
	// ahead of the bytes it still passes on): the session's credit lives
	// until the last of them (rframe.last).
	count uint64
	ahead bool
}

// Conn is a connection the handshake bound (Client, Server), for NewMux,
// which carries its sessions. Its methods are safe from any goroutine.
//
// Reads go through a read-ahead buffer (read.go; docs/performance.md,
// P3): a burst of small frames is one read of the connection, and an idle
// connection holds no pooled buffer.
type Conn struct {
	credit *Credit
	nc     net.Conn
	rhdr   [5 + 2 + MaxSID + countLen]byte // a header, and a window or close frame or a data frame's sid

	// The read-ahead (read.go), the receiving goroutine's only.
	rsmall [rsmallLen]byte
	rbig   *[MaxChunk]byte // from dataBufs while bytes are buffered in it, else nil
	rbuf   []byte          // read ahead and not yet taken: a tail of rsmall or *rbig
	rfull  bool            // the last read filled its buffer: more is likely waiting
	rlong  bool            // the last payload went straight to its buffer (long frames)
	rerr   error           // a read's error that came with enough bytes: the next read's

	wmu     sync.Mutex
	wbuf    *[]byte         // frames not yet written; nil when none
	writing bool            // a write is in flight, wmu released
	waiters []*waiter       // goroutines parked on wmu's conditions (parkLocked)
	woken   uint64          // how many parkLocked woke (TestManyWritersWakeForTheirTurn)
	spare   []*waiter       // parked before, reused: no allocation per wait
	inBuf   map[string]bool // sessions with a data frame in wbuf (turns)
	turns   []*waiter       // senders waiting for the next buffer (turns)
	// lastData is the session of the last data frame buffered; mixed, how
	// many more flushes yield (writeLocked) since data of two sessions
	// last followed each other: a connection that one session writes on
	// writes at once.
	lastData string
	mixed    int
	pongEnd  int // len(*wbuf) when its last frame is a pong; 0: it is not
	// Senders waiting for room in wbuf take a ticket and go in its order:
	// ticket is the next one to give, serving the one whose turn it is.
	ticket, serving uint64
	abandoned       map[uint64]bool // tickets whose sender gave up (a write deadline)
	werr            error

	dialer          bool // this side dialed: Mux picks odd session ids
	peerMaxSessions int
	peerFeatures    uint32
	hop             bool          // Config.Hop: half closes are acknowledged once passed on
	muteEndAck      bool          // Config.muteEndAck (tests)
	endAckIdle      time.Duration // CloseWriteSync's idle bound (Config.endAckIdle, else 30 s)
	features        uint32        // what this side announced
	maxSessions     int           // the peer may have this many open toward this side
	live            Liveness
	id              Identity
	t0              time.Time
	rxAt            atomic.Int64 // time.Since(t0) of the last bytes received (Conn.read)
	txAt            atomic.Int64 // time.Since(t0) of the last frame buffered to send (frameWaitLocked)
	pong            chan [pingLen]byte
	goingAway       atomic.Bool // either side sent GOAWAY
	peerGoAway      chan struct{}
	peerGoAwayOnce  sync.Once
	// sentGA, peerGA: the GOAWAY this side sent (its first), the peer's
	// (its first), each stored before goingAway.
	sentGA, peerGA atomic.Pointer[GoAwayError]
	// goAwayAt is time.Since(t0) when this side sent GOAWAY (0: not yet;
	// never 0 nor before lastPing once sent, Conn.goAway);
	// drained is closed once a pong answered a ping sent after it:
	// the peer read the GOAWAY, and every OPEN it sent before has arrived.
	goAwayAt    atomic.Int64
	drained     chan struct{}
	drainedOnce sync.Once
	// gaOut is closed once this side's first GOAWAY is buffered: a cut's
	// ABORTs follow it (Mux.cut).
	gaOut     chan struct{}
	gaOutOnce sync.Once
	// lastPing is the time of the latest ping buffered (wmu): pings carry
	// strictly growing times, so a pong tells which frames the peer read
	// (Session.Sync's waits, syncs, under smu).
	lastPing int64
	smu      sync.Mutex
	syncs    []syncWait

	rx, tx  atomic.Uint64 // bytes read and written after the handshake (Stats)
	aborted atomic.Uint64 // ABORT frames sent and received (Stats)

	errMu   sync.Mutex
	err     error // why the connection ended (ErrDeadPeer), set before it closes
	cause   error // what ended it when the peer or the network did (ConnDown)
	closing atomic.Bool
	downOne sync.Once
}

// newConnV2 returns a Conn over nc, bound by Client (dialer) or Server;
// up starts its liveness.
func newConnV2(nc net.Conn, cfg Config, peerWindow, peerMaxSessions int, dialer bool) *Conn {
	c := &Conn{nc: nc}
	c.credit = NewCredit(cfg.Window, peerWindow, c.sendWindow)
	c.credit.flush = c.flush
	c.credit.blocked = c.sendBlocked
	c.credit.winMax, c.credit.budget = cfg.WindowMax, cfg.WindowBudget
	c.dialer, c.peerMaxSessions, c.live = dialer, peerMaxSessions, cfg.Liveness
	c.maxSessions = cfg.MaxSessions
	c.hop = cfg.Hop
	c.muteEndAck = cfg.muteEndAck
	c.endAckIdle = cmp.Or(cfg.endAckIdle, endAckIdle)
	c.t0 = time.Now()
	c.pong = make(chan [pingLen]byte, 1)
	c.peerGoAway = make(chan struct{})
	c.drained = make(chan struct{})
	c.gaOut = make(chan struct{})
	return c
}

// up records the connection's peer and observer and reports it up.
// The connection's liveness starts here, once they are set.
func (c *Conn) up(obs Observer, id Identity) {
	if traceOn {
		traceUp(c)
	}
	c.id, c.credit.obs = id, obs
	c.credit.grows = !traceFixedWindows() // this side grows its windows only past Window (WindowMax)
	if traceOn {
		traceGrowUp(c)
	}
	if obs != nil {
		obs.ConnUp(id)
	}
	if traceOn {
		// Here, not in keepAlive: its goroutine may first run after the
		// Conn closed and its tester removed LINKTRACE's directory.
		traceLive(c, "Live", 0, 0, 0, -1, false)
	}
	go c.keepAlive()
}

// Version is the connection's wire version: 2, the only one since v0.5.0.
func (c *Conn) Version() int { return MaxVersion }

// sendMsg buffers a message frame; Flush, or a full buffer, writes it. The
// caller does not modify b afterwards. The peer reads it from Recv
// (Frame.Msg); a Mux on the peer drops it, so messages are for callers that
// drive the Conn themselves.
func (c *Conn) sendMsg(b []byte) error {
	if len(b) == 0 {
		return errEmpty
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.frameLocked(typeMsg, "", b, nil)
}

// sendDataFrame buffers sid's data as data frames, as SendMsg does. The caller
// acquired credit for it (Credit().Acquire). On a FeatureChain connection
// the first data or close of a session the peer opened is preceded by an
// ACCEPT when nothing answered it yet (a Mux's Session answers itself).
func (c *Conn) sendDataFrame(sid string, data []byte) error {
	if len(sid) > MaxSID {
		return errSID
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.acceptLocked(sid, nil); err != nil {
		return err
	}
	return c.dataLocked(sid, data, nil, nil)
}

// writeDeadline is a session's write deadline as its sends see it: set,
// sends never write to the network inline (a goroutine does); past, a
// send waiting for room in the write buffer gives up.
type writeDeadline struct {
	set, past atomic.Bool
}

// expired is whether wd (nil: none) passed.
func (wd *writeDeadline) expired() bool { return wd != nil && wd.past.Load() }

// sendData is SendData for a Session, which answered its session before
// it sends (autoAccept: no acceptLocked here, docs/performance.md P6),
// bounded by wd: past it, it returns os.ErrDeadlineExceeded with the
// frame not buffered. With flush it then flushes under the same lock, and
// flushErr is Flush's: one lock per small Write, not two (P5).
// It buffers nothing once the session's write side closed (wclosed, set
// before CloseWrite buffers its CLOSE) or its credit ended (before every
// other CLOSE or ABORT is buffered): checked under wmu, so no data
// follows this side's FIN (spec/README.md "Design of the fixes"); and
// again just before each frame is buffered: frameLocked may have waited
// for room or its turn (wmu let go meanwhile: review F1), and the receive
// loop forgets a refused or reset session's credit without wmu (C12).
func (c *Conn) sendData(sid string, data []byte, wd *writeDeadline, wclosed *atomic.Bool, flush bool) (flushErr, err error) {
	if len(sid) > MaxSID {
		return nil, errSID
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	open := func(n int) error {
		if wclosed.Load() || !c.credit.sendable(sid, n) {
			return io.ErrClosedPipe
		}
		return nil
	}
	if err := open(0); err != nil {
		return nil, err
	}
	if err := c.dataLocked(sid, data, wd, open); err != nil {
		return nil, err
	}
	c.credit.sent(sid, len(data))
	if flush {
		c.flushLocked()
		return c.werr, nil
	}
	return nil, nil
}

// dataLocked buffers data frames of at most maxData bytes each; recheck
// (nil: none) as frameWaitLocked's, which logs the frame's SendData.
func (c *Conn) dataLocked(sid string, data []byte, wd *writeDeadline, recheck func(n int) error) error {
	for len(data) > 0 {
		n := min(len(data), MaxData)
		if err := c.frameWaitLocked(typeData, sid, data[:n], wd, recheck); err != nil {
			return err
		}
		if recheck == nil {
			c.credit.sentRaw(sid, n)
			if traceOn {
				traceEv(c.credit.tr, traceEvent{ev: "SendData", sid: sid, n: n})
			}
		}
		data = data[n:]
	}
	return nil
}

// sendOpenFrame buffers an OPEN frame for session sid, with header
// (the opener's bytes, at most 64 KiB), and starts the session's credit
// (or takes over the credit its caller opened with Credit.Open). It
// refuses an id the link opened whose credit lives (WIRE.md section 5).
// It refuses a session past the peer's max sessions (ErrFull) and any on a
// connection that is going away (ErrGoAway). On a FeatureChain
// connection the frame is a CHAIN-OPEN with a zero Chain.
func (c *Conn) sendOpenFrame(sid string, header []byte) error {
	return c.sendOpen(sid, header, Chain{})
}

// sendOpen is SendOpen with ch for a CHAIN-OPEN.
func (c *Conn) sendOpen(sid string, header []byte, ch Chain) error {
	switch {
	case len(sid) > MaxSID:
		return errSID
	case len(header) > MaxHeader:
		return errHeader
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	// Checked with the frame buffered under one lock: once the peer's
	// GOAWAY was read, no OPEN goes out after a frame written since (the
	// pong that ends the peer's drain barrier, GoAway); and two opens at
	// the peer's max sessions never both pass (byUs sessions open only
	// here, under wmu).
	// The OPEN may wait for its turn (wmu let go): the GOAWAY is looked at
	// again just before it is buffered, after a pong that never waits
	// (review F2). A session whose CLOSE or ABORT is not buffered yet still
	// counts: its credit is forgotten under wmu, after that frame took its
	// place in line (review F3). An id whose credit lives is refused
	// (WIRE.md section 5, review F5).
	goingAway := func(int) error {
		if c.goingAway.Load() {
			return ErrGoAway
		}
		return nil
	}
	if err := goingAway(0); err != nil {
		return err
	}
	if c.credit.inUse(sid) {
		return errSIDInUse
	}
	if c.credit.count(byUs) >= c.peerMaxSessions {
		return ErrFull
	}
	c.credit.open(sid, byUs)
	b := make([]byte, 0, 1+traceLen+len(header))
	b = append(append(append(b, ch.Hops), ch.Trace[:]...), header...)
	if err := c.frameWaitLocked(typeChainOpen, sid, b, nil, goingAway); err != nil {
		c.credit.forget(sid, -1) // the peer never heard of it
		if traceOn && err == ErrGoAway {
			traceEv(c.credit.tr, traceEvent{ev: "OpenRefused", sid: sid})
		}
		return err
	}
	if traceOn {
		traceEv(c.credit.tr, traceEvent{ev: "Open", sid: sid})
	}
	return nil
}

// sendAccept buffers an ACCEPT frame for sid (FeatureChain): the path
// beyond this side is hops long.
func (c *Conn) sendAccept(sid string, hops uint8) error {
	if len(sid) > MaxSID {
		return errSID
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	answered := c.credit.answering(sid)
	err := c.frameLocked(typeAccept, sid, []byte{hops}, nil)
	// A frame fails only once the connection's writes did (werr), every
	// later one with it: the answer is taken all the same, its frame as
	// one buffered and lost at the close (spec/Link.tla CloseAt).
	if traceOn && (err == nil || answered) {
		traceEv(c.credit.tr, traceEvent{ev: "Accept", sid: sid})
	}
	return err
}

// acceptLocked buffers an ACCEPT for sid before this side's first frame
// on a session the peer opened and nothing answered (FeatureChain): a
// caller of Conn sends no answers of its own. wmu is held.
func (c *Conn) acceptLocked(sid string, wd *writeDeadline) error {
	if !c.credit.answering(sid) {
		return nil
	}
	err := c.frameLocked(typeAccept, sid, []byte{0}, wd)
	if traceOn { // answered, whether or not its frame went: as sendAccept
		traceEv(c.credit.tr, traceEvent{ev: "Accept", sid: sid})
	}
	return err
}

// errSIDInUse is SendOpen's refusal of an id whose session's credit
// lives (WIRE.md section 5).
var errSIDInUse = errors.New("link: session id in use")

// testHookAbortForgot, set by a test, runs in sendAbort once the
// session's credit is forgotten.
var testHookAbortForgot atomic.Pointer[func()]

// testHookLiveFire, set by a test, runs in keepAlive as its timer fired,
// before it reads the clock, with the ping waiting for its answer.
var testHookLiveFire atomic.Pointer[func(*Conn, time.Duration)]

// sendAbort buffers an ABORT frame for sid (FeatureChain) and ends its
// credit, as a reset does.
func (c *Conn) sendAbort(sid string, a *Abort) error {
	if len(sid) > MaxSID {
		return errSID
	}
	code := 3 // the trace's: 4 a refusal, 5 Mux.cut's (spec/Link.tla CutForget)
	switch {
	case a.Refused:
		code = 4
	case a == cutAbort:
		code = 5
	}
	// Forgotten under wmu, as sendClose does: an OPEN checked against the
	// peer's max sessions goes after this frame (review F3).
	c.wmu.Lock()
	count := c.credit.forget(sid, code).txCount() // every byte buffered before it: the peer reads them first
	if h := testHookAbortForgot.Load(); h != nil {
		(*h)()
	}
	err := c.frameLocked(typeAbort, sid, c.appendCount(appendAbort(nil, a), count), nil)
	if traceOn && err == nil {
		traceEv(c.credit.tr, traceEvent{ev: "Close", sid: sid, n: code})
	}
	c.wmu.Unlock()
	if err == nil {
		c.abort(a, false)
	}
	return err
}

// sendAbortAt buffers an ABORT for sid counting count bytes, ahead of
// those of them not yet buffered: a hop's reset, sent on at once while it
// still passes on the bytes its own peer wrote before its reset (WIRE.md
// section 12). sid's credit lives until the last of them is buffered
// (Credit.sendable), then ends; done is true when none is left (it ended
// here).
func (c *Conn) sendAbortAt(sid string, a *Abort, count uint64) (done bool, err error) {
	if len(sid) > MaxSID {
		return true, errSID
	}
	c.wmu.Lock()
	done, count = c.credit.resetOut(sid, count)
	err = c.frameLocked(typeAbort, sid, c.appendCount(appendAbort(nil, a), count), nil)
	if traceOn && err == nil {
		traceEv(c.credit.tr, traceEvent{ev: "Close", sid: sid, n: 3})
	}
	c.wmu.Unlock()
	if err == nil {
		c.abort(a, false)
	}
	return done, err
}

// sendAbortCut buffers a second ABORT for sid, after sendAbortAt's,
// counting only the bytes buffered (Session.cutAhead); none once the last
// counted byte went (the credit ended).
func (c *Conn) sendAbortCut(sid string, a *Abort) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	count, ok := c.credit.cutOut(sid)
	if !ok {
		return nil
	}
	err := c.frameLocked(typeAbort, sid, c.appendCount(appendAbort(nil, a), count), nil)
	if traceOn && err == nil {
		traceEv(c.credit.tr, traceEvent{ev: "Close", sid: sid, n: 3})
	}
	return err
}

// abort counts an ABORT frame sent or received (byPeer) and reports it.
func (c *Conn) abort(a *Abort, byPeer bool) {
	c.aborted.Add(1)
	if c.credit.obs != nil {
		c.credit.obs.SessionAbort(*a, byPeer)
	}
}

// ConnStats is a connection's counters since its handshake, for the
// caller's metrics. Stats reads them when they are wanted (a scrape):
// nothing counts per frame, and nothing runs between reads.
type ConnStats struct {
	// BytesIn and BytesOut are the bytes read from and written to the
	// connection after the handshake, framing included.
	BytesIn, BytesOut uint64
	// SessionsOpened counts the sessions opened by OPEN frames, by either
	// side (Observer.SessionOpen); SessionsAborted the ABORT frames sent
	// or received, refusals included (Observer.SessionAbort).
	SessionsOpened, SessionsAborted uint64
	// CreditWaits counts the times a sender waited for credit, and
	// CreditWait is how long they waited in all (Observer.CreditWait).
	CreditWaits uint64
	CreditWait  time.Duration
	// QueuedBytes is a gauge: the bytes received and not yet read by
	// their sessions.
	QueuedBytes int
	// WindowGrowths counts the sessions' windows grown (FeatureGrow);
	// WindowGrown is a gauge: the growth past Config.Window the open
	// sessions hold, summed (at most Config.WindowBudget).
	WindowGrowths uint64
	WindowGrown   int
}

// Stats returns the connection's counters (ConnStats). Safe from any
// goroutine, during and after the connection's life.
func (c *Conn) Stats() ConnStats {
	cr := c.credit
	cr.mu.Lock()
	opened, queued, growths, grown := cr.openedN, cr.queued, cr.growths, cr.grown
	cr.mu.Unlock()
	return ConnStats{
		BytesIn: c.rx.Load(), BytesOut: c.tx.Load(),
		SessionsOpened: opened, SessionsAborted: c.aborted.Load(),
		CreditWaits: cr.waits.Load(), CreditWait: time.Duration(cr.waitNanos.Load()),
		QueuedBytes: queued, WindowGrowths: growths, WindowGrown: grown,
	}
}

// add adds o's counters to s; QueuedBytes, a gauge, is not added.
func (s *ConnStats) add(o ConnStats) {
	s.BytesIn += o.BytesIn
	s.BytesOut += o.BytesOut
	s.SessionsOpened += o.SessionsOpened
	s.SessionsAborted += o.SessionsAborted
	s.CreditWaits += o.CreditWaits
	s.CreditWait += o.CreditWait
	s.WindowGrowths += o.WindowGrowths
}

// sendCloseFrame buffers a CLOSE frame for sid: half, the side
// sends no more of the session and still takes the peer's; else it
// neither sends nor takes more, and the session's credit ends.
func (c *Conn) sendCloseFrame(sid string, half bool) error {
	code := byte(closeFull)
	if half {
		code = closeHalf
	}
	return c.sendClose(sid, code)
}

// sendResetFrame is SendClose of the whole session saying it failed: a peer
// that reads CLOSE code 2 (link v0.3.0 and later) reads it as a reset,
// an older one as a close.
func (c *Conn) sendResetFrame(sid string) error {
	code := byte(closeFull)
	if c.peerFeatures&featureReset != 0 {
		code = closeReset
	}
	return c.sendClose(sid, code)
}

func (c *Conn) sendClose(sid string, code byte) error {
	if len(sid) > MaxSID {
		return errSID
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.sendCloseLocked(sid, code)
}

// sendCloseSync buffers sid's CLOSE of its write side and a Sync's ping
// after it under one wmu: the Sync is pending (syncPending) before the
// peer can read the CLOSE, and so before the session can end at the
// peer's answer and a leaving connection close (spec/Join.tla CloseWrite,
// Leave). The channel is closed once that ping's pong was read.
func (c *Conn) sendCloseSync(sid string) (<-chan struct{}, error) {
	if len(sid) > MaxSID {
		return nil, errSID
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.sendCloseLocked(sid, closeHalf); err != nil {
		return nil, err
	}
	return c.syncLocked(), nil
}

func (c *Conn) sendCloseLocked(sid string, code byte) error {
	if err := c.acceptLocked(sid, nil); err != nil {
		return err
	}
	body := []byte{code}
	if code != closeHalf {
		s := c.credit.forget(sid, int(code))
		if code == closeReset { // every byte buffered before it: the peer reads them first
			body = c.appendCount(body, s.txCount())
		}
	}
	err := c.frameLocked(typeClose, sid, body, nil)
	switch {
	case err == nil && code == closeHalf:
		// buffered, not yet written: wmu is held (a write takes the buffer under it)
		c.credit.halfClosed(sid, finSent, traceEvent{ev: "Close", sid: sid, n: int(code)})
	case traceOn && err == nil:
		traceEv(c.credit.tr, traceEvent{ev: "Close", sid: sid, n: int(code)})
	}
	return err
}

// goAway tells the peer to open no more sessions on this
// connection, and why: the open ones may run for drain, then this side
// closes it. It also stops this side opening more (ErrGoAway). It writes
// at once, which waits for as long as a peer that reads nothing leaves no
// room: the caller bounds it (Mux.goAway). A later goAway sends the first's
// reason and text again.
func (c *Conn) goAway(drain time.Duration, why GoAwayReason, text string) error {
	c.sentGA.CompareAndSwap(nil, &GoAwayError{Reason: why, Text: text})
	c.goingAway.Store(true)
	ga := c.sentGA.Load()
	b := goAwayBody(uint32(max(drain, 0).Milliseconds()), ga.Reason, ga.Text) // #nosec G115 -- a drain in ms fits
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if err := c.frameLocked(typeGoAway, "", b, nil); err != nil {
		return err
	}
	if traceOn {
		traceEv(c.credit.tr, traceEvent{ev: "GoAway", n: int(ga.Reason)})
	}
	// At least 1 (0 is "not yet": a clock that has not moved since t0, a
	// test bubble's, would leave Drained open for ever) and at or past
	// every ping buffered before (pingTime runs ahead of such a clock).
	c.goAwayAt.CompareAndSwap(0, max(int64(time.Since(c.t0)), c.lastPing, 1))
	c.gaOutOnce.Do(func() { close(c.gaOut) })
	c.flushLocked()
	return c.werr
}

// ping sends a ping now (its pong arrives after every frame the peer sent
// before it read this one).
func (c *Conn) ping() { c.control(typePing, nil) }

// pingTime is a ping's body, its time, read under wmu: at or before
// goAwayAt for a ping buffered before the GOAWAY, past it (at least
// goAwayAt + 1, whatever the clock's resolution) for one after, so only
// the latter's pong closes Drained (spec/README.md, finding 5).
func (c *Conn) pingTime() []byte {
	t := max(int64(time.Since(c.t0)), c.lastPing+1)
	if at := c.goAwayAt.Load(); at > 0 {
		t = max(t, at+1)
	}
	c.lastPing = t
	return binary.BigEndian.AppendUint64(make([]byte, 0, pingLen), uint64(t)) // #nosec G115 -- a duration since t0 is positive
}

// syncWait is a Sync waiting for the pong of its ping (time at).
type syncWait struct {
	at   int64
	done chan struct{}
}

// sync buffers a ping after every frame buffered so far and returns a
// channel closed once its pong (or a later one's) came: the peer read
// those frames (a pong answers a ping after reading every frame before it).
func (c *Conn) sync() <-chan struct{} {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.syncLocked()
}

func (c *Conn) syncLocked() <-chan struct{} {
	w := syncWait{at: c.lastPing + 1, done: make(chan struct{})} // every ping from here on
	c.smu.Lock()
	c.syncs = append(c.syncs, w)
	c.smu.Unlock()
	c.controlLocked(typePing, nil)
	return w.done
}

// syncPending is the done channel of the last Sync still waiting for its
// pong (each pong answers every Sync before it), nil when none waits.
func (c *Conn) syncPending() <-chan struct{} {
	c.smu.Lock()
	defer c.smu.Unlock()
	if len(c.syncs) == 0 {
		return nil
	}
	return c.syncs[len(c.syncs)-1].done
}

// synced ends the Syncs a pong of time t answers.
func (c *Conn) synced(t int64) {
	c.smu.Lock()
	defer c.smu.Unlock()
	k := 0
	for _, w := range c.syncs {
		if w.at <= t {
			close(w.done)
		} else {
			c.syncs[k] = w
			k++
		}
	}
	c.syncs = c.syncs[:k]
}

// goAwayErr is Open's refusal once either side sent GOAWAY: the peer's
// reason if it sent one, else this side's.
func (c *Conn) goAwayErr() error {
	ga := c.peerGA.Load()
	if ga == nil {
		ga = c.sentGA.Load()
	}
	if ga == nil {
		return ErrGoAway
	}
	e := *ga
	return &e
}

// isGoingAway reports whether either side sent GOAWAY.
func (c *Conn) isGoingAway() bool { return c.goingAway.Load() }

// Done is closed once the connection is closed.
func (c *Conn) Done() <-chan struct{} { return c.credit.closed }

// endErr is why the connection ended when the link ended it (ErrDeadPeer),
// else nil.
func (c *Conn) endErr() error {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	return c.err
}

// sendBlocked is the Credit's BLOCKED: a window frame of 0 bytes for sid,
// buffered behind the session's data; the sender's wait flushes it.
func (c *Conn) sendBlocked(sid string) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_ = c.frameLocked(typeWindow, "", AppendWindow(make([]byte, 0, 1+len(sid)+4), sid, 0), nil)
}

// sendWindow is the Credit's grant: a window frame, written at once.
func (c *Conn) sendWindow(sid string, n int) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	err := c.frameLocked(typeWindow, "", AppendWindow(make([]byte, 0, 1+len(sid)+4), sid, n), nil)
	if traceOn { // the grant is spent either way: a closed connection drops the frame
		traceEv(c.credit.tr, traceEvent{ev: "Window", sid: sid, n: n})
	}
	if err == nil {
		c.flushLocked()
	}
}

// A data frame of a session with a write deadline (wd) waits for room or
// its turn until the deadline, then returns os.ErrDeadlineExceeded; it
// then leaves the network writes to a goroutine.
func (c *Conn) frameLocked(typ byte, sid string, body []byte, wd *writeDeadline) error {
	return c.frameWaitLocked(typ, sid, body, wd, nil)
}

// frameWaitLocked is frameLocked with recheck (nil: none), which runs just
// before the frame is buffered when the frame waited (for room or its
// turn, wmu let go meanwhile), and for every data frame (given its
// length): its error is returned and nothing is buffered. A sender checks its frame's preconditions under wmu before
// it calls this; recheck is that check again, for what changed while it
// waited (spec/Link.tla SendCheck/SendBuffer, OpenCheck/OpenBuffer).
func (c *Conn) frameWaitLocked(typ byte, sid string, body []byte, wd *writeDeadline, recheck func(n int) error) error {
	waited := false
	wait := func() { // before wmu is let go
		if !waited && traceOn && recheck != nil {
			ev := "SendWait"
			if typ != typeData {
				ev = "OpenWait"
			}
			traceEv(c.credit.tr, traceEvent{ev: ev, sid: sid})
		}
		waited = true
	}
	n := len(body)
	withSID := typ == typeData || typ == typeClose || typ >= typeAccept
	if withSID {
		n += 1 + len(sid)
	}
	// Turns: while senders wait for room, a session whose data is already
	// in the buffer waits for the next one, so they each get a frame into
	// every write instead of one busy session filling buffer after buffer
	// (a waiter wakes only when a write takes the buffer, a running sender
	// at once; on a slow link one of 8 sessions moved nothing for seconds).
	// The write that takes the buffer gives it its place in line (a ticket,
	// takeLocked): woken, it may run long after senders that never
	// slept, and a network with room took the buffers those filled
	// meanwhile (under load one of 8 sessions moved nothing for 2.4 s on a
	// 1 MiB/s path; TestTurnsKeepTheirPlace).
	var my uint64
	queued := false
	var w *waiter // this sender's, once it waits
	defer c.spareLocked(&w)
	if typ == typeData && c.werr == nil && len(c.waiters) > 0 && c.wbuf != nil && c.inBuf[sid] {
		w = c.waiterLocked()
		c.turns = append(c.turns, w)
		for !w.queued && c.werr == nil && len(c.waiters) > 0 && c.wbuf != nil && c.inBuf[sid] {
			if wd.expired() {
				c.leaveTurns(w)
				return os.ErrDeadlineExceeded
			}
			wait()
			if !c.writing { // no write to wait for: this sender writes the buffer
				c.writeOrDrainLocked(wd)
				continue
			}
			c.parkLocked(w)
		}
		if my, queued = w.my, w.queued; !queued {
			c.leaveTurns(w)
		}
	}
	// A full buffer goes out first, by this sender or the write in flight.
	// Senders that wait for room take their turns in the order they came
	// (a ticket each): woken together, they would race for the room, and
	// on a slow link one could lose for seconds. Pings and pongs never
	// wait: keepAlive must not block on a network that takes nothing more.
	full := func() bool { return c.wbuf != nil && len(*c.wbuf)+5+n > cap(*c.wbuf) }
	if !queued && typ != typePing && typ != typePong && c.werr == nil && (c.ticket != c.serving || full()) {
		my, queued = c.ticket, true
		c.ticket++
	}
	if queued {
		for c.werr == nil && (my != c.serving || full()) {
			if wd.expired() { // give up the ticket: the next waiting one takes its turn
				if my == c.serving {
					c.nextTurnLocked()
				} else {
					if c.abandoned == nil {
						c.abandoned = map[uint64]bool{}
					}
					c.abandoned[my] = true
				}
				return os.ErrDeadlineExceeded
			}
			wait()
			if my == c.serving && !c.writing {
				c.writeOrDrainLocked(wd)
				continue
			}
			if w == nil {
				w = c.waiterLocked()
			}
			w.my, w.queued = my, true // wakeTurnLocked finds it by its ticket
			c.parkLocked(w)
		}
		if my == c.serving {
			c.nextTurnLocked()
		}
	}
	if c.werr != nil {
		return c.werr
	}
	// A data frame is checked again even when it did not wait: the receive
	// loop forgets a session's credit (the peer's CLOSE or ABORT) without
	// wmu, so the check that buffers it is this one, which logs its
	// SendData under the credit's lock, ordered with that Forget (finding
	// C12).
	if recheck != nil && (waited || typ == typeData) {
		if err := recheck(len(body)); err != nil {
			return err
		}
	}
	if c.wbuf == nil {
		c.wbuf = writeBufs.Get().(*[]byte)
	}
	b := binary.BigEndian.AppendUint32(*c.wbuf, uint32(n)) // #nosec G115 -- n <= maxFrame
	b = append(b, typ)
	if withSID {
		b = append(append(b, byte(len(sid))), sid...) // #nosec G115 -- len(sid) <= MaxSID
	}
	*c.wbuf = append(b, body...)
	c.txAt.Store(int64(time.Since(c.t0)))
	if typ == typeData {
		if c.inBuf == nil {
			c.inBuf = map[string]bool{}
		}
		c.inBuf[sid] = true
		if sid != c.lastData { // docs/performance.md, P4
			c.lastData, c.mixed = sid, mixedFlushes
		}
	}
	return nil
}

// mixedFlushes is how many flushes yield once data of two sessions
// followed each other.
const mixedFlushes = 64

// waiter is a goroutine parked on wmu's conditions (parkLocked): a sender
// waiting for room in wbuf, for its turn (a ticket, my, once queued) or for
// the write in flight, or closeFlushed.
//
// Each is woken alone, only when it may go on (docs/performance.md, P9;
// TestManyWritersWakeForTheirTurn): the sender whose ticket is served
// (wakeTurnLocked), and, once no write is in flight, those without a
// ticket (wroteLocked). One condition variable for all of them woke every
// waiting sender for each frame, and each took wmu only to wait again: 64
// sessions writing at once moved 2.5 GiB/s, mostly scheduler and lock
// handoffs.
type waiter struct {
	wake   chan struct{} // capacity 1: a wakeup sent before the wait is kept
	my     uint64
	queued bool
}

// signal wakes w, or leaves it a wakeup if it is not waiting yet.
func (w *waiter) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// waiterLocked returns a waiter without a ticket, reused if one is spare.
func (c *Conn) waiterLocked() *waiter {
	if n := len(c.spare); n > 0 {
		w := c.spare[n-1]
		c.spare = c.spare[:n-1]
		return w
	}
	return &waiter{wake: make(chan struct{}, 1)}
}

// spareLocked keeps *w, if any, for the next wait.
func (c *Conn) spareLocked(w **waiter) {
	if *w == nil {
		return
	}
	select {
	case <-(*w).wake: // a wakeup it did not wait for
	default:
	}
	(*w).my, (*w).queued = 0, false
	c.spare = append(c.spare, *w)
}

// parkLocked waits, wmu released, until w is woken. The caller checks its
// condition again: a wakeup may be for a condition that has passed.
func (c *Conn) parkLocked(w *waiter) {
	c.waiters = append(c.waiters, w)
	c.wmu.Unlock()
	<-w.wake
	c.wmu.Lock()
	c.woken++
	for i, o := range c.waiters {
		if o == w {
			c.waiters = append(c.waiters[:i], c.waiters[i+1:]...)
			break
		}
	}
}

// wakeTurnLocked wakes the sender whose ticket is served.
// ponytail: a scan of the parked waiters, at most the connection's
// senders; a map by ticket if many hundreds wait at once.
func (c *Conn) wakeTurnLocked() {
	for _, w := range c.waiters {
		if w.queued && w.my == c.serving {
			w.signal()
			return
		}
	}
}

// wroteLocked ends the write in flight: it wakes the sender whose ticket
// is served and those without one (they may write the buffer themselves),
// or, after a failed write, every waiter.
func (c *Conn) wroteLocked() {
	c.writing = false
	for _, w := range c.waiters {
		if c.werr != nil || !w.queued || w.my == c.serving {
			w.signal()
		}
	}
}

// leaveTurns removes t, which got no ticket, from the senders waiting for
// their turn.
func (c *Conn) leaveTurns(t *waiter) {
	for i, w := range c.turns {
		if w == t {
			c.turns = append(c.turns[:i], c.turns[i+1:]...)
			return
		}
	}
}

// nextTurnLocked passes the turn for room in the buffer to the next
// ticket, past those whose sender gave up (a write deadline).
func (c *Conn) nextTurnLocked() {
	c.serving++
	for c.abandoned[c.serving] {
		delete(c.abandoned, c.serving)
		c.serving++
	}
	c.wakeTurnLocked() // the next ticket's turn
}

// writeOrDrainLocked writes the buffer inline, or, for a sender with a
// write deadline (which must not wait on the network), from a goroutine.
func (c *Conn) writeOrDrainLocked(wd *writeDeadline) {
	if wd != nil && wd.set.Load() {
		c.writing = true
		go c.drain()
		return
	}
	c.writeLocked(false)
}

// wakeWriters wakes the senders waiting for room or their turn: a write
// deadline passed.
func (c *Conn) wakeWriters() {
	c.wmu.Lock()
	for _, w := range c.waiters {
		w.signal()
	}
	c.wmu.Unlock()
}

// flushAsync is Flush with the write from a goroutine: the caller never
// waits on the network.
func (c *Conn) flushAsync() error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if !c.writing && c.wbuf != nil {
		c.writing = true
		go c.drain()
	}
	return c.werr
}

// writeLocked writes the buffered frames, and those buffered while it
// writes, until none are left. wmu is released during each write: senders
// keep buffering, and their frames go out together in the next one.
// Writes stay in order because only one runs at a time (writing). With
// yield the writer first lets other runnable goroutines run: on a busy
// CPU they buffer their frames for this write instead of each writing
// its own; on an idle one it returns at once. Flush yields only while
// more than one session sends (mixed): one that sends alone would wait
// for nobody, a scheduler round trip per write.
//
// The sender that starts writing writes once: what was buffered meanwhile
// goes out from a drain goroutine, so that sender gets back to its own
// session. Writing for as long as others kept buffering, a sender on a
// slow, busy connection never did (its session stalled for seconds while
// the others moved).
func (c *Conn) writeLocked(yield bool) {
	c.writing = true
	if yield {
		c.wmu.Unlock()
		runtime.Gosched()
		c.wmu.Lock()
	}
	c.writeOneLocked()
	if c.wbuf != nil && c.werr == nil {
		go c.drain() // writing stays set until it is done
		return
	}
	c.wroteLocked()
}

// drain writes what was buffered while a sender wrote, and what is
// buffered meanwhile, until none is left.
func (c *Conn) drain() {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	for c.wbuf != nil && c.werr == nil {
		c.writeOneLocked()
	}
	c.wroteLocked()
}

// takeLocked takes the buffer to write, and starts a new one.
func (c *Conn) takeLocked() *[]byte {
	b := c.wbuf
	c.wbuf, c.pongEnd = nil, 0
	clear(c.inBuf)              // a new buffer: every session's turn again
	for _, t := range c.turns { // those waiting for it, first in line
		t.my, t.queued = c.ticket, true
		c.ticket++
	}
	clear(c.turns)
	c.turns = c.turns[:0]
	c.wakeTurnLocked() // the sender waiting on the full buffer starts a new one
	return b
}

// writeOneLocked writes the buffered frames, wmu released meanwhile.
func (c *Conn) writeOneLocked() {
	if c.wbuf == nil || c.werr != nil {
		return
	}
	b := c.takeLocked()
	c.wmu.Unlock()
	n, err := c.nc.Write(*b)
	c.tx.Add(uint64(n))      // #nosec G115 -- n >= 0
	if cap(*b) <= writeBuf { // not one grown for a huge frame
		*b = (*b)[:0]
		writeBufs.Put(b)
	}
	c.wmu.Lock()
	if err != nil {
		c.werr = err
	}
}

// writeFailed reports whether a write on c failed.
func (c *Conn) writeFailed() bool {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.werr != nil
}

// flush writes the buffered frames: inline when no write is in flight,
// else the write in flight takes them next. The buffer goes back to the
// pool once written, so an idle connection holds none.
func (c *Conn) flush() error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.flushLocked()
	return c.werr
}

func (c *Conn) flushLocked() {
	if !c.writing && c.wbuf != nil {
		yield := c.mixed > 0
		if yield {
			c.mixed--
		}
		c.writeLocked(yield)
	}
}

// recvFrame returns the next data, message, open or close frame; it applies
// the others itself and charges data frames against their session's
// window. A peer that breaks the credit rules gets ErrCredit (credit.go);
// the caller closes the connection on any error. A connection the link
// ended returns why (ErrDeadPeer).
func (c *Conn) recvFrame() (rxFrame, error) {
	f, err := c.next()
	if err != nil {
		return rxFrame{}, err
	}
	if f.sid != nil { // a data frame: the caller's own sid and payload
		f.SID = string(f.sid)
		if f.view {
			d := make([]byte, len(f.Data))
			copy(d, f.Data)
			f.Data = d
		}
	}
	return f.rxFrame, nil
}

// next is Recv for a receive loop that takes a data frame's sid and short
// payload as views (Mux.Serve).
func (c *Conn) next() (rframe, error) {
	for {
		f, ok, err := c.recv()
		if err != nil {
			if e := c.endErr(); e != nil {
				return rframe{}, e
			}
			c.lost(err)
			return rframe{}, err
		}
		if ok {
			if n := len(f.Data); n > 0 {
				known, last, err := c.credit.receivedSID(f.sid, n)
				if err != nil {
					c.lost(err)
					return rframe{}, err
				}
				f.known, f.last = known, last
			}
			return f, nil
		}
	}
}

// recv reads one frame; ok is false for a frame it applied.
func (c *Conn) recv() (rframe, bool, error) {
	c.recvIdle()
	if err := c.readFull(c.rhdr[:6]); err != nil {
		return rframe{}, false, err
	}
	n := int(binary.BigEndian.Uint32(c.rhdr[:4]))
	if n > MaxFrame || n < 1 {
		return rframe{}, false, ErrFrame
	}
	typ := c.rhdr[4]
	// rhdr[5] is the body's first byte: a data, open or close frame's sid_len.
	switch typ {
	case typeData:
		l := int(c.rhdr[5])
		if l > n-1 || n-1-l > MaxData {
			return rframe{}, false, ErrFrame // WIRE.md section 4, whatever the window
		}
		if m := n - 1 - l; m < viewMax {
			b, err := c.view(l + m)
			if err != nil {
				return rframe{}, false, err
			}
			return rframe{sid: b[:l], rxFrame: rxFrame{Data: b[l:]}, view: true}, true, nil
		}
		f := rframe{sid: c.rhdr[6 : 6+l], rxFrame: rxFrame{Data: newData(n - 1 - l)}}
		if err := c.readFull(f.sid); err != nil {
			return rframe{}, false, err
		}
		if err := c.readFull(f.Data); err != nil {
			return rframe{}, false, err
		}
		return f, true, nil
	case typeMsg:
		b := make([]byte, n)
		b[0] = c.rhdr[5]
		if err := c.readFull(b[1:]); err != nil {
			return rframe{}, false, err
		}
		return rframe{rxFrame: rxFrame{Msg: b}}, true, nil
	case typeWindow:
		b, err := c.small(n, 5, 5+MaxSID)
		if err != nil {
			return rframe{}, false, err
		}
		sid, inc, err := ParseWindow(b)
		if err != nil {
			return rframe{}, false, err
		}
		if inc == 0 && c.credit.grows {
			c.credit.peerBlocked(sid) // a BLOCKED (spec/CreditGrow.tla RecvAB)
			return rframe{}, false, nil
		}
		return rframe{}, false, c.credit.Grant(sid, inc)
	case typeChainOpen:
		l := int(c.rhdr[5])
		fixed := 1 + traceLen
		if l > n-1-fixed || n-1-l-fixed > MaxHeader {
			return rframe{}, false, ErrFrame
		}
		b := make([]byte, n-1)
		if err := c.readFull(b); err != nil {
			return rframe{}, false, err
		}
		sid := string(b[:l])
		if c.credit.inUse(sid) {
			return rframe{}, false, ErrFrame // an id in use (WIRE.md section 5)
		}
		if c.credit.count(byPeer) >= c.maxSessions {
			return rframe{}, false, ErrFull // the peer ignored this side's max sessions
		}
		c.credit.open(sid, byPeer)
		if traceOn {
			traceEv(c.credit.tr, traceEvent{ev: "Recv", t: "open", sid: sid})
		}
		f := rxFrame{SID: sid, Open: true, Header: b[l+fixed:]}
		f.Chain.Hops = b[l]
		copy(f.Chain.Trace[:], b[l+1:])
		return rframe{rxFrame: f}, true, nil
	case typeAccept:
		b, err := c.small(n, 2, 2+MaxSID)
		if err != nil {
			return rframe{}, false, err
		}
		l := int(b[0])
		if l != n-2 {
			return rframe{}, false, ErrFrame
		}
		sid := string(b[1 : 1+l])
		known, err := c.credit.answered(sid)
		if traceOn && err == nil {
			traceEv(c.credit.tr, traceEvent{ev: "Recv", t: "accept", sid: sid})
		}
		if err != nil || !known {
			return rframe{}, false, err // an unknown session's: ignored
		}
		return rframe{rxFrame: rxFrame{SID: sid, Accept: true, Chain: Chain{Hops: b[n-1]}}}, true, nil
	case typeAbort:
		l := int(c.rhdr[5])
		cl := c.countLen()
		if n < 9+l+cl || n > 9+l+cl+MaxAbortMsg {
			return rframe{}, false, ErrFrame
		}
		b := make([]byte, n-1)
		if err := c.readFull(b); err != nil {
			return rframe{}, false, err
		}
		a, err := parseAbort(b[l : len(b)-cl])
		if err != nil {
			return rframe{}, false, err
		}
		sid := string(b[:l])
		if a.Refused {
			if known, err := c.credit.answered(sid); err != nil || !known {
				if traceOn && err == nil { // read and dropped: its line, or the trace's queue keeps it (C18 k)
					traceEv(c.credit.tr, traceEvent{ev: "Recv", t: "close", sid: sid, n: 4})
				}
				return rframe{}, false, err
			}
		}
		count := c.credit.rcvdOf(sid) // no count (countsResets): what arrived
		if cl > 0 {
			count = binary.BigEndian.Uint64(b[len(b)-cl:])
		}
		ahead, err := c.credit.resetAt(sid, count)
		if err != nil {
			return rframe{}, false, err
		}
		if traceOn {
			code := 3
			if a.Refused {
				code = 4
			}
			e := traceEvent{ev: "Recv", t: "close", sid: sid, n: code}
			if ahead {
				e.t, e.n = "ahead", int(count) // #nosec G115 -- a test's bytes
			}
			traceEv(c.credit.tr, e)
		}
		c.abort(a, true)
		return rframe{rxFrame: rxFrame{SID: sid, Close: true, Reset: true, Abort: a, ahead: ahead, count: count}}, true, nil
	case typeClose:
		b, err := c.small(n, 2, 2+MaxSID+countLen)
		if err != nil {
			return rframe{}, false, err
		}
		l, code := int(b[0]), byte(closeReset+1)
		if l+2 <= n {
			code = b[l+1]
		}
		want := 2 // sid_len, sid, code; a reset's count after it
		if code == closeReset {
			want += c.countLen()
		}
		if l != n-want || code > closeReset {
			return rframe{}, false, ErrFrame
		}
		sid, half := string(b[1:1+l]), code == closeHalf
		var count uint64
		ahead := false
		e := traceEvent{ev: "Recv", t: "close", sid: sid, n: int(code)}
		switch {
		case half:
			c.credit.halfClosed(sid, finRecv, e)
		case code == closeReset:
			count = c.credit.rcvdOf(sid) // no count (countsResets): what arrived
			if c.countsResets() {
				count = binary.BigEndian.Uint64(b[l+2:])
			}
			if ahead, err = c.credit.resetAt(sid, count); err != nil {
				return rframe{}, false, err
			}
			if traceOn {
				if ahead {
					e.t, e.n = "ahead", int(count) // #nosec G115 -- a test's bytes
				}
				traceEv(c.credit.tr, e)
			}
		case traceOn:
			c.credit.Forget(sid)
			traceEv(c.credit.tr, e)
		default:
			c.credit.Forget(sid)
		}
		return rframe{rxFrame: rxFrame{SID: sid, Close: true, Half: half, Reset: code == closeReset, ahead: ahead, count: count}}, true, nil
	case typePing, typePong:
		b, err := c.small(n, pingLen, pingLen)
		if err != nil {
			return rframe{}, false, err
		}
		if typ == typePing {
			// keepAlive answers, never this loop; only the latest ping
			// needs an answer (a GOAWAY's ping must get one). recv is the
			// only sender, so the send finds room.
			select {
			case <-c.pong:
			default:
			}
			if traceOn { // before the send: keepAlive's Pong may log at once
				traceEv(c.credit.tr, traceEvent{ev: "Recv", t: "ping"})
			}
			c.pong <- [pingLen]byte(b)
		} else {
			sent := time.Duration(binary.BigEndian.Uint64(b)) // #nosec G115 -- our own ping's time
			c.synced(int64(sent))
			// Past goAwayAt: a ping buffered after our GOAWAY (pingTime).
			if at := c.goAwayAt.Load(); at > 0 && int64(sent) > at {
				c.drainedOnce.Do(func() { close(c.drained) })
			}
			if traceOn {
				traceEv(c.credit.tr, traceEvent{ev: "Recv", t: "pong"})
			}
			if rtt := time.Since(c.t0) - sent; c.credit.obs != nil && rtt >= 0 && sent > 0 {
				c.credit.obs.PingRTT(rtt)
			}
		}
		return rframe{}, false, nil
	case typeGoAway:
		if n < 4 || n > 4+MaxReason {
			return rframe{}, false, ErrFrame
		}
		b := make([]byte, n-1)
		if err := c.readFull(b); err != nil {
			return rframe{}, false, err
		}
		ga := parseGoAwayReason(b[3:]) // the body's first byte is rhdr[5]: drain_ms is it and b[:3]
		c.peerGA.CompareAndSwap(nil, ga)
		if traceOn {
			// The mark and its line under wmu, as sendOpen checks the
			// mark, buffers its OPEN and logs it: the trace orders them
			// as the wire does (the receive loop logged it without wmu,
			// so an OPEN buffered first could be logged after it).
			c.wmu.Lock()
			c.goingAway.Store(true)
			traceEv(c.credit.tr, traceEvent{ev: "Recv", t: "goaway", n: int(ga.Reason)})
			c.wmu.Unlock()
		} else {
			c.goingAway.Store(true)
		}
		c.peerGoAwayOnce.Do(func() {
			close(c.peerGoAway)
			if c.credit.obs != nil {
				c.credit.obs.GoAway(c.id)
			}
		})
		return rframe{}, false, nil
	case typeEndAck:
		b, err := c.small(n, 1, 1+MaxSID)
		if err != nil {
			return rframe{}, false, err
		}
		if l := int(b[0]); l != n-1 {
			return rframe{}, false, ErrFrame
		}
		return rframe{rxFrame: rxFrame{SID: string(b[1:n]), EndAck: true}}, true, nil
	default:
		return rframe{}, false, ErrFrame
	}
}

// sendEndAck buffers an ENDACK for sid (FeatureEndAck): this side's
// reader took the peer's half close (WIRE.md section 13).
func (c *Conn) sendEndAck(sid string) error {
	if len(sid) > MaxSID {
		return errSID
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return c.frameLocked(typeEndAck, sid, nil, nil)
}

// small reads the rest of a frame body of n bytes, which must be within
// [lo, hi], into rhdr; its first byte (rhdr[5]) is already read.
func (c *Conn) small(n, lo, hi int) ([]byte, error) {
	if n < lo || n > hi {
		return nil, ErrFrame
	}
	b := c.rhdr[5 : 5+n]
	if err := c.readFull(b[1:]); err != nil {
		return nil, err
	}
	return b, nil
}

// keepAlive runs a connection's liveness: it pings once nothing
// arrived for the interval, ends the connection (ErrDeadPeer) once nothing
// arrived for the timeout after the ping, and answers the peer's pings.
// It also pings once it sent nothing for the interval, though bytes
// arrive: its peer then hears from it at least every interval, even when
// that peer's own ping waits behind megabytes this side reads slowly.
func (c *Conn) keepAlive() {
	iv, to := c.live.Interval, c.live.Timeout
	t := time.NewTimer(iv)
	defer t.Stop()
	pingAt, looked := time.Duration(-1), false
	for {
		select {
		case <-c.credit.closed:
			return
		case b := <-c.pong:
			c.control(typePong, b[:])
			continue
		case <-t.C:
		}
		if h := testHookLiveFire.Load(); h != nil {
			(*h)(c, pingAt)
		}
		now, rx, tx := c.liveNow()
		if traceOn {
			traceLive(c, "Fire", now, rx, tx, pingAt, looked)
		}
		dead, ping, due, at, look := liveFire(now, rx, tx, pingAt, looked, iv, to, iv/4)
		if dead {
			if traceOn {
				traceLive(c, "Dead", now, rx, tx, pingAt, looked)
			}
			c.fail(ErrDeadPeer)
			return
		}
		if ping {
			c.ping()
		}
		pingAt, looked = at, look
		t.Reset(due - now)
	}
}

// liveNow is keepAlive's clock as its timer fires: now, the last read
// (rxAt) and the last frame buffered to send (txAt), since the Conn's t0,
// in whole microseconds, the unit of its trace (spec/TraceLive.tla). Decided on nanoseconds, a fire with now - rx
// a fraction of a microsecond under Interval was idle to the code and a
// ping to the model, which then refused the trace's next step (link
// spec-traces, TestChainMiddleHopFaultsMixed, 2026-12-10).
func (c *Conn) liveNow() (now, rx, tx time.Duration) {
	return time.Since(c.t0).Truncate(time.Microsecond), time.Duration(c.rxAt.Load()).Truncate(time.Microsecond), time.Duration(c.txAt.Load()).Truncate(time.Microsecond)
}

// liveFire is one pass of keepAlive's loop once its timer fired at now,
// the last bytes received at rx, the last frame sent at tx, the ping
// waiting for its answer sent at pingAt (-1: none), looked whether an
// earlier fire since it found nothing read, all since the Conn's t0 (spec/Liveness.tla FireAt;
// liveness_mbt_test.go replays the model's steps on it): the peer is dead,
// or keepAlive pings first (ping), then waits for its timer at due with
// the ping at at (-1: none) and look.
//
// The verdict needs a look (spec/README.md "Starvation"): a process that
// did not run for a while has its timer fire before its receive loop read
// the bytes waiting in the socket, so a fire that finds nothing read is a
// look first, and the verdict comes at a later fire, gap after the look at
// the earliest: the receive loop runs meanwhile.
func liveFire(now, rx, tx, pingAt time.Duration, looked bool, iv, to, gap time.Duration) (dead, ping bool, due, at time.Duration, look bool) {
	if pingAt >= 0 && rx < pingAt { // nothing since the ping
		if looked && now-pingAt >= to {
			return true, false, 0, pingAt, true
		}
		return false, false, max(pingAt+to, now+gap), pingAt, true
	}
	if rx+iv > now { // heard from within an interval
		if tx+iv > now { // and sent within one
			return false, false, min(rx, tx) + iv, -1, false
		}
		// Sent nothing for an interval: ping so the peer hears from this
		// side (its own ping may wait behind data this side reads slowly).
		// No ping waits for an answer: the verdict stays rx's, as before.
		return false, true, rx + iv, -1, false
	}
	// Ping, and look again an interval on (Timeout is at least that): once
	// the pong came the next ping goes Interval after it, so a peer that
	// dies right after it is dead Interval + Timeout after its last frame
	// (not 2 x Timeout).
	return false, true, now + iv, now, false
}

// control writes a ping or pong at once, from a goroutine of its own when
// no write is in flight: keepAlive never waits for the network.
//
// A pong that still waits as the last frame buffered answers a newer ping
// in its place (it is then still after every frame sent before that ping
// was read): a peer that pings faster than it reads gets one pong per
// write, never a buffer that grows with its pings.
func (c *Conn) control(typ byte, b []byte) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.controlLocked(typ, b)
}

func (c *Conn) controlLocked(typ byte, b []byte) {
	if typ == typePing {
		b = c.pingTime()
	}
	if typ == typePong && c.wbuf != nil && len(*c.wbuf) == c.pongEnd {
		copy((*c.wbuf)[c.pongEnd-pingLen:], b)
		if traceOn {
			traceEv(c.credit.tr, traceEvent{ev: "Pong", n: 1})
		}
		return
	}
	if c.frameLocked(typ, "", b, nil) != nil {
		return
	}
	if traceOn {
		e := traceEvent{ev: "Pong"}
		if typ == typePing {
			e.ev = "Ping"
			if at := c.goAwayAt.Load(); at > 0 && int64(binary.BigEndian.Uint64(b)) > at { // #nosec G115 -- our own time
				e.n = 1
			}
		}
		traceEv(c.credit.tr, e)
	}
	if typ == typePong {
		c.pongEnd = len(*c.wbuf)
	}
	if !c.writing {
		c.writing = true
		go c.drain()
	}
}

// fail ends the connection for err, which Recv and Err then report.
func (c *Conn) fail(err error) {
	c.errMu.Lock()
	if c.err == nil {
		c.err = err
	}
	c.errMu.Unlock()
	_ = c.Close()
}

// lost records what ended the connection when this side did not close it
// (ConnDown's error): the peer's close (io.EOF), a reset, a broken frame.
func (c *Conn) lost(err error) {
	select {
	case <-c.credit.closed:
		return
	default:
	}
	if c.closing.Load() {
		return
	}
	c.errMu.Lock()
	if c.cause == nil {
		c.cause = err
	}
	c.errMu.Unlock()
}

// closeWait is how long a Close lets the network connection say goodbye:
// TLS writes an alert first, and waits 5 s for a peer that reads nothing
// (its host gone, or stuck) to leave it room.
const closeWait = 100 * time.Millisecond

// Close closes the connection; senders waiting for credit give up.
// ConnDown gets why it ended: ErrDeadPeer, what the peer or the network
// did (lost), or nil when this side closed it; SessionClose, the same
// error, for each session still open, before it. A later Close returns
// the connection's close error (net.ErrClosed on a TCP or TLS
// connection). It returns within a tenth of a second, whatever the peer
// reads.
func (c *Conn) Close() error {
	c.down()
	return c.closeNet()
}

// closeNet closes the network connection. Past closeWait its writes fail
// at once, a TLS goodbye's too, whose own deadline this replaces.
func (c *Conn) closeNet() error {
	t := time.AfterFunc(closeWait, func() { _ = c.nc.SetWriteDeadline(time.Unix(1, 0)) })
	defer t.Stop()
	return c.nc.Close()
}

// down ends what the connection carries, before its network connection
// closes: nobody waits for that to learn it.
func (c *Conn) down() {
	c.credit.Close()
	c.downOne.Do(func() {
		if traceOn {
			traceEv(c.credit.tr, traceEvent{ev: "ConnClose"})
		}
		if c.credit.obs != nil {
			why := c.why()
			c.credit.cutSessions(why)
			c.credit.obs.ConnDown(c.id, why)
		}
	})
}

// why is what ended the connection: ErrDeadPeer, what the peer or the
// network did (lost), or nil when this side closed it.
func (c *Conn) why() error {
	c.errMu.Lock()
	defer c.errMu.Unlock()
	if c.err != nil {
		return c.err
	}
	return c.cause
}

// closeFlushed closes the connection once the frames buffered so far are
// written: a leaving connection's last tails and CLOSE frames reach the
// peer. Where the connection has a write side of its own to close (TCP,
// TLS) it closes that and leaves the rest to the peer's close, so frames
// the peer sends meanwhile (window updates) do not reset the connection
// under bytes it has yet to read; after wait it closes anyway.
func (c *Conn) closeFlushed(wait time.Duration) {
	c.closing.Store(true)
	c.wmu.Lock()
	var w *waiter
	for (c.writing || c.wbuf != nil) && c.werr == nil {
		if !c.writing {
			c.flushLocked()
			continue
		}
		if w == nil {
			w = c.waiterLocked()
		}
		c.parkLocked(w) // woken by wroteLocked
	}
	c.spareLocked(&w)
	if traceOn {
		traceEv(c.credit.tr, traceEvent{ev: "Leave"})
	}
	c.wmu.Unlock()
	if cw, ok := c.nc.(interface{ CloseWrite() error }); ok {
		t := time.AfterFunc(wait, func() { _ = c.Close() }) // CloseWrite waits as Close does (closeWait)
		defer t.Stop()
		if cw.CloseWrite() == nil {
			<-c.credit.closed
			return
		}
	}
	_ = c.Close()
}
