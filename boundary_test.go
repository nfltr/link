// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/nfltr/link"
)

// TestEndToEndOverAFakeHop runs link on its own, as a program that uses
// nothing but this module and the standard library would: two peers in
// one process, joined through a forwarding hop over in-memory pipes, no
// relay and no other layer. The origin's bytes reach the far end and
// come back, the far end's answer and the open's trace cross the hop,
// the end of the stream is acknowledged by the far end's reader across
// the hop (FeatureEndAck), and a refusal reports where it came from.
func TestEndToEndOverAFakeHop(t *testing.T) {
	t.Parallel()

	o, h1 := bind(link.NoAuth) // origin -> hop
	h2, f := bind(link.NoAuth) // hop -> far end

	chains := make(chan link.Chain, 2)
	far := link.NewMux(f)
	go far.Serve(func(header []byte, s *link.Session) {
		chains <- s.Chain()
		if string(header) != "echo" {
			_ = s.Refuse(link.CodeApp+1, "no such service")
			return
		}
		_ = s.Accept()
		_, _ = io.Copy(s, s)
		_ = s.CloseWriteSync()
	})
	onward := link.NewMux(h2)
	go onward.Serve(nil)
	hop := link.NewMux(h1)
	go hop.Serve(link.Forward(func(ctx context.Context, in *link.Session) (*link.Session, error) {
		return onward.Open(ctx, in.Header())
	}, link.ForwardConfig{}))
	m := link.NewMux(o)
	go m.Serve(nil)
	t.Cleanup(func() { _ = m.Close(); _ = hop.Close(); _ = onward.Close(); _ = far.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := m.Open(ctx, []byte("echo"))
	if err != nil {
		t.Fatal(err)
	}
	payload := make([]byte, 3<<20) // several windows: credit flows across the hop
	_, _ = rand.Read(payload)
	sent := make(chan error, 1)
	go func() {
		if _, err := s.Write(payload); err != nil {
			sent <- err
			return
		}
		sent <- s.CloseWriteSync() // returns once the far end's reader took the end
	}()
	if err := s.Answered(ctx); err != nil {
		t.Fatalf("answer: %v", err)
	}
	if got := s.PathLen(); got != 1 {
		t.Errorf("PathLen %d, want 1 (one hop beyond the peer)", got)
	}
	got, err := io.ReadAll(s)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("echoed %d bytes, want the %d sent, unchanged", len(got), len(payload))
	}
	if err := <-sent; err != nil {
		t.Fatalf("write and acknowledged end: %v", err)
	}
	if c := <-chains; c.Hops != 1 || c.Trace != s.Chain().Trace {
		t.Errorf("far end saw hops %d trace %x, want 1 and the origin's %x", c.Hops, c.Trace, s.Chain().Trace)
	}

	r, err := m.Open(ctx, []byte("ftp"))
	if err != nil {
		t.Fatal(err)
	}
	var a *link.Abort
	if err := r.Answered(ctx); !errors.As(err, &a) || !a.Refused || a.Code != link.CodeApp+1 || a.Hops != 1 {
		t.Fatalf("refusal: %v (%+v), want the far end's code %d one hop beyond the peer", err, a, link.CodeApp+1)
	}
}
