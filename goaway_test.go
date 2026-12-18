// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestDrainReasonReachesThePeersOpen: the reason and text a side drains
// with are what the peer's Open fails with (spec/Link.tla
// GoAwayReasonRead), and the drainer's own Open names its own.
func TestDrainReasonReachesThePeersOpen(t *testing.T) {
	c, s := v2pair(t, v2cfg, v2cfg)
	dm, lm := NewMux(c), NewMux(s)
	go func() { _ = dm.Serve(nil) }()
	go func() { _ = lm.Serve(v2echo) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := lm.DrainReason(ctx, GoAwayRevoked, "credential revoked"); err != nil {
		t.Fatal(err)
	}
	var ga *GoAwayError
	_, err := openV2(dm, "y")
	if !errors.Is(err, ErrGoAway) || !errors.As(err, &ga) {
		t.Fatalf("peer's open after GOAWAY: %v", err)
	}
	if *ga != (GoAwayError{Reason: GoAwayRevoked, Text: "credential revoked", Remote: true}) {
		t.Fatalf("peer read %+v", *ga)
	}
	if !strings.Contains(err.Error(), "revoked: credential revoked") || !strings.Contains(err.Error(), "open the session on another connection") {
		t.Fatalf("error text %q", err)
	}
	if _, err := openV2(lm, "z"); !errors.As(err, &ga) || ga.Remote || ga.Reason != GoAwayRevoked {
		t.Fatalf("drainer's own open: %v", err)
	}
}

// TestDrainSendsDrain: a plain Drain's reason is GoAwayDrain, and a later
// DrainReason keeps the first reason (one reason per connection).
func TestDrainSendsDrain(t *testing.T) {
	c, s := v2pair(t, v2cfg, v2cfg)
	dm, lm := NewMux(c), NewMux(s)
	go func() { _ = dm.Serve(nil) }()
	go func() { _ = lm.Serve(v2echo) }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := lm.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	_ = lm.c.goAway(0, GoAwayShutdown, "late")
	var ga *GoAwayError
	if _, err := openV2(dm, "y"); !errors.As(err, &ga) || ga.Reason != GoAwayDrain || ga.Text != "" {
		t.Fatalf("peer's open after Drain: %v", err)
	}
}

// TestGoAwayReasonField: how a GOAWAY's reason field reads (WIRE.md
// section 9): an old peer's (no mark) is unknown with its text, an
// unknown code is unknown, never an error, and text is valid UTF-8.
func TestGoAwayReasonField(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		b    []byte
		want GoAwayError
	}{
		{"old-empty", nil, GoAwayError{}},
		{"old-text", []byte("restart"), GoAwayError{Text: "restart"}},
		{"mark-only", []byte{goAwayMark}, GoAwayError{}},
		{"known", append([]byte{goAwayMark, byte(GoAwayReplaced)}, "again"...), GoAwayError{Reason: GoAwayReplaced, Text: "again"}},
		{"unknown-code", append([]byte{goAwayMark, 200}, "new"...), GoAwayError{Text: "new"}},
		{"bad-utf8", []byte{goAwayMark, byte(GoAwayIdle), 0xC3}, GoAwayError{Reason: GoAwayIdle, Text: "�"}},
	} {
		got := parseGoAwayReason(tc.b)
		tc.want.Remote = true
		if *got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, *got, tc.want)
		}
	}
	if s := GoAwayReason(200).String(); s != "unknown" {
		t.Errorf("code 200 names %q", s)
	}
	if s := GoAwayProtocolError.String(); s != "protocol_error" {
		t.Errorf("GoAwayProtocolError names %q", s)
	}
}

// TestGoAwayTextBound: a long text is cut to MaxGoAwayText at a UTF-8
// boundary, and the whole field stays within MaxReason (what link v0.14
// and older accept: an old peer reads a new GOAWAY as before).
func TestGoAwayTextBound(t *testing.T) {
	t.Parallel()

	b := goAwayBody(0, GoAwayMove, strings.Repeat("é", MaxGoAwayText))
	text := b[6:]
	if len(text) > MaxGoAwayText || len(text) < MaxGoAwayText-1 || !utf8.Valid(text) {
		t.Fatalf("text %d bytes, valid %v", len(text), utf8.Valid(text))
	}
	if len(b)-4 > MaxReason {
		t.Fatalf("reason field %d bytes, past MaxReason", len(b)-4)
	}
}
