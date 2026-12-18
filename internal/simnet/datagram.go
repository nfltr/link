// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package simnet

import (
	"hash/fnv"
	"math/rand/v2" // nosemgrep: math-random-used -- a seeded schedule a test replays, not a secret
	"net"
	"os"
	"sync"
	"time"
)

// DatagramFaults are a datagram network's faults, each drawn per packet
// from the seed.
type DatagramFaults struct {
	Loss        float64       // a packet is dropped with this probability
	Delay       time.Duration // every packet's one-way delay
	Jitter      time.Duration // up to this much more delay: a later packet may overtake (reorder)
	Dup         float64       // a packet arrives twice, the copy up to Jitter later
	Blackout    float64       // a packet starts a blackout of its direction: it and every packet for up to BlackoutMax dropped
	BlackoutMax time.Duration
	// A starved receiver: before a read, with probability ReadStall, a
	// socket stops reading for up to ReadStallMax, while what arrives
	// queues in its buffer of Buffer packets (0: 1024) and the rest is
	// dropped (a loaded machine's late reader and full socket buffer).
	ReadStall    float64
	ReadStallMax time.Duration
	Buffer       int
}

// Datagrams is a seeded in-memory datagram network (UDP's semantics: a
// packet arrives once, late, twice, out of order or never), for a
// simulator run of a datagram path (QUIC) in a testing/synctest bubble:
// a packet's delay is a timer, so it runs on the bubble's clock. Each
// socket draws its packets' faults from its own source, seeded by the
// network's seed and the socket's name, so a packet's fate depends only
// on the seed and how many packets its socket sent before it.
type Datagrams struct {
	mu    sync.Mutex
	seed  uint64
	f     DatagramFaults
	socks map[string]*Socket
	down  bool
	stats DatagramStats
}

// DatagramStats counts what a network did to its packets.
type DatagramStats struct {
	Sent, Lost, Duplicated, Full int // Full: dropped at a full receive buffer
}

// NewDatagrams returns an empty network whose faults are f, drawn from
// seed.
func NewDatagrams(seed uint64, f DatagramFaults) *Datagrams {
	return &Datagrams{seed: seed, f: f, socks: map[string]*Socket{}}
}

// Listen returns the socket named name (its address) on n.
func (n *Datagrams) Listen(name string) *Socket {
	h := fnv.New64a()
	_, _ = h.Write([]byte(name))
	buf := n.f.Buffer
	if buf <= 0 {
		buf = 1024
	}
	s := &Socket{n: n, addr: udpAddr(name), rng: rand.New(rand.NewPCG(n.seed, h.Sum64())), // #nosec G404 -- a seeded simulation's losses, replayable by design, not a secret
		rrng: rand.New(rand.NewPCG(n.seed, h.Sum64()^0x7ead)), in: make(chan packet, buf), done: make(chan struct{})} // #nosec G404 -- as above
	n.mu.Lock()
	n.socks[name] = s
	n.mu.Unlock()
	return s
}

// SetDown drops every packet both ways while down (a blackout the driver
// starts and ends).
func (n *Datagrams) SetDown(down bool) {
	n.mu.Lock()
	n.down = down
	n.mu.Unlock()
}

// Stats returns what n did to its packets so far.
func (n *Datagrams) Stats() DatagramStats {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.stats
}

type packet struct {
	b    []byte
	from net.Addr
}

type udpAddr string

func (a udpAddr) Network() string { return "udp" }
func (a udpAddr) String() string  { return string(a) }

// Socket is one end's net.PacketConn on a Datagrams network. A write
// never blocks; a packet that finds the receiver's buffer (DatagramFaults.Buffer)
// full is dropped, as a socket's.
type Socket struct {
	n          *Datagrams
	addr       udpAddr
	rng        *rand.Rand // under n.mu
	rrng       *rand.Rand // the reader's stalls: one reader at a time
	blackUntil time.Time  // under n.mu
	in         chan packet
	done       chan struct{}
	once       sync.Once
	mu         sync.Mutex
	deadline   time.Time
	moved      chan struct{} // closed when the deadline moves
}

// ReadFrom returns the next packet that arrived.
func (s *Socket) ReadFrom(b []byte) (int, net.Addr, error) {
	if f := s.n.f; f.ReadStall > 0 {
		stall := s.rrng.Float64() < f.ReadStall
		d := time.Duration(s.rrng.Int64N(int64(f.ReadStallMax) + 1))
		if stall {
			select {
			case <-time.After(d):
			case <-s.done:
			}
		}
	}
	for {
		s.mu.Lock()
		dl := s.deadline
		if s.moved == nil {
			s.moved = make(chan struct{})
		}
		moved := s.moved
		s.mu.Unlock()
		var tm *time.Timer
		var tc <-chan time.Time
		if !dl.IsZero() {
			tm = time.NewTimer(time.Until(dl))
			tc = tm.C
		}
		var p packet
		var err error
		select {
		case p = <-s.in:
		case <-s.done:
			err = net.ErrClosed
		case <-tc:
			err = os.ErrDeadlineExceeded
		case <-moved:
			if tm != nil {
				tm.Stop()
			}
			continue
		}
		if tm != nil {
			tm.Stop()
		}
		if err != nil {
			return 0, nil, err
		}
		return copy(b, p.b), p.from, nil
	}
}

// WriteTo sends b to the socket named to.String(), with the faults its
// draw picks.
func (s *Socket) WriteTo(b []byte, to net.Addr) (int, error) {
	select {
	case <-s.done:
		return 0, net.ErrClosed
	default:
	}
	n, f := s.n, s.n.f
	n.mu.Lock()
	n.stats.Sent++
	dst := n.socks[to.String()]
	// every draw is taken for every packet, so that one fault's outcome
	// never shifts the draws of the packets after it
	lost := s.rng.Float64() < f.Loss
	black := s.rng.Float64() < f.Blackout
	blackFor := time.Duration(s.rng.Int64N(int64(f.BlackoutMax) + 1))
	delay := f.Delay + time.Duration(s.rng.Int64N(int64(f.Jitter)+1))
	dup := s.rng.Float64() < f.Dup
	dupDelay := delay + time.Duration(s.rng.Int64N(int64(f.Jitter)+1))
	now := time.Now()
	if black && !now.Before(s.blackUntil) {
		s.blackUntil = now.Add(blackFor)
	}
	drop := n.down || dst == nil || lost || now.Before(s.blackUntil)
	if drop {
		n.stats.Lost++
	} else if dup {
		n.stats.Duplicated++
	}
	n.mu.Unlock()
	if drop {
		return len(b), nil
	}
	p := packet{b: append([]byte(nil), b...), from: s.addr}
	time.AfterFunc(delay, func() { dst.deliver(p) })
	if dup {
		time.AfterFunc(dupDelay, func() { dst.deliver(p) })
	}
	return len(b), nil
}

func (s *Socket) deliver(p packet) {
	select {
	case s.in <- p:
	default:
		s.n.mu.Lock()
		s.n.stats.Full++
		s.n.mu.Unlock()
	}
}

// Close ends the socket: its reads and writes fail net.ErrClosed.
func (s *Socket) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}

// LocalAddr is the socket's name.
func (s *Socket) LocalAddr() net.Addr { return s.addr }

// SetDeadline sets the read deadline (writes never block).
func (s *Socket) SetDeadline(t time.Time) error { return s.SetReadDeadline(t) }

// SetReadDeadline sets the time a ReadFrom waiting for a packet returns
// os.ErrDeadlineExceeded.
func (s *Socket) SetReadDeadline(t time.Time) error {
	s.mu.Lock()
	s.deadline = t
	if s.moved != nil {
		close(s.moved)
		s.moved = nil
	}
	s.mu.Unlock()
	return nil
}

// SetWriteDeadline does nothing: writes never block.
func (s *Socket) SetWriteDeadline(time.Time) error { return nil }
