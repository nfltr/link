// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package pathswitch

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// Tests of single steps of spec/TraceDirectPath.tla: one Conn whose peer
// is the test, writing frames by hand and reading what the Conn wrote,
// in a synctest bubble, so that "nothing more is sent" is a check after
// synctest.Wait (every goroutine blocked), not a timeout.

// capStream fails every Write past the 64th: a Conn that keeps sending
// (an ACK resent forever) ends its stream instead of spinning.
type capStream struct {
	*memStream
	writes int
}

func (s *capStream) Write(b []byte) (int, error) {
	if s.writes++; s.writes > 64 {
		return 0, errKilled
	}
	return s.memStream.Write(b)
}

// rawPeer is the test's end of a Conn's stream.
type rawPeer struct {
	t     *testing.T
	local *capStream // the Conn's end
	peer  *memStream
}

func rawPair(t *testing.T) *rawPeer {
	a, b := memPair()
	return &rawPeer{t: t, local: &capStream{memStream: a}, peer: b}
}

// send writes frames to the Conn.
func (p *rawPeer) send(frames ...[]byte) {
	for _, f := range frames {
		if _, err := p.peer.Write(f); err != nil {
			p.t.Fatalf("raw peer: write: %v", err)
		}
	}
}

// sent takes what the Conn wrote so far (call after synctest.Wait), one
// string per frame: "D:<bytes>", "K<n>", "E<n>", "R<n>", "O<epoch>/<n>", "X".
func (p *rawPeer) sent() []string {
	in := p.peer.r
	in.mu.Lock()
	b := in.buf
	in.buf = nil
	in.mu.Unlock()
	r := bufio.NewReader(bytes.NewReader(b))
	var out []string
	var buf []byte
	for {
		f, err := readFrame(r, &buf)
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			p.t.Fatalf("raw peer: the Conn's frames: %v (%q)", err, b)
		}
		switch f.t {
		case fData:
			out = append(out, "D:"+string(f.data))
		case fOpen:
			out = append(out, fmt.Sprintf("O%d/%d", f.epoch, f.n))
		case fAbort:
			out = append(out, "X")
		default:
			out = append(out, fmt.Sprintf("%c%d", f.t, f.n))
		}
	}
}

func (p *rawPeer) end() { p.local.kill() }

func rawCfg() Config { return Config{Window: 64, Detach: 5 * time.Second} }

func data(s string) []byte { return appendData(nil, []byte(s), len(s)) }

func wantSent(t *testing.T, action string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: the Conn sent %q, want %q", action, got, want)
	}
}

// TraceDirectPath.tla:Abort — a second Abort of a session this end
// already reset sends nothing more: one ABORT; nor does an Abort after
// the peer's ABORT was taken, its answer still being written: the
// session stays the peer's reset, never this end's too, which would send
// its bytes and a second ABORT (mutant abort-reabort).
func TestAbortOnce(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		s := Server(p.local, "relay", rawCfg())
		s.Abort()
		s.Abort()
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Abort", p.sent(), "X")
	})
	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		s := Server(p.local, "relay", rawCfg())
		p.local.w.set(func(p *pipe) { p.held = true })
		p.send(appendCount(nil, fAbort, 0))
		synctest.Wait() // the answer's Write waits
		s.Abort()
		p.local.w.set(func(p *pipe) { p.held = false })
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Abort", p.sent(), "X")
	})
}

// TraceDirectPath.tla:RecvEnd — an END whose count is below the bytes
// taken is a protocol error: the session is reset, Read fails after the
// bytes, never io.EOF (mutant recvend-count-loose).
func TestRecvEndCountBelowRcvd(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		s := Server(p.local, "relay", rawCfg())
		p.send(data("abc"), appendCount(nil, fEnd, 1))
		synctest.Wait()
		b := make([]byte, 8)
		if n, err := s.Read(b); string(b[:n]) != "abc" || err != nil {
			t.Fatalf("TraceDirectPath.tla:Recv: Read %q, %v", b[:n], err)
		}
		if _, err := s.Read(b); !errors.Is(err, ErrProtocol) {
			t.Fatalf("TraceDirectPath.tla:RecvEnd: END(1) after 3 bytes taken; Read: %v, want ErrProtocol", err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:RecvEnd", p.sent(), "X")
	})
}

// TraceDirectPath.tla:SendEnd — a client that moved sends nothing on the
// new stream but its OPEN until the server's RESUME, its END neither
// (mutant sendend-sWait-ignored).
func TestSendEndWaitsForResume(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p1, p2 := rawPair(t), rawPair(t)
		defer p1.end()
		defer p2.end()
		c := Client(p1.local, "relay", rawCfg())
		if _, err := c.Move(p2.local, "direct", token); err != nil {
			t.Fatal(err)
		}
		if err := c.CloseWrite(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:SendEnd before Resume", p2.sent(), "O2/0")
		p2.send(appendCount(nil, fResume, 0))
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:SendEnd", p2.sent(), "E0")
	})
}

// TraceDirectPath.tla:Read — bytes held past half the window hold the
// ACK back until the application reads them; that Read sends it
// (mutant read-no-wake).
func TestReadSendsTheAckDue(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		s := Server(p.local, "relay", rawCfg())
		msg := string(bytes.Repeat([]byte("x"), 40)) // > Window/2
		p.send(data(msg))
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Ack held past Window/2", p.sent())
		b := make([]byte, 64)
		if n, err := s.Read(b); n != 40 || err != nil {
			t.Fatalf("TraceDirectPath.tla:Read: %d, %v", n, err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Read", p.sent(), "K40")
	})
}

// TraceDirectPath.tla:Ack — an ACK goes out once per count: none for
// nothing received, one after the bytes are read, none again while
// nothing more comes (mutant ack-due-nonstrict).
func TestAckOncePerCount(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		s := Server(p.local, "relay", rawCfg())
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Ack of nothing", p.sent())
		p.send(data("abc"))
		synctest.Wait()
		b := make([]byte, 8)
		if n, err := s.Read(b); string(b[:n]) != "abc" || err != nil {
			t.Fatalf("TraceDirectPath.tla:Read: %q, %v", b[:n], err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Ack", p.sent(), "K3")
	})
}

// TraceDirectPath.tla:Ack: a reader that empties the buffer after every
// DATA sends the first ACK at once, then one per ackEvery for all that came
// since, not one per DATA; a quarter window due does not wait, and after a
// pause the next goes at once (mutants ack-per-read, ack-held-forever).
func TestAcksOfAReaderThatKeepsUp(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		cfg := rawCfg()
		cfg.Window = 4000
		s := Server(p.local, "relay", cfg)
		b := make([]byte, 2000)
		take := func(k int) {
			t.Helper()
			p.send(data(string(bytes.Repeat([]byte("x"), k))))
			synctest.Wait()
			if n, err := s.Read(b); n != k || err != nil {
				t.Fatalf("Read: %d, %v, want %d", n, err, k)
			}
			synctest.Wait()
		}
		for range 50 {
			take(10)
		}
		wantSent(t, "the first ACK", p.sent(), "K10")
		time.Sleep(ackEvery)
		synctest.Wait()
		wantSent(t, "the ACK of the rest", p.sent(), "K500")
		take(1000)
		wantSent(t, "a quarter window", p.sent(), "K1500")
		time.Sleep(ackEvery)
		synctest.Wait()
		wantSent(t, "nothing new", p.sent())
		take(10)
		wantSent(t, "after a pause", p.sent(), "K1510")
	})
}

// TraceDirectPath.tla:Ack: an ACK held back by ackEvery is never lost: it
// goes for bytes no Read will take (the reading closed), and before the
// ABORT of an end that resets (mutants ack-held-dropped,
// abort-forgets-held-ack).
func TestHeldAckGoes(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		cfg := rawCfg()
		cfg.Window = 4000
		s := Server(p.local, "relay", cfg)
		b := make([]byte, 8)
		take := func() {
			t.Helper()
			p.send(data("abc"))
			synctest.Wait()
			if n, err := s.Read(b); n != 3 || err != nil {
				t.Fatalf("Read: %d, %v", n, err)
			}
			synctest.Wait()
		}
		take()
		wantSent(t, "the first ACK", p.sent(), "K3")
		if err := s.CloseRead(); err != nil {
			t.Fatal(err)
		}
		p.send(data("abc"))
		synctest.Wait()
		wantSent(t, "held back", p.sent())
		time.Sleep(ackEvery)
		synctest.Wait()
		wantSent(t, "the reading closed", p.sent(), "K6")
	})
	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		cfg := rawCfg()
		cfg.Window = 4000
		s := Server(p.local, "relay", cfg)
		b := make([]byte, 8)
		for range 2 {
			p.send(data("abc"))
			synctest.Wait()
			if n, err := s.Read(b); n != 3 || err != nil {
				t.Fatalf("Read: %d, %v", n, err)
			}
			synctest.Wait()
		}
		wantSent(t, "the first ACK", p.sent(), "K3")
		s.Abort()
		synctest.Wait()
		wantSent(t, "Abort", p.sent(), "K6", "X")
	})
}

// TraceDirectPath.tla:Resume — the server's RESUME says where the client
// sends from on the new stream: bytes sent on the old stream and not
// counted there are sent again (mutant resume-nxt-not-set).
func TestResumeResendsFromItsCount(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p1, p2 := rawPair(t), rawPair(t)
		defer p1.end()
		defer p2.end()
		c := Client(p1.local, "relay", rawCfg())
		if _, err := c.Write([]byte("abcdef")); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Send", p1.sent(), "D:abcdef")
		if _, err := c.Move(p2.local, "direct", token); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Open", p2.sent(), "O2/0")
		p2.send(appendCount(nil, fResume, 2))
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Resume", p2.sent(), "D:cdef")
	})
}

// TraceDirectPath.tla:Recv — the bytes taken count: their ACK carries
// them (mutant recv-count-dropped).
func TestRecvCounts(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		p := rawPair(t)
		defer p.end()
		s := Server(p.local, "relay", rawCfg())
		p.send(data("abc"), data("de"))
		synctest.Wait()
		b := make([]byte, 8)
		if n, err := io.ReadAtLeast(s, b, 5); string(b[:n]) != "abcde" || err != nil {
			t.Fatalf("TraceDirectPath.tla:Recv: Read %q, %v", b[:n], err)
		}
		synctest.Wait()
		wantSent(t, "TraceDirectPath.tla:Recv", p.sent(), "K5")
	})
}
