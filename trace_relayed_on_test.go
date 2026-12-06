// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRelayedTraceFilePerPath: a test that builds several relayed paths
// (TestEndAckEmptyStreamRelayedCloseRaceIsClean's 20 runs) writes one
// trace each: one file holding 20 paths' steps is no path's behaviour.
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
