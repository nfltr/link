// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"errors"
	"time"
)

// featureEndAck is feature bit 2 (WIRE.md sections 6 and 13): the side
// reads ENDACK frames and sends one when its reader takes the peer's half
// close (io.EOF), so the peer's CloseWriteSync returns once the far end's
// program read the session's whole stream, through any joins
// (spec/RelayedClose.tla ReadTruth: not at the Mux's
// receipt, after which the program may still fail).
const featureEndAck uint32 = 1 << 2

// ackWait is a half close's wait for the peer's ENDACK.
type ackWait struct {
	done  chan struct{}
	err   error
	empty bool // the stream carried no byte (emptyEnd)
}

// expectAck registers sid's wait for its ENDACK (m.mu not held), before
// the CLOSE is buffered, so the answer is never missed; empty: the session
// sent no byte (its writes ended with the half close).
func (m *Mux) expectAck(sid string, empty bool) *ackWait {
	w := &ackWait{done: make(chan struct{}), empty: empty}
	m.mu.Lock()
	if m.acks == nil {
		m.acks = map[string]*ackWait{}
	}
	m.acks[sid] = w
	m.mu.Unlock()
	return w
}

// ackDone ends sid's wait: nil at its ENDACK, else why it never comes.
func (m *Mux) ackDone(sid string, err error) { m.ackEnd(sid, err, false) }

// closeAck ends sid's wait at the peer's whole close f: closeAckErr, or
// nil when f was clean and the stream carried no byte (emptyEnd), also
// once the session was dropped here (both halves passed).
func (m *Mux) closeAck(f rxFrame) { m.ackEnd(f.SID, closeAckErr(f), f.Abort == nil && !f.Reset) }

func (m *Mux) ackEnd(sid string, err error, clean bool) {
	m.mu.Lock()
	w := m.acks[sid]
	delete(m.acks, sid)
	leaving := m.leaving
	m.mu.Unlock()
	if w == nil {
		return
	}
	if clean && w.empty {
		err = nil
	}
	w.err = err
	close(w.done)
	if leaving {
		m.leave()
	}
}

const endAckIdle = 30 * time.Second // the idle bound (Config.endAckIdle in tests)

// waitAck waits for w: nil at the ENDACK, even when the connection ended
// since; else the session's or the connection's end, or ErrEndAckIdle
// once nothing of the session was acknowledged for endAckIdle (checked
// every endAckIdle: it gives up within twice that after the last
// progress; a mute
// far end, or a hop's onward one: pings keep the connection up, they are
// no progress; spec/RelayedClose.tla AIdle, mutant
// liveness-counts-as-progress). It resets the session then.
func (s *Session) waitAck(w *ackWait) (err error) {
	if traceOn { // spec/TraceRelayedClose.tla ARet: CloseWriteSync's result
		defer func() { traceRCRet(s, err) }()
	}
	c := s.m.c
	t := time.NewTicker(c.endAckIdle)
	defer t.Stop()
	last := c.credit.progress(s.id)
	for {
		select {
		case <-w.done:
			return w.err
		case <-c.Done():
			select {
			case <-w.done:
				return w.err
			default:
			}
			traceRC(s.m, s.id, "A", "ADown")
			return syncEnded(c)
		case <-t.C:
			if p := c.credit.progress(s.id); p != last {
				last = p
				continue
			}
			select {
			case <-w.done:
				return w.err
			default:
			}
			traceRC(s.m, s.id, "A", "AIdle")
			traceRC(s.m, s.id, "Jout", "JIdle")
			s.m.ackDone(s.id, ErrEndAckIdle) // a leaving connection awaits it no more
			_ = s.Reset()
			return ErrEndAckIdle
		}
	}
}

// ErrEndAckIdle is CloseWriteSync's error when the far end acknowledged
// nothing of the session, its end included, for the idle bound (30 s):
// the session is reset.
var ErrEndAckIdle = errors.New("link: the far end acknowledged nothing of the session within the idle bound")

// HoldEndAck makes the caller send the session's ENDACK (AckEnd) once it
// passed the peer's end on: a join (peerlink.Join) on a hop (Config.Hop)
// acknowledges only what its onward peer acknowledged. A caller that
// holds and never calls AckEnd leaves the peer's CloseWriteSync to fail
// with ErrEndAckIdle.
func (s *Session) HoldEndAck() { s.heldAck.Store(true) }

// AckEnd sends the session's ENDACK once: the peer's half close was
// taken by this side's reader (io.EOF; a Close after every byte read),
// or passed on (a join's, HoldEndAck). Without end acknowledgements (WIRE.md section 13),
// or before the peer's half close, it sends nothing.
func (s *Session) AckEnd() {
	if s.m.c.muteEndAck {
		return
	}
	if !s.peerHalf.Load() {
		return
	}
	s.ackMu.Lock()
	if s.acked {
		s.ackMu.Unlock()
		return
	}
	if s.err.Load() == nil {
		s.acked = true
		if s.m.c.sendEndAck(s.id) == nil {
			_ = s.m.c.flush()
		}
	}
	paid := s.paid() // sent, or failed: none goes
	s.ackMu.Unlock()
	if paid {
		s.m.leave()
	}
}

// readEnd: a reader took the peer's half close (a clean io.EOF): the end
// of a session no join holds is acknowledged here (spec/EndAckLeg.tla
// REof, spec/RelayedClose.tla CEnd).
func (s *Session) readEnd() {
	if !s.heldAck.Load() {
		s.AckEnd()
	}
}

// ackAtClose: a Close after the reader took every byte but not yet the
// end acknowledges it (a reader that knows the stream's length; before
// the close, so the peer reads the ENDACK first). With a byte unread it
// does not: the peer's wait reads the close as a reset (closeAckErr).
func (s *Session) ackAtClose() {
	if s.heldAck.Load() || !s.q.Empty() {
		return
	}
	if !s.rmu.TryLock() { // a Read runs: it takes the end itself
		return
	}
	rest := len(s.rest)
	s.rmu.Unlock()
	if rest == 0 {
		s.AckEnd()
	}
}

// closeAckErr is how the peer's whole close ends this side's wait, its
// ENDACK not read first: never nil. A far end acknowledges an end its
// reader took before its close (readEnd, ackAtClose), so a close without
// one came before its program read the whole stream (or this side's FIN
// reached it): the end is not known delivered,
// ErrReset (as a TCP close with data unread is an RST; quiclink's 'A');
// an abort its own error (spec/EndAckLeg.tla RClose, spec/RelayedClose.tla
// CClose, mutant close-acks: a clean close read as the ENDACK).
func closeAckErr(f rxFrame) error {
	if f.Abort != nil {
		return f.Abort
	}
	return ErrReset
}

// closedFirst is CloseWriteSync's error once the peer closed the session
// whole before this side's FIN: the end is not known delivered, unless
// the stream carried no byte (emptyEnd).
func (s *Session) closedFirst() error {
	if e := s.err.Load(); e != nil {
		return *e
	}
	if !s.wrote.Load() { // emptyEnd
		return nil
	}
	return ErrReset
}

// emptyEnd: the peer's clean whole close loses nothing of a stream that
// carried no byte, so the wait for its end ends nil (as a TCP close(2) in
// FIN_WAIT_2 still ACKs a bare FIN; spec/EndAckLeg.tla EmptyClosed,
// NoFalseReset, spec/RelayedClose.tla RelayedCloseEmpty.cfg, mutant
// close-resets: relay-core TestConnIsANetConn/BasicIO's second Close read
// a reset); with a byte sent, ErrReset (closeAckErr).

// CloseWriteSyncReceived is CloseWriteSync that also reports the next
// hop's receipt: received runs once that hop's Mux read the CLOSE (the
// pong of a ping buffered with it), before the far end's ENDACK, which it
// then waits for (end acknowledgements). A join ends its hold at received,
// never at the ENDACK: two joins whose FINs cross each hold the end the
// other's ENDACK waits for (spec/HopHold.tla, mutant hold-until-ack).
// received does not run when the connection ended first, or once
// CloseWrite was called before (it is CloseWriteSync then).
func (s *Session) CloseWriteSyncReceived(received func()) error {
	synced, err := s.closeWrite(true)
	switch {
	case err != nil:
		return err
	case synced == nil:
		return s.CloseWriteSync()
	}
	err = waitSync(s.m.c, synced)
	if err == nil {
		received()
	}
	if w := s.ack.Load(); w != nil {
		return s.waitAck(w)
	}
	return err
}

// onwardTook waits until the peer took this side's half close: its
// ENDACK, or with no wait for one the pong of a ping after the close.
func (s *Session) onwardTook() error {
	if w := s.ack.Load(); w != nil {
		return s.waitAck(w)
	}
	return s.sync()
}

// nack tells a peer still waiting for this session's ENDACK, once the
// session ended here (both half closes passed), that it never comes: a
// reset of the sid (its wait ends with ErrReset). True when it sent one.
func (s *Session) nack() bool {
	if !closed(s.done) || !s.peerHalf.Load() || s.peerClosed.Load() && !s.finSent.Load() {
		return false
	}
	return s.sendNack()
}

// lateNack is nack for a Reset or AbortWith that ran while the second of
// the two half closes was still ending the session: its nack came before
// done closed (drop's last step), or before this side's CloseWrite noted
// its CLOSE (finSent), so it sent nothing; then it read peerClosed, and no
// reset of its own goes. Without this the peer's wait lasted its idle
// bound (spec/EndAnswer.tla Answered, mutant no-late-nack). A peer that
// closed whole waits for nothing: one half of the two never passed.
func (s *Session) lateNack() {
	if s.peerHalf.Load() && s.finSent.Load() {
		s.sendNack()
	}
}

// sendNack sends the reset that ends the peer's wait for this session's
// ENDACK, unless the end was acknowledged (or refused) already.
func (s *Session) sendNack() bool {
	s.ackMu.Lock()
	if s.acked {
		s.ackMu.Unlock()
		return false
	}
	s.acked = true
	if s.m.c.sendResetFrame(s.id) == nil {
		_ = s.m.c.flush()
	}
	paid := s.paid()
	s.ackMu.Unlock()
	if paid {
		s.m.leave()
	}
	return true
}

// owe counts s, as it is dropped, while its ENDACK is held (HoldEndAck: a
// join passes it on once its onward peer acknowledged) and not yet sent:
// a leaving connection closes only once it went (AckEnd) or never will
// (sendNack), never with it lost (Mux.leave; spec/HopHold.tla DrainR,
// TestLeavingConnectionWaitsForAHeldEndAck).
func (s *Session) owe() {
	if !s.heldAck.Load() || !s.peerHalf.Load() || !s.finSent.Load() || s.err.Load() != nil ||
		s.m.c.muteEndAck {
		return
	}
	s.ackMu.Lock()
	defer s.ackMu.Unlock()
	if s.acked || s.owed {
		return
	}
	s.owed = true
	s.m.mu.Lock()
	s.m.owed++
	s.m.mu.Unlock()
}

// paid ends owe's count (ackMu held, after the frame was buffered): true
// when it did, and the caller lets a leaving connection close (Mux.leave).
func (s *Session) paid() bool {
	if !s.owed {
		return false
	}
	s.owed = false
	s.m.mu.Lock()
	s.m.owed--
	s.m.mu.Unlock()
	return true
}
