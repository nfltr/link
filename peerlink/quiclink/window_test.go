// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nfltr/link/peerlink"
	"github.com/nfltr/link/peerlink/quiclink"
	"github.com/nfltr/quic-go"
)

// TestMaxWindowAutoTunes: a session's stream window starts at Window and
// may grow to MaxWindow (quic-go's auto-tuning; 0: Window, fixed), the
// connection's stays 16 Windows (one session on a 260 ms
// path needs more than its first 16 MiB, a connection's memory bound does
// not move).
func TestMaxWindowAutoTunes(t *testing.T) {
	t.Parallel()

	dial := func(context.Context, string, *quic.Config) (*quic.Conn, error) { return nil, nil }
	const mib = 1 << 20
	for _, tc := range []struct {
		cfg              quiclink.Config
		initial, max, cn uint64
	}{
		{quiclink.Config{Dial: dial}, mib, mib, 16 * mib},
		{quiclink.Config{Dial: dial, Window: 16 * mib}, 16 * mib, 16 * mib, 256 * mib},
		{quiclink.Config{Dial: dial, Window: 16 * mib, MaxWindow: 64 * mib}, 16 * mib, 64 * mib, 256 * mib},
		{quiclink.Config{Dial: dial, MaxWindow: 4 * mib}, mib, 4 * mib, 16 * mib},
	} {
		qc := mustNew(t, tc.cfg).QUICConfig()
		if qc.InitialStreamReceiveWindow != tc.initial || qc.MaxStreamReceiveWindow != tc.max ||
			qc.InitialConnectionReceiveWindow != tc.cn || qc.MaxConnectionReceiveWindow != tc.cn {
			t.Errorf("Window %d MaxWindow %d: stream %d up to %d, connection %d up to %d; want %d up to %d, %d", tc.cfg.Window, tc.cfg.MaxWindow,
				qc.InitialStreamReceiveWindow, qc.MaxStreamReceiveWindow, qc.InitialConnectionReceiveWindow, qc.MaxConnectionReceiveWindow, tc.initial, tc.max, tc.cn)
		}
	}
	// ConnWindow: the connection's window starts at Window and grows to
	// MaxWindow, each growth asked of the hook.
	asked := 0
	qc := mustNew(t, quiclink.Config{Dial: dial, Window: mib / 2, MaxWindow: 8 * mib, ConnWindow: func(*quic.Conn, uint64) bool { asked++; return false }}).QUICConfig()
	if qc.InitialConnectionReceiveWindow != mib/2 || qc.MaxConnectionReceiveWindow != 8*mib || qc.AllowConnectionWindowIncrease == nil {
		t.Errorf("ConnWindow: connection %d up to %d (hook set %v); want %d up to %d, the hook set", qc.InitialConnectionReceiveWindow, qc.MaxConnectionReceiveWindow, qc.AllowConnectionWindowIncrease != nil, mib/2, 8*mib)
	} else if qc.AllowConnectionWindowIncrease(nil, 1); asked != 1 {
		t.Errorf("ConnWindow: quic-go's hook did not ask ConnWindow")
	}
	for _, cfg := range []quiclink.Config{{Dial: dial, Window: 16 * mib, MaxWindow: 8 * mib}, {Dial: dial, MaxWindow: -1}} {
		if _, err := quiclink.New(cfg); err == nil || !strings.Contains(err.Error(), "Config.MaxWindow") {
			t.Errorf("Window %d MaxWindow %d: New %v, want an error naming Config.MaxWindow", cfg.Window, cfg.MaxWindow, err)
		}
	}
}

// TestMaxWindowOnALongPath: 4 MiB in order over a 10 ms path with a
// window of 128 KiB (MinWindow) that may grow to 1 MiB (quic-go's auto-tuning, the
// reader keeping up). make spec-traces runs it with -tags linktrace: both
// ends' window steps (trace_autowin_on.go), checked by
// spec/TraceAutoWindow.tla. It runs in a synctest bubble over an
// in-memory network (memNet), so the transfer's time is the path's: it
// ends within 200 ms, which a window that does not grow misses.
func TestMaxWindowOnALongPath(t *testing.T) {
	t.Parallel()
	wall := simWall()
	synctest.Test(t, func(t *testing.T) {
		nw := &memNet{inbox: map[string]chan memPacket{}, delay: 5 * time.Millisecond}
		cfg := quiclink.Config{Window: 128 << 10, MaxWindow: 1 << 20}
		a, b, end := memPair(t, nw.listen("a"), nw.listen("b"), wall, cfg, cfg)
		defer end()
		start := time.Now()
		if err := moveInOrder(a, b, 4<<20, "window"); err != nil {
			t.Fatal(err)
		}
		// 118 ms; a window fixed at 128 KiB takes 368 ms.
		if d := time.Since(start); d > 200*time.Millisecond {
			t.Fatalf("4 MiB in %v of the path's time, want at most 200 ms: the window did not grow to MaxWindow", d)
		}
	})
}

// moveInOrder has b open a session toward a (meta) and send size bytes,
// byte i being byte(i), then end its writes; a checks it reads them all,
// in order. It fails after 30 s of the bubble's time.
func moveInOrder(a, b *quiclink.Node, size int, meta string) error {
	done := make(chan error, 1)
	go func() {
		_ = a.Serve(func(_ string, _ []byte, s peerlink.Session) {
			defer s.Close()
			buf := make([]byte, 32<<10)
			var n int
			for {
				k, err := s.Read(buf)
				for i := range k {
					if buf[i] != byte(n+i) {
						done <- fmt.Errorf("byte %d out of order", n+i)
						return
					}
				}
				n += k
				if err != nil {
					if n != size {
						err = fmt.Errorf("read %d bytes of %d: %w", n, size, err)
					} else {
						err = nil
					}
					done <- err
					return
				}
			}
		})
	}()
	go func() { _ = b.Serve(func(string, []byte, peerlink.Session) {}) }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := b.Open(ctx, "a", []byte(meta))
	if err != nil {
		return err
	}
	defer s.Close()
	buf := make([]byte, size)
	for i := range buf {
		buf[i] = byte(i)
	}
	if _, err := s.Write(buf); err != nil {
		return err
	}
	if err := s.CloseWrite(); err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("a has not read the %d bytes in 30 s of the path's time", size)
	}
}
