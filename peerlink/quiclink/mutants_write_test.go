// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/nfltr/link/peerlink"
)

// TraceAutoWindow.tla:Read — on a chain connection the opener's Read takes
// the accepter's answer off the stream before the data: it reads the far
// end's bytes, not the answer's.
func TestMutAutoWindowOpenerReadsAnswerFirst(t *testing.T) {
	l := quicPair(t)
	go func() {
		_ = l.b.Serve(func(_ string, _ []byte, s peerlink.Session) {
			_ = s.(peerlink.ChainSession).Accept()
			_, _ = s.Write([]byte("hi"))
			_ = s.CloseWrite()
		})
	}()
	go func() { _ = l.a.Serve(func(_ string, _ []byte, s peerlink.Session) { _ = s.Reset() }) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = l.a.Drain(ctx)
		_ = l.b.Drain(ctx)
	})
	s, err := l.a.Open(context.Background(), "b", []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	_ = s.SetReadDeadline(time.Now().Add(10 * time.Second)) // a bound: fails, never hangs
	b, err := io.ReadAll(s)
	if err != nil || string(b) != "hi" {
		t.Fatalf("TraceAutoWindow.tla:Read: the opener read %q, %v; want \"hi\" (the answer taken off first)", b, err)
	}
}
