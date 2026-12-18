// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package peerlink

import (
	"os"
	"path/filepath"
	"testing"
)

// TestJoinCloseTraceEndsAtAFailureOutsideTheModel: a write onto A (the
// client) that failed before any JoinClose step closed A (a cut
// connection, a drain's deadline: TestJoinSendsDrainDeadlineOn, the chain
// fault tests) is no step of JoinClose.tla, which has no failure; a
// failed write after the joint closed A is its D1Copy ok 0.
// serial: sets the package variable traceFiles
func TestJoinCloseTraceEndsAtAFailureOutsideTheModel(t *testing.T) {
	dir := t.TempDir()
	cut := &joint{tr: &joinTrace{jcpath: filepath.Join(dir, "cut.ndjson")}}
	traceJC(cut, "D1Copy", "ok", 0)
	traceJC(cut, "D1End", "kind", "close")
	if _, err := os.Stat(filepath.Join(dir, "cut.ndjson")); !os.IsNotExist(err) {
		t.Fatalf("a write that failed with A not closed by the joint was logged (%v)", err)
	}
	closed := &joint{tr: &joinTrace{jcpath: filepath.Join(dir, "closed.ndjson")}}
	traceJC(closed, "D0Fail", "now", 1)
	traceJC(closed, "D1Copy", "ok", 0)
	b, err := os.ReadFile(filepath.Join(dir, "closed.ndjson"))
	if err != nil || string(b) != "{\"ev\":\"D0Fail\",\"now\":1}\n{\"ev\":\"D1Copy\",\"ok\":0}\n" {
		t.Fatalf("after the joint closed A: %q, %v", b, err)
	}
}
