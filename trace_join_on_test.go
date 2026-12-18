// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
)

// TestJoinTraceEndsAtAFailureOutsideTheModel: a write onto A that fails
// because A's peer reset it (or its connection was cut: the chain fault
// tests) is no step of JoinClose.tla, whose only failure is B's whole
// close: the joint logs nothing from there (a D1Copy ok 0 with A never
// closed by the joint was rejected).
// serial: sets the environment
func TestJoinTraceEndsAtAFailureOutsideTheModel(t *testing.T) {
	dir, err := os.MkdirTemp("", "jctrace")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("LINKTRACE_JOIN", dir)
	synctest.Test(t, func(t *testing.T) {
		cfg := Config{Window: testWindow, Auth: testToken}
		x, in, _, _ := pipePair(t, cfg, cfg, nil)
		out, y, _, _ := pipePair(t, cfg, cfg, nil)
		_ = x.Reset()
		within(t, in.Done(), "A's peer's reset never arrived")
		ret := make(chan error, 1)
		go func() { ret <- join(in, out) }()
		if _, err := y.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		_ = y.Close()
		within(t, ret, "join never returned")
	})
	fs, _ := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	for _, f := range fs {
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), `"ok":0`) {
			t.Fatalf("%s logs a failed write onto A that the joint did not close:\n%s", f, b)
		}
	}
}
