// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package soak

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/pprof"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/peerlinktest"
)

// A "peer silent" outside every fault window (an unexpected
// link.ErrDeadPeer) is explained from the run's artifacts: the first one
// of a run writes <SOAKOUT without .json>-silent.txt (stats.Diagnostics
// names it) with every goroutine's stack, each open session's bytes and
// last read and write, and the TCP proxy's pipes: per direction the bytes
// read and written, the last of each and what the pipe is doing since
// when (peerlinktest.PipeStats). A sender gone quiet shows as a pipe whose
// last read is old; a receiver that stopped reading as a pipe writing
// since then; a receive loop stuck elsewhere in its stack.

// tracker keeps a pair's open sessions and its proxy's pipes.
type tracker struct {
	mu    sync.Mutex
	live  map[*sessionRec]struct{}
	ended []*sessionRec                   // the last sessions that ended in an error, newest last
	pipes func() []peerlinktest.PipeStats // nil: no TCP proxy (QUIC)
}

// sessionRec is one open session: times from time.Now (monotonic).
type sessionRec struct {
	kind                string
	size                int
	opened, closed      time.Time
	err                 error // why it ended (ended)
	read, written       atomic.Int64
	lastRead, lastWrite atomic.Pointer[time.Time]
}

func (k *tracker) open(kind string, size int) *sessionRec {
	r := &sessionRec{kind: kind, size: size, opened: time.Now()}
	k.mu.Lock()
	if k.live == nil {
		k.live = map[*sessionRec]struct{}{}
	}
	k.live[r] = struct{}{}
	k.mu.Unlock()
	return r
}

// done: r ended, in err when not nil (kept among ended, the last 32).
func (k *tracker) done(r *sessionRec, err error) {
	k.mu.Lock()
	delete(k.live, r)
	if err != nil {
		r.closed, r.err = time.Now(), err
		k.ended = append(k.ended, r)
		if len(k.ended) > 32 {
			k.ended = k.ended[1:]
		}
	}
	k.mu.Unlock()
}

func (r *sessionRec) wrote(n int) {
	r.written.Add(int64(n))
	now := time.Now()
	r.lastWrite.Store(&now)
}

// recReader counts what a session's reads return.
type recReader struct {
	r   interface{ Read([]byte) (int, error) }
	rec *sessionRec
}

func (c recReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	if n > 0 {
		c.rec.read.Add(int64(n))
		now := time.Now()
		c.rec.lastRead.Store(&now)
	}
	return n, err
}

// diagWritten: a run writes its first unexpected ErrDeadPeer's diagnostics only.
var diagWritten atomic.Bool

// diagnose writes the diagnostics of err, an unexpected error of config
// name in epoch e (started at start, d long), when it is the run's first
// ErrDeadPeer.
func diagnose(k *tracker, name string, e int, start time.Time, d time.Duration, err error, st *stats) {
	if !errors.Is(err, link.ErrDeadPeer) || !diagWritten.CompareAndSwap(false, true) {
		return
	}
	now := time.Now()
	var b bytes.Buffer
	fmt.Fprintf(&b, "soak diagnostics: %s, epoch %d at %.3f of it (%s), %s\nerror: %v\n\n",
		name, e, float64(now.Sub(start))/float64(d), now.Sub(start).Round(time.Millisecond), now.Format(time.RFC3339Nano), err)
	ago := func(t *time.Time) string {
		if t == nil {
			return "never"
		}
		return now.Sub(*t).Round(time.Millisecond).String() + " ago"
	}
	k.mu.Lock()
	recs := make([]*sessionRec, 0, len(k.live))
	for r := range k.live {
		recs = append(recs, r)
	}
	ended := append([]*sessionRec(nil), k.ended...)
	k.mu.Unlock()
	sort.Slice(recs, func(i, j int) bool { return recs[i].opened.Before(recs[j].opened) })
	row := func(r *sessionRec) {
		fmt.Fprintf(&b, "  %s %d %s %d %s %d %s", r.kind, r.size, ago(&r.opened), r.written.Load(), ago(r.lastWrite.Load()),
			r.read.Load(), ago(r.lastRead.Load()))
		if r.err != nil {
			fmt.Fprintf(&b, " ended %s: %v", ago(&r.closed), r.err)
		}
		b.WriteByte('\n')
	}
	fmt.Fprintf(&b, "sessions open (%d): kind size opened written last-write read last-read\n", len(recs))
	for _, r := range recs {
		row(r)
	}
	fmt.Fprintf(&b, "sessions ended in an error, the last %d, oldest first: the same, then when and why\n", len(ended))
	for _, r := range ended {
		row(r)
	}
	if k.pipes != nil {
		fmt.Fprintf(&b, "\nproxy pipes: conn direction read written held last-read last-write state since\n")
		for _, p := range k.pipes() {
			fmt.Fprintf(&b, "  %d %s %d %d %d %s %s %s %s\n", p.Conn, p.Dir, p.Read, p.Written, p.Read-p.Written,
				agoZero(now, p.LastRead), agoZero(now, p.LastWrite), p.State, agoZero(now, p.Since))
		}
	}
	b.WriteString("\ngoroutines:\n")
	_ = pprof.Lookup("goroutine").WriteTo(&b, 2)
	out := os.Getenv("SOAKOUT")
	if out == "" {
		out = filepath.Join("out", "soak.json")
	}
	path := strings.TrimSuffix(out, ".json") + "-silent.txt"
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	if werr := os.WriteFile(path, b.Bytes(), 0o600); werr != nil {
		path = "not written: " + werr.Error()
	}
	fmt.Fprintf(os.Stderr, "soak-diag: %s %s epoch %d: %s\n", name, err, e, path)
	st.mu.Lock()
	st.Diagnostics = path
	st.mu.Unlock()
}

func agoZero(now, t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	return now.Sub(t).Round(time.Millisecond).String() + " ago"
}

// TestDiagnoseSilent: a black-holed link pair outside any fault window
// fails an echo with ErrDeadPeer, and the run's diagnostics name the
// session, both pipes of the proxy (no bytes since the hole) and the
// goroutines; a second ErrDeadPeer writes nothing more.
// serial: sets the environment
func TestDiagnoseSilent(t *testing.T) {
	out := filepath.Join(t.TempDir(), "soak.json")
	t.Setenv("SOAKOUT", out)
	diagWritten.Store(false)
	t.Cleanup(func() { diagWritten.Store(false) })
	p := linkPair(t, false)
	go func() { _ = p.b.Serve(func(_ string, h []byte, s peerlink.Session) { accept(&probeQueue{}, h, s) }) }()
	st := &stats{}
	if err := echo(p, 1<<10, st); err != nil {
		t.Fatal(err)
	}
	p.blackHole()
	start := time.Now()
	err := echo(p, 4<<20, st)
	if !errors.Is(err, link.ErrDeadPeer) {
		t.Fatalf("echo across a black hole: %v, want ErrDeadPeer", err)
	}
	diagnose(p.track, "link-forward", 7, start, time.Minute, err, st)
	if st.Diagnostics != strings.TrimSuffix(out, ".json")+"-silent.txt" {
		t.Fatalf("diagnostics %q", st.Diagnostics)
	}
	b, rerr := os.ReadFile(st.Diagnostics)
	if rerr != nil {
		t.Fatal(rerr)
	}
	txt := string(b)
	for _, want := range []string{"link-forward, epoch 7", "peer silent", "sessions open (0)", "ended in an error, the last 1", "  echo 4194304 ",
		" dialer>target ", " target>dialer ", " holed ", "goroutine ", "soak.TestDiagnoseSilent"} {
		if !strings.Contains(txt, want) {
			t.Errorf("diagnostics lack %q:\n%.3000s", want, txt)
		}
	}
	st.Diagnostics = ""
	diagnose(p.track, "link-forward", 8, start, time.Minute, err, st)
	if st.Diagnostics != "" {
		t.Errorf("a second ErrDeadPeer wrote %q", st.Diagnostics)
	}
}
