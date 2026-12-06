// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build !linktrace

package pathswitch

import "testing"

// tracedSize is n: untraced, a test moves its full sizes.
func tracedSize(n int) int { return n }

// traced: the test binary records traces (-tags linktrace).
const traced = false

// traceSmallFrames: traced only.
func traceSmallFrames(t *testing.T, n uint64) {}
