// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/nfltr/link/peerlink"
	quic "github.com/nfltr/quic-go"
)

// A Demux serves several classes of connections on one quic.Transport (one
// UDP socket), told apart by the application protocol their TLS
// handshake names (RFC 7301): each class is a set of
// application protocols with a Node of its own (Config.Class), its own
// certificate, session ticket key and limits. A connection's class is
// chosen from its ClientHello (tls.Config.GetConfigForClient: the first
// protocol the client offers that a class serves), before the handshake
// goes on; a connection that offers none is refused there (TLS alert
// no_application_protocol) and touches no class.
//
// What keeps one class from the other's resources:
//   - connections: ClassConfig.MaxConns counts a class's connections from
//     their ClientHello to their end, and ClassConfig.Admit asks the
//     class's own budget; a connection over either fails its handshake.
//   - sessions: QUIC's stream credit is per connection (Config.MaxSessions),
//     so a class holds at most MaxConns x MaxSessions.
//   - bytes: a connection's receive window grows only as its own class's
//     Config.ConnWindow allows (a class's budget is asked about its own
//     connections and no other's).
//   - accepting: each class has its own queue of accepted connections; a
//     class whose Node does not take them is refused (CodeBusy), never
//     queued in front of another.
//   - session tickets: each class's tickets are sealed with a key of its
//     own, so one class's ticket resumes nothing in another.
//   - address validation tokens (NEW_TOKEN): void. The transport checks a
//     token before it reads the ClientHello, with one key, so a token
//     cannot name a class; the Demux sets Transport.MaxTokenAge below zero
//     and no token validates a later connection. A Retry token (the
//     caller's Transport.VerifySourceAddress) belongs to one attempt and
//     proves an address only: the class's limits still decide.
//   - stateless resets: one key for the socket and a token per connection
//     ID (RFC 9000 section 10.3): a reset made for one connection ends no
//     other. The Demux sets a random Transport.StatelessResetKey when the
//     caller set none.
//
// The transport fixes a connection's QUIC settings before it reads the
// ClientHello, so the Demux listens with one envelope of its classes'
// settings: liveness, ACK policy, congestion control, pacing, packet size,
// datagrams, MaxSessions and the most a session's and a connection's
// window grow to must be the same in every class (Serve says which is
// not: the transport grants a window's growth in whole steps, so a class
// with a smaller maximum would stop a step short of it), and windows
// start at the smallest class's first window. A Demux of one class
// listens exactly as its Node would alone.
type Demux struct {
	tr *quic.Transport

	mu      sync.Mutex
	classes []*Class
	byALPN  map[string]*Class
	ln      *quic.Listener
	serving bool
	closed  bool
	done    chan struct{} // closed by Close
	refuse  *tls.Config   // serves no protocol a client can offer

	unknown atomic.Uint64
}

// ClassConfig is one class of a Demux.
type ClassConfig struct {
	// Name names the class in errors.
	Name string
	// ALPNs are the application protocols that select the class, in the
	// class's order of preference; no two classes share one.
	ALPNs []string
	// MaxConns is how many connections of the class may be open at once,
	// those still in their handshake included (0: no limit of the
	// Demux's; Admit may still refuse).
	MaxConns int
	// Admit, where set, is asked for each connection of the class once
	// its ClientHello chose the class and MaxConns held it: an error
	// fails the handshake. ctx ends when the connection does (give back
	// there what Admit took: context.AfterFunc). The value is the
	// connection's, read with ClassValue.
	Admit func(ctx context.Context) (value any, err error)
}

// ClassStats counts a class's connections.
type ClassStats struct {
	Conns   int    // open now, handshakes included
	Chosen  uint64 // ClientHellos that chose the class
	Refused uint64 // of those, refused: MaxConns, Admit, a draining Node, a full accept queue
}

// Class is a class of a Demux: the listener of one Node (Config.Class).
type Class struct {
	d   *Demux
	cfg ClassConfig

	// Under d.mu.
	tls     *tls.Config // the Node's, with the class's ALPNs and ticket key
	qc      *quic.Config
	conns   int
	closed  bool
	stopped chan struct{} // closed with the class
	chosen  uint64
	refused uint64
	drains  func() error // the Node's: non-nil error once it drains

	queue chan *quic.Conn
}

// classQueue is how many accepted connections wait for a class's Node
// (quic-go's own accept queue is as long).
const classQueue = 32

// CodeBusy closes a connection whose class did not take it: its Node's
// accept queue was full, or the class closed.
const CodeBusy quic.ApplicationErrorCode = 5

// ErrDemuxClosed ends a Node's Serve when its Demux closed under it.
var ErrDemuxClosed = errors.New("quiclink: the demux closed")

// errClassFull fails the handshake of a connection over its class's
// MaxConns.
var errClassFull = errors.New("quiclink: the class holds no more connections")

// demuxSlot is one connection's place in a Demux, in its context from the
// transport's first packet of it; class is set by its ClientHello.
type demuxSlot struct {
	ctx      context.Context // ends with the connection
	verified bool            // an address token validated it (ClientInfo.AddrVerified)
	class    atomic.Pointer[Class]
	value    atomic.Value // Admit's, boxed
}

type demuxSlotKey struct{}

type boxed struct{ v any }

func slotOf(ctx context.Context) *demuxSlot {
	s, _ := ctx.Value(demuxSlotKey{}).(*demuxSlot)
	return s
}

// ClassValue is the value its class's Admit gave the connection whose
// context ctx is (quic.Conn.Context); nil without one.
func ClassValue(ctx context.Context) any {
	if s := slotOf(ctx); s != nil {
		if b, ok := s.value.Load().(boxed); ok {
			return b.v
		}
	}
	return nil
}

// NewDemux makes the Demux of tr's socket; add its classes (Class) and
// their Nodes (Config.Class), then Serve. It sets tr's ConnContext, its
// MaxTokenAge and, when unset, its StatelessResetKey; it refuses a
// Transport whose ConnContext or MaxTokenAge the caller set.
func NewDemux(tr *quic.Transport) (*Demux, error) {
	switch {
	case tr == nil:
		return nil, errors.New("quiclink: NewDemux needs a quic.Transport")
	case tr.ConnContext != nil:
		return nil, errors.New("quiclink: the Demux's Transport has a ConnContext: a class's ClassConfig.Admit takes its place")
	case tr.MaxTokenAge != 0:
		return nil, errors.New("quiclink: the Demux's Transport has a MaxTokenAge: a Demux honours no NEW_TOKEN token")
	}
	d := &Demux{tr: tr, byALPN: map[string]*Class{}, done: make(chan struct{})}
	tr.ConnContext = d.connContext
	tr.MaxTokenAge = -1 // every NEW_TOKEN token is too old: none validates a connection of any class
	if tr.StatelessResetKey == nil {
		tr.StatelessResetKey = resetKey()
	}
	return d, nil
}

// Class adds a class, before Serve; its Node is made with Config.Class.
func (d *Demux) Class(cfg ClassConfig) (*Class, error) {
	if len(cfg.ALPNs) == 0 {
		return nil, fmt.Errorf("quiclink: class %q names no ALPN: a Demux tells classes apart by them", cfg.Name)
	}
	if cfg.MaxConns < 0 {
		return nil, fmt.Errorf("quiclink: class %q: MaxConns %d: want 0 (no limit) or more", cfg.Name, cfg.MaxConns)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.serving || d.closed {
		return nil, fmt.Errorf("quiclink: class %q added after the Demux's Serve: add every class first", cfg.Name)
	}
	seen := map[string]bool{}
	for _, p := range cfg.ALPNs {
		if o := d.byALPN[p]; o != nil || seen[p] || p == "" {
			return nil, fmt.Errorf("quiclink: class %q: ALPN %q is empty or already selects a class: each ALPN selects one", cfg.Name, p)
		}
		seen[p] = true
	}
	c := &Class{d: d, cfg: cfg, queue: make(chan *quic.Conn, classQueue), stopped: make(chan struct{})}
	for _, p := range cfg.ALPNs {
		d.byALPN[p] = c
	}
	d.classes = append(d.classes, c)
	return c, nil
}

// bind gives the class its Node's settings (New).
func (c *Class) bind(qc *quic.Config, tc *tls.Config) error {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	switch {
	case c.qc != nil:
		return fmt.Errorf("quiclink: class %q already has a Node: one Node serves a class", c.cfg.Name)
	case c.d.serving:
		return fmt.Errorf("quiclink: class %q got its Node after the Demux's Serve: make every Node first", c.cfg.Name)
	}
	tc = tc.Clone()
	tc.MinVersion = tls.VersionTLS13
	tc.NextProtos = append([]string(nil), c.cfg.ALPNs...)
	// A ticket key of the class's own: Clone carries the caller's keys, and
	// TLS resumes a ticket whatever protocol it was issued under.
	var key [32]byte
	_, _ = rand.Read(key[:]) // never fails (crypto/rand)
	tc.SetSessionTicketKeys([][32]byte{key})
	c.qc, c.tls = qc, tc
	return nil
}

// Stats is the class's counts.
func (c *Class) Stats() ClassStats {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	return ClassStats{Conns: c.conns, Chosen: c.chosen, Refused: c.refused}
}

// Unknown counts the connections refused for offering no protocol of any
// class.
func (d *Demux) Unknown() uint64 { return d.unknown.Load() }

// connContext is the Transport's ConnContext: the connection's slot.
func (d *Demux) connContext(ctx context.Context, info *quic.ClientInfo) (context.Context, error) {
	s := &demuxSlot{ctx: ctx, verified: info.AddrVerified}
	return context.WithValue(ctx, demuxSlotKey{}, s), nil
}

// pick is the listener's GetConfigForClient: the class of a ClientHello,
// admitted, or the config that refuses it.
func (d *Demux) pick(chi *tls.ClientHelloInfo) (*tls.Config, error) {
	s := slotOf(chi.Context())
	if s == nil {
		return nil, errors.New("quiclink: a connection without its Demux slot")
	}
	if c := s.class.Load(); c != nil { // asked twice for one connection: admitted once
		return c.tls, nil
	}
	d.mu.Lock()
	var c *Class
	for _, p := range chi.SupportedProtos {
		if c = d.byALPN[p]; c != nil {
			break
		}
	}
	if c == nil {
		d.mu.Unlock()
		d.unknown.Add(1)
		return d.refuse, nil
	}
	c.chosen++
	var err error
	switch {
	case c.closed:
		err = peerlink.ErrDraining
	case c.drains != nil && c.drains() != nil:
		err = peerlink.ErrDraining
	case c.cfg.MaxConns > 0 && c.conns >= c.cfg.MaxConns:
		err = errClassFull
	}
	if err != nil {
		c.refused++
		d.mu.Unlock()
		return nil, err
	}
	c.conns++
	d.mu.Unlock()
	context.AfterFunc(s.ctx, func() {
		d.mu.Lock()
		c.conns--
		d.mu.Unlock()
	})
	if c.cfg.Admit != nil {
		v, err := c.cfg.Admit(s.ctx)
		if err != nil {
			d.mu.Lock()
			c.refused++
			d.mu.Unlock()
			return nil, err
		}
		s.value.Store(boxed{v})
	}
	s.class.Store(c)
	return c.tls, nil
}

// grow is the listener's AllowConnectionWindowIncrease: a connection's
// window grows as its class allows (a class without ConnWindow: to the
// maximum every class shares).
func (d *Demux) grow(q *quic.Conn, delta uint64) bool {
	s := slotOf(q.Context())
	if s == nil {
		return false
	}
	c := s.class.Load()
	if c == nil {
		return false
	}
	if f := c.qc.AllowConnectionWindowIncrease; f != nil {
		return f(q, delta)
	}
	return true
}

// envelope is the one quic.Config every class's connections start with.
func (d *Demux) envelope() (*quic.Config, error) {
	var env *quic.Config
	var name string
	for _, c := range d.classes {
		qc := c.qc
		if qc == nil {
			return nil, fmt.Errorf("quiclink: class %q has no Node: make one with Config.Class before the Demux's Serve", c.cfg.Name)
		}
		if env == nil {
			env, name = qc.Clone(), c.cfg.Name
			continue
		}
		differs := func(field string) error {
			return fmt.Errorf("quiclink: classes %q and %q differ in Config.%s: the transport fixes it before it knows a connection's class, so every class of a Demux sets the same", name, c.cfg.Name, field)
		}
		switch {
		case env.HandshakeIdleTimeout != qc.HandshakeIdleTimeout || env.MaxIdleTimeout != qc.MaxIdleTimeout || env.KeepAlivePeriod != qc.KeepAlivePeriod:
			return nil, differs("Liveness")
		case env.MaxIncomingStreams != qc.MaxIncomingStreams:
			return nil, differs("MaxSessions")
		case env.EnableDatagrams != qc.EnableDatagrams:
			return nil, differs("Datagrams")
		case env.CongestionControl != qc.CongestionControl:
			return nil, differs("Congestion")
		case env.DisablePacing != qc.DisablePacing:
			return nil, differs("NoPacing")
		case env.MaxPacketSize != qc.MaxPacketSize:
			return nil, differs("MaxPacketSize")
		case *env.AckFrequency != *qc.AckFrequency:
			return nil, differs("Acks")
		case env.MaxStreamReceiveWindow != qc.MaxStreamReceiveWindow:
			return nil, differs("MaxWindow (the most a session's window grows to: Window when MaxWindow is 0)")
		case env.MaxConnectionReceiveWindow != qc.MaxConnectionReceiveWindow:
			return nil, differs("MaxWindow (the most a connection's window grows to: 16 Windows without ConnWindow, MaxWindow with it)")
		}
		env.InitialStreamReceiveWindow = min(env.InitialStreamReceiveWindow, qc.InitialStreamReceiveWindow)
		env.InitialConnectionReceiveWindow = min(env.InitialConnectionReceiveWindow, qc.InitialConnectionReceiveWindow)
	}
	if env == nil {
		return nil, errors.New("quiclink: the Demux has no class: add one with Class before Serve")
	}
	env.AllowConnectionWindowIncrease = d.grow
	env.GetConfigForClient = nil
	return env, nil
}

// Serve listens on the Transport and hands each connection to its class's
// Node until Close; the Transport stays the caller's. An error of the
// listener other than Close's ends it.
func (d *Demux) Serve() error {
	d.mu.Lock()
	if d.serving || d.closed {
		d.mu.Unlock()
		return errors.New("quiclink: the Demux serves once")
	}
	env, err := d.envelope()
	if err != nil {
		d.mu.Unlock()
		return err
	}
	var all []string
	for _, c := range d.classes {
		all = append(all, c.cfg.ALPNs...)
	}
	// What a ClientHello of no class gets: a config whose protocols it did
	// not offer, so TLS answers no_application_protocol before it looks
	// for a certificate.
	d.refuse = &tls.Config{MinVersion: tls.VersionTLS13, NextProtos: all}
	ln, err := d.tr.Listen(&tls.Config{MinVersion: tls.VersionTLS13, NextProtos: all, GetConfigForClient: d.pick}, env)
	if err != nil {
		d.mu.Unlock()
		return err
	}
	d.ln, d.serving = ln, true
	d.mu.Unlock()
	for {
		q, err := ln.Accept(context.Background())
		if err != nil {
			select {
			case <-d.done:
				return nil
			default:
			}
			_ = d.Close()
			return err
		}
		c := (*Class)(nil)
		if s := slotOf(q.Context()); s != nil {
			c = s.class.Load()
		}
		if c == nil || !c.offer(q) {
			_ = q.CloseWithError(CodeBusy, "the class takes no connection now")
		}
	}
}

// offer queues q for the class's Node; false: closed, or its queue full.
func (c *Class) offer(q *quic.Conn) bool {
	c.d.mu.Lock()
	defer c.d.mu.Unlock()
	if c.closed {
		c.refused++
		return false
	}
	select {
	case c.queue <- q:
		return true
	default:
		c.refused++
		return false
	}
}

// Close ends the Demux: its listener, and every class (a Node's Serve
// returns ErrDemuxClosed unless it drains). Connections stay their Nodes'.
func (d *Demux) Close() error {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil
	}
	d.closed = true
	close(d.done)
	ln := d.ln
	classes := d.classes
	d.mu.Unlock()
	for _, c := range classes {
		_ = c.Close()
	}
	if ln != nil {
		return ln.Close()
	}
	return nil
}

// Close ends the class: its ClientHellos are refused from now on, and the
// connections still queued for its Node are closed. The Demux's other
// classes go on.
func (c *Class) Close() error {
	c.d.mu.Lock()
	if c.closed {
		c.d.mu.Unlock()
		return nil
	}
	c.closed = true
	close(c.stopped)
	c.d.mu.Unlock()
	for {
		select {
		case q := <-c.queue:
			_ = q.CloseWithError(CodeBusy, "the class closed")
		default:
			return nil
		}
	}
}

// accept is the class's next connection, for its Node's Serve.
func (c *Class) accept() (*quic.Conn, error) {
	select {
	case q := <-c.queue:
		return q, nil
	case <-c.stopped:
		return nil, ErrDemuxClosed
	}
}

// serves marks the class's Node as serving: drains reports its Drain.
func (c *Class) serves(drains func() error) {
	c.d.mu.Lock()
	c.drains = drains
	c.d.mu.Unlock()
}
