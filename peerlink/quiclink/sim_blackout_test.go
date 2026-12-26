// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"container/heap"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	quic "github.com/nfltr/quic-go"
)

// TestSimBlackout (DIRECTBACK, UNDERLOAD's finding: under load a 6 s
// blackout of nfltr's direct path never read as one): seeded runs of two
// Nodes at LivenessFast over an in-memory UDP network in a synctest bubble,
// a stream of bytes from a to b, then a blackout (every packet both ways
// dropped) of a seeded length, with each watch tick late by a seeded
// amount up to a seeded starvation (a loaded machine's late timers: at
// random, or every other tick). The
// oracle: a blackout longer than the starved watch's bound closes a's
// stream within that bound of its start (spec/QuicWatch.tla's LoadBound);
// one shorter than DeadAfter closes nothing and b reads every byte a
// wrote, in order; no run hangs (the bubble ends). LINKSIM_SEED and
// LINKSIM_STEPS (runs, default 200) pick the seeds; FuzzSimBlackout
// searches further.
func TestSimBlackout(t *testing.T) {
	first, err := strconv.ParseUint(os.Getenv("LINKSIM_SEED"), 10, 64)
	if err != nil {
		first = 1
	}
	n, err := strconv.Atoi(os.Getenv("LINKSIM_STEPS"))
	if err != nil {
		n = 200
		if testing.Short() {
			n = 50
		}
	}
	wall := simWall()
	for seed := first; seed < first+uint64(n); seed++ { // #nosec G115 -- a count
		synctest.Test(t, func(t *testing.T) {
			if err := simBlackout(t, seed, wall); err != nil {
				t.Fatalf("seed %d (LINKSIM_SEED=%d LINKSIM_STEPS=1): %v", seed, seed, err)
			}
		})
	}
}

func FuzzSimBlackout(f *testing.F) {
	for s := range uint64(8) {
		f.Add(s)
	}
	wall := simWall()
	f.Fuzz(func(t *testing.T, seed uint64) {
		synctest.Test(t, func(t *testing.T) {
			if err := simBlackout(t, seed, wall); err != nil {
				t.Fatalf("seed %d: %v", seed, err)
			}
		})
	})
}

// simBlackoutBound is the starved watch's bound from the last packet to
// the close (QuicWatch.tla's LoadBound at LivenessFast: G = 750 ms, Quiet
// = Interval + Timeout/2 = 3 s, LoadTicks = 6, each tick late by up to
// late), plus the path's round trip.
func simBlackoutBound(late time.Duration) time.Duration {
	const g, d, rtt = 750 * time.Millisecond, 750 * time.Millisecond / 4, 10 * time.Millisecond
	return 6*(g+late) + d + late + 2*rtt
}

// simWall makes the test PKI at the wall clock, outside any bubble, and
// returns that time: a bubble's clock starts in 2000, before the
// certificates, so the sim's TLS checks them at it.
func simWall() time.Time {
	_ = serverTLS("b")
	return time.Now()
}

// simTLS is c checking certificates at the wall time wall.
func simTLS(c *tls.Config, wall time.Time) *tls.Config {
	c.Time = func() time.Time { return wall }
	return c
}

func simBlackout(t *testing.T, seed uint64, wall time.Time) error {
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	l := link.LivenessFast
	late := []time.Duration{0, 100 * time.Millisecond, 250 * time.Millisecond, 500 * time.Millisecond}[rng.IntN(4)]
	bound := simBlackoutBound(late)
	var off time.Duration // the blackout's length
	switch rng.IntN(3) {
	case 0: // short: nothing may close
		off = time.Duration(rng.Int64N(int64(l.Interval)))
	case 1: // past the bound: must close
		off = bound + time.Duration(rng.Int64N(int64(10*time.Second)))
	default: // between: either, but never a hang or a wrong byte
		off = l.Interval + time.Duration(rng.Int64N(int64(bound)))
	}
	// each tick late by up to late: at random, or every other tick by all
	// of it (a process starved in bursts: every second tick a gap)
	alternate := rng.IntN(2) == 0
	var tickMu sync.Mutex
	ticks := map[string]int{}
	quiclink.SetWatchTickHook(func(peer string) {
		tickMu.Lock()
		ticks[peer]++
		d := time.Duration(rng.Int64N(int64(late) + 1))
		if alternate {
			d = late * time.Duration(ticks[peer]%2)
		}
		tickMu.Unlock()
		time.Sleep(d)
	})
	defer quiclink.SetWatchTickHook(nil)

	nw := &memNet{inbox: map[string]chan memPacket{}}
	pa, pb := nw.listen("a"), nw.listen("b")
	tr := &quic.Transport{Conn: pa}
	b := mustNew(t, quiclink.Config{PacketConn: pb, TLS: simTLS(serverTLS("b"), wall), Liveness: l})
	a := mustNew(t, quiclink.Config{Liveness: l,
		Dial: func(ctx context.Context, _ string, qc *quic.Config) (*quic.Conn, error) {
			return tr.Dial(ctx, pb.LocalAddr(), simTLS(clientTLS("a", "b"), wall), qc)
		}})
	got := make(chan []byte, 1)
	go func() {
		_ = b.Serve(func(_ string, _ []byte, s peerlink.Session) {
			buf, _ := io.ReadAll(s)
			got <- buf
			_ = s.Close()
		})
	}()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.Drain(ctx)
		_ = b.Drain(ctx)
		_ = tr.Close()
		_ = pa.Close()
		_ = pb.Close()
		time.Sleep(time.Minute) // every goroutine of the bubble ends (a tick's late sleep, quic-go's timers)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := a.Open(ctx, "b", nil)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer s.Reset() //nolint:errcheck // before the Drains: b's handler ends
	// a writes a numbered byte every 10 ms; its read side sees the close
	var sent []byte
	werr := make(chan error, 1)
	closed := make(chan time.Time, 1)
	go func() { // a's read side ends with an error only when the connection closed
		if _, err := io.Copy(io.Discard, s); err != nil {
			closed <- time.Now()
		}
	}()
	start := time.Now().Add(2 * time.Second)
	go func() {
		for i := 0; time.Now().Before(start.Add(off + 3*time.Second)); i++ {
			if _, err := s.Write([]byte{byte(i)}); err != nil {
				werr <- err
				return
			}
			sent = append(sent, byte(i))
			time.Sleep(10 * time.Millisecond)
		}
		werr <- s.CloseWrite()
	}()
	time.Sleep(time.Until(start))
	nw.setDown(true)
	time.AfterFunc(off, func() { nw.setDown(false) })
	cut := start.Add(bound)
	select {
	case at := <-closed:
		<-werr
		if off < l.Interval {
			return fmt.Errorf("a blackout of %v (under Interval %v, ticks late up to %v) closed the stream %v after it began", off, l.Interval, late, at.Sub(start))
		}
		if at.After(cut) {
			return fmt.Errorf("a blackout of %v closed the stream %v after it began, want within %v (ticks late up to %v)", off, at.Sub(start), bound, late)
		}
		return nil
	case <-time.After(time.Until(cut.Add(time.Millisecond))):
	}
	if off > bound {
		after := "never"
		select {
		case at := <-closed:
			after = at.Sub(start).String()
		case <-time.After(time.Minute):
		}
		return fmt.Errorf("a blackout of %v (ticks late up to %v): the stream still open %v after it began, want closed within %v (the watch's verdict); it closed after %s", off, late, bound, bound, after)
	}
	// it lived: every byte a wrote reaches b, in order, after the blackout
	if err := <-werr; err != nil {
		return fmt.Errorf("a blackout of %v the connection lived through: a's write: %w", off, err)
	}
	select {
	case buf := <-got:
		if string(buf) != string(sent) {
			return fmt.Errorf("a blackout of %v: b read %d bytes, a wrote %d (or not the same)", off, len(buf), len(sent))
		}
	case at := <-closed:
		if off < l.Interval {
			return fmt.Errorf("a blackout of %v (under Interval %v) closed the stream %v after it began", off, l.Interval, at.Sub(start))
		}
	case <-time.After(30 * time.Second):
		return fmt.Errorf("a blackout of %v the connection lived through: b has not read a's end 30 s on (hung)", off)
	}
	return nil
}

// memNet is an in-memory UDP network for a synctest bubble: each packet
// arrives delay (0: 5 ms) after it was sent, in the order sent, unless
// the network is down (dropped). A rate (bytes per second, 0: none) makes
// each sender's link a bottleneck with an unbounded queue: a packet
// leaves once the ones before it have. Every nth packet a sender sends
// (0: none) arrives late later, so the next ones overtake it.
type memNet struct {
	delay time.Duration
	rate  float64
	nth   int
	late  time.Duration
	mu    sync.Mutex
	down  bool
	gone  map[string]bool // addresses cut off for good: packets from and to them are dropped
	muted memAddr         // packets from it are dropped on arrival (sent before the mute too)
	small memAddr         // packets over most bytes from it are dropped (loseOver)
	most  int
	reply memAddr              // its packets arrive only as answers (onlyReplies)
	heard map[string]time.Time // when each address last got a packet
	inbox map[string]chan memPacket
}

type memPacket struct {
	b    []byte
	from net.Addr
}

type memAddr string

func (a memAddr) Network() string { return "udp" }
func (a memAddr) String() string  { return string(a) }

func (n *memNet) setDown(v bool) {
	n.mu.Lock()
	n.down = v
	n.mu.Unlock()
}

// cut drops every packet from and to c's address from now on.
func (n *memNet) cut(c *memPC) {
	n.mu.Lock()
	if n.gone == nil {
		n.gone = map[string]bool{}
	}
	n.gone[c.udp.String()] = true
	n.mu.Unlock()
}

// setRate makes each sender's link carry bps bytes per second from now on.
func (n *memNet) setRate(bps float64) {
	n.mu.Lock()
	n.rate = bps
	n.mu.Unlock()
}

// loseOver drops every packet over most bytes that a sends from now on
// (0: none).
func (n *memNet) loseOver(a memAddr, most int) {
	n.mu.Lock()
	n.small, n.most = a, most
	n.mu.Unlock()
}

// replyFor is how long after a packet arrived onlyReplies lets answers pass.
const replyFor = 50 * time.Millisecond

// onlyReplies drops every packet a sends from now on but those sent within
// replyFor of one that arrived there: a NAT that sends on only what comes
// back from where its inside last sent to, the inside sending elsewhere soon.
func (n *memNet) onlyReplies(a memAddr) {
	n.mu.Lock()
	n.reply, n.heard = a, map[string]time.Time{}
	n.mu.Unlock()
}

func (n *memNet) mute(a memAddr) {
	n.mu.Lock()
	n.muted = a
	n.mu.Unlock()
}

func (n *memNet) listen(name string) *memPC {
	ch := make(chan memPacket, 1024)
	n.mu.Lock()
	// A UDP address with a port of its own: the trace recorders tell a
	// connection's two ends apart by their ports.
	udp := &net.UDPAddr{IP: net.IPv6loopback, Port: len(n.inbox) + 1}
	n.inbox[udp.String()] = ch
	n.mu.Unlock()
	return &memPC{n: n, addr: memAddr(name), udp: udp, in: ch, done: make(chan struct{})}
}

// memPC is one end's socket on a memNet.
type memPC struct {
	n        *memNet
	addr     memAddr
	udp      *net.UDPAddr // its address on the network
	in       chan memPacket
	done     chan struct{}
	once     sync.Once
	mu       sync.Mutex
	deadline time.Time
	moved    chan struct{} // closed when the deadline moves
	free     time.Time     // when the sender's bottleneck has sent what it holds (memNet.rate)
	sent     int           // packets sent (memNet.nth)
	q        dueQueue      // packets on their way, by arrival time, then sent order
}

func (c *memPC) ReadFrom(b []byte) (int, net.Addr, error) {
	c.mu.Lock()
	dl := c.deadline
	if c.moved == nil {
		c.moved = make(chan struct{})
	}
	moved := c.moved
	c.mu.Unlock()
	var tc <-chan time.Time
	if !dl.IsZero() {
		tm := time.NewTimer(time.Until(dl))
		defer tm.Stop()
		tc = tm.C
	}
	select {
	case p := <-c.in:
		return copy(b, p.b), p.from, nil
	case <-c.done:
		return 0, nil, net.ErrClosed
	case <-tc:
		return 0, nil, os.ErrDeadlineExceeded
	case <-moved:
		return c.ReadFrom(b)
	}
}

func (c *memPC) WriteTo(b []byte, to net.Addr) (int, error) {
	select {
	case <-c.done:
		return 0, net.ErrClosed
	default:
	}
	c.n.mu.Lock()
	down, ch, rate := c.n.down, c.n.inbox[to.String()], c.n.rate
	down = down || c.n.gone[to.String()] || c.n.gone[c.udp.String()]
	down = down || c.n.most > 0 && c.n.small == c.addr && len(b) > c.n.most
	down = down || c.n.reply != "" && c.n.reply == c.addr && time.Since(c.n.heard[c.udp.String()]) > replyFor
	c.n.mu.Unlock()
	if down || ch == nil {
		return len(b), nil
	}
	d := c.n.delay
	if d == 0 {
		d = 5 * time.Millisecond
	}
	c.mu.Lock()
	now := time.Now()
	if rate > 0 {
		if c.free.Before(now) {
			c.free = now
		}
		c.free = c.free.Add(time.Duration(float64(len(b)) / rate * float64(time.Second)))
		d += c.free.Sub(now)
	}
	c.sent++
	if c.n.nth > 0 && c.sent%c.n.nth == 0 {
		d += c.n.late
	}
	heap.Push(&c.q, dueDatagram{due: now.Add(d), seq: c.sent, p: memPacket{b: append([]byte(nil), b...), from: c.udp}, to: ch})
	c.mu.Unlock()
	time.AfterFunc(d, c.arrive)
	return len(b), nil
}

// packets is the number of packets c has sent.
func (c *memPC) packets() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sent
}

// arrive delivers every packet due by now, in order: packets due at the
// same instant arrive as sent, not in whatever order their timers run.
func (c *memPC) arrive() {
	c.mu.Lock()
	var due []dueDatagram
	for len(c.q) > 0 && !c.q[0].due.After(time.Now()) {
		due = append(due, heap.Pop(&c.q).(dueDatagram))
	}
	c.mu.Unlock()
	c.n.mu.Lock()
	muted := c.n.muted == c.addr
	if c.n.heard != nil && len(due) > 0 {
		for addr, ch := range c.n.inbox {
			if ch == due[0].to {
				c.n.heard[addr] = time.Now()
			}
		}
	}
	c.n.mu.Unlock()
	if muted {
		return
	}
	for _, d := range due {
		select {
		case d.to <- d.p:
		default: // a full socket buffer drops it
		}
	}
}

func (c *memPC) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func (c *memPC) LocalAddr() net.Addr { return c.udp }
func (c *memPC) SetDeadline(t time.Time) error {
	return c.SetReadDeadline(t)
}

func (c *memPC) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.deadline = t
	if c.moved != nil {
		close(c.moved)
		c.moved = nil
	}
	c.mu.Unlock()
	return nil
}
func (c *memPC) SetWriteDeadline(time.Time) error { return nil }

// dueDatagram is a packet on a memNet on its way to the inbox to.
type dueDatagram struct {
	due time.Time
	seq int
	p   memPacket
	to  chan memPacket
}

// dueQueue is a heap by due time, then arrival.
type dueQueue []dueDatagram

func (q dueQueue) Len() int { return len(q) }
func (q dueQueue) Less(i, j int) bool {
	if !q[i].due.Equal(q[j].due) {
		return q[i].due.Before(q[j].due)
	}
	return q[i].seq < q[j].seq
}
func (q dueQueue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *dueQueue) Push(x any)   { *q = append(*q, x.(dueDatagram)) }
func (q *dueQueue) Pop() any {
	old := *q
	d := old[len(old)-1]
	*q = old[:len(old)-1]
	return d
}
