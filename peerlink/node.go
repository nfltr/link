// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlink

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/internal/linkhook"
)

// Config is a Node's settings. Every policy in it is the caller's.
type Config struct {
	// Dial connects to peer with its security done (TLS, mutual TLS, or
	// none on a trusted path). It is also where a caller fails fast toward
	// a peer it takes for unreachable: its error returns from Open at once
	// (with Pool.Backoff nil). nil: the Node dials nothing, and Open opens
	// on the connections the peer dialled in (Serve accepted them): see
	// Open.
	Dial func(ctx context.Context, peer string) (net.Conn, error)
	// Connect is the peers Serve dials when it starts and keeps Pool.Min
	// connections to (at least one) until Drain, so that they open
	// sessions toward this Node on connections it dialled: a Node behind
	// NAT, say, that its peers cannot dial. Serve takes those sessions as
	// it takes the ones on accepted connections.
	Connect []string
	// Listener is where Serve accepts connections, its security done (a
	// TLS listener, say). nil: the Node only dials.
	Listener net.Listener
	// Link configures every connection, dialled and accepted: Auth (a
	// listener needs one; the peer name Serve passes is the
	// Identity.Subject its Verify returns), Liveness, Window, MaxSessions.
	// Its Observer is not used: see Observer.
	Link link.Config
	// Pool configures the connections to each peer: Min, Max, Grow,
	// GrowWait, Backoff. Its Link and Dial are not used.
	Pool link.PoolConfig
	// Observer, when set, returns the observer for the connections to and
	// from peer (nil: none): for a dialled connection the name Open was
	// given, for an accepted one the authenticated Subject, asked once the
	// handshake verified it.
	Observer func(peer string) link.Observer
	// ServedPeer, when set, names the peer of a connection Serve accepted,
	// for accept and Observer, from the connection Listener returned and
	// the Identity Config.Link.Auth verified (its remote address, say, where
	// peers share one credential). nil: the Identity's Subject.
	ServedPeer func(nc net.Conn, id link.Identity) string
}

// Node is a Link over github.com/nfltr/link: a link.Pool per peer it opens
// sessions to (made at the first Open, or by Serve for Config.Connect;
// kept while it has a connection up, a session or an Open, a Connect
// peer's until Drain), and a link.Mux per connection Serve accepts. Sessions
// go both ways on every connection: a peer opens sessions on the
// connections this Node dialled (Serve takes them), and a Node without
// Config.Dial opens sessions on the connections its peers dialled in.
// Sessions are *link.Session (some wrapped, with every method): read
// deadlines, no write deadlines. Its methods are safe from any goroutine;
// a second Drain returns nil.
type Node struct {
	cfg Config

	mu       sync.Mutex
	pools    map[string]*peerPool
	served   map[string][]*link.Mux // accepted connections, by peer; none empty
	changed  chan struct{}          // closed when served changes
	accept   func(string, []byte, Session)
	draining bool
	drained  chan struct{}   // closed when Drain starts
	opened   sync.WaitGroup  // dialled sessions not yet closed
	accepted sync.WaitGroup  // sessions taken on dialled connections, not yet closed
	conns    sync.WaitGroup  // accepted connections not yet ended, handshakes included
	drainCtx context.Context // Drain's, for a connection whose handshake outlasted its start
}

var (
	_ Link    = (*Node)(nil)
	_ Session = (*session)(nil)
	_ Session = (*link.Session)(nil)
)

// New returns a Node; it dials nothing until Open or Serve. It refuses a
// Config that cannot work, naming the field: neither Dial nor Listener;
// a Listener without Config.Link.Auth; Connect without Dial; an invalid Link
// (link.Config.Validate) or Pool.
func New(cfg Config) (*Node, error) {
	switch {
	case cfg.Dial == nil && cfg.Listener == nil:
		return nil, errors.New("peerlink: Config.Dial and Config.Listener are both nil: set Dial to open sessions to peers, Listener to take theirs, or both")
	case cfg.Listener != nil && cfg.Link.Auth == nil:
		return nil, errors.New("peerlink: Config.Listener is set but Config.Link.Auth is nil: set link.NameAuth(name) on a trusted network, link.CertAuth over mutual TLS, or an Authenticator of your own")
	case len(cfg.Connect) > 0 && cfg.Dial == nil:
		return nil, errors.New("peerlink: Config.Connect needs Config.Dial: set Dial to reach the peers it names")
	}
	if err := cfg.Link.Validate(); err != nil {
		return nil, fmt.Errorf("peerlink: Config.Link: %w", err)
	}
	if cfg.Dial != nil {
		pc := cfg.Pool
		pc.Link, pc.Dial = cfg.Link, func(ctx context.Context) (net.Conn, error) { return cfg.Dial(ctx, "") } // as newPool sets them
		if err := pc.Validate(); err != nil {
			return nil, fmt.Errorf("peerlink: Config.Pool: %w", err)
		}
	}
	return &Node{cfg: cfg, pools: map[string]*peerPool{}, served: map[string][]*link.Mux{},
		changed: make(chan struct{}), drained: make(chan struct{})}, nil
}

// DeadAfter is the Node's dead-peer bound: Interval + Timeout of
// Config.Link.Liveness (zero: link.LivenessDefault), given every Node uses
// the same liveness (a listener's zero liveness takes the dialer's).
func (n *Node) DeadAfter() time.Duration {
	l := n.cfg.Link.Liveness
	if l == (link.Liveness{}) {
		l = link.LivenessDefault
	}
	return l.Interval + l.Timeout
}

// Open opens a session to peer on one of its pool's connections. Without
// Config.Dial it opens on one of the connections peer dialled in (the one
// with the fewest sessions, not going away); while peer has none, Open
// waits for one until ctx ends, then fails with ErrPeerUnreachable (and
// ctx's error). The link.Chain ctx carries (link.ContextWithChain) goes in
// the open (link.Mux.Open).
func (n *Node) Open(ctx context.Context, peer string, header []byte) (Session, error) {
	if n.cfg.Dial == nil {
		return n.openServed(ctx, peer, header)
	}
	n.mu.Lock()
	if n.draining {
		n.mu.Unlock()
		return nil, ErrDraining
	}
	pp := n.poolLocked(peer)
	pp.users++
	n.opened.Add(1) // before Drain's Wait: both under mu
	n.mu.Unlock()
	s, err := pp.Open(ctx, header)
	if err != nil {
		n.opened.Done()
		n.release(peer, pp, -1, 0)
		return nil, fmt.Errorf("peerlink: open to %q: %w", peer, err)
	}
	return &session{Session: s, done: func() { n.opened.Done(); n.release(peer, pp, -1, 0) }}, nil
}

// openServed opens a session on a connection peer dialled in.
func (n *Node) openServed(ctx context.Context, peer string, header []byte) (Session, error) {
	var refused []*link.Mux
	for {
		n.mu.Lock()
		if n.draining {
			n.mu.Unlock()
			return nil, ErrDraining
		}
		best := n.pickLocked(peer, refused)
		changed := n.changed
		n.mu.Unlock()
		if best == nil {
			select {
			case <-changed:
				continue
			case <-ctx.Done():
				n.mu.Lock()
				names := slices.Sorted(maps.Keys(n.served))
				n.mu.Unlock()
				return nil, fmt.Errorf("%w %q (no connection from it; connected: %q): %w", ErrPeerUnreachable, peer, names, ctx.Err())
			}
		}
		s, err := best.Open(ctx, header)
		if err == nil {
			return s, nil
		}
		// It stopped taking sessions meanwhile, or its writes failed (the
		// peer reset it; its Serve has yet to see it end): another, or the
		// peer's next, connection may take the session.
		if !errors.Is(err, link.ErrGoAway) && !errors.Is(err, link.ErrFull) && !errors.Is(err, net.ErrClosed) && linkhook.Flush(best.Conn()) == nil {
			return nil, err
		}
		refused = append(refused, best)
	}
}

// pickLocked is the connection peer dialled in with the fewest sessions,
// not going away and not in refused; nil: none. It looks at peer's
// connections alone, however many peers are connected: every open of every
// peer waits for n.mu.
func (n *Node) pickLocked(peer string, refused []*link.Mux) (best *link.Mux) {
	for _, m := range n.served[peer] {
		if !slices.Contains(refused, m) && !linkhook.GoingAway(m.Conn()) && (best == nil || m.Sessions() < best.Sessions()) {
			best = m
		}
	}
	return best
}

// peerPool is a peer's pool and what keeps it: its connections up, and
// the Opens and sessions toward the peer (n.mu guards both counts).
type peerPool struct {
	*link.Pool
	users, up int
}

// poolLocked returns peer's pool, made when it has none.
func (n *Node) poolLocked(peer string) *peerPool {
	pp := n.pools[peer]
	if pp == nil {
		pp = &peerPool{}
		pp.Pool = n.newPool(peer, pp)
		n.pools[peer] = pp
	}
	return pp
}

// release counts users and connections up leaving (negative) or coming
// (positive) on pp, and closes pp once it has none and peer is not one
// Serve keeps connections to: a peer named by an address that changes
// leaves no state behind, and a gone one is not redialled (Pool.Min).
func (n *Node) release(peer string, pp *peerPool, users, up int) {
	n.mu.Lock()
	pp.users += users
	pp.up += up
	idle := pp.users == 0 && pp.up == 0 && !n.draining && n.pools[peer] == pp && !slices.Contains(n.cfg.Connect, peer)
	if idle {
		delete(n.pools, peer)
	}
	n.mu.Unlock()
	if idle {
		_ = pp.Close()
	}
}

func (n *Node) newPool(peer string, pp *peerPool) *link.Pool {
	pc := n.cfg.Pool
	if slices.Contains(n.cfg.Connect, peer) {
		pc.Min = max(pc.Min, 1)
	}
	pc.Accept = func(h []byte, s *link.Session) { n.acceptDialled(peer, h, s) }
	pc.Link = n.cfg.Link
	var o link.Observer = link.NopObserver{}
	if n.cfg.Observer != nil {
		if po := n.cfg.Observer(peer); po != nil {
			o = po
		}
	}
	pc.Link.Observer = &poolObserver{Observer: o, n: n, peer: peer, pp: pp}
	pc.Dial = func(ctx context.Context) (net.Conn, error) { return n.cfg.Dial(ctx, peer) }
	p, err := link.NewPool(pc)
	if err != nil {
		panic(err) // New validated pc's fields
	}
	return p
}

// acceptDialled hands a session peer opened on a connection this Node
// dialled to Serve's accept; before Serve or once draining, it is refused
// (link.CodeRefused, link.CodeDraining).
func (n *Node) acceptDialled(peer string, h []byte, s *link.Session) {
	n.mu.Lock()
	accept, draining := n.accept, n.draining
	ok := accept != nil && !draining
	if ok {
		n.accepted.Add(1) // before Drain's Wait: both under mu
	}
	n.mu.Unlock()
	switch {
	case draining:
		_ = s.Refuse(link.CodeDraining, "draining")
		return
	case !ok:
		_ = s.Refuse(link.CodeRefused, "not serving")
		return
	}
	accept(peer, h, &session{Session: s, done: n.accepted.Done})
}

// session is a session on a dialled connection: Drain waits for its Close
// or Reset.
type session struct {
	*link.Session
	once sync.Once
	done func()
}

func (s *session) Close() error {
	err := s.Session.Close()
	s.once.Do(s.done)
	return err
}

func (s *session) Reset() error {
	err := s.Session.Reset()
	s.once.Do(s.done)
	return err
}

func (s *session) Refuse(code uint32, msg string) error {
	return s.AbortWith(&link.Abort{Refused: true, Code: code, Msg: msg})
}

func (s *session) AbortWith(a *link.Abort) error {
	err := s.Session.AbortWith(a)
	if err == nil {
		s.once.Do(s.done)
	}
	return err
}

// Serve takes the sessions peers open until Drain: on the connections it
// accepts on Config.Listener (if any), and on the connections this Node
// dialled, Config.Connect's among them, which it dials now. A failed
// handshake closes that connection only. A closed listener other than by Drain ends Serve with its error;
// any other Accept error (EMFILE, ECONNABORTED) is retried after a backoff
// of 5 ms doubling to 1 s, as net/http does. Until Serve began, a session
// a peer opens on a connection Open dialled is refused (link.CodeRefused,
// "not serving"): when peers open sessions back, let Serve dial them
// (Connect) before this Node opens any.
func (n *Node) Serve(accept func(peer string, header []byte, s Session)) error {
	n.mu.Lock()
	n.accept = accept
	if !n.draining {
		for _, peer := range n.cfg.Connect {
			n.poolLocked(peer)
		}
	}
	n.mu.Unlock()
	if n.cfg.Listener == nil {
		<-n.drained
		return nil
	}
	var backoff time.Duration
	for {
		nc, err := n.cfg.Listener.Accept()
		if err != nil {
			n.mu.Lock()
			draining := n.draining
			n.mu.Unlock()
			if draining {
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return err
			}
			backoff = min(max(2*backoff, 5*time.Millisecond), time.Second)
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		n.mu.Lock()
		if n.draining { // accepted before the listener closed: no session on it yet
			n.mu.Unlock()
			_ = nc.Close()
			continue
		}
		n.conns.Add(1) // before Drain's Wait: both under mu
		n.mu.Unlock()
		go n.serveConn(nc, accept)
	}
}

func (n *Node) serveConn(nc net.Conn, accept func(string, []byte, Session)) {
	defer n.conns.Done()
	cfg := n.cfg.Link
	cfg.Observer = nil
	if n.cfg.Observer != nil {
		cfg.Observer = &servedObserver{of: func(id link.Identity) link.Observer { return n.cfg.Observer(n.servedPeer(nc, id)) }}
	}
	// A dialer silent for the dead-peer bound in its handshake is dead too.
	// As for liveness (spec/README.md "Starvation"), the bound's fire is a
	// look: the verdict comes a quarter interval later, once the handshake
	// read what waited in the socket while this process did not run (a
	// deadline on nc would fail that read before it looked).
	ctx, cancel := context.WithCancel(context.Background())
	gap := n.cfg.Link.Liveness.Interval / 4
	if n.cfg.Link.Liveness == (link.Liveness{}) {
		gap = link.LivenessDefault.Interval / 4
	}
	look := time.AfterFunc(n.DeadAfter(), func() { time.AfterFunc(gap, cancel) })
	c, id, err := link.Server(ctx, nc, cfg)
	look.Stop()
	cancel()
	if err != nil {
		_ = nc.Close()
		return
	}
	m := link.NewMux(c)
	peer := n.servedPeer(nc, id)
	n.mu.Lock()
	n.served[peer] = append(n.served[peer], m)
	n.changedLocked()
	if n.draining {
		// Drain began during the handshake: the peer may have opened
		// sessions already; they run to their end like the others.
		go func() { _ = m.Drain(n.drainCtx) }()
	}
	n.mu.Unlock()
	_ = m.Serve(func(h []byte, s *link.Session) { accept(peer, h, s) })
	n.mu.Lock()
	if left := slices.DeleteFunc(n.served[peer], func(o *link.Mux) bool { return o == m }); len(left) > 0 {
		n.served[peer] = left
	} else {
		delete(n.served, peer)
	}
	n.changedLocked()
	n.mu.Unlock()
}

func (n *Node) changedLocked() {
	close(n.changed)
	n.changed = make(chan struct{})
}

func (n *Node) servedPeer(nc net.Conn, id link.Identity) string {
	if n.cfg.ServedPeer != nil {
		return n.cfg.ServedPeer(nc, id)
	}
	return id.Subject
}

// Drain closes the listener, sends GOAWAY on every accepted connection
// (each closes once its sessions ended), resets the sessions peers open on
// dialled connections from then on, waits for the sessions on dialled
// connections to be closed, then closes every pool. At ctx's end it
// closes everything at once and returns ctx's error; one goroutine then
// waits until the caller closed (Close or Reset) every session it still
// holds, cut or not.
func (n *Node) Drain(ctx context.Context) error {
	// ctx's end is this Drain's to act on (below); its deadline is each
	// connection's too, which then aborts the sessions it still carries
	// (link.CodeDrainDeadline) before it closes.
	mctx := context.WithoutCancel(ctx)
	deadline, hasDeadline := ctx.Deadline()
	if hasDeadline {
		var stop context.CancelFunc
		mctx, stop = context.WithDeadline(mctx, deadline)
		defer stop()
	}
	n.mu.Lock()
	first := !n.draining
	n.draining = true
	served := slices.Concat(slices.Collect(maps.Values(n.served))...)
	if first {
		n.drainCtx = mctx
		close(n.drained)
	}
	n.mu.Unlock()
	if first && n.cfg.Listener != nil {
		_ = n.cfg.Listener.Close()
	}
	for _, m := range served {
		go func() { _ = m.Drain(mctx) }()
	}
	idle := make(chan struct{})
	go func() {
		n.opened.Wait()
		n.accepted.Wait()
		n.conns.Wait() // every accepted connection ended, a late handshake's too
		close(idle)
	}()
	var err error
	select {
	case <-idle:
		// the connections' own cut at the deadline (racing ctx's timer)
		if hasDeadline && !time.Now().Before(deadline) {
			err = context.DeadlineExceeded
		}
	case <-ctx.Done():
		err = ctx.Err()
		if hasDeadline { // each connection's own cut: its aborts first
			bound, stop := context.WithTimeout(context.Background(), 2*time.Second) // one for them all
			for _, m := range served {
				select {
				case <-m.Conn().Done():
				case <-bound.Done():
				}
			}
			stop()
		}
	}
	n.mu.Lock()
	var pools []*link.Pool
	for _, pp := range n.pools {
		pools = append(pools, pp.Pool)
	}
	served = slices.Concat(slices.Collect(maps.Values(n.served))...) // a late handshake's too
	n.mu.Unlock()
	var closes sync.WaitGroup // at once: a stuck peer's close takes a moment, and they would add up
	for _, m := range served {
		closes.Go(func() { _ = m.Close() })
	}
	for _, p := range pools {
		closes.Go(func() { _ = p.Close() })
	}
	closes.Wait()
	return err
}

// poolObserver counts the connections of peer's pool up (release) and
// hands every event to the caller's observer.
type poolObserver struct {
	link.Observer
	n    *Node
	peer string
	pp   *peerPool
}

func (o *poolObserver) ConnUp(id link.Identity) {
	o.n.release(o.peer, o.pp, 0, 1)
	o.Observer.ConnUp(id)
}

func (o *poolObserver) ConnDown(id link.Identity, err error) {
	o.Observer.ConnDown(id, err)
	o.n.release(o.peer, o.pp, 0, -1)
}

// servedObserver hands an accepted connection's events to the observer
// Config.Observer returns for its peer, once ConnUp names the peer.
type servedObserver struct {
	link.NopObserver // Observer requires it; every event is forwarded below
	of               func(link.Identity) link.Observer
	o                atomic.Pointer[link.Observer]
}

func (s *servedObserver) get() link.Observer {
	if o := s.o.Load(); o != nil {
		return *o
	}
	return link.NopObserver{}
}

func (s *servedObserver) ConnUp(id link.Identity) {
	o := s.of(id)
	if o == nil {
		o = link.NopObserver{}
	}
	s.o.Store(&o)
	o.ConnUp(id)
}

func (s *servedObserver) ConnDown(id link.Identity, err error) { s.get().ConnDown(id, err) }
func (s *servedObserver) SessionOpen()                         { s.get().SessionOpen() }
func (s *servedObserver) SessionClose(err error)               { s.get().SessionClose(err) }
func (s *servedObserver) CreditWait(d time.Duration)           { s.get().CreditWait(d) }
func (s *servedObserver) PingRTT(d time.Duration)              { s.get().PingRTT(d) }
func (s *servedObserver) GoAway(id link.Identity)              { s.get().GoAway(id) }
func (s *servedObserver) Hop(e link.HopEvent)                  { s.get().Hop(e) }
