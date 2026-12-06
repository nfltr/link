// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package peerlink

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/nfltr/link/internal/linkhook"
)

// Trace mode (go test -tags linktrace, LINKTRACE=<dir>) writes one JSON
// line per step of spec/Join.tla a joint of a plain conn (the client) and
// a link session takes, to <dir>/join-<n>.ndjson, under the step's lock
// and one process-wide lock; spec/TraceJoin.tla checks each file against
// the model (make spec-traces). The client's, the peer's and the
// network's steps are not logged: the check finds them.
//
//	Copy        client bytes written onto the session (one model byte)
//	CloseWrite  the client's FIN: the session's CloseWrite, its Sync next
//	Fin         the peer's FIN read; n: 1 held while the Sync waits, 0 passed on
//	Synced      the Sync answered
//	Finish      both directions ended cleanly: the client closed
//	Lost        the client aborted (the session's error: the connection's end)
//
// A test marks two joints of one relayed path (traceHopHold: the app conn
// of the agent's joint G and of the relay's joint R) when
// LINKTRACE_HOPHOLD names a directory; their CloseWrite, Fin, Synced and
// Lost, Acked (the CloseWriteSync after CloseWrite returned clean: the
// far end's ENDACK) and Closed (the joint closed its app conn whole:
// finish, or the Done branch's close), go to <dir>/hophold-<test>.ndjson as well, with "j"
// the joint, under the same lock; spec/TraceHopHold.tla checks it. A far
// end app of R's (traceHopHold's far: a QUIC session whose app reads its
// end only once its own CloseWriteSync returned, HopHold.tla SeqApp) logs
// AppRead through linkhook.TraceHopRead, before it sends the ENDACK.
const traceOn = true

func init() {
	linkhook.TraceHopHold = traceHopHold
	linkhook.TraceHopRead = traceHopRead
}

type traceState = *joinTrace

type joinTrace struct {
	path   string
	client int    // the index of the plain conn in joint.c
	lost   bool   // Lost written: the client is aborted once (traceMu)
	hop    string // G or R: a marked joint of spec/HopHold.tla
	hpath  string
	jcpath string // LINKTRACE_JOIN: spec/TraceJoinClose.tla's file (traceMu)
	jcA    bool   // a JoinClose step closed A (D1End close, D0Fail now 1; traceMu)
}

// A joint's side closed whole (LINKTRACE_JOIN=<dir>): the steps of
// spec/JoinClose.tla a joint of a plain conn (A, the client) and a link
// session (B) takes go to <dir>/joinclose-peer-<n>.ndjson, as link's join's do
// (trace_join_on.go): D1Copy (a write of B's bytes onto A, ok 1 or 0),
// D1End (B's bytes ended cleanly: kind fin, A's half close, or close, B's
// peer closed it whole) and D0Fail (a write onto B failed, its peer closed
// it whole: now 1, A closed now, or 0, left to direction 1).
var jcSeq atomic.Int64

// traceJC writes one JoinClose step of j's.
// A write onto A that failed before any step closed A (A's own failure:
// its connection cut, a drain's deadline) is no step of the model, which
// has no failure: the trace ends there.
func traceJC(j *joint, ev string, k string, v any) {
	if j.tr == nil {
		return
	}
	traceMu.Lock()
	defer traceMu.Unlock()
	t := j.tr
	if t.jcpath == "" {
		return
	}
	switch {
	case ev == "D1Copy" && v == 0 && !t.jcA:
		t.jcpath = ""
		return
	case ev == "D1End" && v == "close", ev == "D0Fail" && v == 1:
		t.jcA = true
	}
	traceLine(t.jcpath, map[string]any{"ev": ev, k: v})
}

// traceWholeClose: a write onto the session failed because its peer
// closed it whole (cleanClose), which Join.tla leaves to JoinClose.tla
// (LINKTRACE_JOIN): j's Join trace ends here.
func traceWholeClose(j *joint) {
	if j.tr == nil {
		return
	}
	traceMu.Lock()
	j.tr.path = ""
	traceMu.Unlock()
}

// traceToClient reports whether direction i writes onto j's client.
func traceToClient(j *joint, i int) bool {
	return j.tr != nil && 1-i == j.tr.client // traceJC looks at jcpath
}

var (
	traceMu    sync.Mutex
	traceFiles = map[string]*os.File{}
	traceN     atomic.Int64
	hopRoles   = map[net.Conn]string{} // traceMu
	hopFar     = map[net.Conn]string{} // traceMu: far end apps, by joint
	hopPath    string
)

// traceHopHold marks the joints whose app conn is g (G) and r (R) for
// test, and far as R's far end apps, when LINKTRACE_HOPHOLD names a
// directory; the func it returns ends it.
func traceHopHold(test string, g, r net.Conn, far ...net.Conn) func() {
	dir := os.Getenv("LINKTRACE_HOPHOLD")
	if dir == "" {
		return func() {}
	}
	traceMu.Lock()
	defer traceMu.Unlock()
	hopRoles = map[net.Conn]string{g: "G", r: "R"}
	hopFar = map[net.Conn]string{}
	for _, c := range far {
		hopFar[c] = "R"
	}
	hopPath = filepath.Join(dir, "hophold-"+strings.ReplaceAll(test, "/", "-")+".ndjson")
	return func() {
		traceMu.Lock()
		hopRoles, hopFar, hopPath = map[net.Conn]string{}, map[net.Conn]string{}, ""
		traceMu.Unlock()
	}
}

// traceHopRead writes AppRead (spec/TraceHopHold.tla) when c is a marked
// joint's far end app: it read the end and sends the ENDACK next.
func traceHopRead(c net.Conn) {
	traceMu.Lock()
	defer traceMu.Unlock()
	if j := hopFar[c]; j != "" && hopPath != "" {
		traceLine(hopPath, map[string]any{"ev": "AppRead", "n": 0, "j": j})
	}
}

// traceStart starts j's trace when LINKTRACE names a directory and j joins
// exactly one link session to a plain conn.
func traceStart(j *joint) {
	dir := os.Getenv("LINKTRACE")
	a, b := linkOf(j.c[0]) != nil, linkOf(j.c[1]) != nil
	if a == b {
		return
	}
	client := 0
	if a {
		client = 1
	}
	t := &joinTrace{client: client}
	if dir != "" {
		t.path = filepath.Join(dir, fmt.Sprintf("join-%d.ndjson", traceN.Add(1)))
	}
	if jc := os.Getenv("LINKTRACE_JOIN"); jc != "" {
		t.jcpath = filepath.Join(jc, fmt.Sprintf("joinclose-peer-%d.ndjson", jcSeq.Add(1)))
	}
	traceMu.Lock()
	t.hop, t.hpath = hopRoles[j.c[client]], hopPath
	traceMu.Unlock()
	if t.path != "" || t.hop != "" || t.jcpath != "" {
		j.tr = t
	}
}

// traceJoin writes one step of j's.
func traceJoin(j *joint, ev string, n int) {
	t := j.tr
	if t == nil {
		return
	}
	traceMu.Lock()
	defer traceMu.Unlock()
	if ev == "Lost" {
		if t.lost {
			return
		}
		t.lost = true
	}
	if t.path != "" && ev != "Acked" && ev != "Closed" { // Acked and Closed are HopHold's only
		traceLine(t.path, map[string]any{"ev": ev, "n": n})
	}
	switch ev {
	case "CloseWrite", "Fin", "Synced", "Acked", "Closed", "Lost":
		if t.hop != "" && t.hpath != "" {
			traceLine(t.hpath, map[string]any{"ev": ev, "n": n, "j": t.hop})
		}
	}
}

// traceCopy logs a write's Copy before the write is issued, so no step of
// another goroutine's (the client's Lost: watch, the other direction's
// abort) lands between the bytes reaching the session and their Copy
// line. A Copy logged after the write returned could follow a Lost taken
// meanwhile, an order Join.tla forbids (Copy needs d0 = "run"). False, and
// nothing logged, once Lost was: wrote logs the Copy of any bytes the
// write still took, after the Lost, and the trace is rejected.
func traceCopy(j *joint) bool {
	t := j.tr
	traceMu.Lock()
	defer traceMu.Unlock()
	if t.lost {
		return false
	}
	if t.path != "" {
		traceLine(t.path, map[string]any{"ev": "Copy", "n": 0})
	}
	return true
}

// traceLine appends line to path's file (traceMu held).
func traceLine(path string, line map[string]any) {
	b, err := json.Marshal(line)
	if err != nil {
		panic(err)
	}
	f := traceFiles[path]
	if f == nil {
		if f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err != nil { // #nosec G304 -- the tester's LINKTRACE
			panic(err)
		}
		traceFiles[path] = f
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		panic(err)
	}
}

// traceClient reports whether c is j's client (the plain conn).
func traceClient(j *joint, c net.Conn) bool { return j.tr != nil && j.c[j.tr.client] == c }
