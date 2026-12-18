// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink_test

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink/quiclink"
)

// waitErr is ch's result within d; else it fails naming the action.
// realclock: quic-go (its timers and real UDP; not shown to run in a synctest bubble)
func waitErr(t *testing.T, ch chan error, d time.Duration, action string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(d):
		t.Fatalf("%s: CloseWriteSync still waits after %v", action, d)
		return nil
	}
}

// TestHeldEndIsNotAcknowledgedAtRead (TraceHopHold.tla:AppRead): a joint
// that holds the end (HoldEndAck) reads the FIN without acknowledging
// it; its Close before AckEnd says 'C' 'A', so the writer's
// CloseWriteSync fails with link.ErrReset, never nil.
func TestHeldEndIsNotAcknowledgedAtRead(t *testing.T) {
	a, _, acc := endAckPair(t, 0, nil, endAckProtos...)
	s, r := openSent(t, a, acc, "x")
	r.HoldEndAck()
	done := closeSync(s)
	if b, err := io.ReadAll(r); err != nil || string(b) != "x" {
		t.Fatalf("read %q, %v", b, err)
	}
	_ = r.Close()
	if err := waitErr(t, done, 10*time.Second, "TraceHopHold.tla:AppRead"); !errors.Is(err, link.ErrReset) {
		t.Fatalf("TraceHopHold.tla:AppRead: CloseWriteSync %v, want link.ErrReset: the held end was acknowledged at the read", err)
	}
}

// TestEndAckWrittenByteIsNotEmpty (TraceEndAckLeg.tla:SClose, w = "1"): a
// stream that carried a single byte is not empty: the peer's clean Close
// before reading it fails CloseWriteSync with link.ErrReset (emptyEnd and
// endErr read nil only for a stream with no byte).
func TestEndAckWrittenByteIsNotEmpty(t *testing.T) {
	a, _, acc := endAckPair(t, 0, nil, endAckProtos...)
	s, r := openSent(t, a, acc, "x")
	done := closeSync(s)
	_ = r.Close()
	if err := waitErr(t, done, 10*time.Second, "TraceEndAckLeg.tla:SClose"); !errors.Is(err, link.ErrReset) {
		t.Fatalf("TraceEndAckLeg.tla:SClose: CloseWriteSync of a 1-byte stream after the peer's clean close: %v, want link.ErrReset", err)
	}
}

// TestEndAckCloseAfterResetSaysAbort (TraceEndAckLeg.tla:RClose): a Close
// that overtakes a concurrent Reset's failEnd (reset already set) says
// 'A', not the clean 'C' 'A': the writer of an empty stream reads
// link.ErrReset, not nil.
func TestEndAckCloseAfterResetSaysAbort(t *testing.T) {
	a, _, acc := endAckPair(t, 0, nil, endAckProtos...)
	s, r := openEmpty(t, a, acc)
	r.HoldEndAck() // the FIN's read sends 'R' only: the final word is Close's
	done := closeSync(s)
	if _, err := io.ReadAll(r); err != nil { // s's FIN went out: its wait runs
		t.Fatal(err)
	}
	quiclink.MarkResetForTest(r)
	_ = r.Close()
	if err := waitErr(t, done, 10*time.Second, "TraceEndAckLeg.tla:RClose"); !errors.Is(err, link.ErrReset) {
		t.Fatalf("TraceEndAckLeg.tla:RClose: CloseWriteSync after the peer's reset: %v, want link.ErrReset", err)
	}
}

// TestEndAckReadEOFAfterAckSendsNoEnd (TraceEndAckLeg.tla:REnd, ack = "0"):
// Read's io.EOF after a concurrent Close's or Reset's final word took the
// acknowledgement sends the receipt only, no 'E': the writer's wait gets
// no answer. A second session's end on the same control stream, read
// after it, marks that the first's bytes were read.
func TestEndAckReadEOFAfterAckSendsNoEnd(t *testing.T) {
	a, _, acc := endAckPair(t, 0, nil, endAckProtos...)
	s, r := openSent(t, a, acc, "x")
	t.Cleanup(func() { _ = s.Reset() })
	done := closeSync(s)
	quiclink.ReadEOFAfterAckForTest(r)
	s2, r2 := openSent(t, a, acc, "y")
	if !quiclink.SameConnForTest(r, r2) {
		t.Fatal("TraceEndAckLeg.tla:REnd: the sessions are on two connections: no common control stream")
	}
	done2 := closeSync(s2)
	if b, err := io.ReadAll(r2); err != nil || string(b) != "y" {
		t.Fatalf("read %q, %v", b, err)
	}
	if err := waitErr(t, done2, 10*time.Second, "TraceEndAckLeg.tla:REnd"); err != nil {
		t.Fatalf("TraceEndAckLeg.tla:REnd: the marker session's CloseWriteSync: %v", err)
	}
	select {
	case <-quiclink.EndDoneForTest(s):
		t.Fatalf("TraceEndAckLeg.tla:REnd: the wait got an answer (%v): readEOF after the acknowledgement sent 'E'", <-done)
	default:
	}
}

// TestEndAckAnswerBeforeCutWins (TraceEndAckLeg.tla:Cut, ErrTruth): the
// far end's 'E' read before the connection's end is the wait's answer,
// even when both are pending as the wait looks: CloseWriteSync is nil,
// never link.ErrConnClosed.
// realclock: quic-go (its timers and real UDP; not shown to run in a synctest bubble)
func TestEndAckAnswerBeforeCutWins(t *testing.T) {
	a, _, acc := endAckPair(t, 0, nil, endAckProtos...)
	for i := range 16 { // each on a new connection: a redials
		s, r := openSent(t, a, acc, "x")
		r.HoldEndAck() // 'R' at the read, 'E' only at AckEnd
		var cbErr error
		received := func() { // the wait's loop: it looks again only after
			r.AckEnd()
			select {
			case <-quiclink.EndDoneForTest(s):
			case <-time.After(10 * time.Second):
				cbErr = errors.New("no 'E' read")
				return
			}
			select {
			case <-quiclink.CloseConnForTest(s):
			case <-time.After(10 * time.Second):
				cbErr = errors.New("the connection did not end")
			}
		}
		done := make(chan error, 1)
		go func() { done <- s.CloseWriteSyncReceived(received) }()
		if b, err := io.ReadAll(r); err != nil || string(b) != "x" {
			t.Fatalf("%d: read %q, %v", i, b, err)
		}
		err := waitErr(t, done, 30*time.Second, "TraceEndAckLeg.tla:Cut")
		if cbErr != nil {
			t.Fatalf("%d: TraceEndAckLeg.tla:Cut: %v", i, cbErr)
		}
		if err != nil {
			t.Fatalf("%d: TraceEndAckLeg.tla:Cut: CloseWriteSync %v, want nil: the 'E' came before the connection's end", i, err)
		}
	}
}

// TestEndAckMuteFarEndIdlesBounded (TraceEndAckLeg.tla:SIdle): a far end
// that reads nothing (no MAX_STREAM_DATA) gives the wait up at the idle
// bound with link.ErrEndAckIdle.
func TestEndAckMuteFarEndIdlesBounded(t *testing.T) {
	a, _, acc := endAckPair(t, 200*time.Millisecond, nil, endAckProtos...)
	s, r := openSent(t, a, acc, "tail")
	quiclink.TraceMuteForTest(r)
	if err := waitErr(t, closeSync(s), 10*time.Second, "TraceEndAckLeg.tla:SIdle"); !errors.Is(err, link.ErrEndAckIdle) {
		t.Fatalf("TraceEndAckLeg.tla:SIdle: CloseWriteSync %v, want link.ErrEndAckIdle", err)
	}
}
