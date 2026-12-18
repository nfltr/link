// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package bytequeue

import "testing"

// TraceSessionRead.tla:Pop — a pop takes its slice's bytes off the
// queue's size: a full queue that was popped empty takes a push again.
func TestQueuePopFreesItsBytes(t *testing.T) {
	t.Parallel()

	q := New(2)
	if !q.Push([]byte("ab")) { // full
		t.Fatal("Push under the limit failed")
	}
	if b, ok, _ := q.PopUnless(nil); !ok || string(b) != "ab" {
		t.Fatalf("PopUnless: %q, %v", b, ok)
	}
	q.mu.Lock()
	size := q.size
	q.mu.Unlock()
	if size != 0 {
		t.Fatalf("TraceSessionRead.tla:Pop: the queue holds %d bytes after its only slice was popped; want 0", size)
	}
	if err := q.PushWithin([]byte("c"), 0); err != nil {
		t.Fatalf("TraceSessionRead.tla:Pop: a push on the queue popped empty: %v", err)
	}
}
