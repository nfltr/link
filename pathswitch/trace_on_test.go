// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package pathswitch

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestTraceEndsAtOnce: a test's end ends its session's trace at both
// ends at one line of the file, so that a frame one end sends after it
// leaves no line at the other either. Ended one end at a time, the
// client's ACK of the server's END went out untraced and the server's
// TakeAck of it was traced: spec-traces rejected TestWaitAckedThenMove's
// a2c (a TakeAck of an ACK never sent).
func TestTraceEndsAtOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE", dir)
	cl, sv := memPair()
	cfg := Config{Window: 64, Detach: 5 * time.Second}
	s := Server(sv, "relay", cfg)
	c := Client(cl, "relay", cfg)
	t.Cleanup(func() { c.Abort(); s.Abort() })
	tracePair(t.Name(), c, s)
	traceEnd(c)
	c.mu.Lock()
	c.trace("Ack", "client", 1, 5, "")
	c.mu.Unlock()
	s.mu.Lock()
	s.trace("TakeAck", "server", 1, 5, "")
	s.mu.Unlock()
	b, err := os.ReadFile(dir + "/" + t.Name() + ".ndjson")
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(b)), "\n"); len(lines) != 1 {
		t.Fatalf("the trace after its end: %q, want only Init", lines[1:])
	}
}
