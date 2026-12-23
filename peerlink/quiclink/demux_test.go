// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	quic "github.com/nfltr/quic-go"
)

// The two classes of the Demux tests, as a relay's one UDP port has them:
// anonymous shares and an organisation's agents.
const (
	alpnShare = "test-share/1"
	alpnAgent = "test-agent/1"
)

// demuxLab is one Demux on a memNet socket ("b") in the caller's bubble.
type demuxLab struct {
	t    *testing.T
	wall time.Time
	nw   *memNet
	pc   *memPC
	tr   *quic.Transport
	d    *quiclink.Demux
	tls  *tls.Config // every class's: one config, as a relay's one certificate
	ends []func()
}

func newDemuxLab(t *testing.T, wall time.Time) *demuxLab {
	t.Helper()
	nw := &memNet{inbox: map[string]chan memPacket{}}
	pc := nw.listen("b")
	tr := &quic.Transport{Conn: pc}
	d, err := quiclink.NewDemux(tr)
	if err != nil {
		t.Fatal(err)
	}
	stc := simTLS(serverTLS("b"), wall)
	// Used before the Demux has it, as a relay's TCP port uses the same
	// config: its ticket keys exist already and every Clone carries them.
	_, _ = stc.DecryptTicket(nil, tls.ConnectionState{})
	return &demuxLab{t: t, wall: wall, nw: nw, pc: pc, tr: tr, d: d, tls: stc}
}

// demuxSession is a session a class's Node accepted.
type demuxSession struct {
	peer   string
	header string
	s      peerlink.Session
}

// demuxClass is a class, its Node and the sessions it accepted.
type demuxClass struct {
	c     *quiclink.Class
	n     *quiclink.Node
	got   chan demuxSession
	conns sync.Map // peer -> *quic.Conn
}

// class adds a class and its Node (peers named by their addresses); serve
// starts every Node and the Demux.
func (l *demuxLab) class(cc quiclink.ClassConfig, nc quiclink.Config) *demuxClass {
	l.t.Helper()
	c, err := l.d.Class(cc)
	if err != nil {
		l.t.Fatal(err)
	}
	dc := &demuxClass{c: c, got: make(chan demuxSession, 4096)}
	nc.Class, nc.TLS = c, l.tls
	nc.ServedPeer = func(q *quic.Conn) (string, error) {
		dc.conns.Store(q.RemoteAddr().String(), q)
		return q.RemoteAddr().String(), nil
	}
	dc.n = mustNew(l.t, nc)
	return dc
}

func (l *demuxLab) serve(classes ...*demuxClass) {
	for _, dc := range classes {
		go func() {
			_ = dc.n.Serve(func(peer string, header []byte, s peerlink.Session) {
				dc.got <- demuxSession{peer, string(header), s}
			})
		}()
		l.ends = append(l.ends, func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			_ = dc.n.Drain(ctx)
		})
	}
	go func() {
		if err := l.d.Serve(); err != nil {
			l.t.Errorf("the Demux's Serve: %v", err)
		}
	}()
	synctest.Wait()
}

// end closes everything the lab made and waits out quic-go's timers.
func (l *demuxLab) end() {
	for i := len(l.ends) - 1; i >= 0; i-- {
		l.ends[i]()
	}
	_ = l.d.Close()
	_ = l.tr.Close()
	_ = l.pc.Close()
	time.Sleep(time.Minute)
}

// demuxClient is one party: a socket of its own and a Node that dials the
// lab's socket offering protos.
type demuxClient struct {
	l      *demuxLab
	pc     *memPC
	tr     *quic.Transport
	n      *quiclink.Node
	read   atomic.Pointer[[]byte] // the last datagram its socket read
	protos []string
	last   atomic.Pointer[quic.Conn] // the last connection dialled
	// edit, where set, changes each dial's TLS and QUIC settings.
	edit func(*tls.Config, *quic.Config)
}

func (l *demuxLab) client(nc quiclink.Config, protos ...string) *demuxClient {
	l.t.Helper()
	pc := l.nw.listen("a")
	c := &demuxClient{l: l, pc: pc, protos: protos}
	c.tr = &quic.Transport{Conn: &tapPC{memPC: pc, c: c}}
	nc.Dial = func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) { return c.dial(ctx, qc) }
	c.n = mustNew(l.t, nc)
	l.ends = append(l.ends, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = c.n.Drain(ctx)
		_ = c.tr.Close()
		_ = pc.Close()
	})
	return c
}

// tapPC is a client's socket that keeps the last datagram read.
type tapPC struct {
	*memPC
	c *demuxClient
}

func (p *tapPC) ReadFrom(b []byte) (int, net.Addr, error) {
	n, from, err := p.memPC.ReadFrom(b)
	if err == nil {
		d := append([]byte(nil), b[:n]...)
		p.c.read.Store(&d)
	}
	return n, from, err
}

// dial is one connection of the client's own (qc nil: its Node's).
func (c *demuxClient) dial(ctx context.Context, qc *quic.Config) (*quic.Conn, error) {
	if qc == nil {
		qc = c.n.QUICConfig()
	}
	tc := simTLS(clientTLS("a", "b", c.protos...), c.l.wall)
	if c.edit != nil {
		c.edit(tc, qc)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q, err := c.tr.Dial(ctx, c.l.pc.LocalAddr(), tc, qc)
	if err == nil {
		c.last.Store(q)
	}
	return q, err
}

// open opens a session on the client's Node and returns it with the
// class's end of it.
func (c *demuxClient) open(dc *demuxClass, header string) (peerlink.Session, demuxSession, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := c.n.Open(ctx, "b", []byte(header))
	if err != nil {
		return nil, demuxSession{}, err
	}
	// A stream reaches the far end with its first bytes.
	if _, err := s.Write([]byte("x")); err != nil {
		return nil, demuxSession{}, err
	}
	select {
	case got := <-dc.got:
		return s, got, nil
	case <-ctx.Done():
		_ = s.Reset()
		return nil, demuxSession{}, errors.New("the class's Node accepted no session")
	}
}

// TestDemuxRoutesByALPN: on one socket a connection reaches the Node of
// the class its ALPN names and no other, and a client that offers
// protocols of two classes gets the class of the first it offers.
func TestDemuxRoutesByALPN(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{})
		l.serve(share, agent)
		for _, tc := range []struct {
			name   string
			protos []string
			want   *demuxClass
			alpn   string
		}{
			{"share", []string{alpnShare}, share, alpnShare},
			{"agent", []string{alpnAgent}, agent, alpnAgent},
			{"agent first", []string{alpnAgent, alpnShare}, agent, alpnAgent},
			{"an unknown one first", []string{"other/1", alpnShare}, share, alpnShare},
		} {
			c := l.client(quiclink.Config{}, tc.protos...)
			s, got, err := c.open(tc.want, tc.name)
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if got.header != tc.name {
				t.Errorf("%s: the class's Node got header %q", tc.name, got.header)
			}
			q, _ := tc.want.conns.Load(got.peer)
			if p := q.(*quic.Conn).ConnectionState().TLS.NegotiatedProtocol; p != tc.alpn {
				t.Errorf("%s: negotiated %q, want %q", tc.name, p, tc.alpn)
			}
			_ = s.Reset()
			_ = got.s.Reset()
		}
		synctest.Wait()
		if n := len(share.got) + len(agent.got); n != 0 {
			t.Errorf("%d sessions reached a Node beside the ones opened", n)
		}
		if s, a := share.c.Stats(), agent.c.Stats(); s.Chosen != 2 || a.Chosen != 2 || s.Refused+a.Refused != 0 {
			t.Errorf("share %+v, agent %+v, want 2 chosen each, none refused", s, a)
		}
	})
}

// TestDemuxRefusesUnknownALPN: a connection that offers no class's
// protocol fails its handshake with TLS's no_application_protocol and
// counts in no class.
func TestDemuxRefusesUnknownALPN(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{})
		l.serve(share, agent)
		c := l.client(quiclink.Config{}, "other/1", quiclink.ALPNEndAck)
		q, err := c.dial(context.Background(), nil)
		if err == nil {
			_ = q.CloseWithError(0, "")
			t.Fatal("a connection of an unknown ALPN was accepted")
		}
		var te *quic.TransportError
		const noApplicationProtocol = 0x100 + 120 // CRYPTO_ERROR + the TLS alert (RFC 9001 section 4.8)
		if !errors.As(err, &te) || te.ErrorCode != noApplicationProtocol || !te.Remote {
			t.Fatalf("the dial failed with %v, want the listener's no_application_protocol", err)
		}
		synctest.Wait()
		if s, a := share.c.Stats(), agent.c.Stats(); s.Chosen+a.Chosen != 0 || s.Conns+a.Conns != 0 || l.d.Unknown() != 1 {
			t.Errorf("share %+v, agent %+v, unknown %d: want no class touched, 1 unknown", s, a, l.d.Unknown())
		}
	})
}

// TestDemuxTicketsStayInTheirClass: a session ticket a class issued
// resumes a connection of that class and none of another, though every
// class has the same certificate from one tls.Config already in use.
func TestDemuxTicketsStayInTheirClass(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{})
		l.serve(share, agent)
		cache := tls.NewLRUClientSessionCache(8) // one party's, whatever it dials
		resumed := func(proto string) bool {
			t.Helper()
			c := l.client(quiclink.Config{}, proto)
			c.edit = func(tc *tls.Config, _ *quic.Config) { tc.ClientSessionCache = cache }
			q, err := c.dial(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second) // the listener's ticket arrives
			did := q.ConnectionState().TLS.DidResume
			_ = q.CloseWithError(0, "")
			return did
		}
		if resumed(alpnShare) {
			t.Fatal("the first connection resumed")
		}
		if !resumed(alpnShare) {
			t.Fatal("a share's ticket did not resume a share connection: the test shows nothing")
		}
		if resumed(alpnAgent) {
			t.Fatal("a share's ticket resumed an agent connection")
		}
		if !resumed(alpnAgent) {
			t.Fatal("an agent's ticket did not resume an agent connection")
		}
		if resumed(alpnShare) {
			t.Fatal("an agent's ticket resumed a share connection")
		}
	})
}

// countingTokens is a quic.TokenStore that counts the tokens it gave a
// dial.
type countingTokens struct {
	quic.TokenStore
	popped atomic.Int32
}

func (c *countingTokens) Pop(key string) *quic.ClientToken {
	tok := c.TokenStore.Pop(key)
	if tok != nil {
		c.popped.Add(1)
	}
	return tok
}

// TestDemuxNewTokenValidatesNoLaterConnection: an address validation
// token (NEW_TOKEN) a connection of one class received validates no later
// connection, of the other class or its own: the transport checks tokens
// before it knows a class, so a Demux honours none.
func TestDemuxNewTokenValidatesNoLaterConnection(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{})
		l.serve(share, agent)
		store := &countingTokens{TokenStore: quic.NewLRUTokenStore(4, 4)}
		verified := func(dc *demuxClass, proto string) bool {
			t.Helper()
			c := l.client(quiclink.Config{}, proto)
			c.edit = func(_ *tls.Config, qc *quic.Config) { qc.TokenStore = store }
			s, got, err := c.open(dc, "")
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second) // the listener's NEW_TOKEN arrives
			q, _ := dc.conns.Load(got.peer)
			_ = s.Reset()
			_ = got.s.Reset()
			return quiclink.DemuxVerified(q.(*quic.Conn))
		}
		if verified(share, alpnShare) {
			t.Fatal("the first connection, with no token, was validated")
		}
		if verified(agent, alpnAgent) {
			t.Fatal("a share connection's token validated an agent connection's address")
		}
		if verified(share, alpnShare) {
			t.Fatal("an agent connection's token validated a share connection's address")
		}
		if verified(share, alpnShare) {
			t.Fatal("a share connection's token validated a later share connection's address")
		}
		if n := store.popped.Load(); n != 3 {
			t.Fatalf("%d dials presented a token, want 3: the test shows nothing", n)
		}
	})
}

// TestDemuxRetryTokenBuysNoAdmission: with Retry on (the caller's
// Transport.VerifySourceAddress) a connection's address is validated
// before its class is known, and its class's limit still decides: a full
// class refuses it while the other class takes its own.
func TestDemuxRetryTokenBuysNoAdmission(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		l.tr.VerifySourceAddress = func(net.Addr) bool { return true }
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}, MaxConns: 1}, quiclink.Config{})
		l.serve(share, agent)
		a1 := l.client(quiclink.Config{}, alpnAgent)
		s, got, err := a1.open(agent, "")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Reset()     //nolint:errcheck
		defer got.s.Reset() //nolint:errcheck
		if q, _ := agent.conns.Load(got.peer); !quiclink.DemuxVerified(q.(*quic.Conn)) {
			t.Fatal("no Retry validated the connection: the test shows nothing")
		}
		if q, err := l.client(quiclink.Config{}, alpnAgent).dial(context.Background(), nil); err == nil {
			_ = q.CloseWithError(0, "")
			t.Fatal("a second agent connection passed its class's limit of 1 with a Retry token")
		}
		s2, got2, err := l.client(quiclink.Config{}, alpnShare).open(share, "")
		if err != nil {
			t.Fatalf("a share connection beside the full agent class: %v", err)
		}
		_ = s2.Reset()
		_ = got2.s.Reset()
		if st := agent.c.Stats(); st.Conns != 1 || st.Refused != 1 {
			t.Errorf("agent %+v, want 1 connection and 1 refused", st)
		}
	})
}

// TestDemuxFloodOfOneClassLeavesTheOther: a flood of share connections
// fills the share class to its limit and no further, each past it fails
// its handshake, and meanwhile an agent connects, opens sessions up to
// its own stream credit and moves bytes; a share connection's end frees
// its place.
func TestDemuxFloodOfOneClassLeavesTheOther(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		const limit, flood, sessions = 4, 40, 3
		var admitted atomic.Int32
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}, MaxConns: limit,
			Admit: func(ctx context.Context) (any, error) {
				admitted.Add(1)
				context.AfterFunc(ctx, func() { admitted.Add(-1) })
				return "share", nil
			}}, quiclink.Config{MaxSessions: sessions})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}, MaxConns: limit}, quiclink.Config{MaxSessions: sessions})
		l.serve(share, agent)

		// The flood: every share client dials at once and holds what it got,
		// with every session its connection may carry.
		var mu sync.Mutex
		var held []*quic.Conn
		var opened []peerlink.Session
		defer func() { // a session counts in its Node until its Reset
			for _, s := range opened {
				_ = s.Reset()
			}
			for len(share.got) > 0 {
				_ = (<-share.got).s.Reset()
			}
		}()
		var wg sync.WaitGroup
		for range flood {
			c := l.client(quiclink.Config{}, alpnShare)
			wg.Go(func() {
				for range sessions {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					s, err := c.n.Open(ctx, "b", nil)
					cancel()
					if err != nil {
						return
					}
					_, _ = s.Write([]byte("x"))
					mu.Lock()
					opened = append(opened, s)
					mu.Unlock()
				}
				mu.Lock()
				held = append(held, c.last.Load())
				mu.Unlock()
			})
		}
		wg.Wait()
		time.Sleep(time.Second) // the sessions' first bytes arrive
		if len(held) != limit {
			t.Fatalf("%d share connections were accepted in the flood, want the class's %d", len(held), limit)
		}
		if st := share.c.Stats(); st.Conns != limit || st.Refused != flood-limit || admitted.Load() != limit {
			t.Fatalf("share %+v, %d admitted, want %d connections and %d refused", st, admitted.Load(), limit, flood-limit)
		}
		if n := len(share.got); n != limit*sessions {
			t.Fatalf("the flood opened %d share sessions, want %d (%d a connection)", n, limit*sessions, sessions)
		}
		share.conns.Range(func(_, q any) bool {
			if v := quiclink.ClassValue(q.(*quic.Conn).Context()); v != "share" {
				t.Errorf("a share connection's class value is %v, want its Admit's", v)
			}
			return true
		})

		// The agents, with the share class full: a connection, its sessions,
		// bytes both ways.
		a := l.client(quiclink.Config{}, alpnAgent)
		for i := range sessions {
			s, got, err := a.open(agent, "agent")
			if err != nil {
				t.Fatalf("agent session %d beside the flood: %v", i, err)
			}
			go func() { _, _ = io.Copy(got.s, got.s); _ = got.s.Close() }()
			msg := strings.Repeat("y", 1<<16)
			go func() { _, _ = s.Write([]byte(msg)); _ = s.CloseWrite() }()
			back, err := io.ReadAll(s)
			if err != nil || string(back) != "x"+msg {
				t.Fatalf("agent session %d echoed %d bytes, %v, want %d", i, len(back), err, len(msg)+1)
			}
			_ = s.Close()
		}
		agent.conns.Range(func(_, q any) bool {
			if v := quiclink.ClassValue(q.(*quic.Conn).Context()); v != nil {
				t.Errorf("an agent connection carries the class value %v: a share's", v)
			}
			return true
		})
		if st := agent.c.Stats(); st.Conns != 1 || st.Refused != 0 {
			t.Errorf("agent %+v, want its 1 connection, none refused", st)
		}

		// A share connection ends: its place is free again.
		_ = held[0].CloseWithError(0, "")
		time.Sleep(time.Second)
		q, err := l.client(quiclink.Config{}, alpnShare).dial(context.Background(), nil)
		if err != nil {
			t.Fatalf("a share connection after one ended: %v", err)
		}
		held = append(held[1:], q)
		for _, q := range held {
			_ = q.CloseWithError(0, "")
		}
		time.Sleep(time.Second)
		if st := share.c.Stats(); st.Conns != 0 || admitted.Load() != 0 {
			t.Errorf("share %+v, %d admitted after every connection ended, want 0", st, admitted.Load())
		}
	})
}

// TestDemuxWindowGrowsWithinItsClass: a connection's receive window grows
// only as its own class allows, though every connection starts with the
// same one: the share class's budget refuses growth and is asked about
// share connections only; the agent class's is asked about agent
// connections only and lets one grow from the first window to the
// maximum.
func TestDemuxWindowGrowsWithinItsClass(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		const window = 128 << 10
		type asks struct{ own, foreign, bytes atomic.Int64 }
		budget := func(a *asks, class string, allow bool) func(*quic.Conn, uint64) bool {
			return func(q *quic.Conn, delta uint64) bool {
				if quiclink.ClassValue(q.Context()) != class {
					a.foreign.Add(1)
				}
				a.own.Add(1)
				if allow {
					a.bytes.Add(int64(delta)) // #nosec G115 -- a window
				}
				return allow
			}
		}
		admit := func(class string) func(context.Context) (any, error) {
			return func(context.Context) (any, error) { return class, nil }
		}
		var shareAsks, agentAsks asks
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}, Admit: admit("share")},
			quiclink.Config{Window: window, MaxWindow: 16 * window, ConnWindow: budget(&shareAsks, "share", false)}) // the share pool is spent
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}, Admit: admit("agent")},
			quiclink.Config{Window: window, MaxWindow: 16 * window, ConnWindow: budget(&agentAsks, "agent", true)})
		l.serve(share, agent)
		move := func(dc *demuxClass, proto string) {
			t.Helper()
			c := l.client(quiclink.Config{}, proto)
			s, got, err := c.open(dc, "")
			if err != nil {
				t.Fatal(err)
			}
			const size = 6 << 20
			go func() { _, _ = s.Write(make([]byte, size)); _ = s.CloseWrite() }()
			if n, err := io.Copy(io.Discard, got.s); err != nil || n != size+1 {
				t.Fatalf("%s: read %d bytes, %v, want %d", proto, n, err, size+1)
			}
			_ = s.Close()
			_ = got.s.Close()
		}
		move(share, alpnShare)
		if shareAsks.own.Load() == 0 {
			t.Error("the share class was never asked for a window: the test shows nothing")
		}
		if n := agentAsks.own.Load(); n != 0 {
			t.Errorf("the agent class's budget was asked %d times while only a share moved bytes", n)
		}
		// The share's connection stays open; it is quiet once the packets
		// that follow its last bytes have arrived.
		time.Sleep(time.Second)
		asked := shareAsks.own.Load()
		move(agent, alpnAgent)
		if n := agentAsks.bytes.Load(); n != 15*window {
			t.Errorf("the agent class granted its connection %d bytes of growth, want %d (from the first window to the maximum)", n, 15*window)
		}
		if n := shareAsks.own.Load() - asked; n != 0 {
			t.Errorf("the share class's budget was asked %d times while only an agent moved bytes", n)
		}
		if n := shareAsks.foreign.Load() + agentAsks.foreign.Load(); n != 0 {
			t.Errorf("a class's budget was asked %d times about connections of another class", n)
		}
	})
}

// TestDemuxClassThatDoesNotAcceptIsRefused: a class whose Node takes no
// connection holds classQueue of them and refuses the rest, and the other
// class's connections are served meanwhile.
func TestDemuxClassThatDoesNotAcceptIsRefused(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{})
		l.serve(agent) // the share class's Node never serves
		const queue, dials = 32, 40
		var busy atomic.Int32
		var wg sync.WaitGroup
		for range dials {
			c := l.client(quiclink.Config{}, alpnShare)
			wg.Go(func() {
				q, err := c.dial(context.Background(), nil)
				if err != nil {
					return
				}
				select {
				case <-q.Context().Done():
					var ae *quic.ApplicationError
					if errors.As(context.Cause(q.Context()), &ae) && ae.ErrorCode == quiclink.CodeBusy {
						busy.Add(1)
					}
				case <-time.After(2 * time.Second):
				}
			})
			// One handshake at a time: quic-go holds 32 finished handshakes
			// the listener has not taken yet and refuses the next itself
			// (CONNECTION_REFUSED), which 40 at one instant of the bubble's
			// clock reached once in 200 runs.
			time.Sleep(time.Millisecond)
		}
		s, got, err := l.client(quiclink.Config{}, alpnAgent).open(agent, "")
		if err != nil {
			t.Fatalf("an agent connection beside a class that does not accept: %v", err)
		}
		_ = s.Reset()
		_ = got.s.Reset()
		wg.Wait()
		if n := busy.Load(); n != dials-queue {
			t.Errorf("%d share connections were closed CodeBusy, want %d (all past the queue of %d)", n, dials-queue, queue)
		}
		_ = share.c.Close()
	})
}

// TestDemuxDrainOfOneClassLeavesTheOther: a Node's Drain refuses its
// class's new connections and closes neither the socket nor the other
// class, whose connections and sessions go on.
func TestDemuxDrainOfOneClassLeavesTheOther(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{})
		l.serve(share, agent)
		a := l.client(quiclink.Config{}, alpnAgent)
		s, got, err := a.open(agent, "before")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := share.n.Drain(ctx); err != nil {
			t.Fatalf("the share Node's Drain: %v", err)
		}
		if q, err := l.client(quiclink.Config{}, alpnShare).dial(context.Background(), nil); err == nil {
			_ = q.CloseWithError(0, "")
			t.Fatal("a share connection was accepted after its class's Node drained")
		}
		if _, err := s.Write([]byte("still")); err != nil {
			t.Fatalf("the agent's session after the share class drained: %v", err)
		}
		_ = s.Reset()
		_ = got.s.Reset()
		s2, got2, err := l.client(quiclink.Config{}, alpnAgent).open(agent, "after")
		if err != nil {
			t.Fatalf("a new agent connection after the share class drained: %v", err)
		}
		_ = s2.Reset()
		_ = got2.s.Reset()
	})
}

// TestDemuxRefusesWhatCannotWork: the errors of a Demux that cannot serve
// name what to change.
func TestDemuxRefusesWhatCannotWork(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		wantErr := func(err error, part string) {
			t.Helper()
			if err == nil || !strings.Contains(err.Error(), part) {
				t.Errorf("got %v, want an error naming %q", err, part)
			}
		}
		l := newDemuxLab(t, wall)
		defer l.end()
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		_, err := l.d.Class(quiclink.ClassConfig{Name: "twice", ALPNs: []string{alpnShare}})
		wantErr(err, "already selects a class")
		_, err = l.d.Class(quiclink.ClassConfig{Name: "none"})
		wantErr(err, "names no ALPN")
		_, err = quiclink.New(quiclink.Config{Class: share.c, TLS: l.tls})
		wantErr(err, "already has a Node")
		_, err = quiclink.New(quiclink.Config{Class: share.c, TLS: l.tls, PacketConn: l.pc})
		wantErr(err, "Config.Class is set with")
		empty, err := l.d.Class(quiclink.ClassConfig{Name: "empty", ALPNs: []string{"empty/1"}})
		if err != nil {
			t.Fatal(err)
		}
		wantErr(l.d.Serve(), `class "empty" has no Node`)
		_ = mustNew(t, quiclink.Config{Class: empty, TLS: l.tls, MaxSessions: 7})
		wantErr(l.d.Serve(), "differ in Config.MaxSessions")
		l2 := newDemuxLab(t, wall)
		defer l2.end()
		l2.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, quiclink.Config{})
		l2.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{Window: 4 << 20})
		wantErr(l2.d.Serve(), "the most a session's window grows to")
		l3 := newDemuxLab(t, wall)
		defer l3.end()
		l3.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}},
			quiclink.Config{Window: 128 << 10, MaxWindow: 2 << 20, ConnWindow: func(*quic.Conn, uint64) bool { return true }})
		l3.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, quiclink.Config{Window: 2 << 20})
		wantErr(l3.d.Serve(), "the most a connection's window grows to")
		_, err = quiclink.NewDemux(&quic.Transport{Conn: l.pc, MaxTokenAge: time.Hour})
		wantErr(err, "MaxTokenAge")
		_, err = quiclink.NewDemux(l.tr)
		wantErr(err, "ConnContext")
	})
}

// TestDemuxResetEndsOnlyItsConnection: the stateless reset the socket
// answers a connection it dropped with (the Demux's one reset key) ends
// that connection and, sent to a connection of the other class or of its
// own, ends neither: a reset's token is its connection ID's.
func TestDemuxResetEndsOnlyItsConnection(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		l := newDemuxLab(t, wall)
		defer l.end()
		fast := quiclink.Config{Liveness: link.LivenessFast}
		share := l.class(quiclink.ClassConfig{Name: "share", ALPNs: []string{alpnShare}}, fast)
		agent := l.class(quiclink.ClassConfig{Name: "agent", ALPNs: []string{alpnAgent}}, fast)
		l.serve(share, agent)
		// A share's connection the listener drops unheard: the network is
		// down past the listener's liveness bound and back before the
		// share's own (LivenessDefault) keep-alive.
		dropped := l.client(quiclink.Config{}, alpnShare)
		s, got, err := dropped.open(share, "")
		if err != nil {
			t.Fatal(err)
		}
		defer s.Reset()     //nolint:errcheck
		defer got.s.Reset() //nolint:errcheck
		q := dropped.last.Load()
		// The share's handshake is confirmed first (the listener's last
		// flight read): the socket answers a handshake packet of a
		// connection it does not know with nothing, not with a reset.
		time.Sleep(time.Second)
		l.nw.setDown(true)
		time.Sleep(share.n.DeadAfter() + time.Second)
		l.nw.setDown(false)
		if q.Context().Err() != nil {
			t.Fatalf("the share's connection ended in the blackout (%v): the test shows nothing", context.Cause(q.Context()))
		}
		// Two live connections made since: an agent's and another share's.
		live := map[string]*demuxClient{"agent": l.client(quiclink.Config{}, alpnAgent), "share": l.client(quiclink.Config{}, alpnShare)}
		sessions := map[string]peerlink.Session{}
		for name, c := range live {
			dc := map[string]*demuxClass{"agent": agent, "share": share}[name]
			s, got, err := c.open(dc, "")
			if err != nil {
				t.Fatal(err)
			}
			sessions[name] = s
			defer s.Reset()     //nolint:errcheck
			defer got.s.Reset() //nolint:errcheck
			go func() { _, _ = io.Copy(got.s, got.s) }()
		}
		select {
		case <-q.Context().Done():
		case <-time.After(time.Minute):
		}
		var reset *quic.StatelessResetError
		if !errors.As(context.Cause(q.Context()), &reset) {
			t.Fatalf("the dropped share's connection ended with %v, want the socket's stateless reset", context.Cause(q.Context()))
		}
		packet := *dropped.read.Load() // the reset: the last datagram it read
		for name, c := range live {
			if _, err := l.pc.WriteTo(packet, c.pc.udp); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			if err := c.last.Load().Context().Err(); err != nil {
				t.Fatalf("the reset of a share's connection ended a live connection of the %s class: %v", name, context.Cause(c.last.Load().Context()))
			}
			s := sessions[name]
			if _, err := s.Write([]byte("live")); err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 5)
			if _, err := io.ReadFull(s, b); err != nil || string(b) != "xlive" {
				t.Fatalf("the %s's session after the foreign reset: read %q, %v", name, b, err)
			}
		}
	})
}
