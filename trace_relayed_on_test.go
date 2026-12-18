// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRelayedTraceFilePerPath: a test that builds several relayed paths
// (TestEndAckEmptyStreamRelayedCloseRaceIsClean's 20 runs) writes one
// trace each: one file holding 20 paths' steps is no path's behaviour.
// serial: sets the environment
func TestRelayedTraceFilePerPath(t *testing.T) {
	dir, err := os.MkdirTemp("", "rctrace")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("LINKTRACE_RELAYED", dir)
	for range 2 {
		a, jin, jout, c := &Session{id: "a"}, &Session{id: "i"}, &Session{id: "o"}, &Session{id: "c"}
		traceRelayed(t.Name(), a, jin, jout, c)
		traceRCEnv("CMute")
		traceRelayedOff()
	}
	if fs, _ := filepath.Glob(filepath.Join(dir, "*.ndjson")); len(fs) != 2 {
		t.Fatalf("two relayed paths wrote %d trace files %v, want 2", len(fs), fs)
	}
}

// TestRelayedTraceJAckOfACloseAtJsAnswer: J takes C's whole close
// (JAck) where it answers A, not where its Mux read the CLOSE: the joint
// answers A only once A's end came in (after JRecv fin: the 'E' of an
// empty stream, the reset of one that carried bytes), and a JAck logged at
// the read, before JRecv fin, is a JAck answering "close", which A never
// read (TestEndAckFarEndClosedFirstFails,
// TestEndAckEmptyStreamRelayedCloseRaceIsClean).
// serial: sets the environment
func TestRelayedTraceJAckOfACloseAtJsAnswer(t *testing.T) {
	dir, err := os.MkdirTemp("", "rctrace")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("LINKTRACE_RELAYED", dir)
	a, jin, jout, c := &Session{id: "a"}, &Session{id: "i"}, &Session{id: "o"}, &Session{id: "c"}
	traceRelayed(t.Name(), a, jin, jout, c)
	traceRCFrame(nil, rxFrame{SID: "o", Close: true})             // C's whole close, read by J
	traceRCFrame(nil, rxFrame{SID: "i", Close: true, Half: true}) // A's FIN
	traceRCFrame(nil, rxFrame{SID: "a", EndAck: true})            // J's answer
	traceRelayedOff()
	fs, _ := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if len(fs) != 1 {
		t.Fatalf("trace files %v", fs)
	}
	b, err := os.ReadFile(fs[0])
	if err != nil {
		t.Fatal(err)
	}
	var evs []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		evs = append(evs, l[strings.Index(l, `"ev":"`)+6:][:strings.Index(l[strings.Index(l, `"ev":"`)+6:], `"`)])
	}
	if got := strings.Join(evs, " "); got != "JRecv JAck ARecv" {
		t.Fatalf("events %q, want \"JRecv JAck ARecv\"", got)
	}
}
