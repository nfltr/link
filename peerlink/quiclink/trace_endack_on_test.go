// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package quiclink_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/peerlinktest"
	"github.com/nfltr/link/peerlink/quiclink"
)

// TestEndAckTraceOneFileThroughAProxy: the two ends of a session write
// one end acknowledgement trace (spec/TraceEndAckLeg.tla) also when a
// proxy between them gives each other addresses (the chain fault tests'
// legs): a file of one end's lines is no behaviour of the leg.
func TestEndAckTraceOneFileThroughAProxy(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE_ENDACK", dir)
	pc := listenUDP(t)
	px := peerlinktest.NewUDPProxy(t, pc.LocalAddr().String())
	b := mustNew(t, quiclink.Config{PacketConn: pc, TLS: serverTLS("b"), Liveness: link.LivenessFast})
	a := mustNew(t, quiclink.Config{Dial: dialer("a", "b", px.Addr(), endAckProtos...), Liveness: link.LivenessFast})
	acc := make(chan peerlink.Session, 1)
	go func() { _ = b.Serve(func(_ string, _ []byte, s peerlink.Session) { acc <- s }) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = a.Drain(ctx)
		_ = b.Drain(ctx)
	})
	s, r := openSent(t, a, acc, "x")
	done := closeSync(s)
	if _, err := io.ReadAll(r); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("CloseWriteSync: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	if err != nil || len(files) != 1 {
		t.Fatalf("trace files %v (%v), want one for the session's two ends", files, err)
	}
	f, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(f), `"by":"o"`) || !strings.Contains(string(f), `"by":"a"`) {
		t.Fatalf("the trace holds one end's lines only:\n%s", f)
	}
}
