// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
)

// TestDrainKeepsAnUnacceptedSession: a draining Node sends DONE once its
// own sessions ended; a session it opened, wrote and closed just before
// is still on its way to the peer. The peer closes the connection on
// DONE only once it has no session left, and a stream whose preamble it
// read but did not yet count, or whose frames had not come, is one: closing then dropped the whole
// session, while the opener's Close and Drain returned nil (link audit
// LOSSAUDIT L2).
func TestDrainKeepsAnUnacceptedSession(t *testing.T) {
	// "arrived": held before the peer counted the stream at all, as if
	// its frames came after the DONE; "preamble": read, not yet counted.
	for _, stage := range []string{"arrived", "preamble"} {
		t.Run(stage, func(t *testing.T) { drainKeeps(t, stage) })
	}
}

// realclock: quic-go (its timers and real UDP; not shown to run in a synctest bubble)
func drainKeeps(t *testing.T, stage string) {
	pc := listenUDP(t)
	b := mustNew(t, quiclink.Config{PacketConn: pc, TLS: serverTLS("b"), Liveness: link.LivenessFast})
	a := mustNew(t, quiclink.Config{Dial: dialer("a", "b", pc.LocalAddr().String()), Liveness: link.LivenessFast})
	got := make(chan []byte, 1)
	go func() {
		_ = b.Serve(func(_ string, _ []byte, s peerlink.Session) {
			p, _ := io.ReadAll(s)
			_ = s.Close()
			got <- p
		})
	}()
	t.Cleanup(func() {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = a.Drain(ctx)
		_ = b.Drain(ctx)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	warm, err := a.Open(ctx, "b", nil) // the connection up, b serving
	if err != nil {
		t.Fatal(err)
	}
	_ = warm.Close()
	<-got

	release := make(chan struct{})
	accepting := make(chan struct{}, 1)
	quiclink.SetAcceptingHook(func(at string) {
		if at != stage {
			return
		}
		select {
		case accepting <- struct{}{}:
		default:
		}
		<-release
	})
	defer quiclink.SetAcceptingHook(nil)
	want := bytes.Repeat([]byte("nfltr-lossaudit "), 1<<10)
	s, err := a.Open(ctx, "b", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write(want); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-accepting: // b read the preamble, has not counted the session
	case <-ctx.Done():
		t.Fatal("b never accepted the stream")
	}
	drained := make(chan error, 1)
	go func() { drained <- a.Drain(ctx) }()
	select {
	case err := <-drained: // the connection closed with the session uncounted
		t.Logf("a's Drain returned (%v) while b still held the session's stream", err)
	case <-time.After(time.Second):
	}
	quiclink.SetAcceptingHook(nil)
	close(release)
	select {
	case p := <-got:
		if !bytes.Equal(p, want) {
			t.Fatalf("b's session read %d of %d bytes; a's Close returned nil", len(p), len(want))
		}
	case <-ctx.Done():
		t.Fatal("b's session never ended")
	}
	if err := <-drained; err != nil {
		t.Fatalf("a's Drain: %v", err)
	}
}
