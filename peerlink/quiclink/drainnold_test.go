// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink

import (
	"bufio"
	"bytes"
	"testing"

	"github.com/nfltr/quic-go/quicvarint"
)

// oldControl is the control stream's parser of a quiclink before 'N'
// (v0.10.8, endack.go control at 806234b) on an ALPNEndAck connection:
// the bytes it acts on, in order. Every other byte it skips.
func oldControl(p []byte) []byte {
	r := bufio.NewReader(bytes.NewReader(p))
	var acts []byte
	for {
		b, err := r.ReadByte()
		if err != nil {
			return acts
		}
		switch b {
		case 'G', 'D':
			acts = append(acts, b)
		case ctlReceipt, ctlEndAck, ctlAbort:
			if _, err := quicvarint.Read(r); err != nil {
				return acts
			}
			acts = append(acts, b)
		}
	}
}

// TestDrainCountIsInvisibleToAnOldPeer: a peer that predates 'N' reads a
// drainer's 'N', its count and 'D' as just the 'D'. With the count as a
// varint, a byte of it read as 'A', 'E' or 'R' took the following bytes
// as a stream id: the 'D' was swallowed (the drainer's Drain hung until
// its ctx ended) or a session of the old peer's got a stray answer.
func TestDrainCountIsInvisibleToAnOldPeer(t *testing.T) {
	t.Parallel()

	counts := []uint64{1 << 20, 1<<32 + 65, 1<<62 - 1}
	for n := uint64(0); n < 1<<16; n++ {
		counts = append(counts, n)
	}
	for _, n := range counts {
		p := append(appendOpened([]byte{ctlOpened}, n), 'D')
		if acts := oldControl(p); string(acts) != "D" {
			t.Fatalf("count %d (% x): an old peer acts on %q, want just the DONE", n, p, acts)
		}
		r := bufio.NewReader(bytes.NewReader(p[1:]))
		k, err := readOpened(r)
		if err != nil || k != n {
			t.Fatalf("count %d (% x): read back %d, %v", n, p, k, err)
		}
		if b, err := r.ReadByte(); err != nil || b != 'D' {
			t.Fatalf("count %d: after it %q, %v; want the DONE", n, b, err)
		}
	}
}
