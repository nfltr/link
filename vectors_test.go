// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// The wire's test vectors (WIRE.md): testdata/wire_vectors.json, one
// object per hello, reply or frame, its fields and its bytes, or bytes a
// decoder refuses and why. The file is written from this code
// (LINK_UPDATE_GOLDEN=1, as the golden recording) and the test holds the
// code to it both ways: the fields encode to the bytes, the bytes decode
// to the fields.
const vectorsFile = "testdata/wire_vectors.json"

// hexBytes is JSON as a hex string.
type hexBytes []byte

func (h hexBytes) MarshalJSON() ([]byte, error) { return json.Marshal(hex.EncodeToString(h)) }

func (h *hexBytes) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	d, err := hex.DecodeString(s)
	*h = d
	return err
}

type vecHello struct {
	MaxVersion  byte     `json:"max_version"`
	Features    uint32   `json:"features"`
	Window      uint32   `json:"window"`
	MaxSessions uint32   `json:"max_sessions"`
	IntervalMS  uint32   `json:"interval_ms"`
	TimeoutMS   uint32   `json:"timeout_ms"`
	AuthMethod  byte     `json:"auth_method"`
	Auth        hexBytes `json:"auth"`
}

type vecReply struct {
	Status      byte   `json:"status"`
	Features    uint32 `json:"features,omitempty"`
	Window      uint32 `json:"window,omitempty"`
	MaxSessions uint32 `json:"max_sessions,omitempty"`
	MaxVersion  byte   `json:"max_version,omitempty"` // status 2
}

type vecFrame struct {
	Type      string   `json:"type"`
	SID       hexBytes `json:"sid,omitempty"`
	Payload   hexBytes `json:"payload,omitempty"` // data, message
	Header    hexBytes `json:"header,omitempty"`  // open
	Increment uint32   `json:"increment,omitempty"`
	Code      byte     `json:"code,omitempty"`     // close
	Ping      hexBytes `json:"ping,omitempty"`     // ping, pong
	DrainMS   uint32   `json:"drain_ms,omitempty"` // goaway
	Reason    string   `json:"reason,omitempty"`   // goaway: the field as link v0.14 and older send it (no code)
	Why       byte     `json:"why,omitempty"`      // goaway: the reason code (WIRE.md section 9)
	Text      string   `json:"text,omitempty"`     // goaway: with a code
	Hops      uint8    `json:"hops,omitempty"`     // accept, abort, chain-open
	Trace     hexBytes `json:"trace,omitempty"`    // chain-open
	Kind      string   `json:"kind,omitempty"`     // abort: refuse or reset
	AbortCode uint32   `json:"abort_code,omitempty"`
	Msg       string   `json:"msg,omitempty"` // abort
	// Count: a reset's (close code 2, abort) bytes of the session its
	// sender buffered before it; Ahead: the decoder received fewer (the
	// reset came ahead of them: the session's credit lives on).
	Count uint64 `json:"count,omitempty"`
	Ahead bool   `json:"ahead,omitempty"`
}

type wireVector struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // hello, reply, frame
	// Chain: a frame decoded on a FeatureChain connection where this side
	// opened session 01 and has no answer yet.
	Chain bool `json:"chain,omitempty"`
	// Grow, EndAck: a frame decoded on a connection where both sides
	// announced FeatureGrow, FeatureEndAck.
	Grow   bool `json:"grow,omitempty"`
	EndAck bool `json:"endack,omitempty"`
	// Unread, Read: bytes of session 01 the decoder received before the
	// frame that its application has not read, has read.
	Unread uint32 `json:"unread,omitempty"`
	Read   uint32 `json:"read,omitempty"`
	// Window: the decoder's window when it is not 262144 (session 01's
	// credit).
	Window uint32    `json:"window,omitempty"`
	Hello  *vecHello `json:"hello,omitempty"`
	Reply  *vecReply `json:"reply,omitempty"`
	Frame  *vecFrame `json:"frame,omitempty"`
	// Invalid: the decoder refuses Hex; the error it returns (errors.Is
	// the named variable, or "error": any).
	Invalid string   `json:"invalid,omitempty"`
	Hex     hexBytes `json:"hex"`
}

// vecSID is the session the frame decoder knows (open, full credit).
var vecSID = hexBytes{0x01}

// traceVec is the vectors' trace.
var traceVec = Trace{0x00, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, 0x88, 0x99, 0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}

// chainConn makes c a FeatureChain connection on which this side opened
// vecSID (no answer yet).
func chainConn(c *Conn) *Conn {
	c.features, c.peerFeatures = features, features
	c.credit.open(string(vecSID), byUs)
	return c
}

// vecSent records n bytes buffered on sid before a reset, its count.
func vecSent(c *Conn, sid string, n uint64) {
	if n == 0 {
		return
	}
	if !c.credit.alive(sid) {
		c.credit.Open(sid)
	}
	c.credit.sentRaw(sid, int(n))
}

// featureConn adds v's FeatureGrow and FeatureEndAck to both sides of c.
func (v wireVector) featureConn(c *Conn) *Conn {
	if v.Grow {
		c.features, c.peerFeatures = c.features|featureGrow, c.peerFeatures|featureGrow
		c.credit.grows, c.credit.winMax, c.credit.budget = true, 4*testWindow, 4*testWindow
	}
	if v.EndAck {
		c.features, c.peerFeatures = c.features|featureEndAck, c.peerFeatures|featureEndAck
	}
	return c
}

func h2(f func(*vecHello)) *vecHello {
	h := &vecHello{MaxVersion: 2, Features: features, Window: 1 << 20, MaxSessions: 1024, IntervalMS: 5000, TimeoutMS: 10000, AuthMethod: MethodToken, Auth: hexBytes("token")}
	if f != nil {
		f(h)
	}
	return h
}

// wireVectors is the vectors file's content: valid ones carry fields (Hex
// is encoded from them), invalid ones bytes.
func wireVectors() []wireVector {
	be := func(n uint32) []byte { return []byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)} }
	cat := func(bs ...[]byte) hexBytes { return hexBytes(bytes.Join(bs, nil)) }
	be64 := func(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }
	hello := func(h *vecHello) hexBytes { return hexBytes(appendHelloV2(nil, h.toHello())) }
	return []wireVector{
		{Name: "hello", Kind: "hello", Hello: h2(nil)},
		{Name: "hello-no-auth", Kind: "hello", Hello: h2(func(h *vecHello) { h.AuthMethod, h.Auth = MethodNone, hexBytes{} })},
		{Name: "hello-bounds", Kind: "hello", Hello: h2(func(h *vecHello) {
			h.Window, h.MaxSessions, h.IntervalMS, h.TimeoutMS, h.Auth = MinWindow, 1, 1000, 1000, bytes.Repeat([]byte{0xa5}, MaxAuth)
		})},
		{Name: "hello-unknown-features", Kind: "hello", Hello: h2(func(h *vecHello) { h.Features, h.MaxVersion = 0xffffffff, 9 })},
		{Name: "hello-features-all", Kind: "hello", Hello: h2(func(h *vecHello) { h.Features, h.AuthMethod, h.Auth = features, MethodName, hexBytes("edge-1") })},
		{Name: "hello-upper-bounds", Kind: "hello", Hello: h2(func(h *vecHello) {
			h.Window, h.MaxSessions, h.IntervalMS, h.TimeoutMS = MaxWindow, MaxSessionsWire, 15000, 0xffffffff
		})},
		{Name: "hello-auth-method-app", Kind: "hello", Hello: h2(func(h *vecHello) { h.AuthMethod, h.Auth = 128, hexBytes{0xca, 0xfe} })},
		{Name: "hello-auth-method-255", Kind: "hello", Hello: h2(func(h *vecHello) { h.AuthMethod = 255 })},

		{Name: "hello-bad-magic", Kind: "hello", Invalid: "ErrFrame", Hex: hexBytes("PRI * HTTP/2.0")},
		{Name: "hello-version-0", Kind: "hello", Invalid: "ErrFrame", Hex: hexBytes("NFDP\x00")},
		{Name: "hello-version-1", Kind: "hello", Invalid: "ErrVersion", Hex: hexBytes("NFDP\x01")},
		{Name: "hello-version-3", Kind: "hello", Invalid: "ErrVersion", Hex: hexBytes("NFDP\x03")},
		{Name: "hello-auth-too-long", Kind: "hello", Invalid: "ErrFrame", Hex: cat(hello(h2(nil))[:27], []byte{0x10, 0x01})},
		{Name: "hello-window-too-small", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.Window = MinWindow - 1 }))},
		{Name: "hello-window-too-large", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.Window = MaxWindow + 1 }))},
		{Name: "hello-max-sessions-0", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.MaxSessions = 0 }))},
		{Name: "hello-max-sessions-too-many", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.MaxSessions = MaxSessionsWire + 1 }))},
		{Name: "hello-interval-too-short", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.IntervalMS = 999 }))},
		{Name: "hello-interval-too-long", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.IntervalMS, h.TimeoutMS = 15001, 15001 }))},
		{Name: "hello-timeout-under-interval", Kind: "hello", Invalid: "ErrFrame", Hex: hello(h2(func(h *vecHello) { h.TimeoutMS = 4999 }))},
		{Name: "hello-truncated", Kind: "hello", Invalid: "error", Hex: hello(h2(nil))[:20]},
		{Name: "hello-without-required-features", Kind: "hello", Invalid: "ErrHandshake", Hex: hello(h2(func(h *vecHello) { h.Features = featureReset }))},

		{Name: "reply-bound", Kind: "reply", Reply: &vecReply{Status: statusBound, Features: features, Window: 1 << 20, MaxSessions: 1024}},
		{Name: "reply-refused", Kind: "reply", Reply: &vecReply{Status: statusRefused}},
		{Name: "reply-version", Kind: "reply", Reply: &vecReply{Status: statusVersion, MaxVersion: MaxVersion}},
		{Name: "reply-bound-upper-bounds", Kind: "reply", Reply: &vecReply{Status: statusBound, Features: 0xffffffff, Window: MaxWindow, MaxSessions: MaxSessionsWire}},
		{Name: "reply-bound-lower-bounds", Kind: "reply", Reply: &vecReply{Status: statusBound, Features: features, Window: MinWindow, MaxSessions: 1}},
		{Name: "reply-bad-status", Kind: "reply", Invalid: "ErrFrame", Hex: hexBytes{3}},
		{Name: "reply-bound-version-3", Kind: "reply", Invalid: "ErrFrame", Hex: cat([]byte{statusBound, 3}, be(0), be(1<<20), be(1024))},
		{Name: "reply-window-too-small", Kind: "reply", Invalid: "ErrFrame", Hex: cat([]byte{statusBound, 2}, be(0), be(MinWindow-1), be(1024))},
		{Name: "reply-max-sessions-0", Kind: "reply", Invalid: "ErrFrame", Hex: cat([]byte{statusBound, 2}, be(0), be(1<<20), be(0))},
		{Name: "reply-window-too-large", Kind: "reply", Invalid: "ErrFrame", Hex: cat([]byte{statusBound, 2}, be(0), be(MaxWindow+1), be(1024))},
		{Name: "reply-max-sessions-too-many", Kind: "reply", Invalid: "ErrFrame", Hex: cat([]byte{statusBound, 2}, be(0), be(1<<20), be(MaxSessionsWire+1))},
		{Name: "reply-truncated", Kind: "reply", Invalid: "error", Hex: cat([]byte{statusBound, 2}, be(0), be(1<<20))},
		{Name: "reply-version-truncated", Kind: "reply", Invalid: "error", Hex: hexBytes{statusVersion}},

		{Name: "data", Kind: "frame", Frame: &vecFrame{Type: "data", SID: vecSID, Payload: hexBytes("hello")}},
		{Name: "data-empty", Kind: "frame", Frame: &vecFrame{Type: "data", SID: hexBytes("\x02"), Payload: hexBytes{}}},
		{Name: "message", Kind: "frame", Frame: &vecFrame{Type: "message", Payload: hexBytes("_ctl")}},
		{Name: "window", Kind: "frame", Frame: &vecFrame{Type: "window", SID: vecSID, Increment: 0x8000}},
		{Name: "close", Kind: "frame", Frame: &vecFrame{Type: "close", SID: vecSID, Code: closeFull}},
		{Name: "close-half", Kind: "frame", Frame: &vecFrame{Type: "close", SID: vecSID, Code: closeHalf}},
		{Name: "close-reset", Kind: "frame", Frame: &vecFrame{Type: "close", SID: vecSID, Code: closeReset}},
		{Name: "close-reset-count", Kind: "frame", Unread: 3, Read: 2, Frame: &vecFrame{Type: "close", SID: vecSID, Code: closeReset, Count: 5}},
		{Name: "close-reset-ahead", Kind: "frame", Unread: 2, Frame: &vecFrame{Type: "close", SID: vecSID, Code: closeReset, Count: 5, Ahead: true}},
		{Name: "close-reset-count-below-received", Kind: "frame", Unread: 5, Invalid: "ErrFrame", Hex: cat(be(11), []byte{typeClose, 1, 1, closeReset}, be64(3))},
		{Name: "close-reset-without-count", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeClose, 1, 1, closeReset})},
		{Name: "close-full-with-count", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(11), []byte{typeClose, 1, 1, closeFull}, be64(0))},
		{Name: "ping", Kind: "frame", Frame: &vecFrame{Type: "ping", Ping: hexBytes{1, 2, 3, 4, 5, 6, 7, 8}}},
		{Name: "pong", Kind: "frame", Frame: &vecFrame{Type: "pong", Ping: hexBytes{1, 2, 3, 4, 5, 6, 7, 8}}},
		{Name: "goaway", Kind: "frame", Frame: &vecFrame{Type: "goaway", DrainMS: 5000, Reason: "restart"}},
		{Name: "goaway-no-drain", Kind: "frame", Frame: &vecFrame{Type: "goaway"}},
		{Name: "goaway-why", Kind: "frame", Frame: &vecFrame{Type: "goaway", DrainMS: 5000, Why: byte(GoAwayRevoked), Text: "credential revoked"}},
		{Name: "goaway-why-no-text", Kind: "frame", Frame: &vecFrame{Type: "goaway", Why: byte(GoAwayShutdown)}},
		// Limit edges: the largest field each limit allows.
		{Name: "data-sid-max", Kind: "frame", Frame: &vecFrame{Type: "data", SID: bytes.Repeat([]byte{'s'}, MaxSID), Payload: hexBytes("x")}},
		{Name: "chain-open-header-max", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "chain-open", SID: hexBytes("\x07"), Trace: hexBytes(traceVec[:]), Header: bytes.Repeat([]byte{'h'}, MaxHeader)}},
		{Name: "goaway-reason-max", Kind: "frame", Frame: &vecFrame{Type: "goaway", Reason: strings.Repeat("r", MaxReason)}},
		{Name: "goaway-why-text-max", Kind: "frame", Frame: &vecFrame{Type: "goaway", Why: byte(GoAwayIdle), Text: strings.Repeat("t", MaxGoAwayText)}},

		{Name: "frame-length-0", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(0), []byte{typeData, 0})},
		{Name: "frame-too-long", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(MaxFrame+1), []byte{typeData, 0})},
		{Name: "frame-unknown-type", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(1), []byte{8, 0})},
		{Name: "data-sid-past-body", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(2), []byte{typeData, 2, 1})},
		{Name: "window-short", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(4), []byte{typeWindow, 0, 0, 0, 1})},
		{Name: "window-past-peer-window", Kind: "frame", Invalid: "ErrCredit", Hex: cat(be(6), []byte{typeWindow, 1, 1}, be(1))},
		{Name: "close-code-3", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeClose, 1, 1, 3})},
		{Name: "close-sid-mismatch", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(4), []byte{typeClose, 1, 1, 1, 0})},
		{Name: "ping-short", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(7), []byte{typePing, 1, 2, 3, 4, 5, 6, 7})},
		{Name: "pong-long", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(9), []byte{typePong, 1, 2, 3, 4, 5, 6, 7, 8, 9})},
		{Name: "goaway-short", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeGoAway, 0, 0, 0})},
		{Name: "goaway-reason-too-long", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(4+MaxReason+1), []byte{typeGoAway, 0})},
		{Name: "window-long", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(7), []byte{typeWindow, 1, 1}, be(1), []byte{0})},
		{Name: "close-short", Kind: "frame", Invalid: "ErrFrame", Hex: cat(be(2), []byte{typeClose, 1, 1})},
		{Name: "open-sid-in-use", Kind: "frame", Invalid: "ErrFrame", Hex: cat(opens(1), opens(1))},
		{Name: "open-past-max-sessions", Kind: "frame", Chain: true, Invalid: "ErrFull", Hex: opens(17)},
		{Name: "data-past-window", Kind: "frame", Invalid: "ErrCredit", Unread: testWindow - 4, Hex: cat(be(7), []byte{typeData, 1, 1}, []byte("hello"))},
		{Name: "data-to-window", Kind: "frame", Unread: testWindow - 5, Frame: &vecFrame{Type: "data", SID: vecSID, Payload: hexBytes("hello")}},
		{Name: "data-max", Kind: "frame", Window: MaxWindow, Frame: &vecFrame{Type: "data", SID: vecSID, Payload: make(hexBytes, MaxData)}},
		{Name: "data-past-max", Kind: "frame", Window: MaxWindow, Invalid: "ErrFrame", Hex: cat(be(2+MaxData+1), []byte{typeData, 1, 1}, make([]byte, MaxData+1))},

		// FeatureChain (bit 1): frames 8-10.
		{Name: "accept", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "accept", SID: vecSID, Hops: 2}},
		{Name: "abort-refuse", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "abort", SID: vecSID, Kind: "refuse", AbortCode: CodeHopLimit, Hops: 1, Msg: "hop limit"}},
		{Name: "abort-reset", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "abort", SID: vecSID, Kind: "reset", AbortCode: CodeApp + 7}},
		{Name: "abort-reset-ahead", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "abort", SID: vecSID, Kind: "reset", AbortCode: CodeConnLost, Hops: 1, Count: 9, Ahead: true}},
		{Name: "abort-without-count", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(10), []byte{typeAbort, 1, 1, 1}, be(0), []byte{0, 0, 0})},
		{Name: "chain-open", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "chain-open", SID: hexBytes("\x02"), Hops: 3, Trace: hexBytes(traceVec[:]), Header: hexBytes("agent\x00localhost:22")}},
		{Name: "chain-open-no-header", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "chain-open", SID: hexBytes("\x04"), Trace: hexBytes(traceVec[:])}},
		{Name: "chain-open-hops-max", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "chain-open", SID: hexBytes("\x06"), Hops: 255, Trace: hexBytes(traceVec[:])}},
		{Name: "abort-msg-max", Kind: "frame", Chain: true, Frame: &vecFrame{Type: "abort", SID: vecSID, Kind: "reset", AbortCode: CodeConnLost, Hops: 255, Msg: strings.Repeat("m", MaxAbortMsg)}},

		{Name: "open-on-chain-connection", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(2), []byte{typeOpen, 1, 3})},
		{Name: "accept-short", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(2), []byte{typeAccept, 1, 1})},
		{Name: "accept-long", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(4), []byte{typeAccept, 1, 1, 0, 0})},
		{Name: "accept-twice", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeAccept, 1, 1, 0}, be(3), []byte{typeAccept, 1, 1, 0})},
		{Name: "data-before-accept", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeData, 1, 1, 'x'})},
		{Name: "refuse-after-accept", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeAccept, 1, 1, 0}, be(10), []byte{typeAbort, 1, 1, 0}, be(0), []byte{0, 0, 0})},
		{Name: "abort-kind-2", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(10), []byte{typeAbort, 1, 1, 2}, be(0), []byte{0, 0, 0})},
		{Name: "abort-msg-length-mismatch", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(11), []byte{typeAbort, 1, 1, 1}, be(0), []byte{0, 0, 2, 'x'})},
		{Name: "abort-msg-too-long", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(10+MaxAbortMsg+1), []byte{typeAbort, 1, 1, 1}, be(0), []byte{0, 0x04, 0x01}, bytes.Repeat([]byte{'x'}, MaxAbortMsg+1))},
		{Name: "abort-msg-not-utf8", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(11), []byte{typeAbort, 1, 1, 1}, be(0), []byte{0, 0, 1, 0xff})},
		{Name: "chain-open-short", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(10), []byte{typeChainOpen, 1, 3, 0}, traceVec[:7])},
		{Name: "chain-open-header-too-long", Kind: "frame", Chain: true, Invalid: "ErrFrame", Hex: cat(be(2+1+traceLen+MaxHeader+1), []byte{typeChainOpen, 0})},

		// FeatureGrow (bit 3): BLOCKED and credit up to MaxWindow.
		{Name: "window-blocked", Kind: "frame", Grow: true, Read: testWindow, Frame: &vecFrame{Type: "window", SID: vecSID}},
		{Name: "window-grow-to-max", Kind: "frame", Grow: true, Frame: &vecFrame{Type: "window", SID: vecSID, Increment: MaxWindow}},
		{Name: "window-grow-past-max", Kind: "frame", Grow: true, Invalid: "ErrCredit", Hex: cat(be(6), []byte{typeWindow, 1, 1}, be(MaxWindow-testWindow+1))},

		// FeatureEndAck (bit 2): frame 11.
		{Name: "endack", Kind: "frame", EndAck: true, Frame: &vecFrame{Type: "endack", SID: vecSID}},
		{Name: "endack-short", Kind: "frame", EndAck: true, Invalid: "ErrFrame", Hex: cat(be(1), []byte{typeEndAck, 1})},
		{Name: "endack-long", Kind: "frame", EndAck: true, Invalid: "ErrFrame", Hex: cat(be(3), []byte{typeEndAck, 1, 1, 0})},
	}
}

// opens is n open frames of sessions 0x10, 0x11, ...: one past the
// decoder's max_sessions (16) when n is 17.
func opens(n int) hexBytes {
	var b []byte
	for i := range n {
		b = append(append(b, 0, 0, 0, 19, typeChainOpen, 1, byte(0x10+i), 0), traceVec[:]...) // #nosec G115 -- test
	}
	return b
}

func (h *vecHello) toHello() helloV2 {
	return helloV2{
		maxVersion: h.MaxVersion, features: h.Features, window: h.Window, maxSessions: h.MaxSessions,
		liveness: Liveness{Interval: time.Duration(h.IntervalMS) * time.Millisecond, Timeout: time.Duration(h.TimeoutMS) * time.Millisecond},
		method:   h.AuthMethod, auth: h.Auth,
	}
}

// encode is a valid vector's bytes, written by the package's encoders.
func (v wireVector) encode(t *testing.T) hexBytes {
	t.Helper()
	switch {
	case v.Hello != nil:
		return appendHelloV2(nil, v.Hello.toHello())
	case v.Reply != nil && v.Reply.Status == statusBound:
		return appendReplyV2(nil, replyV2{features: v.Reply.Features, window: v.Reply.Window, maxSessions: v.Reply.MaxSessions})
	case v.Reply != nil: // what Server writes to a hello of version 3, and to one it refuses
		hello := []byte("NFDP\x03")
		if v.Reply.Status == statusRefused {
			hello = appendHelloV2(nil, h2(nil).toHello())
		}
		var out bytes.Buffer
		_, _, _ = Server(context.Background(), bufConn{r: bytes.NewReader(hello), w: &out}, Config{Auth: NoAuth})
		return out.Bytes()
	}
	var out bytes.Buffer
	c := v2Conn(bufConn{w: &out})
	if v.Chain {
		chainConn(c)
	}
	v.featureConn(c)
	f, sid := v.Frame, string(v.Frame.SID)
	var err error
	switch f.Type {
	case "accept":
		err = c.sendAccept(sid, f.Hops)
	case "abort":
		vecSent(c, sid, f.Count)
		err = c.sendAbort(sid, &Abort{Refused: f.Kind == "refuse", Code: f.AbortCode, Hops: f.Hops, Msg: f.Msg})
	case "chain-open":
		err = c.sendOpen(sid, f.Header, Chain{Hops: f.Hops, Trace: Trace(f.Trace)})
	case "data":
		c.wmu.Lock() // SendData sends nothing for no bytes; the wire allows an empty data frame
		err = c.frameLocked(typeData, sid, f.Payload, nil)
		c.wmu.Unlock()
	case "message":
		err = c.sendMsg(f.Payload)
	case "window":
		if f.Increment == 0 && v.Grow {
			c.sendBlocked(sid)
			break
		}
		c.sendWindow(sid, int(f.Increment))
	case "endack":
		err = c.sendEndAck(sid)
	case "close":
		switch f.Code {
		case closeFull, closeHalf:
			err = c.sendCloseFrame(sid, f.Code == closeHalf)
		default:
			c.peerFeatures = featureReset | featureResetAt
			vecSent(c, sid, f.Count)
			err = c.sendResetFrame(sid)
		}
	case "ping", "pong":
		typ := byte(typePing)
		if f.Type == "pong" {
			typ = typePong
		}
		c.wmu.Lock()
		err = c.frameLocked(typ, "", f.Ping, nil)
		c.wmu.Unlock()
	case "goaway":
		if f.Why == 0 && f.Text == "" { // an old peer's: drain_ms and the reason as text
			c.wmu.Lock()
			err = c.frameLocked(typeGoAway, "", append(binary.BigEndian.AppendUint32(nil, f.DrainMS), f.Reason...), nil)
			c.wmu.Unlock()
			break
		}
		err = c.goAway(time.Duration(f.DrainMS)*time.Millisecond, GoAwayReason(f.Why), f.Text)
	default:
		t.Fatalf("%s: frame type %q", v.Name, f.Type)
	}
	if err == nil {
		err = c.flush()
	}
	if err != nil {
		t.Fatalf("%s: %v", v.Name, err)
	}
	return out.Bytes()
}

// decodeHello reads a hello as a listener: Magic and version, then the rest.
func decodeHello(b []byte) (*vecHello, error) {
	var got *vecHello
	cfg := Config{Window: testWindow, Auth: anyAuth{}}
	c, _, err := Server(context.Background(), closingConn{bufConn{r: bytes.NewReader(b), w: io.Discard}}, cfg)
	if err != nil {
		return nil, err
	}
	_ = c.Close()
	h, err := readHelloV2(bytes.NewReader(b[len(Magic)+1:])) // the fields Server does not keep
	if err != nil {
		return nil, err
	}
	got = &vecHello{
		MaxVersion: h.maxVersion, Features: h.features, Window: h.window, MaxSessions: h.maxSessions,
		IntervalMS: uint32(h.liveness.Interval.Milliseconds()), TimeoutMS: uint32(h.liveness.Timeout.Milliseconds()), // #nosec G115 -- test
		AuthMethod: h.method, Auth: h.auth,
	}
	return got, nil
}

func decodeReply(b []byte) (*vecReply, error) {
	r, err := readReplyV2(bytes.NewReader(b))
	var ve *VersionError
	switch {
	case errors.Is(err, ErrRefused):
		return &vecReply{Status: statusRefused}, nil
	case errors.As(err, &ve):
		return &vecReply{Status: statusVersion, MaxVersion: byte(ve.Max)}, nil // #nosec G115 -- a byte on the wire
	case err != nil:
		return nil, err
	}
	return &vecReply{Status: statusBound, Features: r.features, Window: r.window, MaxSessions: r.maxSessions}, nil
}

// decodeFrame reads one frame on a connection where session vecSID is
// open with its full credit; the frames Recv applies are read back from
// their effect. Every byte must be consumed.
func decodeFrame(t *testing.T, v wireVector, inc uint32) (*vecFrame, error) {
	name, b := v.Name, []byte(v.Hex)
	c := v2Conn(bufConn{r: bytes.NewReader(b), w: io.Discard})
	if v.Window > 0 {
		c.credit.window = int(v.Window)
	}
	if v.Chain {
		chainConn(c)
	} else {
		c.credit.Open(string(vecSID))
	}
	v.featureConn(c)
	sent := min(int(inc), testWindow)
	if sent > 0 && !c.credit.Acquire(string(vecSID), sent) { // room for the window frame's grant
		t.Fatalf("%s: acquire", name)
	}
	if n := int(v.Unread + v.Read); n > 0 {
		if _, _, err := c.credit.receivedSID(vecSID, n); err != nil {
			t.Fatalf("%s: receive %d: %v", name, n, err)
		}
		c.credit.Consumed(string(vecSID), int(v.Read))
	}
	f, err := c.recvFrame()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var got *vecFrame
	switch {
	case err == nil && f.EndAck:
		got = &vecFrame{Type: "endack", SID: hexBytes(f.SID)}
	case err == nil && f.Accept:
		got = &vecFrame{Type: "accept", SID: hexBytes(f.SID), Hops: f.Chain.Hops}
	case err == nil && f.Abort != nil:
		kind := "reset"
		if f.Abort.Refused {
			kind = "refuse"
		}
		got = &vecFrame{Type: "abort", SID: hexBytes(f.SID), Kind: kind, AbortCode: f.Abort.Code, Hops: f.Abort.Hops, Msg: f.Abort.Msg, Count: f.count, Ahead: f.ahead}
	case err == nil && f.Open:
		got = &vecFrame{Type: "chain-open", SID: hexBytes(f.SID), Hops: f.Chain.Hops, Trace: f.Chain.Trace[:], Header: f.Header}
	case err == nil && f.Close:
		code := byte(closeFull)
		if f.Half {
			code = closeHalf
		} else if f.Reset {
			code = closeReset
		}
		got = &vecFrame{Type: "close", SID: hexBytes(f.SID), Code: code, Count: f.count, Ahead: f.ahead}
	case err == nil && f.Msg != nil:
		got = &vecFrame{Type: "message", Payload: f.Msg}
	case err == nil:
		got = &vecFrame{Type: "data", SID: hexBytes(f.SID), Payload: f.Data}
	case closed(c.peerGoAway):
		ga := c.peerGA.Load() // Recv keeps the reason, not drain_ms
		got = &vecFrame{Type: "goaway", Why: byte(ga.Reason), Text: ga.Text}
	case len(c.pong) == 1:
		p := <-c.pong
		got = &vecFrame{Type: "ping", Ping: p[:]}
	case inc > 0 && c.credit.sessions[string(vecSID)].n == testWindow-sent+int(inc):
		got = &vecFrame{Type: "window", SID: vecSID, Increment: inc}
	case v.Grow && inc == 0 && c.credit.sessions[string(vecSID)].win == 2*testWindow: // a BLOCKED doubled the window
		got = &vecFrame{Type: "window", SID: vecSID}
	default:
		got = &vecFrame{Type: "pong"} // applied with no effect: no GOAWAY of this side's waits on it
	}
	for err == nil {
		if _, err = c.recvFrame(); err == nil && v.Invalid == "" {
			t.Fatalf("%s: bytes left after the frame", name)
		} else if err != nil && !errors.Is(err, io.EOF) {
			return nil, err // a later frame the first ones make invalid
		}
	}
	return got, nil
}

var vectorErrs = map[string]error{
	"ErrFrame": ErrFrame, "ErrCredit": ErrCredit, "ErrVersion": ErrVersion, "ErrRefused": ErrRefused, "ErrHandshake": ErrHandshake, "ErrFull": ErrFull,
}

func TestWireVectors(t *testing.T) {
	gen := wireVectors()
	for i := range gen {
		if gen[i].Invalid == "" {
			gen[i].Hex = gen[i].encode(t)
		}
	}
	if os.Getenv("LINK_UPDATE_GOLDEN") != "" {
		b, err := json.MarshalIndent(gen, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(vectorsFile, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var file []wireVector
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	// Encode: the code writes the file's bytes (and the file has every vector).
	if len(gen) != len(file) {
		t.Fatalf("%d vectors, %s has %d (LINK_UPDATE_GOLDEN=1 rewrites it on purpose)", len(gen), vectorsFile, len(file))
	}
	for i := range gen {
		if normalize(gen[i]) != normalize(file[i]) {
			t.Fatalf("vector %s differs from %s (LINK_UPDATE_GOLDEN=1 rewrites it on purpose)", gen[i].Name, vectorsFile)
		}
	}
	// Decode: the file's bytes read as its fields, or are refused.
	for _, v := range file {
		t.Run(v.Name, func(t *testing.T) {
			var got any
			var err error
			switch v.Kind {
			case "hello":
				got, err = decodeHello(v.Hex)
			case "reply":
				got, err = decodeReply(v.Hex)
			case "frame":
				var inc uint32
				if v.Frame != nil {
					inc = v.Frame.Increment
				}
				got, err = decodeFrame(t, v, inc)
			default:
				t.Fatalf("kind %q", v.Kind)
			}
			if v.Invalid != "" {
				want := vectorErrs[v.Invalid]
				if err == nil || (want != nil && !errors.Is(err, want)) {
					t.Fatalf("decoded to %+v, %v; want %s", got, err, v.Invalid)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := any(v.Hello)
			switch {
			case v.Reply != nil:
				want = v.Reply
			case v.Frame != nil:
				f := *v.Frame
				if f.Type == "goaway" {
					f.DrainMS, f.Reason = 0, "" // an old peer's reason reads as the text of an unknown one
					if f.Text == "" {
						f.Text = v.Frame.Reason
					}
				}
				if f.Type == "pong" {
					f.Ping = nil
				}
				want = &f
			}
			if normalize(got) != normalize(want) {
				t.Fatalf("decoded %+v, want %+v", got, want)
			}
		})
	}
}

// normalize compares empty and nil byte fields alike.
func normalize(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
