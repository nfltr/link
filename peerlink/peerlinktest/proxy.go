// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlinktest

import (
	"io"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link/internal/linkhook"
)

// Proxy relays TCP connections to a target and injects the faults a Pair
// needs: an implementation's test points its dialer at Addr and sets
// Pair.BlackHole, Cut and Throttle to the Proxy's methods.
type Proxy struct {
	ln     net.Listener
	target string
	hole   chan struct{} // closed by BlackHole
	stop   chan struct{} // closed by the test's cleanup
	once   sync.Once
	rate   atomic.Int64 // bytes per second each way; 0: unthrottled
	// deep, set before a connection is relayed, buffers up to that many of
	// its bytes each way in front of the throttle, read as fast as the
	// sender writes (0: the kernel's buffers only): the backlog a loaded
	// Linux host's autotuned socket buffers hold (several MiB), made
	// certain. A path that deep holds more than a Link's sessions may have
	// in flight, so they wait on credit, not on the Link's turns.
	deep atomic.Int64
	// until (Stall) and delay (Delay), in nanoseconds: what a pipe read
	// waits for before it is written on.
	until, delay atomic.Int64

	mu    sync.Mutex
	conns []*net.TCPConn
	pipes []*pipeStat // every pipe relayed, for Pipes
}

// PipeStats is one direction of one relayed connection (Proxy.Pipes): what
// a "peer silent" needs to tell a quiet sender (nothing Read lately) from
// a receiver that stopped reading (State "write" since long ago).
type PipeStats struct {
	Conn      int       // the relayed connection's number, from 1 in accept order
	Dir       string    // "dialer>target" (the dialer's bytes) or "target>dialer"
	Read      int64     // bytes read from the source
	Written   int64     // bytes written to the destination; Read-Written are in the pipe
	LastRead  time.Time // the last read with bytes (zero: none)
	LastWrite time.Time // the last write done (zero: none)
	State     string    // read, hold (Delay, Stall, Throttle), write, holed (BlackHole), ended
	Since     time.Time // when it entered State
}

// pipe states, PipeStats.State by index.
const (
	pipeRead int32 = iota
	pipeHold
	pipeWrite
	pipeHoled
	pipeEnded
)

var pipeStates = [...]string{"read", "hold", "write", "holed", "ended"}

// pipeStat is a pipe's counters; times in Unix nanoseconds.
type pipeStat struct {
	conn                int
	dir                 string
	read, written       atomic.Int64
	lastRead, lastWrite atomic.Int64
	state               atomic.Int64 // state<<56 | since (Unix ns >> 8): one load reads both
}

func (s *pipeStat) set(state int32) {
	s.state.Store(int64(state)<<56 | time.Now().UnixNano()>>8)
}

// Pipes returns every pipe's counters, both directions of each relayed
// connection, cut and ended ones too, in accept order. A connection is
// listed from its accept, before the Proxy dials the target, so once the
// target accepted it; one whose dial failed is listed ended. Safe from
// any goroutine, at any time.
func (p *Proxy) Pipes() []PipeStats {
	p.mu.Lock()
	pipes := append([]*pipeStat(nil), p.pipes...)
	p.mu.Unlock()
	t := func(ns int64) time.Time {
		if ns == 0 {
			return time.Time{}
		}
		return time.Unix(0, ns)
	}
	out := make([]PipeStats, len(pipes))
	for i, s := range pipes {
		st := s.state.Load()
		out[i] = PipeStats{Conn: s.conn, Dir: s.dir, Read: s.read.Load(), Written: s.written.Load(),
			LastRead: t(s.lastRead.Load()), LastWrite: t(s.lastWrite.Load()),
			State: pipeStates[st>>56], Since: t(st & (1<<56 - 1) << 8)}
	}
	return out
}

// NewProxy listens on loopback and relays each connection to target; the
// test's cleanup closes it and every relayed connection.
func NewProxy(t testing.TB, target string) *Proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &Proxy{ln: ln, target: target, hole: make(chan struct{}), stop: make(chan struct{})}
	go p.accept()
	t.Cleanup(func() {
		_ = ln.Close()
		close(p.stop)
		p.Cut()
	})
	return p
}

// Addr is where to dial the target through the Proxy.
func (p *Proxy) Addr() string { return p.ln.Addr().String() }

// BlackHole silently partitions every relayed connection, now and later:
// nothing more crosses either way and nothing is closed (no FIN, no RST),
// so writers block once the kernel's buffers fill, as on a path a NAT or a
// firewall dropped.
func (p *Proxy) BlackHole() { p.once.Do(func() { close(p.hole) }) }

// Cut resets every relayed connection, both sides (RST).
func (p *Proxy) Cut() {
	p.mu.Lock()
	conns := p.conns
	p.conns = nil
	p.mu.Unlock()
	for _, c := range conns {
		_ = c.SetLinger(0)
		_ = c.Close()
	}
}

// Throttle relays at most bytesPerSecond each way on every connection: a
// backlog waits in front of the throttle (the endpoints and the Proxy's
// receive buffers), never behind it. Socket buffers keep their size: a
// shrunk receive buffer stalls an established connection on zero-window
// probes on Linux (a seventh of the rate), and a send buffer of one
// segment (16 KiB, macOS loopback's MTU) waits out the receiver's delayed
// ACK on every write (a tenth to a thirtieth of the rate under load).
func (p *Proxy) Throttle(bytesPerSecond int) { p.rate.Store(int64(bytesPerSecond)) }

// Stall holds every relayed byte, either way, for d from now: the pipes
// read nothing more and write nothing held until then, so writers block
// once the buffers fill; then the path carries on, nothing lost.
func (p *Proxy) Stall(d time.Duration) { p.until.Store(time.Now().Add(d).UnixNano()) }

// Delay adds d to every relayed read, either way, until set to 0: a path
// with that much more latency (and, a pipe being one reader, at most
// 16 KiB per d through it).
func (p *Proxy) Delay(d time.Duration) { p.delay.Store(int64(d)) }

// Fin closes the writing half of every relayed connection, both sides
// (FIN): each end reads EOF as if its peer had closed cleanly, and its
// writes still go through until it closes.
func (p *Proxy) Fin() {
	p.mu.Lock()
	conns := p.conns
	p.mu.Unlock()
	for _, c := range conns {
		_ = c.CloseWrite()
	}
}

// dialed, set by a test, runs in the accept loop once the Proxy dialed
// the target, before it relays the connection.
var dialed atomic.Pointer[func()]

func (p *Proxy) accept() {
	for {
		nc, err := p.ln.Accept()
		if err != nil {
			return
		}
		// The pipes are listed before the target is dialed: once the
		// target accepted the connection, Pipes has it (listed after the
		// dial, a test's Pipes right after its target's Accept could
		// come before them: TestProxyPipesListedOnceTargetAccepts).
		p.mu.Lock()
		n := len(p.pipes)/2 + 1
		up, down := &pipeStat{conn: n, dir: "dialer>target"}, &pipeStat{conn: n, dir: "target>dialer"}
		up.set(pipeRead)
		down.set(pipeRead)
		p.pipes = append(p.pipes, up, down)
		p.mu.Unlock()
		tc, err := net.Dial("tcp", p.target)
		if err != nil {
			_ = nc.Close()
			up.set(pipeEnded)
			down.set(pipeEnded)
			continue
		}
		if f := dialed.Load(); f != nil {
			(*f)()
		}
		a, b := nc.(*net.TCPConn), tc.(*net.TCPConn)
		p.mu.Lock()
		p.conns = append(p.conns, a, b)
		p.mu.Unlock()
		if f := linkhook.TraceRelay; f != nil {
			f(a, b)
		}
		var ended atomic.Int32 // both directions ended: close both
		go p.pipe(b, a, &ended, up)
		go p.pipe(a, b, &ended, down)
	}
}

// pipe relays src to dst. Once holed it parks: it neither reads nor
// closes anything.
func (p *Proxy) pipe(dst, src *net.TCPConn, ended *atomic.Int32, st *pipeStat) {
	defer st.set(pipeEnded)
	buf := make([]byte, 16<<10)
	read := src.Read
	if d := p.deep.Load(); d > 0 {
		read = p.deepRead(src, int(d))
	}
	var due time.Time // when the bytes relayed so far are due at the rate
	for {
		n, err := read(buf)
		if n > 0 {
			st.read.Add(int64(n))
			st.lastRead.Store(time.Now().UnixNano())
		}
		select {
		case <-p.hole:
			st.set(pipeHoled)
			<-p.stop
			return
		default:
		}
		if n > 0 {
			st.set(pipeHold)
			if d := p.delay.Load(); d > 0 {
				time.Sleep(time.Duration(d))
			}
			if u := p.until.Load(); u > 0 {
				time.Sleep(time.Until(time.Unix(0, u)))
			}
			if r := p.rate.Load(); r > 0 {
				// Paced by schedule, not by a sleep per read: Linux hands
				// a small read per segment and each sleep overshoots, so
				// per-read sleeps relayed a fraction of the rate. A
				// relay that fell behind catches up, by 50 ms at most.
				now := time.Now()
				if floor := now.Add(-time.Second / 20); due.Before(floor) {
					due = floor
				}
				due = due.Add(time.Duration(n) * time.Second / time.Duration(r))
				time.Sleep(due.Sub(now))
			}
			st.set(pipeWrite)
			k, werr := dst.Write(buf[:n])
			st.written.Add(int64(k))
			st.lastWrite.Store(time.Now().UnixNano())
			if werr != nil {
				err = werr
			}
		}
		if err == io.EOF {
			_ = dst.CloseWrite()
		} else if err != nil {
			_ = src.Close()
			_ = dst.Close()
		}
		st.set(pipeRead)
		if err != nil {
			if ended.Add(1) == 2 {
				_ = src.Close()
				_ = dst.Close()
			}
			return
		}
	}
}

// deepRead reads src into a buffer of n bytes from a goroutine of its
// own (deep) and returns the buffer's reader.
func (p *Proxy) deepRead(src *net.TCPConn, n int) func([]byte) (int, error) {
	type chunk struct {
		b   []byte
		err error
	}
	q := make(chan chunk, max(n/(16<<10), 1))
	go func() {
		for {
			b := make([]byte, 16<<10)
			k, err := src.Read(b)
			select {
			case q <- chunk{b[:k], err}:
			case <-p.stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	var rest []byte
	var rerr error
	return func(b []byte) (int, error) {
		if len(rest) == 0 && rerr == nil {
			select {
			case c := <-q:
				rest, rerr = c.b, c.err
			case <-p.stop:
				return 0, net.ErrClosed
			}
		}
		k := copy(b, rest)
		if rest = rest[k:]; len(rest) > 0 {
			return k, nil
		}
		return k, rerr
	}
}
