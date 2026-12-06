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

func (p *Proxy) accept() {
	for {
		nc, err := p.ln.Accept()
		if err != nil {
			return
		}
		tc, err := net.Dial("tcp", p.target)
		if err != nil {
			_ = nc.Close()
			continue
		}
		a, b := nc.(*net.TCPConn), tc.(*net.TCPConn)
		p.mu.Lock()
		p.conns = append(p.conns, a, b)
		p.mu.Unlock()
		if f := linkhook.TraceRelay; f != nil {
			f(a, b)
		}
		var ended atomic.Int32 // both directions ended: close both
		go p.pipe(b, a, &ended)
		go p.pipe(a, b, &ended)
	}
}

// pipe relays src to dst. Once holed it parks: it neither reads nor
// closes anything.
func (p *Proxy) pipe(dst, src *net.TCPConn, ended *atomic.Int32) {
	buf := make([]byte, 16<<10)
	read := src.Read
	if d := p.deep.Load(); d > 0 {
		read = p.deepRead(src, int(d))
	}
	var due time.Time // when the bytes relayed so far are due at the rate
	for {
		n, err := read(buf)
		select {
		case <-p.hole:
			<-p.stop
			return
		default:
		}
		if n > 0 {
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
			if _, werr := dst.Write(buf[:n]); werr != nil {
				err = werr
			}
		}
		if err == io.EOF {
			_ = dst.CloseWrite()
		} else if err != nil {
			_ = src.Close()
			_ = dst.Close()
		}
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
