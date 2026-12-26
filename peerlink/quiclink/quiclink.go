// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

// Package quiclink is a peerlink.Link over QUIC (github.com/quic-go/quic-go):
// one QUIC connection per peer, each session a bidirectional QUIC stream.
// QUIC streams are independent: a packet lost on one session delays that
// session only, where a TCP connection holds back every session behind it.
// QUIC also keeps a connection across an address change of its dialler
// (connection migration: Wi-Fi to cellular, a NAT rebinding its port).
//
// On the wire a session's stream starts with a preamble: the header's
// length (two bytes, big endian) and the header. CloseWrite ends the
// stream's send side (FIN); Close ends it and stops reading
// (STOP_SENDING); Reset cancels both sides with an error code, so the peer
// reads an error, never io.EOF. A Node's Drain opens a unidirectional
// control stream on each of its connections and sends GOAWAY ('G') on it,
// then DONE ('D') once its own sessions on that connection ended, after
// 'N' and the count of the streams it opened there; a peer
// opens nothing more on a connection it got GOAWAY on, and the connection
// closes (CONNECTION_CLOSE, code 0) once one side has the other's DONE,
// every stream the other opened arrived, and no session of its own left
// on it: nothing either side still reads is in flight then. A draining Node refuses new connections (CONNECTION_REFUSED)
// and resets the streams peers open (code 1).
//
// Chaining: a connection (ALPNEndAck, the one application protocol)
// carries sessions that answer opens (peerlink.ChainSession): an open's
// link.Chain precedes its preamble, the accepter's answer precedes its
// bytes, and a link.Abort's code and hops travel in the stream error code
// (chain.go), and its sessions acknowledge ends (CloseWriteSync,
// endack.go).
//
// TLS 1.3 is QUIC's own and the caller's: Config.TLS (the listener's
// certificate, its ClientAuth) and the tls.Config the caller dials with.
// Handshakes are 1-RTT: 0-RTT is off (its data can be replayed).
//
// Liveness comes from a link.Liveness: QUIC keep-alive (a PING) Interval
// after the last packet received (no sooner than 1.5 probe timeouts of
// the path: quic-go's floor), and a check of quiclink's own that closes a
// connection that received no packet for that keep-alive period +
// Timeout/2 (conn.watch): a silent peer is dead within Interval +
// 17/16 Timeout of its last packet, or 1.5 PTO + 17/16 Timeout on a path
// whose PTO is over 2/3 of Interval (link's spec/QuicWatch.tla), and
// Timeout/2 or more after the keep-alive went out (quic-go's idle timer
// start: a keep-alive the process sent late moves the verdict with it);
// the check looks at a verdict again Timeout/16 later, after quic-go read
// what waited in the socket (finding QW4). Silence counts only while the process runs: after a gap in
// which the check itself did not run (a starved process), its packets
// waiting in the socket are read before it judges (link's spec/README.md
// "Starvation"). QUIC's own idle timeout, which judges by the clock alone,
// is a backstop of 4 x (Interval + Timeout); against a peer that
// advertises less, QUIC takes the peer's. QUIC's keep-alive is never more
// often than 1.5 probe timeouts of the path. DeadAfter states the bound.
//
// The reverse direction (peerlink's contract): a Node without Config.Dial
// opens its sessions on the connections its peers dialled in, and a Node
// listing a peer in Config.Connect dials it from Serve and keeps a
// connection up, redialling as it ends.
package quiclink

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	quic "github.com/nfltr/quic-go"
)

// Codes of a stream's error: the peer reads a *quic.StreamError with one.
const (
	CodeRefused quic.StreamErrorCode = 1 // draining, not serving, or a bad preamble
	CodeReset   quic.StreamErrorCode = 2 // the peer's Reset
	CodeClosed  quic.StreamErrorCode = 3 // the peer's Close: it reads no more
)

// Connection error codes: the peer reads a *quic.ApplicationError with one.
const (
	CodeDone          quic.ApplicationErrorCode = 0 // drained: no session was left
	CodeDrainDeadline quic.ApplicationErrorCode = 1 // a Drain's ctx ended with sessions open
	CodeUnnamed       quic.ApplicationErrorCode = 2 // ServedPeer refused the connection
	CodeDeadPeer      quic.ApplicationErrorCode = 3 // nothing arrived for DeadAfter
	// CodeNoAckFrequency: the peer did not advertise min_ack_delay
	// (ErrNoAckFrequency).
	CodeNoAckFrequency quic.ApplicationErrorCode = 4
	// 5: CodeBusy (demux.go)
	// CodeControlUnread: the peer left more than 1 MiB of this side's
	// control messages (its sessions' receipts and ends) unread.
	CodeControlUnread quic.ApplicationErrorCode = 6
)

// maxHeader is the longest session header.
const maxHeader = 1<<16 - 1

// Config is a Node's settings. Every policy in it is the caller's.
type Config struct {
	// Dial connects to peer with qc (the Node's QUIC settings: liveness,
	// windows, stream limit) and the caller's TLS: quic.DialAddr(ctx,
	// addr, tlsConf, qc), say, or Transport.Dial on a socket of the
	// caller's. A Node's tls.Configs need NextProtos {ALPNEndAck}: every
	// connection is spoken as ALPNEndAck. Its
	// error returns from Open at once. nil: the Node dials nothing, and
	// Open opens on the connections the peer dialled in (see Open).
	Dial func(ctx context.Context, peer string, qc *quic.Config) (*quic.Conn, error)
	// Connect is the peers Serve dials when it starts and keeps one
	// connection up to until Drain (redialling after 100 ms, doubling to
	// 5 s while dials fail), so that they open sessions toward this Node
	// on it: a Node behind NAT, say, that its peers cannot dial.
	Connect []string
	// PacketConn is the UDP socket Serve accepts connections on, with
	// TLS (its certificate, ClientAuth and ClientCAs to name peers by
	// their certificates; NextProtos ALPNEndAck when empty). nil: the Node only
	// dials.
	PacketConn net.PacketConn
	TLS        *tls.Config
	// Transport, instead of PacketConn, is a quic.Transport the caller
	// shares (direct.go: one UDP socket for the agent link to the relay,
	// QAD and direct paths); Serve listens on it and Drain leaves it
	// open (it closes the listener). Set its StatelessResetKey, as a
	// Node's own Transport does, so a peer learns at once of a connection
	// it dropped.
	Transport *quic.Transport
	// Class, instead of PacketConn or Transport, is the Node's class of a
	// Demux (demux.go): Serve takes the connections whose application
	// protocol chose the class, with TLS (the class's certificate; its NextProtos are the
	// class's ALPNs), and Drain closes the class, never the socket.
	Class *Class
	// ServedPeer names the peer of a connection Serve accepted (for
	// accept); an error closes the connection. nil: the Subject
	// CommonName of the certificate the peer presented, which TLS
	// verified (none: the connection is closed).
	ServedPeer func(c *quic.Conn) (string, error)
	// Liveness: keep-alive after Interval, the connection dead after
	// Interval + Timeout without a packet. Zero: link.LivenessDefault.
	Liveness link.Liveness
	// Window is how many bytes of one session this side buffers (0:
	// link.DefaultWindow, 1 MiB); a connection buffers 16 windows.
	Window int
	// MaxWindow is the most one session's window grows to (0: Window,
	// fixed). It starts at Window and doubles while the reader takes a
	// window within a few RTTs (quic-go's auto-tuning, as Chromium's): a
	// window must cover the path's bandwidth-delay product, 16 MiB held
	// one session on a 260 ms path to 0.45 Gbit/s, and a slow reader's
	// stays small. A connection still buffers at most 16 Windows.
	MaxWindow int
	// ConnWindow, where set, makes a connection's receive window start at
	// Window and grow to MaxWindow, like a session's, each growth by
	// delta asked of ConnWindow first (quic-go's
	// AllowConnectionWindowIncrease; false: the window stays): one budget
	// over every connection of a relay that many parties send to. nil: a
	// connection buffers 16 Windows, fixed. It must not call into c.
	ConnWindow func(c *quic.Conn, delta uint64) bool
	// MaxSessions is how many sessions the peer may have open toward this
	// side on one connection (0: link.DefaultMaxSessions, 1024).
	MaxSessions int
	// Conns is how many connections this Node dials to one peer (0: 1):
	// Open puts a session on an idle one, else dials another while there
	// are fewer, else takes the least loaded. quic-go runs one goroutine
	// per connection for every packet on it, so a peer's sessions on
	// several connections use several cores at both ends (one bulk
	// transfer over several sessions: nfltr-send). Each connection has
	// its own windows (16 sessions' Window) and its own handshake through
	// Dial. Serve's Connect keeps one connection to each peer it names.
	Conns int
	// Datagrams offers QUIC DATAGRAM frames (RFC 9221) on this Node's
	// connections: a session's SendDatagram and OnDatagram (datagram.go),
	// where the peer offers them too.
	Datagrams bool
	// Acks is the ACK rate this Node asks its peers for (zero:
	// DefaultAckPolicy).
	Acks AckPolicy
	// Congestion is the congestion controller of this Node's connections
	// (zero: CongestionBBR).
	Congestion Congestion
	// NoPacing sends the packets the congestion window allows at once
	// instead of spacing them at the controller's rate (zero: paced).
	NoPacing bool
	// MaxPacketSize is the largest UDP payload this Node sends and reads:
	// path MTU discovery stops there and at the peer's (0: 1452; 1200 to
	// 8952, jumbo above 1452: a Dial's quic.Transport sets its own too).
	MaxPacketSize int
	// Socket is the UDP socket settings of PacketConn's (zero: today's,
	// see Socket); SocketBuffers reports what the host gave. A Transport's
	// or Dial's socket is the caller's: set them on its quic.Transport.
	Socket Socket
}

// Node is a peerlink.Link over QUIC. Sessions are *Session: read and write
// deadlines. Its methods are safe from any goroutine.
type Node struct {
	cfg Config
	qc  *quic.Config

	mu       sync.Mutex
	dialled  map[string]*peerConns // the connections this Node dialled, by peer
	served   map[string][]*conn    // the connections Serve accepted, by peer; none empty
	changed  chan struct{}         // closed when served changes
	accept   func(string, []byte, peerlink.Session)
	draining bool
	drained  chan struct{} // closed when Drain starts
	dialling int           // dials in flight: Drain waits for them
	cut      bool          // a Drain's ctx ended: close what a dial still brings
	sessions sync.WaitGroup
	tr       io.Closer      // what Drain closes: the Node's socket, or its listener on a shared Transport
	live     map[*conn]bool // the connections running (run), for Stats
	ended    link.ConnStats // the counters of those that ended

	dgDropped  atomic.Uint64 // DATAGRAM frames dropped
	endAckIdle time.Duration // CloseWriteSync's idle bound (endack.go)
	ctlQueue   int           // a connection's control messages waiting for QUIC, at most (maxCtlQueue; endack.go)
}

var (
	_ peerlink.Link    = (*Node)(nil)
	_ peerlink.Session = (*Session)(nil)
)

// New returns a Node; it dials nothing until Open or Serve. It refuses a
// Config that cannot work, naming the field: neither Dial nor PacketConn;
// a PacketConn without TLS; Connect without Dial; a negative Conns; an
// invalid Liveness, Window or MaxSessions (as link.Config.Validate), Acks,
// Congestion or MaxPacketSize; a negative Socket buffer; Socket without
// PacketConn.
func New(cfg Config) (*Node, error) {
	switch {
	case cfg.PacketConn != nil && cfg.Transport != nil:
		return nil, errors.New("quiclink: Config.PacketConn and Config.Transport are both set: Serve listens on one")
	case cfg.Class != nil && (cfg.PacketConn != nil || cfg.Transport != nil):
		return nil, errors.New("quiclink: Config.Class is set with Config.PacketConn or Config.Transport: the class's Demux has the socket")
	case cfg.Class != nil && cfg.TLS == nil:
		return nil, errors.New("quiclink: Config.Class is set but Config.TLS is nil: set the class's certificate")
	case cfg.Transport != nil && cfg.TLS == nil:
		return nil, errors.New("quiclink: Config.Transport is set but Config.TLS is nil: set the listener's certificate")
	case cfg.Dial == nil && cfg.PacketConn == nil && cfg.Transport == nil && cfg.Class == nil:
		return nil, errors.New("quiclink: Config.Dial and Config.PacketConn are both nil: set Dial to open sessions to peers, PacketConn (and TLS) to take theirs, or both")
	case cfg.PacketConn != nil && cfg.TLS == nil:
		return nil, errors.New("quiclink: Config.PacketConn is set but Config.TLS is nil: set the listener's certificate (and ClientCAs with ClientAuth tls.RequireAndVerifyClientCert, to name peers by their certificates)")
	case len(cfg.Connect) > 0 && cfg.Dial == nil:
		return nil, errors.New("quiclink: Config.Connect needs Config.Dial: set Dial to reach the peers it names")
	case cfg.MaxWindow != 0 && cfg.MaxWindow < max(cmpOr(cfg.Window, link.DefaultWindow), 1):
		return nil, fmt.Errorf("quiclink: Config.MaxWindow %d: want 0 (Window) or at least Window (%d)", cfg.MaxWindow, cmpOr(cfg.Window, link.DefaultWindow))
	case cfg.Conns < 0:
		return nil, fmt.Errorf("quiclink: Config.Conns %d: want 0 (one) or more connections per peer", cfg.Conns)
	}
	if err := (link.Config{Liveness: cfg.Liveness, Window: cfg.Window, MaxSessions: cfg.MaxSessions}).Validate(); err != nil {
		return nil, fmt.Errorf("quiclink: %w", err)
	}
	if err := cfg.validateKnobs(); err != nil {
		return nil, err
	}
	acks := cfg.Acks
	if acks == (AckPolicy{}) {
		acks = DefaultAckPolicy
	}
	if err := acks.validate(); err != nil {
		return nil, err
	}
	n := &Node{cfg: cfg, endAckIdle: endAckIdle, ctlQueue: maxCtlQueue, dialled: map[string]*peerConns{}, served: map[string][]*conn{}, live: map[*conn]bool{},
		changed: make(chan struct{}), drained: make(chan struct{})}
	n.qc = quicConfig(cfg, n.liveness(), acks)
	if h := testHookQUICConfig.Load(); h != nil {
		(*h)(n.qc)
	}
	if cfg.Class != nil {
		if err := cfg.Class.bind(n.qc, cfg.TLS); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// idleBackstop times Interval + Timeout is QUIC's idle timeout: past any
// verdict of watch, which judges only silence it saw while running (QUIC's
// idle timer took a starved process's waiting packets for silence).
const idleBackstop = 4

func cmpOr(v, def int) int {
	if v == 0 {
		return def
	}
	return v
}

func (n *Node) liveness() link.Liveness {
	if n.cfg.Liveness == (link.Liveness{}) {
		return link.LivenessDefault
	}
	return n.cfg.Liveness
}

// DeadAfter is the Node's dead-peer bound: Interval + Timeout of
// Config.Liveness (zero: link.LivenessDefault), and Timeout/16 for the
// verdict's second look (finding QW4), given both Nodes use the same
// liveness, on a path whose probe timeout is at most 2/3 of Interval (on a
// slower one quic-go's keep-alive comes 1.5 PTO after the last packet, and
// the bound is 1.5 PTO + 17/16 Timeout).
func (n *Node) DeadAfter() time.Duration {
	l := n.liveness()
	return l.Interval + l.Timeout + l.Timeout/16
}

// QUICConfig is a copy of the Node's QUIC settings, for Config.Dial.
func (n *Node) QUICConfig() *quic.Config { return n.qc.Clone() }

// conn is one QUIC connection and the sessions this Node has on it.
type conn struct {
	q     *quic.Conn
	peer  string
	n     *Node
	gone  atomic.Bool   // the peer sent GOAWAY: open nothing more here
	done  chan struct{} // the peer sent DONE
	dOnce sync.Once

	ec endConn // its sessions by stream id, the control stream's queue

	opened atomic.Uint64 // streams this side opened on it (Open): its 'N' before DONE

	// under n.mu
	active int
	idle   chan struct{} // closed (and replaced) when active, pending, accepted or peerOpened change
	// The peer's streams: accepted (AcceptStream returned them), pending
	// (accepted, not yet counted in active or refused), and peerOpened,
	// how many the peer opened (its 'N' before its DONE): the connection
	// closes on DONE only once every one of them arrived and ended, so a
	// session the peer opened and closed before its Drain is not dropped
	// in flight (TestDrainKeepsAnUnacceptedSession; HTTP/2 and HTTP/3
	// GOAWAY's last stream ID, RFC 9113 6.8, RFC 9114 5.2).
	accepted, peerOpened uint64
	pending              int

	dg dgrams // datagram receivers (datagram.go)
}

func (n *Node) newConn(q *quic.Conn, peer string) *conn {
	c := &conn{q: q, peer: peer, n: n, done: make(chan struct{}), idle: make(chan struct{})}
	c.ec.wake = make(chan struct{}, 1)
	return c
}

// addLocked counts a session on c; false once draining.
func (c *conn) addLocked() bool {
	if c.n.draining {
		return false
	}
	c.active++
	c.n.ended.SessionsOpened++ // a counter: Stats adds the live connections' bytes to it
	c.n.sessions.Add(1)
	return true
}

func (c *conn) end() {
	c.n.mu.Lock()
	c.active--
	c.changedLocked()
	c.n.mu.Unlock()
	c.n.sessions.Done()
}

// changedLocked wakes the waiters of c's idle state (under n.mu).
func (c *conn) changedLocked() {
	close(c.idle)
	c.idle = make(chan struct{})
}

// watch closes c once no packet arrived for DeadAfter. QUIC's idle timer
// runs from the first packet sent after the last one received, and a
// connection that cannot send then (its writes stalled, its congestion
// window full) sends it late: by as long as it could not send.
// Sampling every Timeout/4 and closing after keepAliveAfter + Timeout/2
// without a packet, and Timeout/2 after quic-go's idle timer started (the
// keep-alive sent), then looking again a quarter period later (DeadAfter)
// while a live peer's answer to the keep-alive arrives within a round trip
// under Timeout/2 (spec/QuicWatch.tla). Short stops (under 1.25 periods,
// unseen in the tick gaps) that delay the keep-alive delay the verdict
// with it (finding QW2); one that ends at the verdict tick, before quic-go
// read the answer waiting in the socket, is taken back by the second look
// (finding QW4).
//
// A tick more than 1.25 periods after the one before came to a process
// that did not run meanwhile: quic-go has not read the packets waiting in
// the socket yet, so that gap is not silence seen (seen moves on by it) and
// the next tick judges (link's spec/README.md "Starvation").
//
// Hearing from the peer is not enough: a path may carry the peer's packets
// and none of ours, or only the small ones. So the same rule judges what the
// peer acknowledges: c closes also once something waited for its ACK all that
// time and none came (TCP_USER_TIMEOUT, RFC 5482; QuicWatchAcks.cfg), and
// the session's owner takes another path.
func (c *conn) watch() {
	l := c.n.liveness()
	g := l.Timeout / 4
	tk := time.NewTicker(g)
	defer tk.Stop()
	now := time.Now()
	w := watchState{last: c.q.ConnectionStats().PacketsReceived, seen: now, prev: now}
	acks := watchState{seen: now, prev: now}
	for {
		select {
		case <-c.q.Context().Done():
			return
		case <-tk.C:
			if h := testHookWatchTick.Load(); h != nil {
				(*h)(c.peer)
			}
			now := time.Now()
			st := c.q.ConnectionStats()
			quiet := keepAliveAfter(l.Interval, st) + l.Timeout/2
			silent := w.tick(now, st.PacketsReceived, st.IdleTimeoutStart, g, quiet)
			unacked := acks.tickAcks(now, st.UnackedSince, g, quiet)
			if !silent && !unacked {
				continue
			}
			// the verdict's second look, g/4 later: the tick may have come
			// before quic-go's run loop read a packet that waited in the
			// socket through a stop (finding QW4, QuicWatch.tla's Look).
			select {
			case <-c.q.Context().Done():
				return
			case <-time.After(g / 4):
			}
			now, st = time.Now(), c.q.ConnectionStats()
			if silent && w.look(now, st.PacketsReceived) {
				_ = c.q.CloseWithError(CodeDeadPeer, "dead peer")
				return
			}
			if unacked && acks.look(now, ackMark(st.UnackedSince)) {
				_ = c.q.CloseWithError(CodeDeadPeer, "nothing acknowledged")
				return
			}
		}
	}
}

// watchState is watch's: the packet count last seen, when it was seen to
// move (or the silence before a gap the watch did not run in, moved on by
// that gap less one tick), and the last tick (spec/QuicWatch.tla's seen and prev).
type watchState struct {
	last       uint64
	seen, prev time.Time
}

// tick is one tick of watch at now, n packets received, quic-go's idle
// timer started at idle: true when no packet came for quiet and none for
// Timeout/2 (2g) since idle (QuicWatch.tla's WatchAt). idle is the
// keep-alive's send time once it went out: a stop too short to show in the
// tick gaps that delayed it delays the verdict too (finding QW2).
func (w *watchState) tick(now time.Time, n uint64, idle time.Time, g, quiet time.Duration) bool {
	gap := now.Sub(w.prev)
	w.prev = now
	switch {
	case n != w.last:
		w.last, w.seen = n, now
		return false
	case gap > g+g/4:
		// all of the gap but the tick's own g: a stop's silence is not
		// the peer's, but a starved process's late ticks still add up to
		// a verdict (QuicWatchLoad.cfg; the whole gap discounted, a dead
		// peer was seen only at the backstop)
		w.seen = w.seen.Add(gap - g)
	}
	return now.Sub(w.seen) >= quiet && now.Sub(idle) >= 2*g
}

// tickAcks is tick for the peer's acknowledgements: since is quic-go's
// UnackedSince, which moves with each ACK of something new and is zero while
// nothing waits for one. Such a time is no silence: the verdict counts from
// the first packet sent after it (QuicWatch.tla with Acks).
func (w *watchState) tickAcks(now, since time.Time, g, quiet time.Duration) bool {
	if since.IsZero() {
		w.last, w.seen, w.prev = 0, now, now
		return false
	}
	return w.tick(now, ackMark(since), since, g, quiet)
}

// ackMark is since as the count tick and look compare: another one, another
// ACK or nothing waiting (0).
func ackMark(since time.Time) uint64 {
	if since.IsZero() {
		return 0
	}
	return uint64(since.UnixNano()) // #nosec G115 -- only compared
}

// look is the second look at a verdict tick took, n packets received by
// now: true (dead) when none came since; else the verdict is taken back
// (QuicWatch.tla's Look).
func (w *watchState) look(now time.Time, n uint64) bool {
	if n == w.last {
		return true
	}
	w.last, w.seen = n, now
	return false
}

// keepAliveAfter is how long after the last packet received quic-go sends
// its keep-alive PING: Interval, or 1.5 probe timeouts of the path when
// that is longer (quic-go's nextKeepAliveTime, PTO = srtt + max(4 x
// rttvar, 1 ms) + the peer's max_ack_delay, 25 ms in quic-go). On a path
// whose probe timeout is over 2/3 of Interval the peer's answer comes that
// much later, and so does the verdict (finding QW1).
func keepAliveAfter(iv time.Duration, st quic.ConnectionStats) time.Duration {
	if st.SmoothedRTT == 0 { // no sample: quic-go's 200 ms PTO, below every Interval
		return iv
	}
	pto := st.SmoothedRTT + max(4*st.MeanDeviation, time.Millisecond) + 25*time.Millisecond
	return max(iv, pto*3/2)
}

// testHookWatchTick, set by a test, runs in watch as a tick came, before
// it reads the clock, with the connection's peer.
var testHookWatchTick atomic.Pointer[func(peer string)]

// testHookQUICConfig, set by a test, edits each new Node's QUIC
// settings (TestPathSwitchUnderLoss: a qlog of each connection).
var testHookQUICConfig atomic.Pointer[func(*quic.Config)]

// testHookAccepting, set by a test, runs as a peer's stream arrived
// (stage "arrived": AcceptStream returned it, nothing counted yet, as if
// its frames were still in flight) and once its preamble was read
// ("preamble": before the session is counted on its connection)
// (TestDrainKeepsAnUnacceptedSession).
var testHookAccepting atomic.Pointer[func(stage string)]

// waitIdle waits until c has no session of this Node's, none of the
// peer's still being accepted and (peer: after its DONE) every stream the
// peer opened arrived, or ctx ends.
func (c *conn) waitIdle(ctx context.Context, peer bool) bool {
	for {
		c.n.mu.Lock()
		ok, idle := c.active == 0 && c.pending == 0 && (!peer || c.accepted >= c.peerOpened), c.idle
		c.n.mu.Unlock()
		if ok {
			return true
		}
		select {
		case <-idle:
		case <-ctx.Done():
			return false
		case <-c.q.Context().Done():
			return false
		}
	}
}

// run serves c until it closes: the streams the peer opens, its control
// stream, and closing c once the peer is DONE and c is idle.
func (c *conn) run() {
	c.n.mu.Lock()
	c.n.live[c] = true
	c.n.mu.Unlock()
	defer func() {
		st := c.q.ConnectionStats()
		c.n.mu.Lock()
		delete(c.n.live, c)
		c.n.ended.BytesIn += st.BytesReceived
		c.n.ended.BytesOut += st.BytesSent
		c.n.mu.Unlock()
	}()
	go c.control()
	go c.watch()
	go func() {
		select {
		case <-c.done:
		case <-c.q.Context().Done():
			return
		}
		if c.waitIdle(c.q.Context(), true) {
			_ = c.q.CloseWithError(CodeDone, "done")
		}
	}()
	for {
		st, err := c.q.AcceptStream(context.Background())
		if err != nil {
			return
		}
		if h := testHookAccepting.Load(); h != nil {
			(*h)("arrived")
		}
		c.n.mu.Lock()
		c.accepted++
		c.pending++
		c.changedLocked()
		c.n.mu.Unlock()
		go c.n.acceptStream(c, st)
	}
}

func (c *conn) usable() bool { return c.q.Context().Err() == nil && !c.gone.Load() }

func (n *Node) changedNow() {
	n.mu.Lock()
	close(n.changed)
	n.changed = make(chan struct{})
	n.mu.Unlock()
}

// Open opens a session to peer: a stream on the connection this Node
// dialled to it (dialled at the first Open, again once it closed or the
// peer sent GOAWAY). Without Config.Dial it opens on one of the
// connections peer dialled in (the one with the fewest sessions, not going
// away); while peer has none, Open waits for one until ctx ends, then
// fails with peerlink.ErrPeerUnreachable (and ctx's error). Toward a peer
// whose every connection is going away (it is draining) Open fails at
// once, with link.ErrGoAway.
func (n *Node) Open(ctx context.Context, peer string, header []byte) (peerlink.Session, error) {
	if len(header) > maxHeader {
		return nil, fmt.Errorf("quiclink: header of %d bytes, at most %d", len(header), maxHeader)
	}
	for {
		c, err := n.pick(ctx, peer, true)
		if err != nil {
			return nil, err
		}
		st, err := c.q.OpenStreamSync(ctx)
		if err == nil {
			c.opened.Add(1)
			s := &Session{stream: st, c: c}
			s.track()
			ch, _ := link.ChainFromContext(ctx)
			if ch.Trace == (link.Trace{}) {
				_, _ = rand.Read(ch.Trace[:])
			}
			s.chain = ch
			pre := append([]byte{ch.Hops}, ch.Trace[:]...)
			_, err = st.Write(appendPreamble(pre, header))
			if err == nil {
				return s, nil
			}
			st.CancelWrite(CodeReset)
			st.CancelRead(CodeReset)
		}
		c.end()
		if ctx.Err() != nil || c.q.Context().Err() == nil {
			return nil, err
		}
		// the connection closed meanwhile: pick (or dial) another
	}
}

// pickServed returns the least-loaded usable connection peer dialled in,
// a session counted on it when add, waiting for one until ctx ends; it
// refuses at once while peer's every connection is going away. It looks at
// peer's connections alone, however many peers are connected: every open of
// every peer waits for n.mu.
func (n *Node) pickServed(ctx context.Context, peer string, add bool) (*conn, error) {
	for {
		n.mu.Lock()
		if n.draining {
			n.mu.Unlock()
			return nil, peerlink.ErrDraining
		}
		var best *conn
		leaving := false
		for _, c := range n.served[peer] {
			if c.q.Context().Err() != nil {
				continue
			}
			leaving = leaving || c.gone.Load()
			if !c.gone.Load() && (best == nil || c.active < best.active) {
				best = c
			}
		}
		changed := n.changed
		ok := best == nil || !add || best.addLocked()
		n.mu.Unlock()
		if !ok {
			return nil, peerlink.ErrDraining
		}
		if best != nil {
			return best, nil
		}
		if leaving {
			return nil, fmt.Errorf("quiclink: %q is draining: %w", peer, link.ErrGoAway)
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, fmt.Errorf("%w %q: %w", peerlink.ErrPeerUnreachable, peer, ctx.Err())
		}
	}
}

// appendPreamble appends a session stream's preamble for header (at most
// maxHeader bytes) to b: its length (2 bytes, big endian), then header.
func appendPreamble(b, header []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(header))) // #nosec G115 -- at most maxHeader, checked by Open
	return append(b, header...)
}

// readPreamble reads a session stream's preamble and returns its header.
func readPreamble(r io.Reader) ([]byte, error) {
	var l [2]byte
	if _, err := io.ReadFull(r, l[:]); err != nil {
		return nil, err
	}
	h := make([]byte, binary.BigEndian.Uint16(l[:]))
	if _, err := io.ReadFull(r, h); err != nil {
		return nil, err
	}
	return h, nil
}

// acceptStream reads a stream's preamble and hands it to Serve's accept;
// before Serve, while draining or on a bad preamble, it is reset.
func (n *Node) acceptStream(c *conn, st *quic.Stream) {
	defer func() { // pending until counted in active (addLocked) or refused
		n.mu.Lock()
		c.pending--
		c.changedLocked()
		n.mu.Unlock()
	}()
	refuse := func() {
		st.CancelRead(CodeRefused)
		st.CancelWrite(CodeRefused)
	}
	_ = st.SetReadDeadline(time.Now().Add(n.DeadAfter()))
	var ch link.Chain
	err := readChain(st, &ch)
	var h []byte
	if err == nil {
		h, err = readPreamble(st)
	}
	if err != nil {
		refuse()
		return
	}
	traceAWRead(c.q, st, preambleLen(h))
	_ = st.SetReadDeadline(time.Time{})
	if h := testHookAccepting.Load(); h != nil {
		(*h)("preamble")
	}
	n.mu.Lock()
	accept, draining := n.accept, n.draining
	ok := accept != nil && c.addLocked()
	n.mu.Unlock()
	if !ok {
		code, msg := link.CodeRefused, "not serving"
		if draining {
			code, msg = link.CodeDraining, "draining"
		}
		_, _ = st.Write(appendAnswer(nil, &link.Abort{Refused: true, Code: code, Msg: msg}))
		_ = st.Close()
		st.CancelRead(CodeRefused)
		return
	}
	s := &Session{stream: st, c: c, accepter: true, chain: ch}
	s.track()
	accept(c.peer, h, s)
}

// Serve takes the sessions peers open until Drain: on the connections it
// accepts on Config.PacketConn (if any) and on the connections this Node
// dialled, Config.Connect's among them, which it dials now. An error of
// the listener other than Drain's ends Serve.
func (n *Node) Serve(accept func(peer string, header []byte, s peerlink.Session)) error {
	n.mu.Lock()
	n.accept = accept
	draining := n.draining
	n.mu.Unlock()
	if !draining {
		for _, peer := range n.cfg.Connect {
			go n.keep(peer)
		}
	}
	if c := n.cfg.Class; c != nil {
		return n.serveClass(c)
	}
	if n.cfg.PacketConn == nil && n.cfg.Transport == nil {
		<-n.drained
		return nil
	}
	qc := n.qc.Clone()
	qc.GetConfigForClient = func(*quic.ClientInfo) (*quic.Config, error) {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.draining {
			return nil, peerlink.ErrDraining // CONNECTION_REFUSED
		}
		return n.qc.Clone(), nil // nil would be quic-go's defaults
	}
	tr := n.cfg.Transport
	if tr == nil {
		s := n.cfg.Socket
		tr = &quic.Transport{Conn: n.cfg.PacketConn, ReceiveBufferSize: s.ReceiveBuffer, SendBufferSize: s.SendBuffer,
			DisableGSO: s.NoGSO, DisableGRO: s.NoGRO, DisableECN: s.NoECN, MaxPacketSize: uint16(n.cfg.MaxPacketSize), // #nosec G115 -- validated
			StatelessResetKey: resetKey()}
	}
	ln, err := tr.Listen(withALPN(n.cfg.TLS), qc)
	if err != nil {
		return err
	}
	var end io.Closer = tr // the Node's own socket
	if n.cfg.Transport != nil {
		end = ln // a shared Transport stays open
	}
	n.mu.Lock()
	if n.draining { // Drain began before the listener was up
		n.mu.Unlock()
		_ = end.Close()
		return nil
	}
	n.tr = end
	n.mu.Unlock()
	for {
		q, err := ln.Accept(context.Background())
		if err != nil {
			n.mu.Lock()
			draining := n.draining
			n.mu.Unlock()
			if draining {
				return nil
			}
			return err
		}
		go n.serveConn(q)
	}
}

// serveClass is Serve on a Demux's class: its connections, until Drain
// (which closes the class) or the Demux's Close.
func (n *Node) serveClass(c *Class) error {
	c.serves(func() error {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.draining {
			return peerlink.ErrDraining
		}
		return nil
	})
	n.mu.Lock()
	if n.draining { // Drain began before Serve
		n.mu.Unlock()
		_ = c.Close()
		return nil
	}
	n.tr = c
	n.mu.Unlock()
	for {
		q, err := c.accept()
		if err != nil {
			n.mu.Lock()
			draining := n.draining
			n.mu.Unlock()
			if draining {
				return nil
			}
			return err
		}
		go n.serveConn(q)
	}
}

// resetKey is a random stateless reset key for one Transport, kept for its
// lifetime (RFC 9000 section 10.3): a packet for a connection it no longer
// knows (one it dropped, say a handshake that timed out while the peer
// thought it done) is answered with a reset, so the peer closes at once
// instead of after its liveness bound.
func resetKey() *quic.StatelessResetKey {
	var k quic.StatelessResetKey
	_, _ = rand.Read(k[:]) // never fails (crypto/rand)
	return &k
}

// withALPN returns tc with NextProtos ALPNEndAck when it names none.
func withALPN(tc *tls.Config) *tls.Config {
	if tc == nil {
		tc = &tls.Config{MinVersion: tls.VersionTLS13}
	}
	if len(tc.NextProtos) > 0 {
		return tc
	}
	tc = tc.Clone()
	tc.NextProtos = []string{ALPNEndAck}
	return tc
}

func (n *Node) serveConn(q *quic.Conn) {
	peer, err := n.servedPeer(q)
	if err != nil {
		_ = q.CloseWithError(CodeUnnamed, err.Error())
		return
	}
	// After ServedPeer: it may answer a connection of another protocol on
	// the socket (relay-core's QAD) and refuse it.
	if refuseWithoutAckFrequency(q) != nil {
		return
	}
	c := n.newConn(q, peer)
	n.mu.Lock()
	if n.draining {
		n.mu.Unlock()
		_ = q.CloseWithError(CodeDone, "draining")
		return
	}
	n.served[peer] = append(n.served[peer], c)
	close(n.changed)
	n.changed = make(chan struct{})
	n.mu.Unlock()
	c.run()
	n.mu.Lock()
	if left := slices.DeleteFunc(n.served[peer], func(o *conn) bool { return o == c }); len(left) > 0 {
		n.served[peer] = left
	} else {
		delete(n.served, peer)
	}
	close(n.changed)
	n.changed = make(chan struct{})
	n.mu.Unlock()
}

func (n *Node) servedPeer(q *quic.Conn) (string, error) {
	if n.cfg.ServedPeer != nil {
		return n.cfg.ServedPeer(q)
	}
	certs := q.ConnectionState().TLS.PeerCertificates
	if len(certs) == 0 || certs[0].Subject.CommonName == "" {
		return "", errors.New("quiclink: the peer presented no certificate with a CommonName")
	}
	return certs[0].Subject.CommonName, nil
}

// keep keeps a connection to peer up until Drain.
func (n *Node) keep(peer string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { <-n.drained; cancel() }()
	backoff := 100 * time.Millisecond
	for ctx.Err() == nil {
		c, err := n.pick(ctx, peer, false)
		if err != nil {
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
			}
			backoff = min(2*backoff, 5*time.Second)
			continue
		}
		backoff = 100 * time.Millisecond
		for {
			n.mu.Lock()
			changed := n.changed
			n.mu.Unlock()
			if !c.usable() {
				break // closed, or GOAWAY: dial the next one
			}
			select {
			case <-c.q.Context().Done():
			case <-changed:
			case <-ctx.Done():
				return
			}
		}
	}
}

// Drain stops the Node: it refuses new connections and the streams peers
// open from now on, sends GOAWAY on every connection (after the dials in
// flight end, on theirs too), and once its sessions on a connection ended
// sends DONE there; it returns once every
// connection closed (see the package doc). At ctx's end it closes every
// connection (code CodeDrainDeadline) and returns ctx's error; one
// goroutine then waits until the caller closed (Close, Reset or
// AbortWith) every session it still holds, cut or not.
func (n *Node) Drain(ctx context.Context) error {
	n.mu.Lock()
	first := !n.draining
	n.draining = true
	if first {
		close(n.drained)
	}
	// A dial in flight (Serve's for Connect stops at drained) ends first,
	// so that its connection gets GOAWAY too: the peer may already be
	// opening sessions on it.
	for n.dialling > 0 && ctx.Err() == nil {
		changed := n.changed
		n.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		}
		n.mu.Lock()
	}
	conns := n.connsLocked()
	n.mu.Unlock()
	for _, c := range conns {
		go func() {
			c.send('G')
			if c.waitIdle(ctx, false) {
				c.sendCtl(ctlOpened, 0)
				c.send('D')
			}
		}()
	}
	idle := make(chan struct{})
	go func() {
		n.sessions.Wait()
		for _, c := range conns {
			<-c.q.Context().Done()
		}
		close(idle)
	}()
	var err error
	select {
	case <-idle:
	case <-ctx.Done():
		err = ctx.Err()
		n.mu.Lock()
		n.cut = true
		cut := n.connsLocked() // with one a dial brought since
		n.mu.Unlock()
		for _, c := range cut {
			_ = c.q.CloseWithError(CodeDrainDeadline, "drain deadline")
		}
	}
	n.mu.Lock()
	tr := n.tr
	n.mu.Unlock()
	if tr != nil {
		_ = tr.Close()
	}
	return err
}

// Stats is the Node's counters, for the caller's metrics: BytesIn and
// BytesOut as QUIC received and sent them on every connection the Node
// had (packet payloads, retransmissions included), and SessionsOpened,
// sessions both ways. Its other fields are zero: QUIC keeps flow control
// and resets to itself.
func (n *Node) Stats() link.ConnStats {
	n.mu.Lock()
	defer n.mu.Unlock()
	st := n.ended
	for c := range n.live {
		qs := c.q.ConnectionStats()
		st.BytesIn += qs.BytesReceived
		st.BytesOut += qs.BytesSent
	}
	return st
}

// connsLocked is every connection of n's: served and dialled.
func (n *Node) connsLocked() []*conn {
	conns := slices.Concat(slices.Collect(maps.Values(n.served))...)
	for _, p := range n.dialled {
		conns = append(conns, p.cs...)
	}
	return conns
}

// Session is a session: a QUIC stream with the net.Conn methods and
// CloseWrite and Reset, and a peerlink.ChainSession. The stream itself is not exposed:
// its own Close, CancelRead and CancelWrite would bypass the answer and
// the end acknowledgement the session keeps.
type Session struct {
	stream *quic.Stream
	c      *conn
	once   sync.Once
	reset  atomic.Bool
	over   atomic.Bool // ended: no datagram receiver from now on
	wrote  atomic.Bool // a byte of this side's was written (emptyEnd)
	closed atomic.Bool // Close ran: a Write's error is net.ErrClosed

	// Answers.
	accepter bool
	chain    link.Chain
	ansOnce  sync.Once // the accepter's answer, sent once
	ans      atomic.Bool
	amu      sync.Mutex // the opener's answer, read once
	abuf     []byte     // its bytes read so far
	aDone    bool
	aErr     error
	pathLen  atomic.Uint32 // the accept's hops

	ends endState // ALPNEndAck (endack.go)
}

var _ net.Conn = (*Session)(nil)

func (s *Session) ended() {
	s.once.Do(func() {
		s.over.Store(true)
		s.untrack()
		s.c.forgetDatagrams(s.stream.StreamID())
		s.c.end()
	})
}

// CloseWrite ends this side's writes: the peer reads io.EOF after them.
func (s *Session) CloseWrite() error {
	if s.reset.Load() {
		return net.ErrClosed
	}
	s.autoAccept()
	if traceOn {
		traceEA(s, "SFin") // after a CloseWriteSync's SClose: none
	}
	return s.emptyEnd(s.stream.Close())
}

// Close ends the session: the peer reads what was written, then io.EOF;
// its writes fail.
func (s *Session) Close() error {
	s.autoAccept()
	// a Write blocked on the peer's window returns now (net.Conn; quic-go's
	// SendStream.Close wakes no Write): what it queued is sent, the rest
	// not (TestCloseUnblocksAWrite, nettest CloseTimeout)
	s.closed.Store(true)
	_ = s.stream.SetWriteDeadline(time.Now())
	var err error
	if !s.reset.Load() {
		if traceOn {
			traceEA(s, "SFin")
		}
		// after the peer's clean Close nil, as link's Close: Close says
		// nothing of delivery, CloseWriteSync does (x/net/nettest BasicIO
		// and PingPong's Close failed before)
		if err = s.stream.Close(); err != nil && s.peerClosed() {
			err = nil
		}
	}
	s.failEnd("RClose") // the peer's end not read: never acknowledged
	s.stream.CancelRead(CodeClosed)
	s.ended()
	return err
}

// Reset ends the session as failed: the peer's reads and writes fail
// (a *link.Abort, CodeUnspecified).
func (s *Session) Reset() error {
	return s.AbortWith(&link.Abort{Code: link.CodeUnspecified, Msg: ""})
}

// LocalAddr is the QUIC connection's local address.
func (s *Session) LocalAddr() net.Addr { return s.c.q.LocalAddr() }

// RemoteAddr is the QUIC connection's peer address (it changes as the
// peer migrates).
func (s *Session) RemoteAddr() net.Addr { return s.c.q.RemoteAddr() }

// SetDeadline sets the read and the write deadline (the stream's).
func (s *Session) SetDeadline(t time.Time) error { return s.stream.SetDeadline(t) }

// SetReadDeadline makes a pending or later Read return an error that is
// os.ErrDeadlineExceeded once t passed; zero t clears it.
func (s *Session) SetReadDeadline(t time.Time) error { return s.stream.SetReadDeadline(t) }

// SetWriteDeadline makes a pending or later Write return an error that
// is os.ErrDeadlineExceeded once t passed; zero t clears it.
func (s *Session) SetWriteDeadline(t time.Time) error { return s.stream.SetWriteDeadline(t) }
