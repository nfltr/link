// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"testing"

	"github.com/nfltr/link/internal/chainbound"
)

// TestChainBoundDefaults pins the stalled-reader bound README.md states
// ("Chaining"): over three links at the default windows a never-read session
// holds at most 7.5 MiB (chainbound.InFlight), and a hop's batch is the
// write batch.
func TestChainBoundDefaults(t *testing.T) {
	t.Parallel()

	if chainbound.Batch != writeBuf {
		t.Fatalf("chainbound.Batch %d, the write batch is %d", chainbound.Batch, writeBuf)
	}
	if got, want := chainbound.InFlight(3, DefaultWindow, DefaultWindowMax), int64(7*DefaultWindow+2*writeBuf); got != want || got != 7864320 {
		t.Fatalf("three links at the defaults: %d bytes, README.md states %d (7.5 MiB)", got, want)
	}
}
