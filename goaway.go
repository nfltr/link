// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"
)

// GoAwayReason is why a side sent GOAWAY (WIRE.md section 9), the code
// its frame carries. A code this version does not know, and a GOAWAY
// from a peer that sends none (link v0.14 and older), read as
// GoAwayUnknown, never as an error.
type GoAwayReason uint8

// The GOAWAY reasons. Mux.Drain sends GoAwayDrain.
const (
	GoAwayUnknown       GoAwayReason = iota // an old peer's GOAWAY, or a code not known here
	GoAwayNormal                            // the work is done; nothing is wrong
	GoAwayShutdown                          // the process is stopping
	GoAwayDrain                             // drained for maintenance or a restart: open elsewhere
	GoAwayMove                              // the connection moves (a new one is up)
	GoAwayReplaced                          // another connection took this one's place
	GoAwayRevoked                           // the credential behind it was revoked
	GoAwayProtocolError                     // the peer broke the protocol
	GoAwayIdle                              // nothing used it for too long
	goAwayReasons                           // the first code not known here
)

var goAwayNames = [goAwayReasons]string{"unknown", "normal", "shutdown", "drain", "move", "replaced", "revoked", "protocol_error", "idle"}

// String is the reason's name in WIRE.md section 9 ("unknown" for a
// code not known here).
func (r GoAwayReason) String() string {
	if r >= goAwayReasons {
		r = GoAwayUnknown
	}
	return goAwayNames[r]
}

// MaxGoAwayText bounds a GOAWAY's text: a longer one is cut (at a UTF-8
// boundary) when sent.
const MaxGoAwayText = 256

// goAwayMark starts a GOAWAY's reason field that carries a code
// (WIRE.md section 9): 0xFF is never a byte of UTF-8, so a reason
// written before the code existed (UTF-8 text) never begins with it.
const goAwayMark = 0xFF

// GoAwayError is why a connection is going away: Open's refusal once
// either side sent GOAWAY (errors.Is(err, ErrGoAway) holds), with the
// reason the peer sent (Remote) or the one this side sent.
type GoAwayError struct {
	Reason GoAwayReason
	Text   string // the sender's words, at most MaxGoAwayText bytes; may be empty
	Remote bool   // the peer sent it
}

// Error names who sent the GOAWAY, its reason and text, and the next step.
func (e *GoAwayError) Error() string {
	who := "this side"
	if e.Remote {
		who = "the peer"
	}
	s := fmt.Sprintf("%v (%s sent GOAWAY: %v", ErrGoAway, who, e.Reason)
	if e.Text != "" {
		s += ": " + e.Text
	}
	return s + "); open the session on another connection"
}

// Unwrap makes errors.Is(err, ErrGoAway) hold.
func (e *GoAwayError) Unwrap() error { return ErrGoAway }

// goAwayBody is a GOAWAY's body: drain_ms(4), 0xFF, code(1), text.
func goAwayBody(drainMS uint32, r GoAwayReason, text string) []byte {
	if len(text) > MaxGoAwayText {
		n := MaxGoAwayText
		for n > 0 && !utf8.RuneStart(text[n]) {
			n--
		}
		text = text[:n]
	}
	b := binary.BigEndian.AppendUint32(make([]byte, 0, 6+len(text)), drainMS)
	return append(append(b, goAwayMark, byte(r)), text...)
}

// parseGoAwayReason reads a GOAWAY's reason field (the body past
// drain_ms): with the mark, its code and text; without (an old peer's),
// GoAwayUnknown and the field as text. An unknown code is GoAwayUnknown.
func parseGoAwayReason(b []byte) *GoAwayError {
	e := &GoAwayError{Remote: true}
	switch {
	case len(b) == 0:
	case b[0] != goAwayMark:
		e.Text = string(b)
	case len(b) >= 2:
		if r := GoAwayReason(b[1]); r < goAwayReasons {
			e.Reason = r
		}
		e.Text = string(b[2:])
	}
	e.Text = strings.ToValidUTF8(e.Text, "�")
	return e
}
