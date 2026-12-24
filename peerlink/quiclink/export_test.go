// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package quiclink

import (
	"context"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/nfltr/quic-go"
)

// PeerGone reports whether peer sent GOAWAY on a connection it dialled
// in to n.
func PeerGone(n *Node, peer string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.ContainsFunc(n.served[peer], func(c *conn) bool { return c.gone.Load() })
}

// Crowd has k more peers connected to n, each with one connection that
// carries nothing; the func it returns takes them away, before a Drain.
func Crowd(n *Node, k int) (leave func()) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for i := range k {
		peer := fmt.Sprintf("peer-%05d", i)
		n.served[peer] = []*conn{{peer: peer}}
	}
	return func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		for i := range k {
			delete(n.served, fmt.Sprintf("peer-%05d", i))
		}
	}
}

// PickServed is the choice of a connection peer dialled in, as each open
// makes it, with no session counted.
func PickServed(ctx context.Context, n *Node, peer string) error {
	_, err := n.pickServed(ctx, peer, false)
	return err
}

// Draining reports whether n's Drain began.
func Draining(n *Node) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.draining
}

// Peers is how many peers n keeps dialled state for.
func Peers(n *Node) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.dialled)
}

// SetWatchTickHook makes f run in each connection's liveness check as a
// tick came, with the connection's peer; nil removes it.
func SetWatchTickHook(f func(peer string)) {
	if f == nil {
		testHookWatchTick.Store(nil)
		return
	}
	testHookWatchTick.Store(&f)
}

// SetQUICConfigHook makes f edit each new Node's QUIC settings; nil
// removes it.
func SetQUICConfigHook(f func(*quic.Config)) {
	if f == nil {
		testHookQUICConfig.Store(nil)
		return
	}
	testHookQUICConfig.Store(&f)
}

// ErrNoDatagramsForTest, ProbeForTest: errNoDatagrams, probe.
var (
	ErrNoDatagramsForTest = errNoDatagrams
	ProbeForTest          = probe
)

// DatagramsDroppedForTest is n's count of dropped DATAGRAM frames.
func DatagramsDroppedForTest(n *Node) uint64 { return n.dgDropped.Load() }

// SetEndAckIdleForTest sets n's CloseWriteSync idle bound.
func SetEndAckIdleForTest(n *Node, d time.Duration) { n.endAckIdle = d }

// SetControlQueueForTest sets how many bytes of a connection's control
// messages may wait at n (maxCtlQueue).
func SetControlQueueForTest(n *Node, max int) { n.ctlQueue = max }

// TraceOnForTest is whether this build traces (-tags linktrace).
const TraceOnForTest = traceOn

// TraceMuteForTest records that s's side reads nothing from now on
// (spec/EndAckLeg.tla RMute; -tags linktrace).
func TraceMuteForTest(s *Session) {
	if traceOn {
		traceEA(s, "RMute")
	}
}

// StreamID is s's QUIC stream id (its datagram tag).
func StreamID(s *Session) int64 { return int64(s.stream.StreamID()) }

// AckFrequency is the ACK policy n's connections ask their peers for.
func AckFrequency(n *Node) *quic.AckFrequency { return n.qc.AckFrequency }

// CongestionControl is the congestion controller n's connections use.
func CongestionControl(n *Node) quic.CongestionControl { return n.qc.CongestionControl }

// EndDoneForTest is closed once s's wait for its peer's end has its
// answer (the peer's 'E' or 'A', endDone).
func EndDoneForTest(s *Session) <-chan struct{} { return s.ends.end }

// EndAnswerAfterCutForTest: s's connection ends its wait first
// (endDone, net.ErrClosed), then the peer's 'E' read before that end is
// handed to s (takeAnswer): the race of TestChainMiddleHopFaultsMixed's trace.
func EndAnswerAfterCutForTest(s *Session) {
	s.endDone(net.ErrClosed, "")
	s.takeAnswer(ctlEndAck, false)
}

// CloseConnForTest closes s's connection and returns its context's Done.
func CloseConnForTest(s *Session) <-chan struct{} {
	_ = s.c.q.CloseWithError(CodeDone, "test")
	return s.c.q.Context().Done()
}

// MarkResetForTest is a Reset's first step (reset set) before its
// failEnd: a concurrent Close's failEnd may run in between.
func MarkResetForTest(s *Session) { s.reset.Store(true) }

// ReadEOFAfterAckForTest is Read's io.EOF (readEOF) once a concurrent
// Close's or Reset's final word (ackWith) took the acknowledgement first.
func ReadEOFAfterAckForTest(s *Session) {
	s.ends.ackMu.Lock()
	s.ends.acked = true
	if traceOn {
		traceEA(s, "RClose") // the Close's final word this stands in for
	}
	s.ends.ackMu.Unlock()
	s.readEOF()
}

// SameConnForTest reports whether x and y are on one connection (one
// control stream).
func SameConnForTest(x, y *Session) bool { return x.c == y.c }

// SetAcceptingHook makes f run as a peer's stream arrived (stage
// "arrived") and after its preamble was read ("preamble"), before its
// session is counted; nil removes it.
func SetAcceptingHook(f func(stage string)) {
	if f == nil {
		testHookAccepting.Store(nil)
		return
	}
	testHookAccepting.Store(&f)
}

// DemuxVerified: the Demux's transport took q's address as validated by a
// token (quic.ClientInfo.AddrVerified).
func DemuxVerified(q *quic.Conn) bool { return slotOf(q.Context()).verified }
