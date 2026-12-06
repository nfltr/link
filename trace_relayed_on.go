// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Relayed close trace (go test -tags linktrace, LINKTRACE_RELAYED=<dir>):
// a test marks the four sessions of one relayed path (traceRelayed: A the
// writer, J's sessions in (from A) and out (to C), C the far end); each
// step of spec/RelayedClose.tla one of them takes is one JSON line in
// <dir>/relayedclose-<test>-<n>.ndjson (n counts the process's marked
// paths: a test that builds several writes one file each), written under trace_on.go's
// process-wide lock: a frame's send is logged before its write, its
// receipt after its read, so the file's order is causal (all three
// parties run in the test's process). spec/TraceRelayedClose.tla checks
// it (make spec-traces); the peers' bytes are not logged (the check
// finds them). Fields:
//
//	ev   the action; t: a frame received (fin, abort, eack); ret: AClose's
//	     wait or err, w: "0" when A wrote no byte (the check's K = 0), else "1"; r: CloseWriteSync's result (ARet: clean or err);
//	     eof: D1End's clean end ("1") or failure ("0"); held: D0Fail's
//	     abort waits for d1 ("1") or goes now ("0")
type rcKey struct {
	m   *Mux
	sid string
}

var rcSeq int // under rc.mu

var rc struct {
	mu    sync.Mutex
	path  string
	roles map[rcKey]string // A, Jin, Jout, C
	rst   map[rcKey]bool   // A's reset was logged (AReset, AIdle)
	gone  bool             // RelayGone logged: J takes no more steps
	jack  bool             // C's whole close read at Jout: its JAck goes before A's next ARecv
}

// traceRelayed marks a relayed path's sessions for test, when
// LINKTRACE_RELAYED names a directory; traceRelayedOff ends it.
func traceRelayed(test string, a, jin, jout, c *Session) {
	dir := os.Getenv("LINKTRACE_RELAYED")
	if dir == "" {
		return
	}
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rcSeq++
	rc.path = filepath.Join(dir, fmt.Sprintf("relayedclose-%s-%d.ndjson", strings.ReplaceAll(test, "/", "-"), rcSeq))
	rc.roles = map[rcKey]string{{a.m, a.id}: "A", {jin.m, jin.id}: "Jin", {jout.m, jout.id}: "Jout", {c.m, c.id}: "C"}
	rc.rst = map[rcKey]bool{}
	rc.gone, rc.jack = false, false
}

func traceRelayedOff() {
	rc.mu.Lock()
	rc.path, rc.roles = "", nil
	rc.mu.Unlock()
}

// traceRC logs ev when sid on m is the marked session of role, with kv's
// field pairs.
func traceRC(m *Mux, sid, role, ev string, kv ...string) {
	rc.mu.Lock()
	k := rcKey{m, sid}
	path, e := rc.path, ev
	jack := false
	if rc.roles[k] != role || rc.gone && (role == "Jin" || role == "Jout") {
		e = ""
	} else if e == "ARecv" && rc.jack {
		rc.jack, jack = false, true
	} else if e == "AReset" || e == "AIdle" {
		if rc.rst[k] { // AIdle's own Reset, or a second one
			e = ""
		}
		rc.rst[k] = true
	}
	rc.mu.Unlock()
	if jack {
		traceRCWrite(path, "JAck", nil)
	}
	if e == "" {
		return
	}
	traceRCWrite(path, e, kv)
}

// traceRCEnv logs a step of the environment the test takes (Cut, CCut,
// CMute, Exit, RelayGone: the relay's process is gone, so its Muxes'
// ends, which the test makes, are no steps of J's).
func traceRCEnv(ev string) {
	rc.mu.Lock()
	path := rc.path
	if ev == "RelayGone" {
		rc.gone = true
	}
	rc.mu.Unlock()
	if path != "" {
		traceRCWrite(path, ev, nil)
	}
}

func traceRCWrite(path, ev string, kv []string) {
	line := map[string]any{"ev": ev}
	for i := 0; i+1 < len(kv); i += 2 {
		line[kv[i]] = kv[i+1]
	}
	traceWrite(path, line)
}

// traceRCFrame logs a non-data frame a marked session received: an ENDACK
// (A's ARecv, J's JAck) or a CLOSE (fin: a half close; abort: a reset or
// an ABORT; close: a clean whole close, J's JAck of C's CClose, else no
// step of the model). ENDACKs for the other direction's ends (J's in, C)
// are no step of it.
func traceRCFrame(m *Mux, f rxFrame) {
	t := "fin"
	switch {
	case f.EndAck:
		traceRC(m, f.SID, "A", "ARecv", "t", "eack")
		traceRC(m, f.SID, "Jout", "JAck")
		return
	case !f.Close:
		return
	case f.Half:
	case f.Abort != nil || f.Reset:
		t = "abort"
	default:
		t = "close"
		// C closed whole before it took A's end: J takes it (JAck) where
		// it answers A, which it does only once A's end came in, so it is
		// logged before A reads that answer (TestRelayedTraceJAckOfACloseAtJsAnswer)
		rc.mu.Lock()
		if rc.roles[rcKey{m, f.SID}] == "Jout" && !rc.gone {
			rc.jack = true
		}
		rc.mu.Unlock()
	}
	traceRC(m, f.SID, "A", "ARecv", "t", t)
	traceRC(m, f.SID, "Jin", "JRecv", "t", t)
	traceRC(m, f.SID, "C", "CRecv", "t", t)
}

// traceRCClose logs A's half close (AClose): its FIN goes now (wait), or
// the session failed already (err).
func traceRCClose(s *Session) {
	r := "wait"
	if s.err.Load() != nil {
		r = "err"
	}
	w := "1" // A wrote a byte (K = 1), or none (K = 0: scripts/spec.sh rctrace)
	if !s.wrote.Load() {
		w = "0"
	}
	traceRC(s.m, s.id, "A", "AClose", "ret", r, "w", w)
}

// traceRCRet logs what A's wait for its ENDACK returned (ARet).
func traceRCRet(s *Session, err error) {
	r := "clean"
	if err != nil {
		r = "err"
	}
	traceRC(s.m, s.id, "A", "ARet", "r", r)
}
