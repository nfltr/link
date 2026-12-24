// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2" // nosemgrep: math-random-used -- a seeded schedule a test replays, not a secret
	"net"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link/simnet"
)

// prefixWindow is every session's window on a prefixPath: a reset's
// prefix of up to three windows waits for credit at each hop.
const prefixWindow = MinWindow

// prefixPath is a session from A to C over hops (0: direct), each
// connection a seeded simnet stream whose directions stall at random, so
// the frames of one hop overtake those of the next in every order
// (spec/RelayedClose.tla: each connection one FIFO, nothing else
// ordered). Run inside a synctest bubble.
type prefixPath struct {
	a, c  *Session // A's (the opener's) and C's end
	relay []*Mux   // each hop's Mux toward C
	stop  func()   // ends the driver
	nets  []*simnet.Net
	cs    chan *Session // C's sessions as they open
}

// old names the connections whose dialer announces no featureResetAt
// (a link before counted resets).
func newPrefixPath(t *testing.T, seed uint64, hops int, old ...int) *prefixPath {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, 0x7265736574))
	cfg := Config{Window: prefixWindow, WindowMax: prefixWindow}
	p := &prefixPath{}
	var ends [][2]*Conn
	for i := 0; i <= hops; i++ {
		f := simnet.Faults{}
		if rng.IntN(2) == 0 {
			f = simnet.Faults{Every: 3 + rng.IntN(20), Stall: true}
		}
		n, x, y := simnet.Pair(rand.New(rand.NewPCG(seed, uint64(i))), fmt.Sprintf("%s-%d-hop%d", t.Name(), seed, i), f) // a trace file of its own
		p.nets = append(p.nets, n)
		var cc, sc *Conn
		var wg sync.WaitGroup
		wg.Go(func() {
			var err error
			ccfg := cfg
			ccfg.noResetAt = slices.Contains(old, i)
			if cc, err = Client(context.Background(), x, ccfg); err != nil {
				t.Error(err)
				_ = x.Close() // the listener's read ends
			}
		})
		wg.Go(func() {
			lcfg := cfg
			lcfg.Auth = NoAuth
			var err error
			if sc, _, err = Server(context.Background(), y, lcfg); err != nil {
				t.Error(err)
				_ = y.Close() // the dialer's read of the reply ends
			}
		})
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		for !closed(done) {
			n.Step()
			time.Sleep(time.Millisecond)
		}
		if cc == nil || sc == nil {
			t.FailNow()
		}
		ends = append(ends, [2]*Conn{cc, sc})
	}
	quit := make(chan struct{})
	driven := make(chan struct{})
	go func() { // the network: each connection moves at its own seeded pace
		defer close(driven)
		for !closed(quit) {
			for _, n := range p.nets {
				n.Step()
			}
			time.Sleep(time.Millisecond)
		}
	}()
	cs := make(chan *Session, 1)
	p.cs = cs
	// Node i+1 serves connection i; node 0 is A, node hops+1 is C.
	for i := 0; i <= hops; i++ {
		srv := NewMux(ends[i][1])
		if i == hops {
			go func() { _ = srv.Serve(func(_ []byte, s *Session) { cs <- s }) }()
			continue
		}
		next := NewMux(ends[i+1][0])
		p.relay = append(p.relay, next)
		go func() { _ = next.Serve(nil) }()
		route := func(ctx context.Context, _ *Session) (*Session, error) { return next.Open(ctx, []byte("c")) }
		go func() { _ = srv.Serve(Forward(route, ForwardConfig{})) }()
	}
	am := NewMux(ends[0][0])
	go func() { _ = am.Serve(nil) }()
	var err error
	if p.a, err = am.Open(context.Background(), []byte("c")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.a.Write(nil); err != nil { // the open goes out
		t.Fatal(err)
	}
	p.c = <-cs
	if err := p.c.Accept(); err != nil {
		t.Fatal(err)
	}
	if err := p.a.Answered(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.stop = func() {
		close(quit)
		<-driven
		for _, e := range ends {
			_ = e[0].Close()
			_ = e[1].Close()
		}
	}
	return p
}

// readPrefix reads r to its end, pausing at random: what it read and how
// its reads ended.
func readPrefix(r io.Reader, rng *rand.Rand) ([]byte, error) {
	var got bytes.Buffer
	b := make([]byte, 1+rng.IntN(3*MaxChunk))
	for {
		if rng.IntN(4) == 0 {
			time.Sleep(time.Duration(rng.IntN(20)) * time.Millisecond)
		}
		n, err := r.Read(b)
		got.Write(b[:n])
		if err != nil {
			return got.Bytes(), err
		}
	}
}

// A reset delivers exactly the bytes written before it, then ErrReset,
// never earlier and never a clean end: direct, through one relay and
// through two, either side resetting, with prefixes from one byte to
// three windows (each waiting for credit at every hop) and every
// connection's directions stalling at seeded moments, so a hop's reset
// overtakes the bytes of the hop after it (spec/RelayedClose.tla
// ResetDeliversPrefix, JAhead; mutants reset-overtakes-data,
// relay-drops-prefix). WIRE.md section 5.
func TestResetDeliversPrefix(t *testing.T) {
	t.Parallel()
	for _, hops := range []int{0, 1, 2} {
		t.Run(fmt.Sprintf("hops=%d", hops), func(t *testing.T) {
			t.Parallel()
			simnet.Seeds(t, 64*1000, func(seed uint64, _ int) error { // 64 seeds (LINKSIM_RUN steps each)
				var failure error
				synctest.Test(t, func(t *testing.T) {
					failure = resetPrefixRun(t, seed, hops)
				})
				return failure
			})
		})
	}
}

func resetPrefixRun(t *testing.T, seed uint64, hops int) error {
	rng := rand.New(rand.NewPCG(seed, 0x707265666978))
	p := newPrefixPath(t, seed, hops)
	defer p.stop()
	w, r := p.a, p.c
	if rng.IntN(2) == 0 {
		w, r = p.c, p.a
	}
	sizes := []int{1, 1 + rng.IntN(MaxChunk), prefixWindow + rng.IntN(2*prefixWindow)}
	data := make([]byte, sizes[rng.IntN(len(sizes))])
	for i := range data {
		data[i] = byte(rng.Uint32())
	}
	type res struct {
		got []byte
		err error
	}
	rc := make(chan res, 1)
	go func() {
		got, err := readPrefix(r, rand.New(rand.NewPCG(seed, 1)))
		rc <- res{got, err}
	}()
	if n, err := w.Write(data); err != nil || n != len(data) {
		return fmt.Errorf("write %d: %d, %v", len(data), n, err)
	}
	if err := w.Reset(); err != nil {
		return fmt.Errorf("reset: %v", err)
	}
	var got res
	select {
	case got = <-rc:
	case <-time.After(time.Minute):
		return fmt.Errorf("the reader never ended (%d bytes written, then a reset)", len(data))
	}
	if !bytes.Equal(got.got, data) || !errors.Is(got.err, ErrReset) {
		return fmt.Errorf("read %d of %d bytes (equal %v), then %v: want every byte, then ErrReset",
			len(got.got), len(data), bytes.Equal(got.got, data), got.err)
	}
	return nil
}

// A link without counted resets (before featureResetAt) still connects
// and reads a reset as one, as before them: on a connection where either
// side lacks the feature the frames carry no count, the reader reads a
// prefix of what was written (all of it is not promised), then ErrReset,
// never a clean end or a protocol error, and the connection carries the
// next session. WIRE.md section 6.
func TestResetToALinkWithoutCounts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ hops, old int }{{0, 0}, {1, 0}, {1, 1}} {
		t.Run(fmt.Sprintf("hops=%d/old=%d", c.hops, c.old), func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(8) {
				synctest.Test(t, func(t *testing.T) {
					rng := rand.New(rand.NewPCG(seed, 0x6f6c64))
					p := newPrefixPath(t, seed, c.hops, c.old)
					defer p.stop()
					w, r := p.a, p.c
					if rng.IntN(2) == 0 {
						w, r = p.c, p.a
					}
					data := bytes.Repeat([]byte("old"), 1+rng.IntN(prefixWindow))
					rc := make(chan error, 1)
					var got []byte
					go func() {
						var err error
						got, err = readPrefix(r, rand.New(rand.NewPCG(seed, 1)))
						rc <- err
					}()
					if _, err := w.Write(data); err != nil {
						t.Fatal(err)
					}
					if err := w.Reset(); err != nil {
						t.Fatal(err)
					}
					var err error
					select {
					case err = <-rc:
					case <-time.After(time.Minute):
						t.Fatal("the reader never ended")
					}
					if !bytes.HasPrefix(data, got) || !errors.Is(err, ErrReset) {
						t.Fatalf("seed %d: read %d of %d bytes (a prefix %v), then %v: want a prefix, then ErrReset",
							seed, len(got), len(data), bytes.HasPrefix(data, got), err)
					}
					q := newPrefixPathNext(t, p)
					if _, err := q.Write([]byte("next")); err != nil {
						t.Fatalf("seed %d: the next session: %v", seed, err)
					}
				})
			}
		})
	}
}

// newPrefixPathNext opens a second session over p's connections and
// returns C's end once A's open was answered: the connections outlived
// the first session's reset.
func newPrefixPathNext(t *testing.T, p *prefixPath) *Session {
	t.Helper()
	s, err := p.a.m.Open(context.Background(), []byte("c"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(nil); err != nil {
		t.Fatal(err)
	}
	c := <-p.cs
	if err := c.Accept(); err != nil {
		t.Fatal(err)
	}
	if err := s.Answered(context.Background()); err != nil {
		t.Fatal(err)
	}
	return c
}

// A far end that never reads cannot hold a reset back: A writes more
// than C's window, so the hop still holds bytes for C, and resets. C's
// session fails at once (Done, Err), and the hop's sessions end once C
// read the counted bytes, which it still reads whole, then ErrReset
// (spec/RelayedClose.tla ResetTakesEffect, mutant
// stuck-reader-blocks-reset). Before, the hop's abort waited behind the
// bytes C's window held back, for ever.
func TestResetReachesAStuckReader(t *testing.T) {
	t.Parallel()
	for _, hops := range []int{1, 2} {
		t.Run(fmt.Sprintf("hops=%d", hops), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				p := newPrefixPath(t, 7, hops)
				defer p.stop()
				data := bytes.Repeat([]byte("stuck"), (prefixWindow+prefixWindow/2)/5)
				if _, err := p.a.Write(data); err != nil {
					t.Fatal(err)
				}
				_ = p.a.Reset()
				select {
				case <-p.c.Done():
				case <-time.After(30 * time.Second):
					t.Fatal("C, which never reads, never learned of the reset (its session still runs)")
				}
				if !errors.Is(p.c.Err(), ErrReset) {
					t.Fatalf("C's Err %v: want the reset", p.c.Err())
				}
				if _, err := p.c.Write([]byte("x")); err == nil {
					t.Fatal("C's write after the reset succeeded")
				}
				got, err := io.ReadAll(p.c)
				if !bytes.Equal(got, data) || !errors.Is(err, ErrReset) {
					t.Fatalf("C read %d of %d bytes, then %v: want every byte, then ErrReset", len(got), len(data), err)
				}
				time.Sleep(time.Second)
				for i, m := range p.relay {
					if n := m.Sessions(); n != 0 {
						t.Fatalf("hop %d holds %d sessions after C read the prefix: want none", i, n)
					}
				}
			})
		})
	}
}

// A reset the hop's session read before the hop joined it (Join answers
// a session, then starts its two directions: here A resets before the
// hop joins at all) still goes on at once: A writes more than C's
// window and resets, then the hop joins. C, which never reads, learns of
// the reset and still reads every byte, then ErrReset. Before, a joint
// took only a reset read after its direction started: this one went on
// after the bytes still to copy, which waited for C's window for ever
// (spec/RelayedClose.tla JStart, ResetTakesEffect, mutant
// join-misses-early-reset).
func TestResetBeforeTheJoinReachesAStuckReader(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		wide := Config{Window: 4 * prefixWindow, WindowMax: 4 * prefixWindow, Auth: testToken}
		narrow := Config{Window: prefixWindow, WindowMax: prefixWindow, Auth: testToken}
		inAcc, cAcc := make(chan *Session, 1), make(chan *Session, 1)
		am, _ := pipeMuxes(t, wide, wide, nil, acceptTo(inAcc))
		toC, _ := pipeMuxes(t, narrow, narrow, nil, acceptTo(cAcc))
		a, err := am.Open(context.Background(), []byte("a"))
		if err != nil {
			t.Fatal(err)
		}
		data := bytes.Repeat([]byte("early"), (prefixWindow+prefixWindow/2)/5)
		if _, err := a.Write(data); err != nil { // the hop's window holds them all
			t.Fatal(err)
		}
		in := within(t, inAcc, "the hop never accepted A's session")
		out, err := toC.Open(context.Background(), []byte("c"))
		if err != nil {
			t.Fatal(err)
		}
		_ = a.Reset()
		synctest.Wait() // the hop's session read the reset: no joint yet
		go func() { _ = join(in, out) }()
		c := within(t, cAcc, "C never accepted the hop's session")
		select {
		case <-c.Done():
		case <-time.After(30 * time.Second):
			t.Fatal("C, which never reads, never learned of the reset that came before the join (its session still runs)")
		}
		if !errors.Is(c.Err(), ErrReset) {
			t.Fatalf("C's Err %v: want the reset", c.Err())
		}
		got, err := readAll(t, c, "C's reads never ended")
		if !bytes.Equal(got, data) || !errors.Is(err, ErrReset) {
			t.Fatalf("C read %d of %d bytes, then %v: want every byte, then ErrReset", len(got), len(data), err)
		}
		time.Sleep(time.Second)
		if n := toC.Sessions(); n != 0 {
			t.Fatalf("the hop holds %d sessions after C read the prefix: want none", n)
		}
	})
}

// A far end that never reads and then closes ends the hop's copy: its
// close tells the hop to stop sending the prefix (the hop holds nothing
// for it after).
func TestResetAheadEndsAtTheFarEndsClose(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPrefixPath(t, 9, 1)
		defer p.stop()
		if _, err := p.a.Write(bytes.Repeat([]byte("z"), prefixWindow+prefixWindow/2)); err != nil {
			t.Fatal(err)
		}
		_ = p.a.Reset()
		select {
		case <-p.c.Done():
		case <-time.After(30 * time.Second):
			t.Fatal("C, which never reads, never learned of the reset")
		}
		_ = p.c.Close()
		time.Sleep(time.Second)
		if n := p.relay[0].Sessions(); n != 0 {
			t.Fatalf("the hop holds %d sessions after C closed: want none", n)
		}
	})
}

// A hop that sent a reset ahead of bytes it then cannot pass on (its
// connection toward A died with them) ends the reset's prefix where it
// stopped: C reads the bytes that came, then an error, never a clean end
// and never a wait for ever. Before, every end of the hop's session after
// its reset ahead was a no-op, and C waited for the rest for good (the
// chain drain test hung so: TestChainMiddleHopFaultsIntegrity/drain).
func TestResetAheadCutShortEndsThePrefix(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := newPrefixPath(t, 11, 2)
		defer p.stop()
		data := bytes.Repeat([]byte("cut"), 20*prefixWindow/3)
		go func() { _, _ = p.a.Write(data) }() // more than the path holds: it waits for credit
		time.Sleep(time.Second)
		_ = p.a.Reset()
		select {
		case <-p.c.Done():
		case <-time.After(30 * time.Second):
			t.Fatal("C never learned of the reset")
		}
		time.Sleep(time.Second)
		_ = p.relay[0].Close() // hop 1 to hop 2: the bytes hop 1 still held are gone
		type read struct {
			n   int
			err error
		}
		r := make(chan read, 1)
		go func() {
			got, err := io.ReadAll(p.c)
			if !bytes.Equal(got, data[:len(got)]) {
				err = fmt.Errorf("read other bytes than A wrote (%w)", err)
			}
			r <- read{len(got), err}
		}()
		select {
		case got := <-r:
			if got.err == nil || got.n >= len(data) {
				t.Fatalf("C read %d of %d bytes, then %v: want fewer, then an error", got.n, len(data), got.err)
			}
		case <-time.After(time.Minute):
			t.Fatal("C's reads never ended: the hop's reset counted bytes it never sent, and nothing ended it")
		}
		time.Sleep(time.Second)
		if n := p.relay[1].Sessions(); n != 0 {
			t.Fatalf("hop 2 holds %d sessions after C read to the end: want none", n)
		}
	})
}

// sidFrame is one frame of a session sid: typ, sid, body.
func sidFrame(typ byte, sid string, body ...byte) []byte {
	b := append([]byte{byte(len(sid))}, sid...)
	b = append(b, body...)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(b))), typ), b...) // #nosec G115 -- small
}

// resetFrame is a close code 2 of sid counting count bytes.
func resetFrame(sid string, count uint64) []byte {
	return sidFrame(typeClose, sid, binary.BigEndian.AppendUint64([]byte{closeReset}, count)...)
}

// rawReset opens session "1" on a Mux from a raw peer, then writes
// frames: what the accepted session read, how its reads ended, whether
// its Done was closed after the first of frames (before the rest), and
// how the Mux's Serve ended.
func rawReset(t *testing.T, frames ...[]byte) (got []byte, rerr error, doneEarly bool, serr error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		a, b := net.Pipe()
		raw := newTestConn(a, testWindow, testWindow)
		_ = raw // the raw side writes a's bytes itself
		m := NewMux(newTestConn(b, testWindow, testWindow))
		acc := make(chan *Session, 1)
		served := make(chan error, 1)
		go func() { served <- m.Serve(func(_ []byte, s *Session) { acc <- s }) }()
		open := sidFrame(typeChainOpen, "1", append(make([]byte, 1+16), 'h')...)
		more := make(chan struct{})
		go func() {
			for i, f := range append([][]byte{open}, frames...) {
				if i == 2 {
					<-more
				}
				if _, err := a.Write(f); err != nil {
					return
				}
			}
		}()
		go func() { _, _ = io.Copy(io.Discard, a) }()
		s := <-acc
		synctest.Wait()
		doneEarly = closed(s.Done())
		close(more)
		got, rerr = io.ReadAll(s)
		_ = m.Close()
		serr = <-served
		_ = a.Close()
	})
	return got, rerr, doneEarly, serr
}

// A reset's count (WIRE.md section 5): the receiver reads exactly the
// bytes it counts, then ErrReset, also when the reset came ahead of
// them (a hop's: the session fails at once, its reads take them as they
// come); a count below what arrived, or bytes past it, is a protocol
// error (spec/RelayedClose.tla CountHolds).
func TestResetCount(t *testing.T) {
	t.Parallel()
	data := func(b string) []byte { return sidFrame(typeData, "1", []byte(b)...) }
	t.Run("after", func(t *testing.T) {
		t.Parallel()
		got, err, _, _ := rawReset(t, data("hello"), resetFrame("1", 5))
		if string(got) != "hello" || !errors.Is(err, ErrReset) {
			t.Fatalf("read %q, %v: want hello, then ErrReset", got, err)
		}
	})
	t.Run("ahead", func(t *testing.T) {
		t.Parallel()
		got, err, early, serr := rawReset(t, resetFrame("1", 5), data("hel"), data("lo"))
		if string(got) != "hello" || !errors.Is(err, ErrReset) {
			t.Fatalf("read %q, %v (serve %v): want hello, then ErrReset", got, err, serr)
		}
		if !early {
			t.Fatal("the session ran on after a reset counting bytes still to come: its Done should be closed")
		}
	})
	t.Run("abort ahead", func(t *testing.T) {
		t.Parallel()
		abort := sidFrame(typeAbort, "1", binary.BigEndian.AppendUint64(appendAbort(nil, &Abort{Code: CodeTimeout, Msg: "late"}), 2)...)
		got, err, _, _ := rawReset(t, abort, data("ok"))
		var a *Abort
		if string(got) != "ok" || !errors.As(err, &a) || a.Code != CodeTimeout {
			t.Fatalf("read %q, %v: want ok, then the abort", got, err)
		}
	})
	t.Run("lowered", func(t *testing.T) { // a hop that lost the rest (Session.cutAhead)
		t.Parallel()
		got, err, _, serr := rawReset(t, resetFrame("1", 5), data("hel"), resetFrame("1", 3))
		if string(got) != "hel" || !errors.Is(err, ErrReset) {
			t.Fatalf("read %q, %v (serve %v): want hel, then ErrReset", got, err, serr)
		}
	})
	for name, frames := range map[string][][]byte{
		"count below what arrived":  {data("hello"), resetFrame("1", 3)},
		"bytes past the count":      {resetFrame("1", 3), data("hello")},
		"a second reset raising it": {resetFrame("1", 3), resetFrame("1", 4)},
		"a reset with no count":     {sidFrame(typeClose, "1", closeReset)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, _, serr := rawReset(t, frames...); !errors.Is(serr, ErrFrame) {
				t.Fatalf("Serve ended with %v: want ErrFrame (a protocol error)", serr)
			}
		})
	}
}
