// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"path/filepath"
	"testing"
)

// TestWaitTraceSkipsAGrowingCredit: a credit whose window grows (a test's
// grows, FeatureGrow) writes no waiters' trace: CreditWaiters.tla's
// window is fixed, a grant past it is CreditGrow.tla's growth
// (TestGrantPastTheHelloWindow's trace was rejected at its Grant).
// serial: sets the environment
func TestWaitTraceSkipsAGrowingCredit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE_WAIT", dir)
	c := NewCredit(MaxChunk, MaxChunk, func(string, int) {})
	c.grows = true
	c.Open("s")
	if fs, _ := filepath.Glob(filepath.Join(dir, "*.ndjson")); len(fs) != 0 {
		t.Fatalf("a growing credit wrote waiters' traces %v", fs)
	}
}
