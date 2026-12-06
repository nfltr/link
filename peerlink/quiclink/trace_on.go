// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package quiclink

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"

	"github.com/nfltr/link/internal/linkhook"
	quic "github.com/nfltr/quic-go"
)

// Trace mode (go test -tags linktrace, LINKTRACE_ENDACK=<dir>): both ends
// of a session on an ALPNEndAck connection write one JSON line per step of
// link's spec/EndAckLeg.tla (Kind quic) they take to one file per stream
// (traceConnName: the connection's TLS exporter, the same at both ends
// whatever addresses each sees through a proxy; and the stream id), under one
// process-wide lock, each logged before the control message it sends and
// after the one it read, so the file's order is one the two ends could
// have taken; spec/TraceEndAckLeg.tla checks the direction of the first
// SClose (make spec-traces). by: "o" the opener's line, "a" the
// accepter's.
//
//	SClose  CloseWriteSync: the FIN, then the wait; w: "0" when the session wrote no byte, else "1"
//	SFin    CloseWrite or Close: the FIN, no wait (a side's first FIN only: quic-go sends one)
//	SRecv   t: "eack" ('E'), "abort" ('A') or "close" ('C' 'A') read for the session
//	SRet    r: the wait's result, "clean" or "err"
//	SIdle   the wait gave up at the idle bound
//	Cut     the wait saw the connection end
//	REnd    Read returned io.EOF; ack: "1" when it sent 'E'
//	REndHeld  a joint's AckEnd: its held 'E' (it read the end before)
//	RFail   'A' from a Reset (Abort, Refuse)
//	RClose  'C' 'A' from a clean Close before the end was read
//	RMute   the test's far end that reads nothing (TraceMuteForTest)
const traceOn = true

var (
	traceMu    sync.Mutex
	traceFiles = map[string]*os.File{}
	traceFins  = map[string]bool{} // file and side: its FIN logged
)

// traceConnName names q in trace files: 8 bytes of its TLS exporter
// (RFC 8446 7.5), which both ends derive alike; the two ports when there
// is none.
func traceConnName(q *quic.Conn) string {
	cs := q.ConnectionState().TLS
	if k, err := cs.ExportKeyingMaterial("EXPORTER-quiclink-trace", nil, 8); err == nil {
		return hex.EncodeToString(k)
	}
	a, b := port(q.LocalAddr()), port(q.RemoteAddr()) // a side's local address may be unspecified
	if b < a {
		a, b = b, a
	}
	return fmt.Sprintf("%d-%d", a, b)
}

func traceEA(s *Session, ev string, kv ...string) {
	dir := os.Getenv("LINKTRACE_ENDACK")
	if dir == "" {
		return
	}
	m := map[string]string{"ev": ev, "by": "o"}
	if s.accepter {
		m["by"] = "a"
	}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	line, _ := json.Marshal(m)
	name := fmt.Sprintf("%s-%d", traceConnName(s.c.q), s.stream.StreamID())
	traceMu.Lock()
	defer traceMu.Unlock()
	if ev == "SClose" || ev == "SFin" {
		if traceFins[name+m["by"]] {
			return // CloseWriteSync's CloseWrite, a Close after CloseWrite: no second FIN
		}
		traceFins[name+m["by"]] = true
	}
	f := traceFiles[name]
	if f == nil {
		var err error
		if f, err = os.Create(dir + "/" + name + ".ndjson"); err != nil {
			panic(err)
		}
		traceFiles[name] = f
	}
	_, _ = f.Write(append(line, '\n'))
}

func port(a net.Addr) int {
	if u, ok := a.(*net.UDPAddr); ok {
		return u.Port
	}
	return 0
}

// traceHopRead: s read its end and sends the 'E' next; peerlink's
// two-joint recorder logs it when a test marked s as a joint's far end app
// (linkhook.TraceHopHold, spec/TraceHopHold.tla AppRead).
func traceHopRead(s *Session) {
	if f := linkhook.TraceHopRead; f != nil {
		f(s)
	}
}
