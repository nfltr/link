# A formal model of link's sessions

`Link.tla` is a TLA+ model of the session protocol of WIRE.md (sections 5,
7, 9 and 12's answers) **as the Go code implements it**, model checked with
TLC (`make spec`). `Trace.tla` checks recorded runs of the real code
against the same model (`make spec-traces`): the Go tests run with
`-tags linktrace` write one JSON line per model action, and TLC must find a
behaviour of `Link` that takes exactly those steps.

This file is the design; it came before the spec and the recorder.

## TLC bounds: what "TLC passed" means

TLC explores every state of a configuration at the constants that file
sets, and only those: a pass says no behaviour violates a property at
these bounds, not that none does at larger ones (that would be a proof).
Each row is generated from the configuration (`scripts/spec-bounds.sh
write`); `make spec` and `make spec-invariants` fail on a row whose
constants differ from its file (`scripts/spec-bounds.sh check`).

<!-- spec-bounds: begin (scripts/spec-bounds.sh write) -->
| configuration | bounds (CONSTANTS) |
|---|---|
| `AckFrequency.cfg` | N = 6, T = 2, R = 3, MAD = 2, S = 3, Reorder = 2, Lossy = {2}, Imm = {5}, Horizon = 6, TS = 0 |
| `AckFrequencyDeep.cfg` | N = 6, T = 2, R = 3, MAD = 2, S = 3, Reorder = 3, Lossy = {2}, Imm = {}, Horizon = 6, TS = 0 |
| `AckFrequencySteady.cfg` | N = 8, T = 1, R = 2, MAD = 2, S = 2, Reorder = 1, Lossy = {5}, Imm = {}, Horizon = 4, TS = 5 |
| `AckRanges.cfg` | N = 7, K = 2, T = 1, Lossy = {4} |
| `AutoWindow.cfg` | Total = 12, W0 = 2, MaxW = 4 |
| `CreditGrow.cfg` | Sids = {1, 2}, W = 2, Max = 4, G = 3, Total = 3, Q = 1 |
| `CreditGrowOne.cfg` | Sids = {1}, W = 2, Max = 4, G = 10, Total = 10, Q = 1 |
| `CreditGrowTurn.cfg` | Sids = {1, 2}, W = 2, Max = 4, G = 3, Total = 3, Q = 1 |
| `CreditGrowWide.cfg` | Sids = {1, 2}, W = 2, Max = 4, G = 3, Total = 4, Q = 1 |
| `CreditWaiters.cfg` | Waiters = {1, 2, 3}, Need <- CfgNeed, K = 2, W = 8 |
| `CreditWaitersLive.cfg` | Waiters = {1, 2, 3}, Need <- CfgNeed, K = 2, W = 8 |
| `DirectPath.cfg` | Total = 3, W = 2, MaxW = 2, MaxDie = 1, MaxPunch = 1, MaxMoves = 2, MaxAbort = 0, MaxRebind = 0, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 0, AppSteps = FALSE, MaxVanish = 0 |
| `DirectPathClose.cfg` | Total = 2, W = 2, MaxW = 2, MaxDie = 1, MaxPunch = 0, MaxMoves = 0, MaxAbort = 1, MaxRebind = 0, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 0, AppSteps = TRUE, MaxVanish = 1 |
| `DirectPathGrow.cfg` | Total = 4, W = 1, MaxW = 2, MaxDie = 0, MaxPunch = 1, MaxMoves = 1, MaxAbort = 0, MaxRebind = 0, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 0, AppSteps = TRUE, MaxVanish = 0 |
| `DirectPathNetChange.cfg` | Total = 2, W = 2, MaxW = 2, MaxDie = 0, MaxPunch = 1, MaxMoves = 2, MaxAbort = 0, MaxRebind = 0, MaxNetChange = 1, Monitor = TRUE, Timers = FALSE, Proof = 0, AppSteps = FALSE, MaxVanish = 0 |
| `DirectPathNetChangeTimers.cfg` | Total = 2, W = 2, MaxW = 2, MaxDie = 0, MaxPunch = 1, MaxMoves = 2, MaxAbort = 0, MaxRebind = 0, MaxNetChange = 1, Monitor = FALSE, Timers = TRUE, Proof = 0, AppSteps = FALSE, MaxVanish = 0 |
| `DirectPathProof.cfg` | Total = 2, W = 2, MaxW = 2, MaxDie = 1, MaxPunch = 1, MaxMoves = 1, MaxAbort = 0, MaxRebind = 0, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 1, AppSteps = FALSE, MaxVanish = 0 |
| `DirectPathRebind.cfg` | Total = 2, W = 2, MaxW = 2, MaxDie = 0, MaxPunch = 1, MaxMoves = 2, MaxAbort = 0, MaxRebind = 1, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 0, AppSteps = FALSE, MaxVanish = 0 |
| `DirectPathReset.cfg` | Total = 2, W = 2, MaxW = 2, MaxDie = 1, MaxPunch = 1, MaxMoves = 1, MaxAbort = 1, MaxRebind = 0, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 0, AppSteps = FALSE, MaxVanish = 0 |
| `DirectPathWide.cfg` | Total = 3, W = 2, MaxW = 2, MaxDie = 1, MaxPunch = 2, MaxMoves = 2, MaxAbort = 0, MaxRebind = 0, MaxNetChange = 0, Monitor = FALSE, Timers = FALSE, Proof = 0, AppSteps = FALSE, MaxVanish = 0 |
| `EndAckLeg.cfg` | K = 2, Kind = "link" |
| `EndAckLegQuic.cfg` | K = 2, Kind = "quic" |
| `EndAnswer.cfg` | (none) |
| `HopHold.cfg` | SeqApp = {}, ConcApp = {}, DrainR = FALSE |
| `HopHoldConc.cfg` | SeqApp = {}, ConcApp = {"R"}, DrainR = FALSE |
| `HopHoldDrain.cfg` | SeqApp = {}, ConcApp = {"R"}, DrainR = TRUE |
| `HopHoldSeq.cfg` | SeqApp = {"R"}, ConcApp = {}, DrainR = FALSE |
| `Join.cfg` | N = 2 |
| `JoinClose.cfg` | K = 2 |
| `Link.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCCredit, Drain = {}, Ends = {0, 1, 2}, MaxOut = 6, MaxPings = 0, Crash = 1, MaxSess = 1 |
| `LinkBoth.cfg` | Sids = {1, 2}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCBoth, Drain = {}, Ends = {1}, MaxOut = 3, MaxPings = 0, Crash = 0, MaxSess = 2 |
| `LinkCrash.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCCrash, Drain = {}, Ends = {0, 1, 2}, MaxOut = 4, MaxPings = 0, Crash = 1, MaxSess = 1 |
| `LinkCut.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCCut, Drain = {"l"}, Ends = {3, 5}, MaxOut = 4, MaxPings = 0, Crash = 0, MaxSess = 1 |
| `LinkCutHalf.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCCut, Drain = {"l"}, Ends = {1, 3, 5}, MaxOut = 4, MaxPings = 0, Crash = 0, MaxSess = 1 |
| `LinkDeaf.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Deaf <- MCDeaf, Chunk = 2, NoSid = 0, MaxBytes <- MCCut, Drain = {"l"}, Ends = {5}, MaxOut = 4, MaxPings = 0, Crash = 0, MaxSess = 1 |
| `LinkDrain.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCDrain, Drain = {"l"}, Ends = {0, 1}, MaxOut = 4, MaxPings = 1, Crash = 0, MaxSess = 1 |
| `LinkRefuse.cfg` | Sids = {1}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCRefuse, Drain = {}, Ends = {0, 3}, MaxOut = 3, MaxPings = 0, Crash = 0, MaxSess = 1 |
| `LinkSess.cfg` | Sids = {1, 3}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCDrain, Drain = {}, Ends = {0, 3}, MaxOut = 3, MaxPings = 0, Crash = 0, MaxSess = 1 |
| `LinkSessHalf.cfg` | Sids = {1, 3}, Owner <- MCOwner, Win <- MCWin, Chunk = 2, NoSid = 0, MaxBytes <- MCDrain, Drain = {}, Ends = {1}, MaxOut = 3, MaxPings = 0, Crash = 0, MaxSess = 1 |
| `Liveness.cfg` | Iv = 2, To = 4, Late = 1, Rtt = 3, Gap = 1, Sleeps = 0, Horizon = 16 |
| `LivenessStarve.cfg` | Iv = 2, To = 4, Late = 1, Rtt = 1, Gap = 1, Sleeps = 2, Horizon = 16 |
| `Pool.cfg` | Ids = {1, 2, 3}, Opens = {1}, Min = 1, Max = 1, Cap = 1, MaxEnv = 2 |
| `PoolClient.cfg` | Ids = {1, 2}, Opens = {1, 2}, Min = 0, Max = 2, Cap = 1, MaxEnv = 0 |
| `PoolClientWake.cfg` | Ids = {1, 2}, Opens = {1, 2}, Min = 0, Max = 1, Cap = 1, MaxEnv = 1 |
| `PoolDrain.cfg` | Ids = {1, 2, 3, 4}, Opens = {}, Min = 2, Max = 2, Cap = 1, MaxEnv = 2 |
| `PoolGrow.cfg` | Ids = {1, 2, 3}, Opens = {1}, Min = 1, Max = 2, Cap = 1, MaxEnv = 1 |
| `PoolWide.cfg` | Ids = {1, 2, 3, 4}, Opens = {1, 2}, Min = 1, Max = 2, Cap = 1, MaxEnv = 1 |
| `QuicDrain.cfg` | MaxA = 2, MaxB = 1 |
| `QuicWatch.cfg` | Iv = 8, To = 16, KA = 0, Rtt = 6, Late = 1, B = 96, Sleeps = 0, MinSleep = 0, MaxSleep = 0, Horizon = 48, Acks = FALSE |
| `QuicWatchAcks.cfg` | Iv = 8, To = 16, KA = 0, Rtt = 6, Late = 1, B = 96, Sleeps = 2, MinSleep = 0, MaxSleep = 6, Horizon = 40, Acks = TRUE |
| `QuicWatchLoad.cfg` | Iv = 8, To = 16, KA = 0, Rtt = 6, Late = 1, B = 96, Sleeps = 8, MinSleep = 2, MaxSleep = 3, Horizon = 60, Acks = FALSE |
| `QuicWatchPTO.cfg` | Iv = 8, To = 16, KA = 12, Rtt = 6, Late = 1, B = 96, Sleeps = 0, MinSleep = 0, MaxSleep = 0, Horizon = 52, Acks = FALSE |
| `QuicWatchStarve.cfg` | Iv = 8, To = 16, KA = 0, Rtt = 6, Late = 1, B = 30, Sleeps = 1, MinSleep = 6, MaxSleep = 12, Horizon = 44, Acks = FALSE |
| `QuicWatchStops.cfg` | Iv = 8, To = 16, KA = 0, Rtt = 6, Late = 1, B = 96, Sleeps = 2, MinSleep = 0, MaxSleep = 5, Horizon = 28, Acks = FALSE |
| `RelayedClose.cfg` | K = 2, W = 2, Chained = FALSE |
| `RelayedCloseEmpty.cfg` | K = 0, W = 1, Chained = FALSE |
| `RelayedCloseReset.cfg` | K = 2, W = 1, Chained = TRUE |
| `SessionRead.cfg` | Readers = {1, 2}, Slices = 2, Copier = 0, WCopier = 0, Pumps = FALSE |
| `SessionReadPump.cfg` | Readers = {1, 2}, Slices = 2, Copier = 2, WCopier = 0, Pumps = TRUE |
| `SessionReadPumpWriteTo.cfg` | Readers = {1, 2, 3}, Slices = 2, Copier = 2, WCopier = 3, Pumps = TRUE |
| `SessionReadWriteTo.cfg` | Readers = {1, 2}, Slices = 2, Copier = 2, WCopier = 0, Pumps = FALSE |
| `SessionReadWriteTos.cfg` | Readers = {1, 2, 3}, Slices = 2, Copier = 2, WCopier = 3, Pumps = FALSE |
| `SessionWrite.cfg` | Writers = {1, 2}, Sets = 2 |
<!-- spec-bounds: end -->

## What is modelled

Two sides, `d` (the dialer) and `l` (the listener), joined by one
connection: an ordered queue of frames each way (`out[p]`, what `p` sent
and the peer has not read yet). The queue stands for `Conn.wbuf` and the
network together: frames are appended under `wmu` in the order they go out,
and TCP keeps that order, so one FIFO per direction is exact.

Per side `p` and session `s`:

| variable | Go | meaning |
|---|---|---|
| `cr[p][s]` | `Credit.sessions[s]` (`sessionCredit`) | `on` (known to the Credit), `n` (send credit), `held`, `cons` |
| `ss[p][s]` | `Mux.sess[s]` (`Session`) | `st` (`none`, `open`, `gone`), `wfin` (`halfClosed`), `rfin` (`peerHalf`), `pclosed` (`peerClosed`), `q` (bytes queued unread), `acc` (answered, FeatureChain) |
| `pend[p][s]` | a `Session.Write` between `acquire` and `sendData` | credit taken, frame not yet buffered |
| `wt[p][s]` | a frame in `frameWaitLocked`, wmu let go | `data` or `open`: checked by its sender, waiting for room or its turn |
| `gpend[p][s]` | `Credit.Consumed` between its unlock and `grant` | a window update decided, not yet buffered |
| `ga`, `sentGA`, `peerGA`, `drained`, `leaving` | `Conn.goingAway`, `goAwayAt`, `peerGoAway`, `drained`, `Mux.leaving` | GOAWAY state |
| `pong[p]` | `Conn.pong` | the latest ping to answer (0 none, 1 before GOAWAY, 2 after) |
| `closed[p]`, `down[p]` | `Conn.Close` ran; `Mux.close` ran (Serve returned) | the connection's end, in two steps |

## What is abstracted

- Bytes are counts, never contents: the order of bytes inside one session
  is TCP's and the queue's, not the protocol's. A frame carries a count.
- Small sizes for model checking (`MCLink.tla`): each side's window `W`
  = 4 (WIRE.md's `window`), the most taken at once `Chunk` = 2
  (`MaxChunk`; `MinWindow` is 2 x `MaxChunk`), the grant threshold
  `W / 4`, a bound on the bytes each side writes on each session. Two
  configurations keep each check to minutes: `Link.cfg`, one
  session, the dialer writes 6 bytes through the window of 4, every close
  code, a side may close its connection abruptly; `LinkDrain.cfg`, one
  session the dialer opens, no data, GOAWAY from the listener (crossing
  the OPEN or not), the drain deadline's abort and a liveness ping.
  Trace validation runs the same actions with the real sizes (the trace's).
- Session ids: one per session, never reused (a `Mux` picks fresh
  uvarints); `Owner[s]` is the side that opens `s` (odd ids the dialer's).
  An open of an id the receiver keeps credit for is a protocol error
  (WIRE.md section 5; `reopen-known` puts the sender's reuse back).
  A `Conn` caller's own `Credit.Open` before its `SendOpen` is no session
  (`ss` stays `none` until the OPEN): the code's check is `Credit.inUse`,
  credit the link opened, not any credit.
- `max_sessions` (`MaxSess`, the same both ways): a side counts its own
  sessions by their credit; `RecvOpen` flags an open past it (`ErrFull`).
  The write scheduler's tickets are not modelled: a frame that waits may be
  overtaken by any other. Their one order the design relies on, a CLOSE
  or ABORT that took its place in line before an OPEN goes out before it,
  is modelled as `OpenCheck` waiting until no close of this side is
  pending (a trace in which an OPEN checks while a close waits would be
  rejected: no test does).
- Not modelled: the handshake, message frames,
  write deadlines (`refund`), `Join`/`Pump`, the chain's hop counts and
  refusals other than GOAWAY's, liveness timers (a ping may be sent at
  any time; a dead peer is the connection closing).
- A connection ends in two logged steps: `Close(p, k)` (`Conn.Close`: the
  peer still reads the first `k` frames of `out[p]`, all of them after a
  graceful `closeFlushed`; frames `p` buffers after it are lost) and
  `Down(p)` (`Mux.close`: Serve returned, every session at `p` is cut).
  Between them `p` may still apply frames (its read-ahead buffer).

## Actions and the Go they model

| action | Go (where the trace event is written) |
|---|---|
| `OpenCheck(p, s)` | `Conn.sendOpen`'s checks (GOAWAY, id, count), the credit started, then the OPEN waits (trace `OpenWait`) |
| `OpenBuffer(p, s)`, `OpenRefused(p, s)` | the GOAWAY checked again after the wait: the OPEN buffered (trace `Open`), or `ErrGoAway` and the credit undone (trace `OpenRefused`) |
| `Open(p, s)` | the check and the OPEN at once, one that did not wait (Trace.tla only) |
| `Accept(p, s)` | `Conn.sendAccept`, `Conn.acceptLocked` |
| `Acquire(p, s, n)` | `Credit.acquire` (credit taken) |
| `SendCheck(p, s)` | `Conn.sendData`'s check of the write side and the credit, then the frame waits (trace `SendWait`) |
| `SendBuffer(p, s)` | `Conn.frameWaitLocked`: the check again after the wait, the frame buffered (trace `SendData`, logged by that check: `Credit.sendable`) |
| `SendData(p, s)` | the two at once, a frame that did not wait: checked again just before it is buffered (C12; Trace.tla only) |
| `Refund(p, s)` | `Credit.refund` (a `Write`'s credit given back, nothing sent: its write side closed, its credit ended or its deadline passed) |
| `CloseWrite(p, s)` | `Session.CloseWrite` (and `CloseWriteSync`): `closeWrite` -> `Conn.sendClose` code 1, in two steps: `CloseWriteMark` (`halfClosed` set) and `CloseWriteSend` (the CLOSE buffered, `finSent`; review r2 LinkSession 1). Trace.tla takes the two as one (`Close` code 1) |
| `Drop(p, s)` | `Mux.drop` after `closeWrite`'s CLOSE ended both halves (trace `Drop`): the session leaves `Mux.sess`; its credit went with the CLOSE (`Credit.halfClosed`) |
| `LateAbortForget(p, s)`, `LateAbortSend(p, s)` | `Session.Abort`/`AbortWith` of a session already gone at `p`: `Conn.sendAbort` (trace `Forget` 3, `Close` 3) forgets nothing more and buffers an ABORT the peer drops (Trace.tla only) |
| `RefuseMark(p, s)` | `Session.AbortWith`/`answer`'s refusal: `ans` taken, the credit forgotten (`Credit.forget` code 4, trace `Forget` 4); its ABORT then is `End` (trace `Close` 4) |
| `Closing(p, s, code)` | `Conn.sendClose` (code 0 from `Session.Close`, 2 from `Session.Reset`) and `Conn.sendAbort` (3, from `Session.Abort`/`AbortWith`): the credit forgotten (`Credit.forget`) |
| `End(p, s)` | the same, once the CLOSE/ABORT is buffered (it may wait for room between the two) |
| `Read(p, s, k)` | a pop of the session's queue -> `Credit.Consumed` |
| `SendWindow(p, s)` | `Credit.Consumed`'s `grant` -> `Conn.sendWindow` |
| `GoAway(p)` | `Conn.goAway` (from `Mux.goAway`) |
| `Ping(p)`, `Pong(p)` | `Conn.control` (`ping`, `keepAlive`'s answer, a waiting pong replaced) |
| `Recv(p)` | `Conn.recv`/`Conn.next` for each frame type, then `Mux.serve`/`Mux.data` |
| `CloseConn(p, k)` | `Conn.Close` (first call) |
| `Leave(p)` | `Mux.leave` -> `closeFlushed` (the leaving side's frames all go out) |
| `Down(p)` | `Mux.close` |
| `DrainPing(p)`, `LeaveWhenDrained(p)`, `EOFClose(p)`, `Crashed(p)` | `Ping(p, 1)` after the GOAWAY (`Mux.goAway`'s ping), `Leave` once drained, `CloseConn` when the peer's end was read (`Conn.recv`'s EOF), `CloseAt` at any point (a crash: the environment) |
| `DrainAsk(p)` | `Mux.goAway` before its GOAWAY has room: the deadline's timer runs (trace `DrainAsk`) |
| `CutBegin(p, q)`, `CutWait(p)` | `Mux.cut`'s first call (`cutting` set, the snapshot `q` of `Mux.sess` under `m.mu`; trace `Cut`, n: its size) and the second (it waits for `cutEnded`; trace `CutWait`) |
| `CutForget(p, s)`, `CutSend(p)` | the cut's goroutine: `Conn.sendAbort` of each session of the snapshot (`cutAbort`): the credit forgotten (trace `Forget` 5), then the ABORT buffered (`DDL`; trace `Close` 5) |
| `CutFlush(p)`, `CutClose(p)` | `closeFlushed` once every ABORT is buffered (trace `Leave`); the cut's closes: at once with no ABORT to send, at closeFlushed's 1 s or the cut's 2 s (trace `ConnClose`) |
| `CutEnd(p)`, `CutReturn(p)` | the connection closed: `cutEnded` closed (trace `CutEnd`); a call of cut returns (trace `CutRet`) |
| `Terminated` | no code: the end states TLC's deadlock check allows |

The receive side applies a frame in one step (`Conn.recv` and the `Mux`
that follows on the same goroutine); the trace event is written by
`Conn.recv`/`Conn.next`. The app-side steps that the code does under two
locks (`Write`: credit, then the frame; `Consumed`: the count, then the
window frame) are two actions, so other steps can fall between them as
they can in Go.

## Invariants

1. **Credit.** A sender never takes more than the peer's window: for a
   session both sides know, `n + pend + data in flight + held at the peer
   + gpend at the peer + window updates in flight = W` (`Conservation`);
   `0 <= n <= W` (`CreditBounds`); the receiver never sees data past its
   window or a window update past its own window (`ErrCredit` never
   happens: `NoProtocolError`).
2. **No data after FIN.** A side never receives data for a session after
   that direction's half-close (it would be dropped by a closed queue).
3. **FIN never overtakes data.** When a close (half or whole) arrives, the
   receiver has queued every byte the peer sent on the session before it
   (a close frame carries `at`, the bytes its sender had sent on the
   session; the receiver has queued exactly that many).
4. **GOAWAY.** After a side read the peer's GOAWAY it opens nothing; an
   open that arrives after the receiver's drain barrier (the pong of the
   ping it sent after its GOAWAY) or after the peer's GOAWAY never happens
   (the code refuses it with a reset: a refused crossed open is an error).
   An OPEN read once the drain deadline's cut began is refused
   (CodeDraining); once the write side shut, every session the peer opened
   that this side read before has its end on the way (`OpensAnswered`,
   "The crossed open's refusal").
5. **Buffers.** A session's queue holds at most the receiver's window,
   and at most the bytes still charged to it (`QueueWithinHeld`): why
   `bytequeue.Push` never waits in the receive loop.
6. **FeatureChain answers.** The opener never receives the accepter's
   data before its ACCEPT, nor a second ACCEPT.
7. **Deadlock.** TLC's deadlock check: a state with nothing enabled is
   only an end: both sides down, or an idle connection (no session open,
   no frame on the way, no write, window update, close or pong pending).

Each protocol error is recorded in `err` by the receive step that would
return `ErrCredit`/`ErrFrame` or break 2-4, so one invariant,
`NoProtocolError` (`err = {}`), names which broke.

## Liveness (weak fairness on every step that is not the application's)

- A session ends at both sides once both applications ended it (Close,
  Reset or CloseWrite each), or once the connection is down.
- A connection that one side closed goes down on both sides.
- A side that sent GOAWAY closes the connection once every session at
  both sides ended.

## Mutants

`make spec-mutants` checks each `Mutant` value on `Link.cfg` (and
`open-after-goaway` on `LinkDrain.cfg`) and passes only when TLC reports a
violation for each. Its checks (mutants, witnesses, trace fixtures) run
`SPEC_JOBS` (default 4) at a time, one TLC worker each, the next starting
as soon as any one ends; `make spec-invariants` runs Link's configurations
beside the other models, `Pool.cfg` and `PoolGrow.cfg` a
third group beside both; make ci runs the two as jobs of
their own. Checks that need no more run on smaller constants derived in
`scripts/spec.sh`: `Link.cfg` without its crash (`Crash = 0`, a tenth of the
states; `WitnessLost`, `CleanEndReceived` and `lost-as-eof` need the crash
and keep `Link.cfg`), `RelayedClose.cfg` with `K = 1`, `DirectPath.cfg` with
`Total = 2`; each mutant there is still caught and each witness reached,
and `make spec-invariants` checks every invariant on the full ones:

- `fin-skips-queue`: a close goes ahead of the frames buffered before it
  (the FIN overtakes data);
- `grant-early`: a window update counts bytes not yet read (credit past
  the window);
- `open-after-goaway`: a side opens after it read the peer's GOAWAY;
- `write-race`: `Conn.sendData` does not look at the write side or the
  credit, so a `Write` that took credit before a `CloseWrite` or `Close`
  of another goroutine sends after its FIN (finding 1, the code before
  its fix).
- `drop-forgets-late` (`LinkSessHalf.cfg`): a CLOSE that ends both
  halves leaves the credit to the drop after it (the code before): the peer opens again on reading it, past max_sessions;
- `open-after-goaway-unanswered` (`LinkCut.cfg`): an OPEN read after
  the cut's snapshot runs (the code before) and gets
  no ABORT (`OpensAnswered`); `shut-before-refusal` (`LinkCut.cfg`): the
  write side shuts with a refusal still to buffer;
- `goaway-reason-dropped`, `goaway-reason-mixed` (`LinkDrain.cfg`, caught
  by Link's `GoAwayReasonRead`): the receiver of a GOAWAY keeps no reason
  (an old peer's "unknown"), or its own instead of the peer's;
- `turns-no-recheck`, `open-no-recheck`, `abort-forget-early`,
  `reopen-known`, `release-early`: the review's F1, F2, F3, F5 and F6
  ("Review findings").

## The code against the specs: state map, code mutants, every test traced (2026-12-06)

- **State map** (`make check-spec-map`, in make ci): `STATEMAP.md` has a
  row for every frame type, state constant and field of the structs that
  hold a session's, path's or stream's state (link, pathswitch, peerlink,
  quiclink): the spec's action or variable for it, `none:` and why it is
  not protocol state, or `gap:` and what the spec lacks (five, listed
  there). `TestSpecStateMap` fails on a new one without a row.
- **Code mutants** (`make spec-mutants`, after the TLA+ mutants):
  `code-mutants.txt` changes one condition in the code of each traced
  action (`Trace*.tla`); the tests it names must fail with it in, after
  a control run passes without it. Actions no code of this repository
  takes (the test harness's and the network's, quic-go's) are `env`
  lines; `TestCodeMutantsApply` fails on a traced action with neither. A
  known survivor is an `open` line (a finding: why it survives).
- **Every test traced** (`make spec-traces`, `scripts/spec.sh traces-all`):
  each test of link, peerlink, pathswitch and quiclink runs with every
  recorder on (then again with `LINKTRACE_GROW` alone: the others fix
  the windows), several tests at once, each in a directory of its own;
  identical traces are checked once, and of a test's distinct traces per
  model the `TRACE_ALL_MAX` (1) longest (then the least cksum) by TLC,
  `TLC_JOBS` (the job's CPUs, `scripts/jobcpus.sh`: GOMAXPROCS, cpu.max,
  nproc) at once. A rejected trace fails the run (exit 1); a check killed
  past `TRACE_ALL_TLC_TIMEOUT` (300 s) is no verdict (exit 75, named, also
  in `$CI_NO_VERDICT`): a check starved at load 50 is not a reject. The
  line gives each trace's length: one over `TRACE_ALL_LONG` (100000) lines
  never finishes; make its test send less.
  The summary counts the distinct traces not checked, prints the
  (test, checker, argument) pairs checked (count, cksum, list: the same
  for two runs of one commit; the traces of racing tests differ) and
  names the tests that wrote none. `scripts/traces-all_test.sh` tests
  these verdicts. `untraced.txt` names the tests that cannot run traced
  and why (allocation and layout tests of the default build). quiclink's
  ACK traces (`-tags quicacktrace`) are `traces`' only.

## The session interface (LinkSession.tla, 2026-11-02)

`LinkSession.tla` is what a layer above link may assume of its sessions
(the guarantees the README's "What a session guarantees" lists), small
enough to read in a minute; `Link.tla` refines it. A layer above (`Pool.tla`
here, relay-core's specs) models link only by these guarantees, never by
`Link.tla`'s frames. The interface is a transition constraint: its `Next`
allows any step in which every guarantee holds, so one step of `Link`
(a receive that ends a session and types its end) is one step of it.

| guarantee (`LinkSession.tla`) | what it says | broken in Link.tla by (`make spec-mutants`, refinement only) |
|---|---|---|
| `GSessions` | an id goes none, open, gone, once (never reused); the opener opens only before GOAWAY (a failed Open, ErrGoAway or the connection's end, is none to gone); the peer's end opens only an id its opener opened; a session ends with a reason (its own whole close, a FIN each way, the peer's Close or reset, the connection's end) | `open-after-goaway`, `open-no-recheck` |
| `GWrites` | writes only on a session opened here whose write side is not ended (no data after FIN, Close or reset); credit: the bytes written that the peer's reader has not taken are at most the peer's window | `write-race`, `turns-no-recheck` (data after FIN); `grant-early`, `release-early` (past the window) |
| `GReads` | a reader gets a prefix of what the peer wrote (in order), at most its window unread, nothing after its end | (a consequence of `GWrites` in Link) |
| `GEnds` | a writer's end is typed once (`fin`, then perhaps `close` or `reset`); a reader's end is `eof` only after every byte the peer wrote before its FIN or Close, `reset` only from the peer's Reset or Abort, `lost` only with the connection's end, `here` only from this side's own Reset, Abort or Refuse, and always from it when the reader had no end yet (`shut` typed `close` or `reset`) | `fin-skips-queue` (EOF before the data), `abort-as-fin` (a reset read as EOF), `lost-as-eof` (a cut session read as EOF), `local-abort-eof` (a session this side reset or aborted read as a clean end: the code before LINKABORT; witness `WitnessHere`) |
| `GConn` | GOAWAY and the connection's end are final; the end ends every session at that side; no protocol error | `abort-forget-early` (open past max_sessions), `reopen-known` (open of an id in use): both only as a protocol error |

The mapping (`MCLink.tla`, `LS`): `st` is `Mux.sess`'s state, `w` the
bytes buffered (`sent`), `d` the bytes queued for the reader (`dlv`), `c`
those it took (`dlv - q`); `wend`, `shut` and `rend` come from two history
fields of a session (`code`: the code of this side's last close, a reset
kept over a later Close; `got`: the first close received while it was
open; `own`: this side's application Reset, Abort or Refuse, `here` when
it ended the reader first, `Session.endHere`, else `after`) and `down`; `fault` is `err # {}`. History only: no action of Link
reads them, so they change no behaviour (the state count grows by the
states they tell apart).

`make spec` checks `Refines` (`PROPERTY Refines`) on `Link.cfg`,
`LinkDrain.cfg` and `LinkSess.cfg` (`Crash = 0`) and on `LinkCrash.cfg`
and `LinkSessHalf.cfg`;
`make spec-invariants` (CI) only on `LinkCrash.cfg`, where it costs
seconds (on the three it tripled CI's run); `make
spec-nightly` on `Link.cfg` with its crash. `make
spec-mutants` checks each mutant above with `Refines` alone (every
invariant of Link left out), the two mutants that exist only for the
interface (`abort-as-fin`: `End` sends a Reset or Abort as a Close;
`lost-as-eof`: `Down` hands a cut session's reader `io.EOF`), and the
witnesses (each must be violated, so the guarantees constrain steps Link
takes): `WitnessEof`, `WitnessReset`, `WitnessLost` and `WitnessCredit`
(a writer past one window: credit came back) on `Link.cfg`,
`WitnessRefused` (an open refused by GOAWAY) on `LinkDrain.cfg`.

GOAWAY's reason (WIRE.md section 9): `GoAway(p, w)` sends the reason `w`
on the frame (each side's distinct in the model, `Why`; a later GOAWAY
carries the first's), the receive keeps it in `gaWhy[p].r`, and Link's
invariant `GoAwayReasonRead` (on `LinkDrain.cfg`, `LinkCut.cfg`,
`LinkCutHalf.cfg`) says the reason a side read is the one its peer sent,
never none. Witness `WitnessGoAwayReason` (a reason read) on
`LinkDrain.cfg`. Traces log it as `GoAway`'s and the goaway `Recv`'s `n`;
`Trace.tla` holds the read one to the frame's. The reason changes no
other step: GOAWAY's effects (no new opens, the drain) are as before.

Assumptions and code (the drift check's table for this interface):

| assumption | source |
|---|---|
| a connection is one ordered, reliable byte stream each way until it ends (TCP, TLS over it, QUIC's stream in quiclink) | RFC 9293 section 3.1; WIRE.md section 1 |
| a process that dies ends its connections (its peer reads an error or nothing: the dead-peer bound) | `Liveness.tla` |

| guarantee | Go |
|---|---|
| ordered, reads | `mux.go` (`Session.Read`, `Mux.data`), `internal/bytequeue` |
| credit | `credit.go` (`Credit`), `conn.go` (`sendData`, `frameWaitLocked`) |
| ends | `mux.go` (`CloseWrite`, `Close`, `Reset`, `end`, `Mux.close`), `chain.go` (`AbortWith`), `conn.go` (`sendClose`, `sendAbort`, `recv`) |
| GOAWAY, ids | `conn.go` (`sendOpen`, `GoAway`), `mux.go` (`Mux.Open`) |
| GOAWAY's reason | `goaway.go` (`goAwayBody`, `parseGoAwayReason`), `conn.go` (`goAway`, `recv`, `goAwayErr`), `mux.go` (`DrainReason`) |
| dead peer | `conn.go` (`keepAlive`) |

Timed and liveness guarantees are not in the transition constraint:
the dead-peer bound is `Liveness.tla`'s `DetectBound` (Interval + Timeout
+ 2 x Late, tight) and `NoFalseDead`, and the ends of sessions and
connections are `Link.tla`'s `SessionsEnd`, `ConnEnds` and `DrainEnds`
(`make spec`). The interface sees their effect: a connection that ends
ends its sessions `lost`.

What `Pool.tla` assumes is this interface: a connection's end ends its
sessions with an error (`GConn`, `rend = "lost"`), an open is refused once
either side sent GOAWAY (`GSessions`), and the side that sent GOAWAY closes
the connection once its sessions ended (`DrainEnds`).

Not in the interface, on purpose: that a session that ended cleanly at a
side (both halves closed) had its tail received by the peer. `CloseWrite`
after the peer's FIN ends the session at once (`Mux.drop`) while this
side's CLOSE and the bytes before it may still be in the write buffer;
a connection that dies then cuts the peer's end (`lost`) after this
side's application saw a clean end, as TCP's close does. relay-core's
frame streams give that guarantee (`NoSilentLoss`, their end
acknowledgement); a layer that needs it over link waits for an answer of
the peer's application, or syncs after its CloseWrite (`Session.sync`: a
ping after the FIN, answered: the peer's Mux read it), as `peerlink.join`
does ("Join's clean end" below). `CloseWrite`'s result is not that
guarantee either: an error says its CLOSE could not be written (the
connection's writes failed or it closed: the peer reads `lost`), nil only
that it was buffered (finding F9).

A Close after `Mux.cut`'s abort (the drain deadline) sends a CLOSE after
the ABORT and a CloseWrite a half CLOSE (`Session.Close`'s `once` and `halfClosed` are not spent by `cut`); the peer
ignores it (the session is gone there) and the writer's end stays typed
as the reset. Harmless; the model has it (`End` and `CloseWrite` keep `code`).

**Finding I1 (spec): `Link.cfg`'s crash was never
taken.** `Crashed` set `crashes' = crashes + 1` while `CloseConn`, which
it called, left `crashes` unchanged: the conjunction was never true, so
no connection ever closed in `Link.cfg` (it has no GOAWAY, the other way
to an end) and its invariants, `ConnEnds` and `SessionsEnd` were checked
only on connections that never end. Found by the interface's witness
`WitnessLost` (never violated: no session ever ended `lost`). Fixed:
`Crashed` counts on `CloseAt`, the close itself; `WitnessLost` guards it.
Severity: medium (a vacuous part of the model, not a code bug: the
connection's end was checked by `LinkDrain.cfg`'s drain and the traces).
`make spec` runs `Link.cfg` with `Crash = 0`; `make spec-invariants` (CI)
leaves it to `make spec-nightly` (4.6 million states, its long pole), and `make spec-mutants` runs its mutants and witnesses.
With the crash taken, invariants and `Refines` hold on `Link.cfg`
(checked once, 2026-11-02: 87,768,000 states, 20,031,413 distinct, depth
43, 51 min with 3 workers on a loaded Mac): `make spec-nightly` (the Linux
runner's nightly, `CI_NIGHTLY`). In CI the crash is `LinkCrash.cfg`'s (one
byte, invariants and `Refines`, 143,610 states) and the mutants' and
witnesses' (`WitnessLost`, `CleanEndReceived`, `lost-as-eof`).

**Finding I2 (model): an OPEN that waited its turn could
open its session after the connection ended.** With I1 fixed, TLC found
`OpenCheck`, a crash, `Down`, then `OpenBuffer`: a session open at a side
whose Mux had stopped (the interface: a connection's end ends every
session). The code does not: `Mux.add` refuses once the Mux is done, and
an OPEN buffered after `Conn.Close` fails at `openChain`'s Flush, which
drops the session. The model now refuses it (`OpenBuffer` needs the
connection open; `OpenRefused` also takes a closed one; `Trace.tla` maps
an `Open` logged after the close to the refusal). The interface's refused
open is any failed Open (ErrGoAway, the connection's end), before any
byte. Severity: low (model only).

## A relayed session's Close (RelayedClose.tla, 2026-11-20)

An agent's accepted relayed session (the relay SDK's `QueueConn`, joined
to its agent-link session by `peerlink.join`) returned from `Close` at
once, before its tail left the process; a program that exits then lost
it. Once the relay held the tail and the FIN, the agent's exit or its
stop's reset still cut it: the relay's session toward the agent read the
failure, not io.EOF, after the FIN (against `LinkSession.tla` GEnds), so
its joint aborted the client (relay-core
`TestRelayedCloseThenExitDeliversTheTail`); a failed write toward the
agent aborted the client at once, before the tail. And acknowledging
the end once the relay read it (the first fix: `CloseWriteSync`'s pong)
still let the agent exit 0 while the client's own link stopped carrying
(pipe `TestRelayedEndDropAfterLastByte`).

Design (`FeatureEndAck`, WIRE.md section 13): A's Close
(`CloseWriteSync`) returns clean once the far end C took the end (C's
Mux received the FIN, in order after every byte: an ENDACK); the relay's joint J, a hop
(`Config.Hop`), holds the ENDACK of the session it reads and sends it
only once its onward `CloseWriteSync` onto C returned at C's ENDACK.
C's connection's end fails that onward wait (the joint aborts A's
session); A's connection's end fails A's wait. A session whose peer's
FIN was read before it failed reads its bytes, then io.EOF; the joint
passes the tail, the FIN, then the failure (an ABORT), and the other
direction's failed write leaves its abort to that one while it runs
(`joint.held`). Prior art: SSH's channel close is answered by the
peer's (RFC 4254 5.3), passed hop by hop as Chaining's accept is. Every such
wait (A's, the joint's onward one) gives up N s after its last progress
(the session's bytes acknowledged advancing), whatever the connection's
pings say, so a far end that answers pings but never acknowledges (mute)
holds no Close (the finding: relay psConn.Close held 600 s);
prior art TCP's user timeout (RFC 5482), which counts unacknowledged
data, not keepalives.
`RelayedClose.tla` (`RelayedClose.cfg`, `make spec` and `make
spec-invariants`, 86,268 states, every action taken): A writes K bytes
and closes; A may then exit, be reset, or its connection cut, or reset
the session before or while its Close (`AResetFirst`, `AResetWaiting`:
its other direction failed); C's
connection may be cut; the relay may crash; C may write a byte, turn
mute (`CMute`) or close the session whole before A's FIN reached it
(`CClose`: J's onward wait, or its copy onto C, ends with an error and J
fails A's session, so A's Close says not delivered); A's and J's idle timers (`AIdle`, `JIdle`) fire only
while no acknowledgement is under way (`Stalled`: time is abstract).
Invariants `NoSilentLoss`, `CloseTruth` (clean only once C holds every
byte and the FIN: pipe `spec/Pipe.tla` CleanExit); liveness
`TailDelivered` (once J read the FIN, C reads every byte and io.EOF
unless C's connection or the relay ended), `CloseEnds`, `SyncEnds`.
Mutants: `close-before-ack` (the SDK's code before) and
`relay-read-ack` (the first fix) (`CloseTruth`), `ack-lost-hang`
(`CloseEnds`), `sync-hang` (`SyncEnds`), `fail-drops-fin` (link's code
before) and `abort-at-write-fail` (the joint's code before)
(`TailDelivered`), `abort-at-sync-fail` (peerlink's joint before: C's
end (`CFin`), synced onto A's failed session, aborted C at once, before
the tail; `ResetDeliversPrefix`), `liveness-counts-as-progress` (`CloseEnds`,
`SyncEnds`), `reset-keeps-endack-wait` (link v0.12.19: `Session.Reset`
kept the ENDACK wait, so a `CloseWriteSync` after it waited the 30 s idle
bound; nfltr connect's `Pump`, a local EOF then a local failure) and
`close-after-reset-waits` (link v0.12.19: a `CloseWrite` racing the
`Reset` registered its wait after the Reset ended the waits; box
`TestConnectMappings` drain_at_shutdown) (`CloseEnds`), `close-acks`
(link before: `closeAckErr` read a clean whole close as
the ENDACK, and a hop's `Session.Close` acknowledged an end its join never
passed on: `TestEndAckFarEndCloseBeforeFinFails`) (`CloseTruth`),
`reset-after-fin-closes` (link v0.14.4: `joint.ended` took a session
ended by a reset after its FIN for one closed whole and closed C's
session cleanly; C's next write failed `io.ErrClosedPipe`, the peer's
whole close, and pipe's listener exited 0 with its bytes untaken:
pipe `TestReceiverStopsEarly/relayed`,
`TestPeerResetAfterFinAbortsTheOtherEnd`) (`ResetIsAbort`: a failure of
A's session reaches C as an abort, never as J's clean whole close).
Witnesses: `WitnessExitThenEof`, `WitnessFinThenAbort`,
`WitnessHeld`, `WitnessCloseErr`, `WitnessIdle`, `WitnessResetWaiting`, `WitnessResetFirst`, `WitnessCClose`,
`WitnessResetAfterFin`.

| assumption | source |
|---|---|
| Each link connection is one FIFO; a connection's end loses the frames not yet read | WIRE.md 1, 4; TCP (RFC 9293) |
| A far end acknowledges a half close once its reader took it (io.EOF, or a Close after every byte); a hop only once passed on | WIRE.md 13 (`Config.Hop`) |
| A connection whose peer is gone ends (the dead-peer bound) | `Liveness.tla` `DetectBound` |
| A program's exit ends its connections; a relay's crash ends both of its | the OS closes a process's sockets |

| actions | code |
|---|---|
| `AClose`, `ARecv`, `ADown`, `AIdle`, `JIdle`, `AResetWaiting`, `AResetFirst` | `mux.go` `CloseWriteSync`, `closeWrite`, `Session.Reset`, `chain.go` `endHere`, `endack.go` (`waitAck`, `ackDone`, `nack`), `credit.go` `progress`; `pathswitch/conn.go` `WaitAcked` (a direct path's: the same idle rule on its acknowledgements); relay `client/agent/queue_close.go` (an accepted session), `client/nfnet/conn.go` `Conn.Close` and `client/tlsend` `CloseWriteSync` (a dialled one; under TLS) |
| `JRecv`, `JDown`, `CRecv`, `CEnd` (`ReadsEof`) | `mux.go` `Mux.handle` (CLOSE, ENDACK), `Mux.close`, `Session.fail`, `Session.end`; `conn.go` (frame 11) |
| `D1Copy`, `D1End`, `JAck`, `JSyncFail`, `D0CFail`, `D0Fail` | `join.go` `joint.ended` (`onwardTook`), `peerlink/chain.go` `joint.ended`, `sync`, `holdEnds`, `ackEnd` |

Trace recorder (`-tags linktrace`,
`LINKTRACE_RELAYED=<dir>`, `trace_relayed_on.go`): a test marks the
four sessions of one relayed path (`traceRelayed`: A, J's in and out,
C; the hop rig of `endack_test.go`), and each of RelayedClose's steps
one of them takes is a line of `<dir>/relayedclose-<test>-<n>.ndjson` (one
file per marked path)
under the process-wide trace lock (all three parties in one process: a
frame's send logged before its write, its receipt after its read, so
the order is causal; no vector clocks). Logged: `AClose`, `ARecv`,
`ADown`, `AIdle`, `AReset` (one of the three resets, by `ret`),
`JRecv`, `D1End`, `JAck`, `JIdle`, `JSyncFail`, `D0CFail`, `CRecv`,
`JAck` also for C's clean whole close (logged as J answers A, just
before A reads that answer: J answers only once A's end came in, and a
`JAck` at the CLOSE's read, before A's FIN, would answer "close"),
`JDown` (J's Mux ends a live session from A with its connection,
`Mux.close`), `D0Fail` (`join.go`: `held` 1 when its abort of C waits
for d1, `cutLater`), and the test's `Cut`, `CCut`, `CMute`, `CClose`, `Exit`,
`RelayGone` (after it J's steps are not logged: its Muxes' ends, which
the test makes, are no steps of a crashed process); `ARet` is an observation (what A's
ENDACK wait returned must be the model's `ret`: `CloseTruth` on the
code's own result). The bytes are not logged: `TraceRelayedClose.tla`
lets TLC take them (K = 1, or 0 when `AClose`'s `w` says A wrote no
byte). `make spec-traces` checks the traces of
`TestEndAckWaitsForTheFarEnd`, `...FailsWhenTheFarEndIsCut`,
`...FailsWhenItsConnectionIsCut` (`ADown`, the gap the first box run
named), `...GivesUpWithoutProgress`, `...ResetEndsTheWait`,
`...FarEndCloseBeforeFinFails` (`CClose`; `CDrop` is taken by TLC,
C's dropped frames being logged as `CRecv`), and (C not half-closed: `newHopRigWith`)
`...ExitThenTheFarEndWrites` (`Exit`, `JDown`, `D0Fail`),
`...CutThenTheFarEndWrites`, `...CutWhileTheTailCopiesHoldsTheAbort`
(`D0Fail` held) and `...FailsWhenTheRelayIsGone` (`RelayGone`);
`TestRelayedCloseTraceEventsMapped` keeps the hook points and the
module's steps the same both ways. Fixtures (`make spec-mutants`):
`relayedclose-ok`, `relayedclose-ok-idle-abort-in-flight`,
`relayedclose-ok-close-first`, `relayedclose-ok-exit`,
`relayedclose-ok-abort-after-fin`, `relayedclose-ok-held`,
`relayedclose-ok-relay-gone`, `relayedclose-ok-empty-close-race` (C's
whole close racing an empty stream's end: its 'E') accepted;
`relayedclose-close-race-acks-bytes` (the same 'E' for a stream that
carried a byte),
`relayedclose-relay-read-ack`, `relayedclose-close-before-ack`,
`relayedclose-reset-keeps-wait`, `relayedclose-close-acks`,
`relayedclose-abort-at-write-fail` (the mutants of those names; the
last recorded from `...CutWhileTheTailCopiesHoldsTheAbort` with
`cutLater`'s hold taken out, which that test's own assertions miss) and
`relayedclose-unknown-step` rejected. Finding (the recorder's first
run): `Stalled` required nothing at all in flight toward A, so the
code's A giving up at the idle bound while J's abort (after `JIdle`)
travelled to it was no behaviour of the model; an abort is no
acknowledgement (`waitAck` counts the session's acknowledged bytes), so
`Stalled` now excludes only an ENDACK in flight (the mutants still
fail as before). Finding (`...CutThenTheFarEndWrites`):
the model held d0's abort of C (`D0Fail`) while d1 synced as well as
while it copied; the code (`cutLater`) holds it only while d1 copies:
once the FIN went to C the abort goes at once, behind it on the same
FIFO, and ends d1's onward wait (no `JSyncFail`: C's connection is up).
Nothing is lost (C reads every byte, then io.EOF), so the model now
takes the code's rule (`D0Fail`: held only while d1 runs; d1 done when
it synced; mutant `abort-at-write-fail` still violates `TailDelivered`),
and the recorder logs `JSyncFail`, `D0CFail` only once C's connection
ended. Not recorded: peerlink's joint (`peerlink/join_close_test.go`;
its holds are `TraceHopHold.tla`'s). J is any joint: link's `join`, or
peerlink's copy joint (`peerlink/chain.go`), whose sides may be link
sessions behind wrappers (followed through `Unwrap` or not), quiclink
sessions or plain conns. Each takes the rules its sides allow: d0's
hold (`D0Fail` held: `cutLater`, `takeCut`) for any side whose reads
end once it was cut (a link session, or a session with `Done`), on a
failed write and on a failed sync of C's end alike; the reset ahead
(`JAhead`: `linkhook.ResetAhead`) only between two link sessions it
reaches (a plain conn, a quiclink session or a wrapper without `Unwrap`
takes the reset after the bytes, the only order those allow). Every
byte accepted before a non-abort close reaches the peer before the peer
sees the end; a reset arrives after exactly the bytes written before
it; a reset comes only from a flagged abort or a failure; both ends
terminate (`peerlink/joint_reset_test.go`; pipe TestStreamVersionByte
relayed lost the version byte about once in 1,200 runs before). A link `Join` hop
whose onward peer lacks the bit acknowledges at the onward pong (the
next hop read it).

An empty stream's end (2026-11-21). After ENDACKTRUTH
a far end's clean whole close before A's FIN reached it failed A's Close
also when A wrote nothing (`closeAckErr`, `closedFirst`): relay-core
`TestConnIsANetConn/BasicIO` (x/net/nettest: c1 writes and closes, c2
reads to io.EOF and closes) read c2's Close as a reset, 14 of 40 runs on
link f16729b. Nothing of an empty stream can be lost: as a TCP close(2)
in FIN_WAIT_2 still ACKs a bare FIN (RFC 9293 3.10.4), J's clean close
(`"close"`, `aclosed`) ends a Close of a stream with no byte clean
(`EmptyClosed`, `NoFalseReset`; `CloseTruth` admits it), and with a byte
written still with an error. J's answer (`CloseAnswers`): its whole
close, or once it read A's FIN (both halves of A's session passed in the
code, where C's end went to A first) a reset, or for an end that carried
no byte its acknowledgement (the recorded `relayedclose-ok-close-first`
takes the reset; box spec-mutants found the model sending only the close). `RelayedCloseEmpty.cfg` (K = 0) checks it;
mutant `close-resets` (the code before) violates `NoFalseReset`, witness
`WitnessEmptyClosed`. Code: `Session.wrote` (set by the first byte
sent), `closeAckErr`'s caller and `closedFirst` in `endack.go`; a hop's
Close whose peer's end its join never passed on (both halves passed: no
CLOSE goes) acknowledges that end instead of resetting it when the peer
sent no byte (`Session.got`, `mux.go` Close).

## A reset's prefix (RelayedClose.tla JAhead, 2026-12-21)

A program that writes a reply (a refusal naming its reason) and then
resets must have the peer read the reply. Over one connection link's
frames are in order, so a reset never overtook the bytes before it;
through a hop it did not either, but the hop passed the reset on only
after its last byte, which waited for the onward reader's credit: a
far end that never reads never learned of the reset, and the hop held
both sessions for ever. Nothing on the wire let a receiver check it got
every byte a reset ended.

Design (WIRE.md sections 5 and 12, `FeatureResetAt`; prior art QUIC's
RESET_STREAM_AT, draft-ietf-quic-reliable-stream-reset, which quiclink
already uses): close code 2 and abort carry the count of the session's
bytes the sender buffered before them. The receiver reads exactly those,
then the failure; more is a protocol error. A hop that reads a reset of
one side (no FIN before it) sends its abort to the other side at once,
ahead of the bytes it still holds, counting every byte that side gets;
the session there fails at once and keeps its credit until the last
counted byte arrived. `RelayedClose.tla` gains C's window `W`, a reader
that stops for good (`CStuck`), the hop's `JAhead` and C's count check:
`ResetDeliversPrefix` (a reset before the FIN, connections up: C's reads
end with the failure only after every byte A wrote), `CountHolds` and
`ResetTakesEffect` (C's session fails while the hop still holds bytes
for it). `RelayedCloseReset.cfg` (K = 2, W = 1) checks them; mutants
`reset-overtakes-data`, `stuck-reader-blocks-reset` and
`relay-drops-prefix` each fail, witnesses `WitnessAhead` and
`WitnessStuckReset` are reached. A stuck reader also stalls the end
acknowledgement, so `Stalled` counts it with a mute far end. The hop
still holds up to C's window per reset session until C reads or closes
(as QUIC's sender keeps the reliable bytes). Tests:
`TestResetDeliversPrefix`, `TestResetReachesAStuckReader`,
`TestResetAheadEndsAtTheFarEndsClose`, `TestResetCount`.

Chained (2026-12-21, the link make ci hang in
`TestChainMiddleHopFaultsIntegrity/drain`): the hop's count also covers
bytes not yet at the hop when its own peer's reset came ahead (a chain),
and the connection toward A may end with them. The hop's copy then ended
short of the count it had sent C, every later end of C's session was a
no-op (one reset only), and C waited for the rest for ever. The fix: the
hop sends a second reset lowering the count to the bytes it sent
(`Session.cutAhead`, `Conn.sendAbortCut`, `Credit.cutOut`; the receiver's
`Credit.resetAt` takes a lower count, never a higher one), as QUIC's
later RESET_STREAM_AT lowers the reliable size. `RelayedClose.tla`
gains `Chained` (A a hop: `AResetAhead`, its reset counts all K and its
bytes follow it), J's `jin`/`jac` (bytes read, the count read), the
hop's "rstcut" in `abortC`, and `PrefixEnds` (once C's session failed,
its reads end unless it stopped reading or a connection or the relay
ended); `RelayedCloseReset.cfg` sets `Chained`. Mutant `ahead-never-cut`
(the old one-reset rule) fails `PrefixEnds`; witness `WitnessCutAhead`
is reached. Test: `TestResetAheadCutShortEndsThePrefix` (failed before).

A reset before the joint runs (2026-12-23): `Join` answers a session,
then starts its two directions, and a hop may join a session its peer
already reset. The joint's hook took only a reset the session read
after the direction started; an earlier one went on after the last byte
still to copy, so a far end that never reads never learned of it.
`RelayedClose.tla` gains the joint's start (`JStart`: before it J's Mux
reads A's frames and no direction runs) and `jtold` (how the joint
learned of the reset: at its receipt, or at its start). The fix: the
session keeps its peer's reset's count (`Session.resetN`) and a joint
setting its hook is given it at once (`Session.onPeerReset`), each
reset once. Mutant `join-misses-early-reset` (the code before) fails
`ResetTakesEffect`: A writes two bytes and resets, J's Mux reads all
three frames, the joint starts, copies the one byte C's window takes,
and C, which stopped reading, never fails. Witness `WitnessEarlyReset`
is reached. Tests: `TestResetBeforeTheJoinReachesAStuckReader`,
peerlink `TestRelayedResetBeforeTheJoinReachesAStuckReader` (both
failed before).

Traces: `Link.tla` has no joint, so no reset ahead; `Trace.tla` adds its
steps (`Ahead`, C20): the count, the bytes still to go at the hop, the
count awaited at the far end.

## A joint's side closed whole (JoinClose.tla, 2026-11-12)

nfltr's connect conformance `TestE2EE/exit_10` flaked on Linux: a client
refused by an organisation service read EOF without the agent's TLS
alert ("cut in transit", exit 6 for 10). The agent writes the alert,
then closes its session whole; the relay's joint (`link.join`, and
`peerlink.join` toward a plain conn) copies the alert toward the client
while the client's own bytes (its last handshake flight's tail) go the
other way. Once the agent's CLOSE is read, the write onto its session
fails (`io.ErrClosedPipe`), and `ended` closed the client's side at
once: the other direction, still writing the alert, failed and dropped
it, and the client read a clean close without it. Silent loss of the
peer's last bytes, whatever they are.

Design: the failed write ends its direction only. The client's side is
closed whole by the later of the two directions: by the other direction
at its end (link's `ended`: `Close` rather than the half close it gives
after the peer's FIN, `joint.whole`; peerlink's: its end, then `finish`
closes both), or by the failing direction when the other ended first
(`joint.over`). `JoinClose.tla` (`JoinClose.cfg`, `make spec` and
`make spec-invariants`, 199 states, every action taken): B's peer writes
K bytes, maybe its FIN, then its whole close; the joint's two directions;
A's peer writes a byte and reads. Invariant `TailDelivered`: A's peer
reads all K bytes before A's end. Liveness `AClosedInTheEnd`: A is
closed whole (a client still writing is never left on a half-open
session). Mutants: `close-at-write-fail` (the code before, caught by
`TailDelivered`), `no-whole` (the failed write leaves A to a half close,
caught by `AClosedInTheEnd`). Witnesses: `WitnessFailFirst`,
`WitnessHalfThenWhole`. Guards: `link` `TestJoinWholeCloseDeliversTheTail`
and `peerlink` `TestPeerWholeCloseDeliversTheTail` (both failed before,
5 of 5: the client read the first window, or nothing, then EOF). Open (closed by, below): the joint's trace recorder
logged no step of this path.

**Traces** (2026-11-20): `link.join`'s and `Forward`'s
joint (`join.go`) records, with `-tags linktrace` and
`LINKTRACE_JOIN=<dir>`, its steps of this model to
`<dir>/joinclose-<n>.ndjson` (`trace_join_on.go`): `D1Copy` (a write onto
A, ok or failed because the joint closed A; a write that failed otherwise,
A's peer's reset or its connection's cut, is no step of this model, which
has no failure: the trace ends there), `D1End` (direction 1's clean end, logged under the
joint's lock where `over` is set, which is where its fin or close is
decided: `whole` cannot change after it) and `D0Fail` (the failed write
onto B, in `closeNow`: now 1 when direction 1 ended, A closed now or by
it already; 0 left to direction 1).
`TraceJoinClose.tla` lets TLC take the peers' and the network's steps
between two lines, as `TraceJoin.tla` does; direction 0's copies and
clean end, which the model leaves out, are not logged. In `make
spec-traces`: `TestJoinWholeCloseDeliversTheTail` and
`TestChainHalfClose`. Code mutant: `close-at-write-fail` put back
(`closeNow` closes A at once); the guard failed and the trace was
rejected at the `D0Fail` (fixture `joinclose-close-at-write-fail`);
`joinclose-ok` and `joinclose-ok-end-first` (direction 1 closed A, then
the failed write) accepted, `joinclose-end-first-left-to-it` (a `D0Fail`
left to a direction 1 that ended already) rejected. peerlink's joint of a plain conn (A) and a
link session (B) records the same steps (
`peerlink/trace_on.go`, `<dir>/joinclose-peer-<n>.ndjson`: `D1Copy` per
write onto A, `D1End` kind close when B's session ended whole, else fin,
`D0Fail` in `ended`'s clean-close branch); `make spec-traces` checks
`TestPeerWholeCloseDeliversTheTail`'s; fixtures `joinclose-ok-peerlink`
accepted, `joinclose-peerlink-close-at-write-fail` (recorded with
`otherOver` taken out of that branch: the guard failed, the trace is
rejected at the `D0Fail`) rejected. JoinClose has no failure step, so
`TestPeerFailureAfterFinDeliversTheTail` (a FIN, then the connection's
end) is `RelayedClose.tla`'s, not checked here.

## Join's clean end (Join.tla, 2026-11-03)

relay-core finding 23: `peerlink.join` of a client's TCP conn and a link
session ended the client cleanly once both directions ended, while the
client's tail and FIN could still be in the link connection's write buffer;
a connection that died then cut the peer (`lost`) after the client saw a
clean end. The same holds at an agent, its target joined to the session.

Design: a direction that ends with the session's `CloseWrite` then syncs
(`Session.sync`: `Conn.sync` registers a wait for every ping from here on,
buffers a ping; a pong of one of them answers it; pings carry strictly
growing times, `lastPing`, so a pong says which frames the peer read:
every frame before its ping, WIRE.md section 8, no wire change). The
joint ends that direction only after the sync; the other direction's clean
end (the peer's FIN to the client) is held meanwhile, so the client reads
no EOF while its own tail may still be lost; a connection that ends first
fails the sync and the joint aborts the client (an RST: `abort`). A FIN
that crosses the client's own on the way is no end the joint can type (a
TCP proxy's limit): the model's clean end is the joint's clean close, or
an EOF given after it read the client's FIN. Bound: one round trip plus
the write buffer; the connection's liveness bounds a dead peer.

`Join.tla` (`Join.cfg`, `make spec` and `make spec-invariants`, 723
states): the client (`CWrite`, `CFin`), the joint (`Copy`, `CloseWrite`,
`RRecv`, `Finish`, `Lost`), the peer's Mux (`ARecv`, `AFin`) and the
connection as two FIFOs that a `Crash` empties. Invariant `NoSilentLoss`:
a client given a clean end had every byte and its FIN read by the peer
once the connection is gone. Mutants (`make spec-mutants`): `no-sync`
(the code before: the end once the FIN is buffered) and `no-hold` (the
peer's FIN passed on while the sync waits), both caught by
`NoSilentLoss`. Witnesses: `WitnessClean`, `WitnessReset`, `WitnessHeld`.
Guard: `peerlink` `TestJoinCleanEndOnlyOnceThePeerReadTheFIN` (failed
before: Join returned nil with the tail in the dead connection's buffer).
Review r2 finding 1 (high): the peer's FIN arriving while
the sync waits ended the session at the joint (both halves closed:
`Mux.drop`, `Done`), and `ended`'s branch for a session closed whole
closed the client at once, outside the hold: a clean end with the tail
unacknowledged, finding 23 back. The model's `RRecv` held every FIN, so
the spec was stronger than the code. Fixed: that branch goes through
`hold` too; mutant `done-skips-hold` (the code before: the same step as
`no-hold`, caught by `NoSilentLoss`); guard
`TestJoinPeerFinDuringSyncIsHeld` (failed before, 3 of 3).
Open: `link.join` (two link sessions: a relay's forwarding hop) passes a
FIN on without a sync; end to end over several hops the last hop's sync
answers only for its own connection (Join 3, decided). The joint's trace
recorder and `TraceJoin.tla`: "Conformance" below. `LostEnds` (weak
fairness on the joint's and the connection's steps, none on the
client's): a client whose connection died ends, however idle (Join 2,
mutant `no-watch`).
A drain (2026-11-08: peerlink `ChainDrainMiddle` on a
Reverse pair failed about 1 in 75 runs under load, the joined session
reset after every byte arrived): the joint's side of the session's
connection drains (`Drain`); once the session ended at its Mux (the
joint's FIN buffered, the peer's read) the leaving connection writes
every buffered frame and shuts its write side (`Leave`, `Mux.leave`), the
peer reads to the end and closes (`PeerClose`), its pongs not yet written
lost (`PFlush` writes one), and the connection ends cleanly (`ConnEnd`).
The code before buffered Sync's ping in a step after the CloseWrite, so
a leave between the two never sent it and the clean end reset the
client. Invariant `DrainNeverResets`: a reset only after a `Crash`.
Fixed: `Session.CloseWriteSync` buffers the CLOSE and Sync's ping under
one write lock (`Conn.sendCloseSync`), the Sync pending before the peer
can read the CLOSE, and `Mux.leave` closes only once every Sync's pong
was read (`Leave` not while `d0` is `sync`). A first fix registered the
Sync just after the CLOSE was flushed: the far end's close answering the
CLOSE ended the session and the leave closed first (1 in about 3,600
runs; the same step as `ping-late`). Mutants `ping-late` (the code
before) and `leave-ignores-sync` (the ping with the CLOSE, the leave not
waiting: the peer's close loses the pong), both caught by
`DrainNeverResets`; witness `WitnessDrained`. Guards: link
`TestCloseWriteSyncOnALeavingConnection` (failed before: CloseWrite then
Sync), peerlink `ChainDrainMiddle` under `GOMAXPROCS=2 -race`, 4 at once
x 150 (failed 3 of 4 before; after, 0 in 30 such rounds).

| model | Go |
|---|---|
| `CloseWrite`, `RRecv` (pong), `Finish`, `Lost` | `peerlink/chain.go` (`joint.ended`, `sync`, `hold`, `finish`, `abort`) |
| the ping and its pong | `mux.go` (`Session.sync`), `conn.go` (`sync`, `synced`, `pingTime`, `keepAlive`) |
| `ARecv` | `conn.go` (`recv`: a ping handed to `keepAlive` after every frame before it) |

## Session reads (SessionRead.tla, 2026-11-14)

`Link.tla` gives a session one reader and takes a `Read` as one pop of
its queue; a read deadline changes nothing it models. `SessionRead.tla`
is the `Read` itself: `Readers` goroutines reading one session at once
(net.Conn allows it; relay's `client/nfnet` nettest does it), the read
deadline's flag (`dlPast`) set by its timer and cleared or moved by
`SetReadDeadline` at any time, the peer pushing `Slices` slices of two
bytes and ending; each read takes one byte.

| action | the Go it models |
|---|---|
| `Push`, `Close` | `Mux.data`'s push, the queue's `Close` at the peer's end |
| `Fire`, `Clear` | the deadline's timer (or a past deadline) and `Wake`; `SetReadDeadline` clearing or moving it |
| `Begin(r)` | `Session.Read`: `rmu` taken, `s.rest` looked at |
| `Pop(r)` | `bytequeue.PopUnless`: the wait, then the deadline, a slice or the end, in one look under the queue's lock |
| `Copy(r)` | `copy(b, s.rest)` and `s.rest = s.rest[n:]` |
| `End(r)` | `Read` returns, `rmu` let go |
| `Decide(r)`, `Cut(r)` | mutants only (`flag-outside-lock`, `no-read-lock`) |
| `WTake(c)` | `Session.WriteTo`'s (and `Pump`'s drain's) `takeRest`: `s.rest` and `s.cur` taken under `rmu`, both nil on the session |
| `WWrite(c)`, `WRel(c)` | `w.Write` of the tail or of a batch, then `releaseData` of what it wrote |
| `WPop(c)` | `bytequeue.PopBatch`: a slice, or the end (WriteTo ignores the read deadline) |

- **`Once`**: each byte goes to one reader, once.
- **`InOrder`**: each reader is handed its bytes in the order sent.
- **`NoLoss`**: a byte sent was handed to a reader or is still held
  (queued, a Read's unread tail, taken by WriteTo).
- **`ReleaseOnce`**, **`NoUseAfterRelease`**: a slice goes back to the
  pool once, and never while a reader reads it.
- **`NoForgedEOF`**: a reader reads `io.EOF` only at the peer's end,
  every byte it sent read (or in another reader's hands): a deadline, set
  or cleared, never reads as the end.

With `Copier` set (2026-11-20), that reader runs
`WriteTo` instead of `Read`: `io.Copy(dst, sess)` beside a `Read`, which
the `Session` doc calls misuse but nothing stopped outside `-tags
linkdebug`. The code before (mutant `writeto-no-lock`) wrote `s.rest`,
then cut it and released `s.cur`, all without `rmu`: a `Read` copying
that tail meanwhile handed the same bytes out again (`Once`), read a
buffer already back in the pool (`NoUseAfterRelease`), and a tail a
`Read` left after WriteTo's write was cut and never read (`NoLoss`). The
design: `WriteTo`, its `OwnedWriter` path and `Pump`'s drain take the
tail through one helper, `takeRest`, under `rmu`, and own it from there.

`SessionRead.cfg` (in `make spec` and `spec-invariants`): two readers,
two slices: 3,162 distinct states, depth 27, about a second; every
action taken but the mutants' and WriteTo's (`-coverage 1`).
`SessionReadWriteTo.cfg` (the same): a Read and a WriteTo, two slices:
1,534 distinct states, depth 26; every action taken but the two Read
mutants'. Mutants (`make
spec-mutants`): `no-read-lock` (the code before: no lock on `s.rest`;
two readers' pops overwrite each other's slice, or both copy one tail)
and `flag-outside-lock` (the code before: `PopUnless` gave up and `Read`
looked at `dlPast` again after the queue's unlock) each break
`NoForgedEOF`. Witnesses (violated): `WitnessTimeout`, `WitnessEOF`,
`WitnessBothRead`, `WitnessSharedTail` (a reader copying a tail left by
the other one's pop); on `SessionReadWriteTo.cfg`, the mutant
`writeto-no-lock` (caught by `Once`; also breaks `NoUseAfterRelease`,
`NoLoss` and `NoForgedEOF` checked alone) and the witnesses
`WitnessWriteToTail` (WriteTo takes a Read's one-byte tail) and
`WitnessBothKinds` (both readers are handed bytes). Guards: `TestSessionConcurrentReads` (red every
run before, and -race's report) and
`TestSessionReadDeadlineClearedNeverEOF` (20,000 rounds: red 6 runs in 10 before, green after, with -race).

**Traces** (2026-11-20): with `-tags linktrace` and
`LINKTRACE_READ=<dir>` each session writes its readers' steps to
`<dir>/read-<n>.ndjson` (`trace_read_on.go`; the queue's steps through a
hook `internal/bytequeue` calls under its lock, `trace_on.go` there), and
`TraceSessionRead.tla` checks each against this model with the trace's
sizes: the operators the model takes with two-byte slices and one-byte
reads take any size (`PushOf`, `CopyOf`, `WPopOf`; `ref` a set of slices
for a batch), and `Grow` is `Mux.data`'s `Append` onto the newest queued
slice (trace only: the model's slices are whole frames). The refactor
keeps the model's state space: 3,162 and 1,534 distinct states, every
mutant and witness as before. Each line is written under its step's lock
(the queue's, or `rmu`); the read deadline's flag is stored under the
queue's lock in a traced build (`setDLPast`), so a `Fire` or `Clear` is
ordered with the pop that looks at it. Readers are goroutines (minus the
goroutine for its `WriteTo`); every step is logged, so a line the model
cannot take rejects the trace. In `make spec-traces`: the three guards
above, sized down under the tag (2,000 bytes; 400 rounds; 4 rounds),
every event taken. Code mutant (planted by hand):
`Read` without `rmu` (the code before LINKREAD): `TestSessionConcurrentReads`
passed without `-race`, its trace was rejected at line 3 (a second
`Begin` while the first reader held `rmu`); kept as fixture
`traces/read-no-read-lock.ndjson`. Fixtures (`make spec-mutants`):
`read-ok` accepted; `read-no-read-lock`, `read-release-early` (a slice
released with bytes left, `NoUseAfterRelease`), `read-forged-eof` (the
end read before the peer's, `NoForgedEOF`), `read-timeout-unfired`,
`read-twice` (WriteTo takes bytes a Read had, `Once`) and `read-lost`
(fewer bytes written than taken, `NoLoss`) rejected.

**Pump** (2026-11-20): LINKTRACE left `Pump` untraced,
and found why the model's copier did not fit it: its drain runs on a
goroutine per burst and takes the tail (`takeRest`) at each run, so a
`Read` beside it (forbidden by `Pump`'s doc only) could leave a tail the
drain's next run wrote after newer bytes (`InOrder`; low: link's own
callers never read a pumped session). `Pumps` (with `Copier`): the copier
runs `Pump`, `PumpOn` sets `pumped`, and its drain takes the tail at the
start of each run (`WTake` from `batch` too: more often than the code).
The design: `Read` looks at `s.pump` under `rmu` and returns `errPumped`
(`Refuse`), so a Read that began first ends before the drain's
`takeRest` takes its tail, and none after leaves one.
`SessionReadPump.cfg` (`make spec`, `spec-invariants`): 816 distinct
states, every action taken but the mutants' `Decide` and `Cut`; mutant
`read-beside-pump` (the code before) breaks `InOrder`; witnesses
`WitnessWriteToTail` (the drain takes a tail a Read left before `Pump`)
and `WitnessRefused`. Guard: `TestSessionReadAfterPumpRefused` (red
before: the Read took bytes). Unexported error: `Pump`'s one caller is
peerlink (`docs/v1-api-review.md` #6). Traced: `Pump` is logged under
the queue's lock (`setPump`), and `Read`'s look at it there too (`Begin`
or `Refuse`, `pumpedRead`); the drain's lines are reader -1, whatever
goroutine runs it. `TestSessionReadBesideWriteTo`'s Pump rounds are
traced now, and `TestSessionReadAfterPumpRefused` and
`TestSessionPumpErrors` run in `spec-traces`. Code mutant: no refusal;
the guard failed and the traces were rejected at the `Begin` after
`Pump` (fixture `read-beside-pump`); `read-ok-pump` accepted.

**WriteTo beside Pump** (2026-11-21): `Pump`'s doc
forbade a `WriteTo` (or a second `Pump`) beside it, and nothing stopped
one: both popped the queue, so the joined session missed the bytes the
`WriteTo` took. `WCopier` is a second reader running `WriteTo`: beside
`Copier`'s `Pump` (`SessionReadPumpWriteTo.cfg`) or beside its `WriteTo`
(`SessionReadWriteTos.cfg`, an allowed pair). The design: one claim
(`Session.copiers`), taken by `WriteTo` with its `takeRest` (`WTake`)
and let go at its return (`WEnd`, also between batches: its writer
failed); `WriteTo`s share it, `Pump` takes it alone. A `WriteTo` once
`Pump` was called returns `errPumped` (`WRefuse`); a `Pump` while a
`WriteTo` runs, or a second `Pump`, calls its done at once with
`errCopied` (`PumpRefuse`; a second one leaves the first running).
Invariant `PumpAlone`: once `Pump` was called no `WriteTo` runs.
`SessionReadPumpWriteTo.cfg`: 7,370 distinct states, every action taken
but the mutants' `Decide` and `Cut`; mutant `writeto-beside-pump` (the
code before) breaks `PumpAlone`; witnesses `WitnessWriteToRefused`,
`WitnessPumpRefused`. `SessionReadWriteTos.cfg`: 20,828 distinct
states, `Once`, `InOrder`, `NoLoss` with two `WriteTo`s and a `Read`;
witness `WitnessTwoWriteTos`; `writeto-no-lock` breaks `Once` there too.
`SessionReadWriteTo.cfg` grew to 2,256 states (`WEnd`). Traced:
`WriteTo`'s claim and its `WTake` (or `WRefuse`), and its release
(`WEnd`), are logged under the queue's lock, as `Pump` (or `PumpRefuse`)
is, so the trace orders the two claims; `TestSessionWriteToBesidePumpRefused`
and `TestSessionAPIPairs` run in `spec-traces` (every new event taken).
Fixtures: `read-ok-pump-refused` (a WriteTo, then a second Pump,
refused) and `read-ok-writeto-refuses-pump` accepted;
`read-writeto-beside-pump` (a WriteTo's take after Pump) and
`read-pump-beside-writeto` (a Pump while a WriteTo runs) rejected. Guards:
`TestSessionWriteToBesidePumpRefused` (red before: the WriteTo took
bytes, the Pump ran), `TestSessionWriteTosShareTheSession`.


## Session API pairs (2026-11-21)

Every public `Session` method that reads, writes or ends, and every pair
of them that may run at once. Allowed pairs (`Session`'s doc, net.Conn)
each have a `-race` stress test (`make test-under-load
PKGS='-run <test> .'`); a forbidden pair is refused by the code, not only
by the docs. Readers: `Read`, `WriteTo` (and `io.Copy`), `SetReadDeadline`;
the unexported `Pump` (peerlink's `Join`). Writers: `Write`,
`SetWriteDeadline`. Ends: `CloseWrite`, `CloseWriteSync`, `Close`,
`Reset` (and `Abort`/`AbortWith`/`Refuse`, `Reset`'s kind).

| pair | allowed | model | test |
|---|---|---|---|
| Read / Read | yes | `SessionRead.cfg` | `TestSessionConcurrentReads`, `TestSessionAPIPairs/read/read`, `FuzzSessionAPI` |
| Read / WriteTo | yes (bytes interleave) | `SessionReadWriteTo.cfg` | `TestSessionReadBesideWriteTo`, `TestSessionAPIPairs/read/writeto` |
| WriteTo / WriteTo | yes | `SessionReadWriteTos.cfg` | `TestSessionAPIPairs/writeto/writeto`, `FuzzSessionAPI` |
| Read / SetReadDeadline | yes | `SessionRead.cfg` | `TestSessionReadDeadlineClearedNeverEOF`, `FuzzSessionAPI` |
| Read after Pump | refused: `errPumped` | `SessionReadPump.cfg` | `TestSessionReadAfterPumpRefused` |
| WriteTo after Pump | refused: `errPumped` | `SessionReadPumpWriteTo.cfg` | `TestSessionWriteToBesidePumpRefused` |
| Pump while a WriteTo runs, second Pump | refused: done(0, `errCopied`) | `SessionReadPumpWriteTo.cfg` | `TestSessionWriteToBesidePumpRefused` |
| Read, WriteTo / Close, Reset | yes (the read returns) | `Link.tla` | `TestSessionAPIPairs/{read,writeto}/{close,reset}` |
| Write / Write | yes (chunks interleave) | `CreditWaiters.tla` | `TestConcurrentAcquiresShareAGrant`, `TestSessionAPIPairs/write/write`, `FuzzSessionAPI` |
| Write / SetWriteDeadline | yes | `SessionWrite.cfg` | `TestSessionWriteWaitingForCreditSeesFirstDeadline` |
| Write / CloseWrite | yes | `Link.tla` (`CloseWriteMark`, `SendBuffer`) | `TestWriteRacingCloseWriteSendsNothingAfterFIN`, `TestSessionAPIPairs/write/closewrite` |
| Write / CloseWriteSync, Close, Reset | yes | `Link.tla` | `TestSessionAPIPairs/write/*` |
| CloseWrite / CloseWrite, Close, Reset | yes | `Link.tla`, `RelayedClose.tla` | `TestSessionAPIPairs/closewrite/*`, `TestEndAckCloseWriteRacingResetEndsTheWait` |
| CloseWriteSync / Close | yes | none (gap: `RelayedClose.tla` has no local whole Close) | `TestCloseWriteSyncRacingCloseReturns`, `TestSessionAPIPairs/closewritesync/close` |
| CloseWriteSync / CloseWrite, Reset | yes | `RelayedClose.tla` (`AResetWaiting`) | `TestSessionAPIPairs/closewritesync/closewrite`, `TestEndAckCloseWriteRacingResetEndsTheWait` |
| Close / Close, Reset; Reset / Reset | yes (`once`) | `Link.tla` | `TestSessionAPIPairs/{close,reset}/*` |

The race `TestSessionAPIPairs` found under `-race`: `CloseWriteSync`
beside `Close` waited out the ENDACK idle bound (30 s, then
`ErrEndAckIdle`): `Close` ended the session's ENDACK waits before
`closeWrite` registered its own. `Close` now sets `shut` before its
`ackDone`, and `closeWrite` looks at it after `expectAck` (as at a Reset
racing it, `close-after-reset-waits`): the wait ends with
`io.ErrClosedPipe`. Code mutant (by hand): without the look the guard
fails (round 4 of 300 with `-race`, round 58 without).
## Session writes (SessionWrite.tla, 2026-11-15)

`Link.tla` takes a `Write` as one step and `CreditWaiters.tla` the wait
for a grant; neither models the write deadline. `SessionWrite.tla` is the
wait in `Session.acquire`: `Writers` goroutines each take the deadline's
channel (`writeWait`), look at the flags, then wait in `Credit.acquire`
for a grant or that channel's close, while `Sets` calls of
`SetWriteDeadline` (past, future or zero), the deadline's timer and a
grant happen at any time.

| action | the Go it models |
|---|---|
| `Set(kind)` | `SetWriteDeadline`: the old channel closed, a new one, `wd.past`, a timer for a future deadline |
| `Fire` | the timer of a future deadline, its generation current |
| `Grant` | the peer's window update (`Credit.Grant`, `wakeAll`) |
| `Take(w)` | `writeWait` under `wdMu` |
| `CheckPast(w)` | `acquire`'s look at `wd.past` |
| `CheckCredit(w)` | `Credit.acquire`'s look at the credit, under its lock: taken (`Need(w)` bytes), or it waits |
| `Wake(w)` | `Credit.acquire`'s select: a grant (the credit looked at again), or the channel closed (look again) |

- **`NoStrandedWriter`**: a Write waiting for credit past its deadline
  holds a closed channel, so it looks again and returns
  `os.ErrDeadlineExceeded`.

`SessionWrite.cfg` (in `make spec` and `spec-invariants`): two writers,
two `SetWriteDeadline` calls: 6,712 distinct states (4,592 before the check was split and counted the credit), about a second;
every action taken (`-coverage 1`). Mutant (`make spec-mutants`):
`nil-channel` (the code before: `writeWait` returned `wdCh`, nil until a
first `SetWriteDeadline`, so a Write waiting when the first deadline was
set waited on nil) breaks `NoStrandedWriter`. Witnesses (violated):
`WitnessTimeout`, `WitnessWokenWaiter`, `WitnessGranted`. Guard:
`TestSessionWriteWaitingForCreditSeesFirstDeadline` (write_test.go; red
every run before; found by nettest's PresentTimeout, 1 run in 40, through
relay's `client/nfnet` `TestConnIsANetConn`).

**Traces** (2026-11-20): the model before took
`acquire`'s two looks (`wd.past`, then the credit under `Credit.mu`) as
one step and a grant as credit for every Write; a trace of the code
needs both as they are: `CheckPast` and `CheckCredit`, a deadline set
between them being the closed channel the wait holds, and the credit a
count (`Window`, `Need(w)`, `GrantOf(k)`; the model's one grant gives
enough for every Write). With `-tags linktrace` and
`LINKTRACE_WRITE=<dir>` each session writes its steps to
`<dir>/write-<n>.ndjson` (`trace_write_on.go`): `Set` (its kind), `Fire`
and `Take` (the channel's number, the model's: the session's count of
channels made, 0 nil) under `wdMu`, the first two before the channel's
close, so a woken Write's `Wake` comes after; `Past` (acquire's look,
under `wdMu` in a traced build); `Check` and `Grant` (refunds too) under
`Credit.mu`, and `Wake` at `Credit.acquire`'s stop. Each call of
`acquire` is a writer; a `Check` of a waiting writer is
`Credit.acquire`'s look again after a grant (`Wake`, or with too little
a step that changes nothing). `TraceSessionWrite.tla` checks each file
step by step. In `make spec-traces`:
`TestSessionWriteWaitingForCreditSeesFirstDeadline`, `TestWriteDeadline`,
`TestWriteDeadlineStuckNetwork`, every event taken. Code mutant: the
nil-channel bug put back (`writeWait` makes no channel); the guard hung
to its bound and the trace was rejected at line 2 (a `Take` of channel
0), fixture `write-nil-channel`; `write-ok` accepted.

## Growing windows (CreditGrow.tla, 2026-11-22)

A session's window was the hello's `window` for its whole life, so one
session moved at most a window per round trip: 1 MiB at 20 ms is 52 MB/s
(a relayed nf1 session 398 Mbit/s at 20 ms against 3.1
Gbit/s at 0). On a connection where both sides announce FeatureGrow
(WIRE.md section 6) a session's window starts at the hello's `window` and
grows with the path, as TCP's receive window does (dynamic right sizing:
Fisk and Feng 2001, Linux `tcp_rcv_space_adjust`; quic-go's and
Chromium's flow control auto-tuning double a window that the reader
emptied within a round trip). Link measures no round trip during a bulk
transfer (pings go only when idle), so the signal is the sender's own: a
sender that must wait for credit sends a window frame of increment 0 for
the session, BLOCKED (RFC 9000 section 19.13, STREAM_DATA_BLOCKED, "input
to tuning of flow control algorithms"), once until its next window update.
It travels behind every data frame the sender sent, so when the receiver
reads it every byte the sender could send has arrived: little unread
means the path, not the reader, held the sender back.

The receiver's rule (`Credit.peerBlocked`): the window doubles when
- the reader keeps up: less than half the window is unread;
- a whole window arrived since it last grew (`epoch`), so a window grows at
  most once per window of bytes, a peer's early or repeated BLOCKED earns
  nothing;
- within `Config.WindowMax` (default 16 MiB) and the connection's budget
  `Config.WindowBudget` (default 64 MiB: the growth past `window`, summed over
  the connection's sessions); a session's end gives its growth back.

The receive loop sends nothing (it never writes: a frame it waited on
could stall every session): the bytes the window grew by go out with the
session's next window update (`Credit.Consumed`, `owed`), which a reader
that keeps up sends within the next quarter window read. A window never
shrinks (credit given is not taken back). The sender's check of a window
update is then the protocol's `MaxWindow` (1 GiB), not the peer's hello.

| action | the Go it models |
|---|---|
| `Send(s)` | `Credit.acquire` takes a byte, the data frame goes out |
| `Block(s)` | `Credit.acquire` must wait: `Conn.sendBlocked` buffers the BLOCKED once until the next update; or any peer's BLOCKED at any time |
| `RecvWin` | `Credit.Grant` (the sender's cap: `MaxWindow`) |
| `RecvAB` | `Credit.receivedSID` (data charged against the session's window) and `Credit.peerBlocked` (the growth, or nothing) |
| `Read(s)` | `Credit.Consumed`: the update once a quarter window was read (`Q`), with `owed` |
| `Stop(s)` | a reader that reads no more |
| `Drop(s)` | `Credit.dropLocked`: the session's growth back to the budget |

Invariants: `NoErr` (no data past a window, no update past the sender's
cap), `Conservation` (credit, data on the way, held, updates on the way and
`owed` make up the window), `CreditBounds` (credit never negative, never
past the window), `WinBounds` (`W <= win <= Max`), `Budget`,
`GrownAccount` (the budget used is the live sessions' growth), `QueueBound`
and `ConnBound` (memory: a session's queue at most its window, a
connection's at most `sessions x W + G`), `NeverReadNoGrowth` (a reader that
never read leaves its window as it was: a stopped reader grows no one's
memory), `StoppedGrowsOnce` (one that stopped lets it grow at most once
more), `NoGrowthAhead` (at most a doubling per window received).
Trace recorder: `trace_grow_on.go` (`-tags linktrace`,
`LINKTRACE_GROW=<dir>`) writes one file per receiving side of a connection,
`<pair>.grow-<side>.ndjson`: its sessions' Open, Send, Block, Data,
Blocked, Read, Win and Drop, both sides' lines under their Credit's lock
and the process-wide trace lock. `TraceCreditGrow.tla` checks each at the
code's grain (a frame and a read of n bytes, an update per quarter
window): the growth a BLOCKED earns is `CreditGrow`'s rule, the values the
code saw after each step the model's, and `NoErr`, `WinBounds`, `Budget`,
`QueueBound`, `NeverReadNoGrowth`, `NoGrowthAhead`, Conservation,
GrownAccount and ConnBound (the last three restated per session) hold at
every line. The frames between the sides are counted per session, not
queued: no receiver step depends on another session's frame order.
`make spec-traces` runs `TRACE_GROW_TESTS` with FeatureGrow on (a linktrace
build announces it unless a fixed-window recorder runs: any other
`LINKTRACE*` variable, `traceFixedWindows`; `Trace.tla` checks `Link.tla`'s
fixed windows, `TraceCreditWaiters.tla` a grant of what the waiters took).
`spec/traces/grow-ok.ndjson` is accepted, and `make spec-mutants` rejects
`grow-no-keepup`, `-no-epoch`, `-no-cap`, `-no-budget`,
`-drop-keeps-growth`, `-grant-not-counted`, `-blocked-twice` and
`-send-past-credit`; `credit.go` with `peerBlocked`'s epoch check deleted
recorded a trace it rejects. `TestWindowGrowthRule` still takes the rule's
steps one by one, a row per mutant.

Liveness: `AllDelivered`. `CreditGrow.cfg` (two sessions, the budget
binding; ~30 s), `CreditGrowOne.cfg` (one session to its cap; seconds),
`CreditGrowWide.cfg` (4 bytes each, full only, ~3 min); `-coverage 1`
takes every action and branch but the two error branches (only mutants
reach them).

Mutants (`make spec-mutants`): `no-keepup` (NeverReadNoGrowth), `no-epoch`
(NeverReadNoGrowth: a BLOCKED before any data), `no-cap` (WinBounds),
`no-budget` (Budget), `drop-keeps-growth` (GrownAccount),
`grant-not-counted` (Conservation: data past the window, ErrCredit),
`fixed-cap-sender` (NoErr: growth toward a peer without FeatureGrow).
Witnesses (each violated): `WitnessGrew`, `WitnessCapped`,
`WitnessBudgetFull`, `WitnessStoppedFull`, `WitnessBlockedNoGrowth`,
`WitnessGrownDelivered`, `WitnessAheadPastFirst`.

### A wait for a turn (TurnBound)

What is on the path ahead of a session's next byte is the other sessions'
data, at most their windows (`TurnBound`): with fixed windows `(n-1) x W`,
with growth `(n-1) x W` plus the connection's growth, and a session's data
on the path does pass its first window (`WitnessAheadPastFirst`). On a
path that buffers more than the windows in front of its bottleneck (a
loaded host's autotuned socket buffers), every session is held at its
credit, and a session waits while the others' credit passes: the bound
peerlinktest's Fairness verdict rests on. A window's growth leaves with one
update, so the round in which the sessions grow puts a growth-sized run of
each on the path: `TestFairnessOnADeepPath` (16 MiB deep, 8 sessions at
4 MiB/s, `-race`) waited 7.2-9.2 MiB with growth, past the 7 MiB of fixed
windows in every run and past half the run in 10 of 50;
with fixed windows 2.0-3.9 MiB, none of 49 past it. That case runs with
fixed windows (`WindowMax` = `Window`) and holds the verdict's wait bound;
with growth it holds the share (every session at least a quarter of a fair
share), as a wait there is bounded by the grown windows, not the run.
Mutant `send-uncharged` (a data frame that takes no credit) fails
`TurnBound` alone (`CreditGrowTurn.cfg`).

## Credit's waiters (CreditWaiters.tla, 2026-11-05)

`Credit`'s methods are safe from any goroutine, so several senders may
`Acquire` on one session at once (relay's `serverStream.Send` did: 427 of 500 frames, every sender waiting). `Link.tla` gives a
session one writer and takes `Acquire` as one step; `CreditWaiters.tla`
is the wait inside it: `Waiters` acquiring `Need[w]` bytes `K` times each
on one session of window `W`, the receiver reading the bytes one at a
time and granting each quarter window back (`Consumed`), the grants in
order.

| action | the Go it models |
|---|---|
| `Check(w)` | `Credit.acquire`'s check under the lock: take the bytes (and send them), or wait on the session's wake channel, taken under the lock |
| `Read` | `Credit.Consumed`: a byte read, a window update once a quarter window was |
| `Grant` | `Credit.Grant` (and `refund`): the credit grows, `wakeAll` |

The code before woke waiters through one token of capacity one
(`sessionCredit.wake`, filled by `Grant`, emptied by a waiter): a grant
woke one waiter, which found too little for itself or took its bytes
and left the rest, and the others slept with credit there; the receiver
grants only for bytes it read, so nothing woke them. The design: a grant
closes the session's wake channel (`wakeAll`), so every waiter checks
again; the first waiter after it makes the next channel (none is made
while no sender waits).

- **`NoStrandedWaiter`** (invariant): no waiter sleeps while the session
  has the credit it waits for, unless it is woken.
- **`Conservation`**: credit, bytes on the wire, bytes read and not yet
  granted, and grants on the way make up the window.
- **`AllDone`** (liveness, weak fairness on every step): every `Acquire`
  completes. It needs `Need[w] <= W - T + 1` (`T` a quarter window): the
  receiver keeps up to `T - 1` read bytes ungranted, in any design.

`CreditWaiters.cfg` (in `make spec` and `spec-invariants`): three waiters
needing 5, 2 and 1 bytes, twice each, `W` 8 (grants of 2): 1,638
distinct states, depth 31, under a second; every action taken
(`-coverage 1`; `Grant`'s one-slot branch only by the mutants).
Mutants (`make spec-mutants`): `one-slot` (the code before) breaks
`NoStrandedWaiter` and, alone (`CreditWaitersLive.cfg`), `AllDone`;
`pass-on` (one-slot, and a waiter that takes its bytes and leaves credit
fills the token again: right only while every waiter needs the same)
breaks `NoStrandedWaiter` (a waiter needing less sleeps until the next
grant) and keeps `AllDone`. Witnesses (violated): `WitnessTwoWait`,
`WitnessTooLittle` (a waiter with credit there, too little for it),
`WitnessWakeAll` (one grant waking two). The guard:
`TestConcurrentAcquiresShareAGrant` (credit_wake_test.go: waiters of 5, 2
and 1 bytes, a grant of 3; red 20 of 20 before the fix).

**Traces** (2026-11-20): with `-tags linktrace` and
`LINKTRACE_WAIT=<dir>` each session's send credit writes, under
`Credit.mu`, its start (`Open`: the window), each `acquire` check (took
or waits) and each grant or refund to `<dir>/wait-<n>.ndjson`
(`trace_wait_on.go`), and `TraceCreditWaiters.tla` checks it: each
`acquire` call is a waiter of its own (`K` 1, its own `Need`); the
receiver is not the model's (a grant is the peer's window update, a
test's or a refund), so a traced grant gives back bytes the waiters took
(`Conservation` still adds up the window). `CreditWaiters.tla`'s
`Need <= W - T + 1` moved from an `ASSUME` into `AllDone`'s hypothesis
(`Satisfiable`): a traced `Acquire` may take the whole window; the
model's state space and checks are unchanged (1,638 distinct states). In
`make spec-traces`: `TestConcurrentAcquiresShareAGrant`,
`TestSessionWriteWaitingForCreditSeesFirstDeadline` and
`TestMuxSlowSessionIsolated`. A waiter that gives up (its write
deadline, the credit closed or forgotten) logs nothing: the model keeps
it waiting, which no invariant minds. Code mutant (planted by hand): the
check `s.n >= n-1` (a waiter takes a byte past its credit): the test
failed and its trace was rejected at line 3 (a take with too little
credit); kept as fixture `traces/wait-off-by-one.ndjson`. The lost
wakeup (`one-slot`) is not a trace check's: the woken waiter's steps
are all the model's, the others' missing ones leave a prefix it accepts;
the guard test and `CreditWaitersLive.cfg` catch it. Fixtures
(`make spec-mutants`): `wait-ok` accepted; `wait-off-by-one`,
`wait-unwoken` (a waiter checks again with no grant) and
`wait-over-window` (a grant past what was taken, `Conservation`)
rejected.

## The drain's cut (Link.tla "Mux.cut", 2026-11-09)

CONNDRAINFLAKE found a race in `Mux.cut` (fixed in 7dabd5e, guard
`TestDrainReturnsAfterTheCutItRaced`): the drain's timer and Drain's ctx
both call it, and the second returned while the first was still sending
its ABORTs. The model had the cut as per-session `Closing(ABT)` steps with
no Mux-level action and no Drain return, so TLC had no state where it
could happen; `-race` cannot see it (every step is locked) and a load
test rarely hits the window. This lane audited every spec action whose
code runs in more than one locked step or is entered from more than one
goroutine or timer.

| action | code | steps in the code | entered from | atomic in the code | in the model |
|---|---|---|---|---|---|
| the drain's cut | `mux.go` `Mux.cut` | `m.mu`: `cutting`, snapshot, `fail`; per session `Conn.sendAbort` (`wmu`: forget; frame, may wait); `closeFlushed` (`wmu`: flush; unlock; `CloseWrite`; wait for the peer's close, 1 s); 2 s timer; `Mux.Close`; `close(cutEnded)` | goAway's `AfterFunc` (timer goroutine), Drain's ctx (`Mux.Drain`, `Pool.Drain`) | no: 6 steps, 2 callers | **split** (was: per-session `Closing(ABT)`): `CutBegin`, `CutWait`, `CutForget`, `CutSend`, `CutFlush`, `CutClose`, `CutEnd`, `CutReturn` |
| Drain's return | `mux.go` `Mux.Drain`, `lateErr` | `goAway`; select on `Done` or ctx; ctx: `cut` | the caller | no: returns after `cut` returns or the connection closed | **added**: `CutReturn`; `DrainReturnsAfterCut` (a return on `Done` is after `closed` by construction) |
| goAway / drain | `mux.go` `Mux.goAway`, `conn.go` `Conn.goAway` | `goingAway` (no lock); `wmu`: GOAWAY, `goAwayAt`, flush; `ping` (`wmu`); `m.mu`: `leaving`; timer; goroutine waits for `drained` -> `leave` | Drain, `Pool.goAway` | no | already split: `GoAway`, `DrainPing`, `LeaveWhenDrained`; `goingAway` before `wmu` is the open's recheck (`OpenCheck`/`OpenBuffer`, review F2) |
| close after GOAWAY | `mux.go` `Mux.leave`, `conn.go` `Conn.closeFlushed` | `m.mu`: decide `left`; goroutine: `wmu` flush loop, unlock, `CloseWrite`, wait | `drop`, goAway's goroutine, `closeIdle`, the cut | no: a frame buffered between unlock and `CloseWrite` goes or not | one step (`Leave`): sound, a frame's step falls before or after it as in the code; a second call (leave and the cut) does nothing more (`CutFlush` on a shut side) |
| the connection's end | `conn.go` `Conn.Close`, `mux.go` `Mux.close` | `credit.Close`, `downOne`, `nc.Close` (`closeNet`: 100 ms at most); `m.mu`: `done`, sessions taken; each session's end | many (`Mux.Close`, the cut, closeFlushed's timer, keepAlive, `recv`'s EOF); `Mux.close` from Serve only | `Conn.Close` idempotent (`downOne`); `Mux.close` one caller | `CloseConn` (first call), `Down` |
| credit grant, window update | `credit.go` `Credit.Consumed`, `conn.go` `Conn.sendWindow` | `credit.mu`: count, grant decided; unlock; `wmu`: WINDOW | the session's reader (`OnPop`) | no | already split: `Read` (gpend), `SendWindow`; a grant after the session's ABORT goes out and the peer ignores it (`RecvWindow` of an unknown session) |
| Write | `mux.go` `Session.send`, `credit.go` `Credit.acquire`, `conn.go` `Conn.sendData` | credit taken; `wmu`: check, frame (may wait), check again | the writer | no | already split: `Acquire`, `SendCheck`, `SendBuffer`, `Refund` |
| open | `mux.go` `Mux.openChain`, `conn.go` `Conn.sendOpen` | `goingAway`; `m.mu`: `add`; `wmu`: check, frame (may wait), check again; Flush; on error `drop` | the opener | no | already split: `OpenCheck`, `OpenBuffer`, `OpenRefused`; a session in `Mux.sess` before its OPEN is in the cut's snapshot (`CutCand`); against the connection's close: `OpenRefused` (closed during the wait), `CloseAt` (a buffered OPEN dropped), `Down` (the opener reads lost) |
| accept of a peer's open | `conn.go` `Conn.recv` (credit opened, trace `Recv`), `mux.go` `Mux.serve` (`add` under `m.mu`) | two: the credit, then the Mux | the receive loop | no: the cut's snapshot can fall between | `RecvOpen` one step; the trace's `CutBegin` takes a snapshot that may lack it; now one read after the snapshot is refused (`Mux.add` under `m.mu`: `OpensAnswered`, "The crossed open's refusal") |
| answer | `chain.go` `Session.answer`, `conn.go` `Conn.sendAccept` | `ansOnce`; `wmu`: ACCEPT | `autoAccept` (first frame), `AcceptPath` | one `wmu` step; not checked against a forgotten credit: an ACCEPT after the cut's ABORT goes out, the peer ignores it | `Accept` (no credit guard, as the code) |
| Close, Reset, Abort | `mux.go` `Session.Close`/`Reset`, `chain.go` `Session.AbortWith`, `conn.go` `sendClose`/`sendAbort` | `once`; `wmu`: forget, frame (may wait); `m.mu`: `drop` | the application, a joint (`joint.abort`, `ended`) | no: the drop follows the frame | already split: `Closing`, `End`; the gap before the drop puts an ended session in the cut's snapshot (`CutCand`: its ABORT goes out after the CLOSE, the peer drops it) |
| CloseWrite | `mux.go` `Session.closeWrite` | `halfClosed`; `wmu`: CLOSE; `finSent` | the application, a joint | no | already split (review r2 LinkSession 1): `CloseWriteMark`, `CloseWriteSend` |
| refusal | `mux.go` `Mux.refuse`, `sendRefusals` | queued under `m.mu`; a goroutine's `sendAbort` | the receive loop | no | `RefuseMark`, `End`; after the end: C11 |

**Bug found (low; fixed in this lane)**: the cut with no session in its
snapshot closed the connection at once (`Mux.Close`), so frames buffered
behind a write in flight were lost: the CLOSE of a session that ended
just before the deadline (dropped from `Mux.sess`, so not in the
snapshot) never reached the peer, which read the connection's end
instead of io.EOF. The model's snapshot (`CutBase` plus any of
`CutEnded`: a session's drop follows its last frame) reaches it;
`CutLosesNoEnd` (the cut's close drops no session's end but at its 2 s
bound) fails with mutant `cut-closes-at-once` (the code before), 9
states deep. Fix: the cut runs closeFlushed on every connection (each has
FeatureChain), with no ABORT to send too (`mux.go` `Mux.cut`). Guard
`TestDrainDeadlineKeepsAnEndedSessionsClose` (failed before: the peer
read `link: connection closed`). `Conservation` now holds while both
sides still write (a frame after the cut's shut goes nowhere: the
crossed OPEN of `CutAbortsAll`), and `FinBeforeShut` is the graceful
drain's (`Leave`), not the cut's: a half-closed session the cut did not
abort loses its FIN to the cut's shut, as `CutAbortsAll` says.

**Bug found (a peer that never reads outlives its drain; fixed)**: the
drain's deadline ran only once the GOAWAY was written (`CutBegin` needed
`sentGA`), and a frame waits for room for as long as the peer reads
nothing. A peer that asked for much, stopped reading and went on sending
pings was alive to `keepAlive` and never cut: `Mux.Drain`, `Pool.Drain`
and a Node's `Drain` waited without end, whatever their ctx. The model had
no such peer: every frame was read in time (`WF(Recv)`), and a GOAWAY's
buffering was one step with the drain. `LinkDeaf.cfg` has it (`Deaf`: a
side that nothing makes read) and the ask for a drain apart from its
GOAWAY (`DrainAsk`, trace `DrainAsk`): `DrainStops` (a drain asked for ends
its connection, whatever the peer reads) fails with mutant
`cut-after-goaway`, the code before. Fix: `Mux.goAway` starts the
deadline's timer before it writes, `Mux.DrainReason` watches its ctx
meanwhile, and `Pool.goAway` writes to each connection on its own. The
cut's ABORTs still follow the GOAWAY (`Conn.gaOut`), so a peer that reads
learns why first: `ReasonBeforeCut`, mutant `abort-before-goaway`. Guards
`TestDrainEndsAPeerThatNeverReads`, `TestPoolDrainEndsAPeerThatNeverReads`,
`TestNodeDrainEndsPeersThatNeverRead`, `TestCutFollowsTheGoAway`; witness
`WitnessCutBeforeGoAway`. `Pool.Close` had the same shape for a connection
with no session (`closeIdle`: its last frames waited for without a bound):
`TestPoolCloseEndsAPeerThatNeverReads`.

**Bug found (data loss; fixed in the link audit)**: `Pool.Drain` at its ctx's
end closed its old connections at once (`Mux.Close`), not with the cut,
so it lost the same frames: an ended session's tail and CLOSE buffered
behind a write in flight (the peer read `link: connection closed`, its
Write and Close having returned nil). The model was right (`Pool.Drain`'s
ctx is one more of the cut's callers, `CutLosesNoEnd`); the code bypassed
the modelled action. Fix: `Pool.Drain` cuts each old connection
(`pool.go`), and waits for the cuts. Guard
`TestPoolDrainEndKeepsEndedSessionsTails` (failed before: the peer read 0
of 2000 bytes, then the connection's end); code mutant
`pool-drain-end-closes`.

**Invariants.** `DrainReturnsAfterCut`: a call of cut (so Drain) returns
only once the cut ended: its connection closed, so every ABORT it buffered
before was written or the connection's end came first, and the caller may
close what the sessions were joined to. `NoProtocolError` now also flags
**data after the session's end**: a data frame read for a session whose
CLOSE or ABORT this side already read (it was dropped unseen before: the
receiver keeps no credit for it).

**Mutants** (`make spec-mutants`, `LinkCut.cfg`):
`second-cut-early` (the code before 7dabd5e: the second call returns at
once) is caught by `DrainReturnsAfterCut`, 4 states deep;
`cut-keeps-credit` (the cut's ABORT leaves the credit: a Write after it)
by `NoProtocolError` (data after the session's end), 16 states deep
(`Conservation` no longer sees it: it holds only while both sides write);
`cut-closes-at-once` by `CutLosesNoEnd` (the bug above).

**Witnesses** (each must be violated): `WitnessCutWaits` (two calls, one
waiting), `WitnessAbortBeforeCut`, `WitnessCutAbortsEnded`, and the
non-guarantee `CutAbortsAll` (below).

**CONNDRAINFLAKE's open question**: a joint's `AbortWith` on a client
session racing the cut's own `sendAbort` of it. `LinkCut.cfg` has
`Session.Abort` (ABT) of the session the cut aborts (`DDL`), both orders.
Settled: both ABORTs go out (neither looks at the other: `sendAbort` does
not check the credit, `AbortWith`'s `once` is not the cut's); the peer
reads the first one buffered (`WitnessAbortBeforeCut`: the joint's reason,
though the cut began) and drops the second (its credit is gone: no
protocol error, `NoProtocolError` holds, and `Refines` holds on
`LinkCut.cfg`: the reader's end is typed once). Which reason the client
reads is the order of the two `wmu` steps; link guarantees neither. In a
relay, a joint aborts the client session only when the agent's side ended
first; after 7dabd5e a single relay lets its agents go only once its
clients' cuts ended, so the agent's end no longer comes first there.

**Finding (low; decided again and fixed in, "The
crossed open's refusal" below)**: `CutAbortsAll` (once the cut
closed the connection, every session open here had its ABORT sent or
ended at the peer) does not hold: an OPEN that crossed the GOAWAY and was
read after the cut's snapshot (a drain deadline shorter than the peer's
delay, or a snapshot that found no session: the cut then closes at once)
gets no ABORT, and its opener reads `lost`. Within link's guarantee (a
session cut at the deadline ends `reset` or `lost`, `GEnds`, LOADTESTS
above); an ABORT or refusal for it could only race the close the same
way. The cut's doc says "each session still open"; it means the ones in
its snapshot.

**Traced**: `TestChainDrainMiddleHop`'s
connections were rejected here, at the drop of a session whose CLOSE
ended both halves (README "The drop's split" below).

**Sizes** (TLC 1.8.0, `-workers 2`, loaded machine): `LinkCut.cfg`
(`Sids {1}`, the accepter writes 1 byte, `Ends {3, 5}`, `MaxOut 4`):
162,643 distinct states, depth 34, 7 s for the invariants (CI's
`spec-invariants`), 2 min with `Refines` and the liveness properties
(`make spec`). `-coverage 1`: `CutBegin` 377, `CutWait` 1,270,
`CutForget` 1,640, `CutSend` 787, `CutFlush` 2,303, `CutClose` 12,658,
`CutEnd` 40,696, `CutReturn` 61,866 distinct states (every cut action
taken). `LinkCutHalf.cfg` (with CloseWrite, `Ends {1, 3, 5}`): 2,931,298
states, 2.5 min (`make spec-nightly-wide`). `LinkDrain.cfg` no longer has the
cut (with it: past 6.4 million states): `Ends {0, 1}`, 299,581 states.

**Traces**: the recorder writes `Cut` (n: the snapshot's size),
`CutWait`, `Forget`/`Close` 5 (`cutAbort`), `CutEnd` and `CutRet`;
`Trace.tla` maps them (`CutTrace`), `Leave` to `CutFlush` once the
cut's ABORTs are buffered. In `make spec-traces`:
`TestDrainReturnsAfterTheCutItRaced`, `TestDrainDeadlineKeepsAnEndedSessionsClose`
(an empty snapshot's flush) and `TestDrainDeadlineAbortsAHeldSession`
(`Close`/`Forget` 5, so `CutForget`, `CutSend`); the summary counts
`Close 5`/`Forget 5`. `TestDrainDeadlineAbortsReachABusyPeer` was checked
once (21 traces, 80 cut ABORT events, all accepted; about 13k lines a
connection, 40 min): too long for each night. `TestChainDrainMiddleHop`
is traced.

## The crossed open's refusal (Link.tla `RecvOpen`, 2026-11-09)

LINKATOMIC's finding F1 (`CutAbortsAll` violated): an OPEN that crossed
the GOAWAY and was read after the drain deadline's snapshot became a
session the cut never aborted: its opener read the connection's end
(`lost`), though nothing had run on it and it could have opened
elsewhere. Decision (coordinator, 2026-11-09): such an OPEN is answered
with link's open refusal, never silence, as HTTP/2's REFUSED_STREAM.

**Only once the cut began.** An OPEN that crosses the GOAWAY before the
drain's deadline still runs to its end like any other session (since
v0.4.2; peerlink's drain contract, `ExampleNode_Drain`,
`TestDrainDuringHandshake`, `TestCrossedOpenRunsOnTheLeavingConnection`):
the graceful drain loses nothing, so it is unchanged (`LinkDrain.cfg`
has the same 342,742 states as before). Refusing every crossed OPEN (the
first reading of the decision) refused requests a drain should have
served (`ExampleNode_Drain` failed on the Linux runner) and would refuse
more clients' opens while a relay drains an agent link.

**Guarantee** `OpensAnswered` (`LinkDrain.cfg`, `LinkCut.cfg`,
`LinkCutHalf.cfg`): once a side's write side shut (Mux.leave's or the
cut's closeFlushed), every session the peer opened whose OPEN it read
before has its end (refusal, ABORT, CLOSE) on the way or ended at the
peer: it ends refused, aborted or ended, never lost while the connection
was up to answer it. Not with a crash, nor at the cut's 2 s bound (its
close comes before any shut). An OPEN read after the shut can get no
answer (`late`); `CutAbortsAll` stays a witness for that case only.

**Model**: `RecvOpen` of an OPEN read once the cut began (`cut.st`; the
code's check is in Mux.add under m.mu, where the cut takes its snapshot,
so an OPEN is in the snapshot or refused) on FeatureChain opens its
credit (it counts until the refusal is buffered, as every refusal's) and
marks the session `refd` with an ABORT due (`closing`); `End` buffers it
(Mux.sendRefusals). A `refd` session is in no snapshot (`CutBase`,
`CutEnded`: not in Mux.sess) and has no application (`AppStep`).
`CutFlush` waits for every refusal due (`RefusalDue`), and
`LeaveWhenDrained` for no session open, a refusal's too: Mux.shutWrite,
before closeFlushed. The refinement maps a refusal due to no read ended
yet (`shut`), and a refusal `End` buffers after the connection's end
(`Down`) types no end (the session ended first: `Refines` on
`LinkCut.cfg` failed without it, 9 states deep, `make spec` only: CI's
`spec-invariants` checks `Refines` on `LinkCrash.cfg`); the interface is
unchanged (the opener reads `reset`: ErrOpenRefused).

**Mutants** (`LinkCut.cfg`): `open-after-goaway-unanswered` (the code
before: the OPEN read after the snapshot runs, out of it) is caught by
`OpensAnswered` 7 states deep; `shut-before-refusal` (the cut's
closeFlushed with a refusal still queued: the race Mux.shutWrite closes)
too, 7 states. Witnesses (violated, as they must be): `WitnessShutAnswers`
(the write side shut under a session the peer opened, its ABORT on the
way), `WitnessDrainRefused` (an opener read the cut's refusal).

**Sizes and coverage** (TLC 1.8.0, invariants, `-coverage 1`):
`LinkCut.cfg` 126,838 distinct states (162,643 before: an OPEN after the
cut is refused, not a session), depth 34, every action taken, the
refusing branch of `RecvOpen` in 317 states; with `Refines` and the
liveness properties 6.5 min; `LinkDrain.cfg` 342,742, as before (13.5 min
with `Refines` and liveness).

**Code** (`mux.go`): `Mux.add` refuses a peer's open once `m.cutting`
(`errCut`), and `Mux.serve` answers it `CodeDraining`; `Mux.shutWrite`
waits for the refusal goroutine and then queues no more (an OPEN read
after it is one read after the shut), called by `Mux.closeFlushed`
before `Conn.closeFlushed` in `leave`, `closeIdle` and the cut. Guard
`TestOpenReadAfterTheCutsSnapshotIsRefused` (a test hook holds the cut's
first ABORT while the OPEN is read; failed before: `link: connection
closed`), in `make spec-traces`. No wire change: the refusal is the
existing abort refuse (code 2, draining; WIRE.md 9).

**Traces**: the cut's refusal logs `Forget` 4 and `Close` 4 (sendAbort);
`Trace.tla` maps the forget to no step (`RefusalDue`: End forgets) and
the close to `End`; one whose `Recv` was logged before the cut's `Cut`
event is an accepted session in the model, refused (`RefuseMark`). A
refusal Mux.shutWrite drops (read after the shut was decided, before
closeFlushed logs `Leave`) leaves the model's refusal due: the trace
check does not hold `Leave` to it for that reason.

## The drop's split (Link.tla `Drop`, 2026-11-09)

LINKATOMIC found `TestChainDrainMiddleHop`'s traces rejected: the model
dropped a session whose CLOSE ended both halves (`CloseWrite` after the
peer's FIN) and forgot its credit in the step that buffered the CLOSE,
where the code forgot it in `Mux.drop`, after the frame: a WINDOW
received between was charged to a credit the code still knew.

**The code was wrong, not only the model (medium; fixed in this lane).**
The peer drops the session when it reads that CLOSE (`RecvClose`: its
own FIN was buffered) and may open another at once: its count of open
sessions fell. This side counts its sessions by their credit
(`Credit.count`, max_sessions), so a receive loop reading that OPEN
before `Mux.drop` ran refused it with `ErrFull`, the connection's end,
with every session on it. Guard: `TestCloseWriteEndingBothHalvesFreesItsSessionAtOnce`
(`MaxSessions` 1; a test hook holds `closeWrite` after its CLOSE; failed
before: `link: connection closed`, 3 of 3). Mutant `drop-forgets-late`
(the code before: the credit forgotten in `Drop`) on `LinkSessHalf.cfg`
(two sessions of the dialer, max_sessions 1, a CloseWrite each way, no
data) is caught by `NoProtocolError` (open past max_sessions), 15 states
deep.

Fix (`Credit.halfClosed`): the credit records each direction's half CLOSE
(`fins`); the second ends it under the credit's lock: this side's, once
its CLOSE is buffered and wmu still held (no write takes the buffer
without wmu, so the peer cannot have read it), with the trace's `Close` 1
logged under the same lock; the peer's, in `Conn.recv` before the next
frame is read, with its `Recv` close. `Mux.drop` then forgets nothing
more.

**The split**: `CloseWriteSend` (and `CloseWrite`, its trace form) forgets
the credit when the peer's FIN was read (`HalfForget`) and leaves the
session open; `Drop` (new, weakly fair, a `Next` disjunct of its own for
`-coverage`) takes it out of `Mux.sess` (`st` gone, `pclosed`). Between
the two, a WINDOW for it is ignored (no credit) and `Mux.leave` waits
(`LeaveWhenDrained`: no session open). The peer's FIN read after this
side's CLOSE still drops the session in the receive step (`RecvClose`:
the receive loop's `Mux.serve` drops it before the next frame). No
invariant was narrowed.

**Traces**: the recorder logs `Drop` in `Mux.drop` (every drop; Trace.tla
maps it to `Drop` while the session waits for it, else to no step: the
other drops follow a step that already ended the session in the model).
With the drop split, `TestChainDrainMiddleHop` showed a second gap: a
joint's `AbortWith` of a session already gone (the peer's ABORT read, or
the connection's end), whose `Forget` 3 and `Close` 3 the model had no
step for (`Closing` needs the session open); `LateAbortForget` and
`LateAbortSend` (Trace.tla only) take them, the ABORT dropped by the peer.
`TestChainDrainMiddleHop` and the guard are in `make spec-traces`.

## Two joints' holds (HopHold.tla, 2026-11-20)

A path with a joint at each end of the agent link: the agent's
(`joinTarget`: its TCP target and the agent-link session) and the
relay's (a TCP visitor and the agent session). A joint that passed its
app's FIN on syncs (`joint.sync`), and while it syncs holds the other
direction's clean end from its app (`Join.tla`'s hold); that held end
carries the ENDACK of it (`ackEnd`). Since RELAYCLOSE the hold ends when
`CloseWriteSync` returns, at the far end's ENDACK. With both apps
half-closing within one trip of each other, the agent's joint waits for
the relay's ENDACK of the visitor-bound end, which the relay holds until
its own sync returns with the agent's ENDACK, which the agent holds until
its sync returns: a cycle only the idle bound breaks, 30 s later, with a
reset of both apps although every byte arrived (finding 1, confirmed in
code: both
apps read every byte, then `connection reset by peer` at 30.15 s, both
joins `ErrEndAckIdle`). Fixing the hold alone left the second defect
(finding 2): the held end whose session ended meanwhile (the `Done`
branch of `joint` direction end) closes a TCP app without `ackEnd`, so
the peer's `CloseWriteSync` still waited 30 s; with both fixed the run
ends cleanly in 263 ms (`chain-fix-experiment.diff` there, not landed:
 owns the code).

Design: the hold ends at the receipt (the Sync pong after the CLOSE:
the next hop's Mux holds the tail and the FIN, `Join.tla`'s original
sync), the ENDACK at the onward end. The ENDACK waits only for Muxes and
kernels, the hold only for a Mux: no wait-for cycle (prior art: deadlock
freedom by a wait-for graph without cycles, Coffman et al. 1971; the
receipt is TCP's own ACK, RFC 9293). `HopHold.tla` (`HopHold.cfg`, 118
states, every action but `AppRead` taken; `HopHoldSeq.cfg`, 117, and
`HopHoldConc.cfg`, 142, every one but the mutant's `HoldFin`): G, R, a FIFO each way between them, both
apps' FINs at any time. Invariants `HoldTruth` (an app's reads end only
once its own FIN sent before is at the next hop's Mux), `AckTruth` (an
end is acknowledged only once the exit app's kernel has it); liveness
`BothEnd` (every end sent is acknowledged: nothing fails here, so no
idle bound may be needed; failures are `RelayedClose.tla`'s and
`Join.tla`'s). Mutants: `hold-until-ack` (the code today, finding 1:
`BothEnd`), `held-end-no-ack` (the code today, finding 2: `BothEnd`),
`no-hold` (`HoldTruth`), `ack-on-receipt` (relay-core's gRPC stream
today: `AckTruth`). Witnesses: `WitnessHeldThenDone`, `WitnessCrossing`.

A joint's close (2026-11-20): a joint closes its app's
conn whole (and the session) only once both its directions ended, its
app's end acknowledged and the other end passed to the app (`JointDone`,
peerlink `joint.finish`). An app conn may be a link session (a relay SDK
end; at the relay, the session toward a joint whose other side syncs
too), whose peer reads a whole close before its end was acknowledged as
a reset (`Session.Close`'s nack since). The held end of
a session that ended (both halves: `joint.ended`'s `Done` branch) closed
its destination at once (`dst.Close`), before the other direction, still
in its sync, passed the ENDACK of that conn's own end: on nfltr-pipe's
relayed path the relay's joint reset the listener's agent session and
the listener exited 6 after a clean two-sided end (pipe
`TestSecondDialIsReset/relayed`, 22 of 50 with link main). Invariant
`CloseAfterAck` (a joint closes its app's conn only once the app's end
was acknowledged), liveness `Closed`; mutant `close-at-end` (the code
before: `CloseAfterAck`); witness `WitnessClosed`. Guard
`TestHopClosesASessionOnlyOnceItsEndIsAcknowledged`. The recorder logs
each close of an app conn whole as `Closed` (`JointDone`): `joint.finish`, and the `Done` branch's close while the
direction from that conn still runs, so a trace of the code with
`close-at-end` put back is rejected (`hophold-close-at-end`).

Trace recorder (`-tags linktrace`,
`LINKTRACE_HOPHOLD=<dir>`, `peerlink/trace_on.go`): a test marks the
two joints of one path by their app conns (`TraceHopHold`: G's target,
R's visitor), and each joint's `CloseWrite` (`AppFin` of the direction
it enters), `Fin` (`ExitEnd` of the one it exits, `n` 1 held),
`Synced` (`Recv` of the receipt), `Acked` (`Recv` of the ENDACK: its
`CloseWriteSync` returned clean), `Closed` (`JointDone`) and `Lost` go to
`<dir>/hophold-<test>.ndjson` under peerlink's trace lock (both joints
in one process: a step logged before its frame's write, a receipt after
its read). A Mux's receipt of a FIN and a held end's `Release` are not
logged: `TraceHopHold.tla` lets TLC take them; it accepts a trace once
every line is taken, every end sent is acknowledged and both joints
closed (`BothEnd`, `Closed` on the finished run), `CloseAfterAck`
checked on every state; `Lost` is no step (nothing fails here).
`make spec-traces` checks both runs of `TestJoinCrossingHalfClosesEnd`;
`TestHopHoldTraceEventsMapped` keeps the recorder's events and the
module's steps the same. Fixtures (`make spec-mutants`), each recorded
from the code with the mutant put in: `hophold-ok-crossing`,
`hophold-ok-sequential` accepted; `hophold-hold-until-ack` (sequential:
`Acked` before `Synced`), `hophold-hold-until-ack-crossing` and
`hophold-held-end-no-ack` (crossing, the lines before the idle bound's
resets: an end never acknowledged), `hophold-close-at-end` (crossing:
R's `Closed` after its `Synced`, before its `Acked`) and
`hophold-unknown-step` (the same run with its `Lost` lines) rejected.

A held end run inside a receipt callback (2026-11-21): a joint whose held end is the other side's whole
close ran that end's `CloseWriteSync` inside the receipt callback of its
own sync (`joint.sync` -> `CloseWriteSyncReceived(received)` -> `unhold`
-> `fin` -> `ended`'s `ds.CloseWriteSync()`), so the sync's own
`CloseWriteSyncReceived` could not return, and the ENDACK it passes back
(`ackEnd(src)`) waited for the far end to acknowledge the other
direction. A QUIC far end acknowledges at its app's read (quiclink's
'E'; a link far end at receipt), so an agent over QUIC that half-closes
with `CloseWriteSync` before it reads the client's tail (the client wrote
and closed whole) waited out the idle bound (30 s, `ErrEndAckIdle`):
`TestEndAckRelayedCloseSequentialApp` (quiclink) failed at 30.0 s on its
third run (before: goroutine dump `peerlink.(*joint).ended.func2` under
`link.(*Session).CloseWriteSyncReceived`). `HopHold.tla` models it:
`SeqApp` (`HopHoldSeq.cfg`: R's app a QUIC far end whose app reads only
once its own `CloseWriteSync` returned; `Pass` then `AppRead`, the
ENDACK at the read), `Tell` (the sync returned and passed its app's
ENDACK on: the code's `Acked`, then `ackEnd`), `inRcv` (a held end in
the receipt callback). Invariant `NoStuck` (every state finished or with
a step: the safety proxy of `BothEnd`, so `make spec` catches a wait-for
cycle in seconds; it also catches `hold-until-ack` and `held-end-no-ack`).
Mutant `hold-in-receipt` (the code before: `NoStuck`, and `BothEnd`,
`Closed` without it), witness `WitnessReadAfterTell`. Fix: the receipt
ends the hold (`syncing`, `Synced`) in the callback and starts the held
end on its own goroutine (`unhold(ok, async)`); after
`CloseWriteSyncReceived` returned the held end still runs inline. 10 runs
in 0.5 s.

Traced with a QUIC far end (2026-11-21): quiclink's
`TestJoinsHoldOntoASequentialQuicApp` builds the two joints in quiclink's
module (peerlink's tests cannot: quiclink's module requires link), G a
TCP target and a link session, R that session's peer and a quiclink
session whose app reads its end only once its own `CloseWriteSync`
returned; a read gate on G's link conn holds R's CLOSE until R's Mux
answered the target's, so R holds that end (14 of 15 Mac runs; the
others' interleavings are steps of the model too). The test marks the
joints through `internal/linkhook` (`TraceHopHold`, `TraceHopRead`,
which peerlink's recorder sets under `-tags linktrace`); quiclink's
`readEOF` logs `AppRead` (the app's read of R's end, `j` "R") before it
sends the 'E', under peerlink's trace lock. `make spec-traces` checks its
three runs as `hopholdquic` with `SeqApp = {"R"}` (`hhtraceseq`): every
module step is taken by a trace now. With the mutant put back
(`unhold(true, false)` in the receipt callback) the test fails at 30.0 s
(`ErrEndAckIdle`); fixtures `hopholdseq-ok-held` (accepted) and
`hopholdseq-hold-in-receipt` (the lines before the idle bound's `Lost`:
rejected) in `make spec-mutants`.

A joint of two syncing conns (2026-11-21): R joins the link session toward G and a quiclink session
whose app is a QUIC far end. Its app's FIN goes onto the session with
`joint.sync` (syncing, the hold on); the session's end, G's FIN, took
`joint.ended`'s `Done` branch (held) only once the session had ended
whole, and before R's own CloseWrite went out (the sync's goroutine had
not run it yet) the `syncerOf(dst)` branch: a second `joint.sync` onto
the quiclink session, unheld, so an app reading beside its
`CloseWriteSync` read the peer's EOF with its own FIN still at R, and the
recorder logged that pass as a second `CloseWrite` (once in 4 runs:
`hopholdseq-sync-no-hold`, rejected). Design: an end read from a link
session onto a conn that syncs it too (not a link session) is an exit
end like a whole close's, held while the other direction syncs and
released at that sync's receipt, a link Mux's; the other way never
holds: the app's FIN onto the session waits for no exit end onto the
app, whose acknowledgement is the app's read (a sequential app reads
only once its own `CloseWriteSync` returned: a cycle). `HopHold.tla`:
`ConcApp` (`HopHoldConc.cfg`, 142 states: R's app a QUIC far end whose
app reads while its `CloseWriteSync` waits; `QuicApp` = `SeqApp` \cup
`ConcApp` acknowledge at the read), and `HoldTruth` judged at the pass
onto the app conn (`Pass`) for every app, as for a TCP app's kernel: an
app that half-closes after the end was passed may read it at once.
Mutants `sync-no-hold` (the code before: `HoldTruth`, in
`HopHoldConc.cfg` and `HopHoldSeq.cfg`), `hold-app-fin` (a hold in that
branch for any sync, the app's FIN held until its own read:
`NoStuck` in `HopHoldSeq.cfg`; `HoldFin`, the action only it takes);
`hold-in-receipt` still caught; witness `WitnessConcRead`. Guards
(no timing: R's sync of the app's end waits before its CloseWrite on a
test's `internal/linkhook.Joint`, so R's session cannot end whole when
G's FIN reaches R; the hook also reports the hold):
`TestJoinHoldsAnEndOntoASyncingApp` (peerlink, a TCP app behind a conn
that syncs) and `TestJoinHoldsOntoAConcurrentQuicApp` (quiclink, the QUIC
far end): with the code before, R passed G's end with a sync of its own
on every run. The fix: `joint.ended` takes the `Done` branch for that end
too (a whole close's `dst.Close` only when the session ended whole).
`make spec-traces` checks the quiclink run as `hopholdconc`
(`hhtraceconc`, `ConcApp = {"R"}`); fixtures `hopholdconc-ok-held`
(accepted) and `hopholdconc-sync-no-hold` (the code before, the lines
before the test's failure) rejected. A link session behind another type
(relay-core's metered conn, a budgeted nf1 leg) is a link session to
these rules when the wrapper has `Unwrap() net.Conn` (`peerlink.Join`'s
doc, `linkOf`): hidden, its end onto a quiclink session
took `joint.sync`, unheld, and its connection went unwatched (Join.tla
`Lost`). The spec is unchanged (the bug was the classification); guards
the `wrapped` cases of `TestJoinHoldsAnEndOntoASyncingApp`,
`TestJoinLostWhileTheClientIsIdle` and quiclink
`TestJoinHoldsOntoAConcurrentQuicApp`.

A drained connection under a held ENDACK (2026-12-08; a relayed nfltr
pipe across a replica's drain exited 6, reset, with every byte back,
once). R's app conn is a link session (nfltr pipe) on a
connection R's side drains (a replica's SIGTERM). R's ENDACK of V's end
is held (`HoldEndAck`) until G's comes, but R passes G's end to V at
the receipt; V acknowledges it at once, the session has ended at R's Mux
and R awaits no ENDACK, so `Mux.leave` closed the connection with R's
ENDACK still to go: V's `CloseWriteSync` read the connection's end.
`HopHold.tla` `DrainR` (`HopHoldDrain.cfg`, 302 states, every action but
the mutant's `HoldFin`): `Drain`, then `Leave` only once R told V's end;
invariant `DrainKeepsAck`, liveness `Leaves`, witness `WitnessLeft`,
mutant `leave-ignores-held-ack` (the code before: `DrainKeepsAck`). The
code: `Session.owe` counts a session dropped with its held ENDACK unsent
(`Mux.owed`); `Mux.leave` waits for it; `AckEnd` or `sendNack` settles it
(`TestLeavingConnectionWaitsForAHeldEndAck`, failed at round 0 before;
code mutant `leave-ignores-held-ack`). Prior art: TCP's orderly release
(RFC 9293 3.6), a side closes only after its last ACK went.

## The end's answer in a race (EndAnswer.tla, 2026-12-27)

Finding: under load about one relayed session in 2000 kept its opener
waiting 30 to 60 s after its client had left. The opener's
`CloseWriteSync` waits for the answer to its end. The client had closed
the session whole, so the relay's joint reset its session toward the
opener (`AbortWith`), at the moment the session's second half close ended
it. By then the peer has forgotten the session and only waits, so the
answer is a reset of its own kind, the nack (`Session.nack`). `nack`
looked at `done`, which `Mux.drop` closes last, and sent nothing; the
reset then found `peerClosed` set and sent nothing either. With the flush
of this side's CLOSE slow, the same came from `finSent`, noted after
`nack` had looked. The wait ended at the idle bound (`ErrEndAckIdle`):
late and with an error, never as a clean end, and no byte was lost.

The other models take a hop's answer as one step (`RelayedClose.tla`
`JAck`), so none could show it. `EndAnswer.tla` takes one read or write of
the flags per step (171 states): `Answered`, once the joint's calls
returned the peer's end has its answer, and `Ends`. Mutants
`no-late-nack` (the code before) and `late-nack-on-done` (the answer still
hangs on `done`); witnesses `WitnessLateOpen`, `WitnessUnnoted` (the two
orders), `WitnessNack`, `WitnessReset`.

| action | code |
|---|---|
| `RecvFin`, `RecvLook`, `RecvDrop` | `mux.go` `Mux.serve` (code 1), `Mux.drop`, `Session.ended` |
| `CwSend`, `CwNote`, `CwLook`, `CwDrop` | `mux.go` `Session.closeWrite`, `Mux.drop` |
| `RsNack`, `RsOnce`, `RsLook`, `RsSend`, `RsLate` | `mux.go` `Session.Reset`, `chain.go` `AbortWith`, `endHere`, `endack.go` `nack`, `lateNack` |
| `ClStart`, `ClLook` | `mux.go` `Session.Close` |

The fix: a reset that finds `peerClosed` looks at the two halves again and
answers (`lateNack`). `TestResetWhileTheSecondHalfCloseEndsTheSession`
forces both orders, for `Reset` and `AbortWith` (all four red without it);
code mutant `reset-no-late-nack`. A quiclink session decides its answer
under one lock (`ackWith`) and has no such window.

## The end read by the far program (2026-11-27)

Finding (pipe `TestReceiverStopsAfterArrival`, 100 of 100
runs red on the Linux VM on both paths; pipe `docs/reliability.md`
defect 5): a receiver whose transport holds the whole stream and whose
program then fails (its stdout broke) left the sender's clean Close nil:
nfltr-pipe's listener exited 0 while the dialler exited 6. Relayed,
link's far end sent ENDACK when its receive loop took the CLOSE
(`mux.go`, "a far end: received is taken"); direct, pathswitch counted
the END in its ACK once `take` had it; the relay SDK's acked end
(`client/agent/queue_close.go` `ackedEnd`) waited for the data bytes
only. All three are a receipt, not the far program's read.

Invariant (pipe `spec/Pipe.tla` CleanExit's assumption, now the
transport's contract): a clean `CloseWriteSync` (or a direct `Close`,
`WaitAcked` of the END) returns nil only once the peer's program read
the end: its `Read` (`WriteTo`, a Pump) returned io.EOF, or it closed
the session whole after reading every byte (a reader that knows the
stream's length). Otherwise the Close reports the peer's reset or
failure, or the idle bound.

Who acknowledges when:

| transport | the acknowledgement | code |
|---|---|---|
| link far end | ENDACK at the reader's io.EOF (`Session.end` -> `readEnd`), or at `Close` after every byte read (`ackAtClose`); a Close with a byte unread sends the CLOSE (or, both halves passed, a reset): the waiter reads `ErrReset` | `endack.go`, `mux.go` (the receipt ack deleted) |
| link hop (`Config.Hop`) | unchanged: the join holds it until its onward `CloseWriteSync` returned (`HoldEndAck`, `HopHold.tla`); the other direction's whole close of that session now waits for that answer to go first (`joint.taking`): the far end's ENDACK and CLOSE come back to back once it acknowledges at its read, and the CLOSE overtook the ENDACK in the two directions' race (`TestJoinPassesTheEndAckBeforeTheClose`, red at run 0; `RelayedClose.tla` `JAck` passes them in order) | `join.go` |
| quiclink | unchanged: 'E' at Read's io.EOF (the reference this lane follows) | `peerlink/quiclink/endack.go` `readEOF` |
| pathswitch | the END counts in R's ACK (and RESUME, OPEN) only once its application read it (Read's io.EOF) or closed its reading with every byte read; a Close that dropped bytes never acknowledges it and resets the session once the END came (`DirectPath.tla` `RCloseReset`); a RESUME without an END not yet read makes S send it again, which R drops; an Abort first sends the ACK due (an END read, then a stop: the peer's direction stays clean; `Ack` then `AbortBy`) | `pathswitch/conn.go` (`rEOF`, `rLost`, `rpos`, `take`, `abort`) |
| relay SDK acked end (direct) | `WaitAcked(Written()+1)`: the END too, not only the bytes | relay `client/agent/queue_close.go` |
| end-to-end TLS | tlsend's `Read`, at the peer's close_notify, starts taking the transport's END behind it in the background (within `EndBound` when the peer keeps the transport; `Close` waits for it): the link END is read once the program read the close_notify, so its ENDACK goes; in the background, a peer that sends its FIN only after this end's Close costs the Read nothing | relay `client/tlsend` (`TLSEnd.tla` `YTake`) |
| TCP visitor leg, gRPC stream | unchanged: a receipt (the far program is not ours; `EndAckLeg.tla` `AtReceipt`) | relay-core |

TLS close_notify: crypto/tls reads nothing past the close_notify, so a
reader under end-to-end TLS never reads the link's END itself. With the
acknowledgement at the reader's io.EOF and tlsend's Read stopping at the
close_notify (the prototype), each end's `CloseWriteSync`
waited for the other's ENDACK, which each end's Close (after its own
`CloseWriteSync`, nfltr-pipe's order) was to send: every clean relayed
session held 30 s (the idle bound) and exited 6. The acknowledgement is
not redefined against close_notify (link knows nothing of TLS); tlsend's
Read takes the END instead (`TLSEnd.tla` mutant `stop-at-notify`:
`XEnds`, `YWEnds`, `YCloses`).

Tests that encoded acknowledgement on receipt: `TestEndAckWaitsForTheFarEnd`,
`TestEndAckExitThenTheFarEndWrites`, `TestCloseWriteSyncOnALeavingConnection`,
`TestFinThenFailureReadsEOF`, `TestJoinFailureAfterFinDeliversTheTail`
waited in `CloseWriteSync` while the far end read nothing yet. They
change, because their far end never read the end while the Close waited:
the first now asserts the new rule (C's Mux holds the end, the Close
still waits until C's reader takes it); the next two read concurrently
with the Close, as a far program does; the last two wanted only "the
peer's Mux has the FIN" and use `CloseWrite` then `sync` (the ping's
pong), which is exactly that. New guard: `TestEndAckWaitsForTheReader`
(read to EOF, read every byte then Close: nil; a reset after arrival, a
Close with a byte unread: `ErrReset`), pathswitch `TestEndAckedOnlyOnceRead`
(the same four and read to EOF then Abort: clean) and
`TestCloseReadDropsAndResets` (was `TestCloseReadDropsAndAcknowledges`:
the END of a stream dropped unread is never acknowledged).
Pathswitch tests changed for the same reason: `TestCloseWaitsForALivePeerPastLinger`
(the bytes after the Close are dropped: a reset, not the clean end),
`TestAbortAfterCleanKeepsTheTail` (the client reads while the server
waits), `TestResetKeepsACleanDirection` and
`TestCleanCloseThenStreamDiesEndsTheWriter` (the waits name the END's
acknowledgement only where the reader read it).

Traces: pathswitch's `Abort` line carries x "unread" when the end resets
for a peer's END its program never took; `TraceDirectPath.tla` maps it
to `RCloseReset` at R, and at S, once this direction is Clean, the
reset is the other direction's, outside `DirectPath.tla` (its header):
from it on every later line is still checked (`PostStep`; before
TRACEGAP the check jumped to the trace's end and took none of them):
no byte of the direction written, sent or taken again, R's application
reads only bytes it took before the reset, no ACK, OPEN count or taken
ACK past what R received, R takes the reset once, no second reset, no
FIN, no RESUME. Any other reset after Clean (fixture
`path-abort-after-clean`) still maps to no action. `ReadEOF` maps to
`AppEOF`. pathswitch traces each `Close` with what it returned (x ""
nil, "reset", "error"): an end that took part in a reset never closes
nil, and after `OtherReset` both ends' Close return the reset
(`CloseTells`). Fixtures: `path-ok-reset-tail` (the recorded
`TestEndAckedOnlyOnceRead/read_a_byte,_then_Close`, accepted) and one
bug each after the reset, which the check before accepted:
`path-data-after-reset`, `path-read-untaken-after-reset`,
`path-ack-after-reset`, `path-reset-twice`, `path-fin-after-reset`,
`path-close-nil-after-reset`, `path-close-error-after-reset`. Code mutant `close-reset-nil` (Close returns nil after a reset) now
names `Close`; trace mutant `close-reset-nil-traced`: with it,
`TestCloseReadDropsAndResets` (which does not look at its Close's
error) passes and its trace is rejected.

Specs (checked with `-coverage 1`, every action taken): `EndAckLeg.tla`
(R's application `RRead`, `REof`; invariant `ReadTruth`, mutant
`ack-on-receipt` on both configurations; witnesses
`WitnessFailAfterArrival`, `WitnessReadThenClose`; 878 and 1,172
states), `RelayedClose.tla` (C's acknowledgement at `CEnd` or at
`CClose` after every byte, C's reset `CReset`; invariant `ReadTruth`,
mutant `ack-on-receipt`; witnesses `WitnessResetAfterArrival`,
`WitnessReadThenClose`; 144,149 states), `DirectPath.tla` (`rEOF`,
`AppEOF`, `RCloseReset`, `EndRead`; invariant `EndTruth`, mutants
`ack-on-receipt`, `close-took-end`; witnesses `WitnessEndRead`,
`WitnessCloseDropReset`; `DirectPathClose.cfg` 109,825 states; mutant
`resume-drops-fin` deleted: a RESUME without an END not yet read is now
the design, R drops the END sent again), relay `TLSEnd.tla` (mutants
`ack-on-receipt`, `stop-at-notify`). Every earlier mutant is still
caught, every witness reached.

An END taken on a stream left: a RESUME (OPEN) sent
while the END was taken but not yet read has no END, so S sends it
again from there (nxt = Total). R's ACK of the END, once its program
read it, then exceeded what S had sent on that stream, S's protocol
error ("ACK(2797), sent 2796": a direct session's END read just after
the move, nfltr `TestGroupDial`). R's ACK counts the END only once it
took it on its stream or the RESUME that opened it counted it
(`AckPos`, `rEndHere`; pathswitch `ackPos`, `rEndHere`); invariant
`AckSent` (an ACK S takes never exceeds `nxt`), mutant `ack-end-unsent`
(today's code before the fix), witness `WitnessEndAckMoved` (an END
sent again, then acknowledged on the new stream). Prior art: TCP's
receiver acknowledges only what arrived on the connection (RFC 9293
3.10.7.4: an ACK of something not yet sent is answered and dropped).

Prior art: the end-to-end argument (Saltzer, Reed, Clark 1984: a
transport's delivery is no application's receipt); TCP's close with
unread data sends RST (RFC 9293 3.10.4 and RFC 1122 4.2.2.13), the
model for a Close with a byte unread; SSH's channel close answered by
the peer's (RFC 4254 5.3); quiclink's 'E' at Read's EOF.

Cross-version (an old peer acknowledges on receipt, the new one at its
reader): a new sender with an old far end gets the ENDACK at the old
Mux's receipt, the contract before (no hang, the weaker guarantee); an
old sender with a new far end waits until the new end's program read
the end, so its Close returns later, and with an error where the far
program failed or closed with bytes unread (before: nil). An old
pathswitch R acknowledges the END at take; a new R acknowledges it
later and drops an END sent again (an old R took a second END as a
protocol error, but an old S resends only from a RESUME without it,
which an old R never sends). No wire change: no feature bit.

Idle bound: a far program that holds the session but neither reads its
end nor closes for 30 s (`endAckIdle`) now ends the sender's
`CloseWriteSync` with `ErrEndAckIdle` and a reset, as a mute far end
did; before, its Mux's receipt ended the wait at once.

Dogfood: nfltr-pipe (nfltr's own pipe, its matrix in pipe's `make ci`)
is the first user; `TestReceiverStopsAfterArrival` runs on both paths.

## One leg's end acknowledgement (EndAckLeg.tla, 2026-11-20)

 S may end its stream after any number of
bytes, and on link R's clean whole close (`RClose`, `rclosed`) is a
`"close"` frame S reads clean when it wrote nothing (`EmptyClosed`,
`NoFalseReset`, `AckTruth` admits it; mutant `close-resets`, witness
`WitnessEmptyClosed`).

 QUIC too (`CloseKinds`). quiclink's clean
`Close` sends 'C' 'A' on the control stream, a `Reset` (or an abort, a
refusal) a bare 'A'; the waiter reads 'C' 'A' as R's `"close"`: nil when
its session wrote no byte, else `ErrReset`. When R's STOP_SENDING
(`CodeClosed`, sent only by a clean `Close`) reaches S before S's own
FIN, `CloseWrite` fails and S reads the same from the stream's error
(`SClose` with `sfail`). An older peer ignores 'C' (no varint follows it)
and reads 'A' as before; an older closer's bare 'A' is a reset, as
before. `EndAckLegQuic.cfg` checks `NoFalseReset` (686 states); mutant
`close-resets` there is quiclink before (`NoFalseReset`), witness
`WitnessEmptyClosed`. The recorder logs `SClose`'s `w` ("0": no byte
written) and `SRecv`'s `t` "close"; fixtures `ok-empty-close` (accepted)
and `close-resets` (rejected).

`RelayedClose.tla` and `HopHold.tla` model a leg as one FIFO whose far
end acknowledges on in-order receipt. `EndAckLeg.tla` checks that each
transport gives that (`Kind`): `link` (FeatureEndAck), `grpc` (a
ConnectTCP stream's `EndAckFrame`), `tcp` (the peer kernel's ACK of the
FIN: Linux `TCP_INFO` `tcpi_unacked` and `tcpi_notsent_bytes` 0, RFC
9293 3.10.4) are one FIFO each way (`EndAckLeg.cfg`, 192 states);
`quic` (`EndAckLegQuic.cfg`, 306 states) hands frames up in any order
(lost and resent packets, RFC 9000 2.2) and carries the acknowledgement
on the connection's control stream (quiclink's 'E', as HTTP/3's control
stream, RFC 9114 6.2.1), unordered with the session's RESET_STREAM, so
the receiver's later failure goes on the control stream too ('A') and
the wait reads only that one. Invariants `AckTruth` (clean only once the
receiver holds every byte and the FIN in order), `ErrTruth` (no error on
a live connection once the acknowledgement was sent), `IdleTruth` (the
idle bound fires only on a far end that acknowledges nothing); liveness
`WaitEnds`. Mutants: `ack-at-write` (quiclink's `CloseWrite`, the
relay's TCP visitor leg "once passed on", the SDK's Close on a gRPC
stream: the code today: `AckTruth`), `liveness-counts-as-progress`
(`WaitEnds`), `total-bound` (pathswitch `Conn.Close` before: `waitHeard(Detach)` with no stall bound gave up 30 s after
the Close whatever the progress: `IdleTruth`; DirectPath.tla's
`CloseKeepsLive`); on QUIC `ack-at-final-size`
(acknowledging at the FIN's frame, quic-go's final-size callback:
`AckTruth`) and `wait-on-stream-reset` (`ErrTruth`). Witnesses
`WitnessClean`, `WitnessIdle`, `WitnessFinFirst` (QUIC only). `SReset`
is taken on the QUIC configuration only. `RClose` on link is the far
end's whole CLOSE before its ENDACK: `closeAckErr` ends the wait with
`ErrReset` (mutant `close-acks` on `EndAckLeg.cfg` too, `AckTruth`; link
before ended it nil).

quiclink is the `quic` leg on a connection that
negotiated `ALPNEndAck` ("peerlink-chain-endack"): its control stream
carries 'R' (receipt), 'E' (the end acknowledgement, `back`'s "eack") and
'A' (`back`'s "abort"), each with the stream's id (RFC 9000 varint).
`RClose` is the receiver's whole `Close` before it read the end: 'C' 'A'
(`back`'s "close"), the end not known delivered (mutant `close-acks`,
`AckTruth`) unless the stream carried no byte. Every quiclink
connection speaks `ALPNEndAck` (the only application protocol), so
negotiation is no state of this model.

Its recorder: `-tags linktrace` with
`LINKTRACE_ENDACK=<dir>` makes both ends of each session on an
`ALPNEndAck` connection write its steps to one file per stream, named by
the connection's TLS exporter so a proxy between the ends changes nothing
(`peerlink/quiclink/trace_on.go`: `SClose`, `SFin` (CloseWrite or Close:
the FIN, no wait), `SRecv`, `SRet`, `SIdle`, `Cut`, `SGone` (this side's
own Close or Reset ended its wait), `REnd`, `REndHeld` (a joint's
`AckEnd`), `RFail`, `RClose`, and the tests' `RMute`), each logged
before the control message it sends and after the one it read;
`TraceEndAckLeg.tla` checks the direction of the first `SClose` or `SFin`
(without one, the peer of the first receiver line's end) against
`EndAckLeg.tla` (Kind quic, K = 1: the bytes and the sender's stream
reset are not logged, TLC takes them between logged steps), with
`AckTruth`, `ErrTruth` and `IdleTruth` (`make spec-traces`; every event
is taken by the six `TestEndAck*` far-end tests). Fixtures
(`spec/traces/endackleg-*`, `make spec-mutants`): `ok`, `ok-close-first`,
`ok-mute-idles`, `ok-fin-nowait`, `ok-held`, `ok-no-close`, `ok-gone`,
`ok-gone-before-answer`, `ok-end-after-close`, `ok-held-after-cut` (the
far end's held 'E' after the sender saw the connection's end: each end
learns it on its own, and a line of the receiver after S's `Cut` is no
step, `LateR`) accepted; `ack-at-write` (an
'E' before the far end read the end), `close-acks` ('E' after the far
end's close), `wait-on-stream-reset` (the wait failed with its 'E' on the
way), `idle-not-mute` (the idle bound on a far end that was not mute),
`end-without-fin` and `held-before-fin` (an end read with no FIN sent),
`end-unacked` (an end read without the 'E' on a live session),
`gone-clean` and `gone-after-answer` (S's own end said clean, or came
after its answer), `eack-then-cut` (an 'E' read, then the wait failed at
the connection's end: the recorder logged `SRecv` for an answer the
cut's end of the wait had overtaken, TestChainMiddleHopFaultsMixed;
`SRecv` is now logged only by the answer that ends the wait,
`TestEndAckTraceNoAnswerAfterTheCut`), `eack-after-cut` (an 'E' read
after the cut) and `unknown-step` rejected.
`TestEndAckTraceEventsMapped` keeps the recorder's events and the model's
steps the same set.

| assumption | source |
|---|---|
| A TCP peer's kernel ACKs a FIN only once it holds every byte before it | RFC 9293 3.10.4, 3.10.7 |
| `TCP_INFO` reports the bytes not yet sent and not yet ACKed (Linux) | tcp(7), `linux/tcp.h` `struct tcp_info` |
| A QUIC stream delivers its bytes and FIN in order after reassembly; frames arrive in any order | RFC 9000 2.2, 3.1 |
| Two QUIC streams are not ordered with each other | RFC 9000 2.2 |
| A ConnectTCP gRPC stream is one FIFO | gRPC over HTTP/2: one stream's DATA frames in order (RFC 9113 5.1) |

## ACK frequency (AckFrequency.tla, 2026-11-21)

A QUIC receiver's ACK policy under the ACK Frequency extension
(draft-ietf-quic-ack-frequency-14) against the sender's loss detection.
quiclink's sender (the fork's `ackhandler`, Config `AckFrequency`) sends one
ACK_FREQUENCY (sequence 0) once the handshake is confirmed: Ack-Eliciting
Threshold T, Requested Max Ack Delay MAD, Reordering Threshold R; it sets
its own packet threshold to R (draft section 9). The receiver ACKs after
more than T ack-eliciting packets, MAD after the oldest one not yet
acknowledged, at once for IMMEDIATE_ACK, and at once only for a hole R deep
or a packet R or more below the Largest Acked (draft 6.2). Before this the
fork's receiver decimated on its own (every 10th packet, min RTT/4) but
acknowledged at once every packet below the last ACK's largest (Chromium's
`wasMissing`): on a path that delivers a quarter of its packets 1-9 places
late that was 0.15-0.36 M ACKs per GiB, a third of both ends' CPU.

| Invariant | Meaning | Mutant that breaks it |
| --- | --- | --- |
| `AckWithinDelay` | every ack-eliciting packet is acknowledged within MAD of its receipt | `alarm-latest` (the alarm moved to each new packet: upstream's timer outside decimation) |
| `CountBound` | at most T wait for an ACK | `count-late` |
| `ImmediateAcked` | a packet with IMMEDIATE_ACK is acknowledged on receipt | `immediate-dropped` |
| `PromptLoss`, `LossDeclared` | a hole R deep is reported at once and the sender has declared it lost | `no-reorder-ack` |
| `NoSpuriousLoss` | under reordering below R no delivered packet is declared lost | `sender-threshold` (the sender keeps upstream's 3) |
| `NoReorderAck` | reordering within R forces no immediate ACK (the saving) | `threshold-ignored` (the fork's `wasMissing` rule) |
| `UpdateAsked`, `NoWastedReorderAck` (`AckFrequencyDeep.cfg`) | once the sender's packet threshold is off (its first spurious loss) it has asked again for Reordering Threshold 0, so no ACK is forced by reordering it did not ask for | `no-update` (one ACK_FREQUENCY at the handshake: quiclink v0.8.0) |
| `UpdateAfterOff` | the receiver drops its reordering ACKs only after the sender stopped relying on them | |

Witnesses (each violated): `WitnessTimer`, `WitnessCount`, `WitnessImm`,
`WitnessReorderReport`, `WitnessLost`, `WitnessLateQuiet`, `WitnessWait`.
`AckFrequencyDeep.cfg` (Reorder = R = S = 3, no IMMEDIATE_ACK,
15718 states, every action taken): a path reordering past R. On Helsinki ->
Singapore quiclink v0.8.0's single request left 2 of 3
one-connection runs at 0.30-0.35 ACK packets per data packet: the receiver
acked at once each packet arriving R or more late or past a hole R deep,
although the sender had turned its packet threshold off at the first
spurious loss (upstream quic-go's adaptive reordering), so those ACKs sped
no loss detection. The sender now asks again (ACK_FREQUENCY sequence 1,
Reordering Threshold 0: draft section 4's update, 6.2's 0) when its packet
threshold goes off (`Update`: the receiver applies it some time later).
Witnesses `WitnessSpurious`, `WitnessApplied`; `PromptLoss`,
`LossDeclared` hold only while the packet threshold is on (time-threshold
detection is not modelled), and are left out of this config with
`NoSpuriousLoss` and `NoReorderAck`, which a reordering past R breaks by
design.
`AckFrequencySteady.cfg` (N 8, T 1, R = S = 2, TS 5, Reorder 1, packet 5
lossy, 8808 states): a steady path. While nothing is lost the sender may ask
for the larger Ack-Eliciting Threshold TS, and asks for T again at the first
loss (`SteadyOnlyClean`, mutant `steady-forever`). TS may exceed R: a hole R
deep is reported at once whatever the count, so `PromptLoss` and
`LossDeclared` hold as under T (mutant `no-reorder-ack`), provided the
receiver sent an ACK before (mutant `steady-early`, which breaks
`PromptLoss`: before its first ACK it reports no hole). When a path counts as
steady is the fork's rule (`SentPacketHandler.SteadyPath`: out of BBR's
startup and recovery, a window of four thresholds, 500 ms and 8 round trips
without a loss) and not modelled: the model lets the sender ask at any point
where nothing is lost. Witnesses `WitnessSteadyWait`, `WitnessSteadyLoss`,
`WitnessSteadyBack`.
`AckFrequency.cfg` (N 6, T 2, R = S = 3, Reorder 2, MAD 2, packet 2 lossy,
packet 5 with IMMEDIATE_ACK, 6 ticks): 5341 states, 5 s, every action
taken (`-coverage 1`).

| Environment assumption | Source |
| --- | --- |
| the receiver handles one packet and decides its ACK before the next (quic-go's run loop) | `connection.go` `handlePackets`, `receivedPacketHandler.ReceivedPacket` |
| an ACK's ranges are what packet-threshold loss detection reads; a late ACK carries a superset | RFC 9002 6.1.1, RFC 9000 13.2.3 |
| time-threshold loss (9/8 RTT) is not modelled: reordering within R places is far below an RTT at the rates measured | RFC 9002 6.1.2; REORDER's path: 1-9 places |
| before the frame arrives the receiver is RFC 9000's (T 1, R 1, max_ack_delay): more ACKs, no guarantee above weakened | draft section 4 |
| the frame is retransmitted when lost (a control frame); a lower sequence number is ignored | draft 4, the fork's `framer` |
| the sender's packet threshold goes off at its first spurious loss and stays off on the connection (no path migration: quiclink opens a connection per path) | upstream quic-go #5905 `detectSpuriousLosses`; `MigratedPath` turns it on again, and the fork then asks for R again |
| before its first ACK the receiver reports no hole (quic-go numbers 1-RTT packets after the handshake's in one space, so the numbers below the first look missing); T < R, so the count sends that first ACK before a hole is R deep (ASSUME) | the fork's `hasNewMissingPackets`, `AckFrequency.validate` |

Code: the fork (github.com/nfltr/quic-go, branch `nfltr`)
`internal/ackhandler/received_packet_tracker.go` (the receiver),
`sent_packet_handler.go` (the packet threshold), `connection.go` (the
frames, `min_ack_delay`); here `peerlink/quiclink/knobs.go` (the policy
quiclink asks for) and `ackfreq.go` (the refusal of a peer without
`min_ack_delay`).
Conformance: the fork's `TestAckFrequencyPolicyInvariants`
(`internal/ackhandler`) drives the real tracker through random reorderings
and losses and checks this spec's invariants on each step. Trace recorder: the fork's `internal/ackhandler/trace_on.go` (tag
`quicacktrace`, `QUICACKTRACE=<dir>`): each 1-RTT receiver writes its
policy, every packet received, IMMEDIATE_ACK, IgnoreBelow and every ACK
built, with the ACK queued, the alarm and the lowest packet held after the
step. `TraceAckFrequency.tla` checks each file: an ack-eliciting packet with
no ACK queued queues one exactly when `Receive`'s `now_` holds (count, late
below the last ACK, a deep hole, or ECN-CE, which the model leaves out),
else the alarm is MAD after the oldest waiting (`AlarmOnTime`); an ACK sent
only if queued is queued or due; one riding another frame may go at any
time (a superset). `make spec-traces` runs `TestAckFrequencyOnReorderingPath`
(4 MiB over a 20 ms path, every 20th datagram 2 ms late) and
`TestRefusesPeerWithoutAckFrequency` with the tag. Rejected fixtures
(`spec/traces/ackfreq-*`, cut from a real run, one line put wrong):
`count-late`, `alarm-latest`, `threshold-ignored`, `no-reorder-ack`,
`late-ignored`, `immediate-dropped`, `timer-early`. Not traced: the
sender's packet threshold (S = R: the fork's
`TestSentPacketHandlerSetPacketThreshold`); IMMEDIATE_ACK is never taken (no
sender of the fork's sends it; the fork's unit tests cover the receiver).

## Auto-tuned windows (AutoWindow.tla, 2026-11-22)

One QUIC stream's receive window auto-tuned from `W0` up to `MaxW`:
quiclink `Config.MaxWindow` sets the fork's `MaxStreamReceiveWindow` above
`InitialStreamReceiveWindow` (`Config.Window`), and the fork's flow
controller (upstream quic-go's auto-tuning, after Chromium's) doubles a
stream's window at a window update when the reader took the last window
fast, never past `MaxW`, advertising read + window. Fixed at 16 MiB, one
direct session Helsinki -> Singapore (260 ms) carried 16 MiB per round
trip at most; relay client's direct sessions now start at 16 MiB and may
grow to 64 MiB. The model: one stream of `Total` bytes, the sender below
the limit it heard, bytes in order, window updates in any order (the
sender keeps the largest), the app reading a byte at a time, an update
once a quarter window was read (`protocol.WindowUpdateThreshold`), and
"fast" the environment's choice at each update.

| Invariant | Meaning | Mutant that breaks it |
| --- | --- | --- |
| `Credit` | the sender never sends past a limit the receiver advertised; no update in flight is above the receiver's limit | `shrink` (a slow epoch halves the window: the limit falls below what was sent) |
| `MemoryBound` | the receiver holds at most `MaxW` unread bytes, whatever the window grew to (quiclink's per-session memory bound) | `grant-unread` (an update counts bytes received, not read) |
| `WindowBound` | the window never exceeds `MaxW` | `no-clamp` |
| `Monotone` (action property) | an advertised limit never falls (RFC 9000 section 4.1) | `shrink` |
| `AllRead` (liveness) | every byte is read | `stale-update` (an update re-sends the old limit) |

Witnesses (each violated): `WitnessGrown` (the window reached `MaxW`),
`WitnessFull` (`MaxW` unread bytes held: the bound is tight).
`AutoWindow.cfg` (Total 12, W0 2, MaxW 4): 66,386 states, seconds, every
action taken (`-coverage 1`).

| Environment assumption | Source |
| --- | --- |
| a stream's bytes are delivered to the app in order once they arrive (reassembly); a lost packet's bytes are sent again | RFC 9000 sections 2.2, 13.3 |
| MAX_STREAM_DATA frames may arrive reordered or be lost; a lost one is sent again with the current limit; a smaller limit than one heard is ignored | RFC 9000 sections 4.1, 13.3, 19.10 |
| the receiver's auto-tuning reads the RTT and the time since its last update (not modelled: "fast" is free); it only doubles, at an update, up to `MaxStreamReceiveWindow` | the fork's `flow_controller_base.go` `maybeAdjustWindowSize` |
| the connection's window (16 Windows, fixed) bounds the sum of the streams' and is not modelled: it only stops senders earlier | the fork's `flow_controller_connection.go`; quiclink `knobs.go` |

Code: the fork's `flow_controller_base.go`, `flow_controller_stream.go`;
here `peerlink/quiclink/knobs.go` (`MaxStreamReceiveWindow` from
`Config.MaxWindow`). Guards: quiclink `TestMaxWindowAutoTunes`, the fork's
`TestBulkUploadOnLongFatPath` (one stream reaches 98 % of a 1 Gbit/s, 260
ms path), quiclink `TestMaxWindowOnALongPath` (4 MiB over a 10 ms path, a
window of 128 KiB that grows to 1 MiB).

Trace recorder (2026-11-22): `-tags linktrace`,
`LINKTRACE_AUTOWIN=<dir>` (`peerlink/quiclink/trace_autowin_on.go`). The
fork's flow controller has no hook, so quiclink records it from outside:
a `quic.Config.Tracer` on both ends turns their qlog events into one file
per stream direction (`<odcid>-<stream>-<receiver c|s>.ndjson`: `Send`,
`Data` a STREAM frame's end, `Update`, `Hear` a MAX_STREAM_DATA) and the
receiver's reads (`Session.Read`, the opener's answer, the accepter's
preamble) add `Read`; the first line `Up` carries the receiver's `W0` and
`MaxW`. `TraceAutoWindow.tla` checks each file against AutoWindow's steps
and invariants (`TypeOK`, `Credit`, `MemoryBound`, `WindowBound`) to its
end (`make spec-traces`: `TestMaxWindowOnALongPath`, every event taken, and
`TestMigration`, whose connection changes its addresses).
What a line cannot show is hidden and bounded: the fork computes an
update's limit (reads + window) when it packs the packet and the recorder
logs a read after the stream counted it, so the reads `r` behind an update
lie between the last update's and min(what arrived, the reads logged plus
the next `Read`'s: with one reader per stream at most one read is under
way); the update is accepted when a window AutoWindow allows (kept, or
doubled up to `MaxW`) gives its limit from such an `r` at which an update
was due. A MAX_STREAM_DATA of a value sent before is a lost frame's resend
(the fork re-sends a frame as it was), one of 0 the fork's queued update
that was no longer due when packed (`ReceiveStream.getControlFrame`):
neither changes the state. Rejected fixtures (`make spec-mutants`,
`spec/traces/autowin-*`): `no-clamp` (a window past `MaxW`: `WindowBound`),
`grant-unread` (a limit from bytes received, not read: `MemoryBound`'s
mutant), `shrink` (a new limit below the last: `Monotone`),
`send-past-limit` (`Credit`), `phantom` (a limit the sender heard that the
receiver never sent: `Credit`), `early` (an update before a quarter window
was read: `UpdateDue`); `autowin-ok` (a resend, a 0 update, a read under
way at an update) is accepted. Not checkable from a trace: `stale-update`
(a resent old limit is a legitimate resend; `AllRead` is the model's), and
"fast" (the fork's RTT-timed epoch). The recorded run: 7,090 lines,
18 updates, the window 128 KiB -> 256 KiB -> 512 KiB -> 1 MiB, accepted.
## ACK ranges (AckRanges.tla, 2026-11-22)

Finding (Helsinki ccx23 -> GCP asia-southeast1-b, 260 ms,
nfltr-send v0.1.13 on the fork with its sender loss trace): the 0.6-2.4 % "resent" lanes
REORDERWAN and FINALWAN estimated were not spurious losses. The sender
declared 1.2-4.6 % of a 4-connection run's packets lost (time threshold,
age = 9/8 RTT) on a path that lost 0.01-0.03 %, and almost none of them was
acknowledged later. The receiver had processed them: its history keeps at
most `MaxNumAckRanges` (64) ranges, and that path delivers 44-50 % of the
packets of some connections tens to hundreds of places late (100-300
holes open at once). Past 64 the history drops its lowest range, so a late
packet arriving below the lowest range kept is a new lowest range dropped
at once: processed, never in an ACK (522,211 ranges dropped in one run).
The connections a path's hash sends that way lose; the others do not
(bimodal: 0.03 % and 2.5 % in one run).

Design. The receiver remembers the packets received since its last ACK
(at most `MaxNumAckRanges`: an ACK goes after more than T, 9 for
quiclink), and an ACK reports first the ranges holding one of them (a
packet the history dropped is its own range, merged with a neighbour),
then the highest other ranges, `MaxNumAckRanges` in all, in descending
order. Prior art: RFC 2018 section 4 (the first SACK block holds the
segment that triggered the ACK), RFC 9000 13.2.3 (a receiver limiting
ranges omits old ones; an omitted range is not a NACK: a QUIC ACK may
leave any acknowledged packet out). The history's bound (the DoS defence)
and the frame's size stay as they are; no new wire. Rejected: a larger
history and frame (upstream's 500 ranges, cut to 32 and then 64 for CPU
and memory: still a depth past which a late packet goes unreported, and an
ACK every 10 packets carrying hundreds of ranges); the sender widening its
time threshold (the packets were never acknowledged: no threshold is wide
enough).

| Invariant | Meaning | Mutant that breaks it |
| --- | --- | --- |
| `ReportedOnce` | every packet received before the last ACK is acknowledged (so the sender declares none lost) | `top-k` (the history's ranges only: quic-go before), `top-first` (the highest K ranges, the new ones not first) |
| `AckedReceived` | no packet not received is acknowledged | |
| `HistoryBound`, `FrameBound` | the history and an ACK hold at most K ranges | |

Witnesses (each violated): `WitnessEvicted` (the history dropped a
received packet), `WitnessFull` (an ACK with K ranges),
`WitnessOrphanAcked` (a packet acknowledged the history no longer holds).
`AckRanges.cfg` (N 7, any delivery order, K 2, T 1, packet 4 lossy): 3508
states, 2 s, every action taken (`-coverage 1`).

| Environment assumption | Source |
| --- | --- |
| an ACK reaches the sender and is not lost (one lost leaves its new packets to the next ACK only if they are among its ranges: a spurious retransmission at the ACK loss rate) | the model's `Ack`; RFC 9000 13.2.3 |
| at most T + 1 <= K packets arrive between ACKs (ASSUME): ACK_FREQUENCY's threshold, or RFC 9000's every second packet | draft-ietf-quic-ack-frequency-14 6.1; the fork's `GetAckFrame` keeps the newest K if more |
| an ACK riding a packet with little room may be cut to fit (`AckFrame.Truncate` drops its lowest ranges): not modelled; quiclink's receiver sends ACK-only packets | the fork's `packet_packer.go` |
| the sender drops a packet from its history once acknowledged: a range reported again changes nothing | RFC 9002 A.7 |

Code: the fork `internal/ackhandler/received_packet_tracker.go`
(`GetAckFrame`), `received_packet_history.go`. Conformance: the fork's
`TestReceivedPacketTrackerReportedOnce` (random late deliveries, every ACK
checked against `ReportedOnce` and `FrameBound`) and
`TestBulkUploadOnReorderingPath/bbr/many-holes/ackfreq`. Trace recorder:
the fork's `internal/ackhandler/trace_on.go` (tag `quicacktrace`,
`QUICACKTRACE=<dir>`, the files `TraceAckFrequency.tla` reads): each `Ack`
line carries its ranges (`rs`). `TraceAckRanges.tla` checks each file:
every `Ack` covers the packets received since the last one, only received
ones, in 1..K valid ranges (descending, a gap between two). Fixtures
(`spec/traces/ackranges-*`, run by `make spec-mutants`): `ok`, the 1-RTT
tracker driven through 1,425 packets up to 250 places late (64-range ACKs,
the history full), accepted; `unreported` (a new packet's range left out),
`phantom` (a range reaching a packet never received), `wide` (65 ranges),
each rejected; the same drive on the code before this lane is rejected at
its first ACK leaving a dropped packet out. `make spec-traces`'s
`ackranges` kind checks the files quiclink's
`TestAckFrequencyOnReorderingPath` and `TestRefusesPeerWithoutAckFrequency`
write (quiclink requires fork `v0.63.1-nfltr.10`, whose Ack lines carry
`rs`). The fork's `loss_trace_on.go` (`QUICLOSSTRACE`)
records the sender's losses by cause, each acknowledged later, and each
range the receiver's history drops: the measurements above.

## quiclink's drain (QuicDrain.tla, 2026-12-12)

Finding (the link audit, L2, fixed in 4c19c6f): a draining quiclink Node sent
DONE ('D') once its own sessions on a connection ended, and a peer holding
DONE closed the connection (CONNECTION_CLOSE, code 0) once it had no
session there. A session the drainer opened, wrote and closed just before
its Drain (its Close returns once the FIN is queued) was not one yet: its
stream still on its way, or accepted with its preamble read and not yet
counted. The close dropped it whole; the opener's Close and Drain returned
nil. The control stream and each session's stream are independent QUIC
streams: DONE may arrive before them.

Design. The peer counts a stream as pending from the moment
`AcceptStream` returns it until `addLocked` counts it or it is refused
(`conn.accepted`, `conn.pending`); the drainer sends 'N' with the count of
streams it opened on the connection (`conn.opened`) before 'D'; the peer
closes on DONE only once it has no session there, none pending, and
`accepted >= peerOpened` (`waitIdle(ctx, true)`). Prior art: HTTP/2 and
HTTP/3 GOAWAY's last stream ID (RFC 9113 6.8, RFC 9114 5.2): the
receiver of the drain learns which of the sender's streams it must still
process before it closes.

`QuicDrain.tla` models one connection between Nodes A and B, either or
both draining: each side's `Open` (`Pick`: counted, not while draining or
after the peer's GOAWAY; `OpenStream`: `conn.opened`; `Close`), each
stream's arrival at the other side (`Arrive`: accepted and pending) in
any order with the control messages, `Count` or `Refuse`, the served
session's `End`, `DrainStart` ('G'), `SendDone` ('N' count, 'D'), `Recv`
(the control stream, in order), `CloseCheck` (run's `waitIdle`),
`CloseConn`, `DrainReturn`, and `Cut` (Drain's ctx ends: CodeDrainDeadline).

| Invariant / property | Meaning | Mutant that breaks it |
| --- | --- | --- |
| `NoSessionLost` | the connection never closes on a DONE while a stream whose Close returned nil is still to be read: served, or on its way to (or being accepted by) a receiver not draining (a draining one refuses it; its opener reads the reset) | `no-pending` (the close does not wait for a stream being accepted), `no-opened` (no 'N' count: the close on DONE once idle, a stream still on its way); the code before 4c19c6f had both |
| `CountsMatch` | `opened`, `accepted`, `pending` are what the streams say; `peerOpened` never exceeds the peer's `opened` | |
| `DrainEnds` (liveness, weak fairness on every step but `Pick`, `DrainStart` and `Cut`) | every Drain returns: nil once the connection closed, or ctx's error at `Cut` | |

Witnesses (each violated): `WitnessClosedOnDone` (the connection closed
on a DONE), `WitnessDoneBeforeArrival` (DONE read before a stream the
drainer closed arrived), `WitnessPendingAtDone` (DONE held with a stream
pending), `WitnessBothDone` (both sides drained), `WitnessDrainReturned`
(a Drain returned on a DONE close).
`QuicDrain.cfg` (A opens up to 2 sessions, B 1, either or both drain):
204,707 distinct states, 4 min on the Mac (2 workers), every action taken
(`-coverage 1`), `DrainEnds` included; each mutant violates
`NoSessionLost` (`make spec-mutants`).

| Environment assumption | Source |
| --- | --- |
| each QUIC stream delivers its bytes in order; distinct streams (the control stream, each session's) are independent: one may arrive before another sent earlier | RFC 9000 2.2, 2.4 |
| `AcceptStream` returns a peer's stream once a frame of it arrived (a stream opened and written always sends one: the preamble) | RFC 9000 3.2; quic-go `AcceptStream` |
| a stream's `Close` returns once its FIN is queued, before the peer read it; CONNECTION_CLOSE drops whatever is still on its way | RFC 9000 10.2 |
| the apps close the sessions they hold, and read what they serve to its end (the Drain waits for them, as documented) | `Drain`'s doc |
| one connection: a peer that read GOAWAY dials a new one for its next `Open` (not modelled) | `pick`, `usable` |

Code: `peerlink/quiclink/quiclink.go` (`conn.run`, `waitIdle`,
`acceptStream`, `Open`, `Drain`), `endack.go` (`sendCtl`, `control`).
Conformance: `TestDrainKeepsAnUnacceptedSession` (stages `arrived`: the
stream not yet accepted, as if its frames came after DONE; `preamble`:
accepted, not yet counted) fails with either code mutant in
(`qd-close-ignores-pending`, `CloseCheck`; `qd-done-without-count`,
`SendDone`). No trace recorder.

Compatibility (an assumption of the model: every peer parses 'N'; a peer
that predates it is the old close rule on DONE): the count is decimal
digits and ';', bytes a peer that predates 'N' skips (it acts only on 'G',
'D', 'R', 'E' and 'A'), so it reads the 'D' after them and closes as
before (`TestDrainCountIsInvisibleToAnOldPeer`, code mutant
qd-count-varint). The count was first a varint: on an ALPNEndAck
connection a byte of it read as 'R', 'E' or 'A' made such a peer take the
next bytes as a stream id, swallowing the 'D' (the drainer's Drain waited
until its ctx ended) or answering one of its sessions; the hosted agent
link (relay and nfltr released apart) mixes the two. A drainer that
predates 'N' sends none: the new peer's `peerOpened` stays 0 and it
closes as before (with the pending count).

## Code map

The files each model stands for (`scripts/check-spec-drift.sh`: a commit
range that changes one changes `spec/` too, or says why the spec still
holds in a `Spec-Reviewed:` trailer).

| model | what | files |
|---|---|---|
| `Link.tla`, `MCLink.tla`, `Trace.tla` | frames, credit, ends, GOAWAY, ids, the write scheduler's waits | `conn.go`, `credit.go`, `mux.go`, `chain.go`, `read.go`, `internal/bytequeue/`, `trace_on.go` |
| `LinkSession.tla` | the interface: what a session guarantees | `mux.go`, `chain.go`, `conn.go` |
| `Liveness.tla`, `TraceLive.tla` | `keepAlive`, the dead-peer bound, `rxAt` | `conn.go`, `read.go`, `liveness.go` |
| `Pool.tla`, `TracePool.tla` | `Pool`: Min, Max, `Open`'s pick, dial and growth, `Drain`, `Close` | `pool.go`, `trace_pool_on.go` |
| `QuicWatch.tla`, `MBTWatch.tla` | quiclink's liveness: `conn.watch`, `watchState.tick`, `keepAliveAfter`, QUIC's idle timeout as its backstop | `peerlink/quiclink/quiclink.go` |
| `Join.tla`, `TraceJoin.tla` | `peerlink.join`'s clean end (`Session.sync`, hold, the watch) | `peerlink/chain.go`, `join.go`, `peerlink/trace_on.go` |
| `JoinClose.tla`, `TraceJoinClose.tla` | a joint's side closed whole by its peer while the other side writes: who closes the other side, and when | `join.go`, `peerlink/chain.go`, `trace_join_on.go` |
| `RelayedClose.tla`, `TraceRelayedClose.tla` | a relayed session's Close, then the program's exit or reset: a FIN then a failure reads io.EOF, the joint passes the tail before the failure | `mux.go`, `join.go`, `endack.go`, `peerlink/chain.go`, `trace_relayed_on.go` |
| `HopHold.tla`, `TraceHopHold.tla` | two joints on one path (the agent's, the relay's), both ends TCP apps, crossing half closes: the hold ends at the next hop's receipt, the ENDACK at the onward end; `DrainR`: the relay's app connection leaves only once its held ENDACK went | `peerlink/chain.go`, `endack.go`, `mux.go`, `peerlink/trace_on.go` |
| `EndAckLeg.tla`, `TraceEndAckLeg.tla` | one leg's end acknowledgement per transport: link, gRPC frames, TCP's kernel ACK, QUIC (reassembly, control stream); the idle bound's progress rule | `endack.go`, `peerlink/quiclink/quiclink.go`, `peerlink/quiclink/endack.go`, `peerlink/quiclink/trace_on.go`, `pathswitch/conn.go` |
| `EndAnswer.tla` | who answers the peer's end when a join resets a session its second half close is ending: the receive loop, `CloseWrite`, `Reset`/`AbortWith` and `Close` over `finSent`, `peerHalf`, `peerClosed` and `done` | `mux.go`, `chain.go`, `endack.go` |
| `AckFrequency.tla`, `TraceAckFrequency.tla` | a QUIC receiver's ACK policy under ACK_FREQUENCY against the sender's loss detection (the fork's `ackhandler` and its `trace_on.go`); the policy quiclink asks for | `peerlink/quiclink/quiclink.go`, `peerlink/quiclink/knobs.go`, `peerlink/quiclink/ackfreq.go` |
| `AckRanges.tla`, `TraceAckRanges.tla` | a QUIC receiver's bounded ACK ranges against what its ACKs report (the fork's `ackhandler`); the ACK policy quiclink asks for bounds the packets between ACKs | `peerlink/quiclink/knobs.go` |
| `CreditWaiters.tla`, `TraceCreditWaiters.tla` | senders waiting in `Credit.Acquire` on one session: the wait and `wakeAll` | `credit.go`, `trace_wait_on.go` |
| `CreditGrow.tla` | a session's window grown with the path (FeatureGrow): BLOCKED, the growth rule, the cap and the connection budget, the growth sent with the next update | `credit.go`, `conn.go`, `config.go`, `trace_grow_on.go` |
| `SessionRead.tla`, `TraceSessionRead.tla` | `Session.Read` from several goroutines (or ones running `WriteTo`, or `Pump` with a `WriteTo` refused), the read deadline set and cleared meanwhile | `mux.go`, `internal/bytequeue/`, `trace_read_on.go` |
| `SessionWrite.tla`, `TraceSessionWrite.tla` | `Session.Write` waiting for credit while `SetWriteDeadline` and its timer run | `mux.go`, `credit.go`, `trace_write_on.go` |
| `DirectPath.tla`, `TraceDirectPath.tla` | the path layer: OPEN, RESUME, ACK, END, ABORT, the window and its growth, `Move` and `Attach` | `pathswitch/conn.go`, `pathswitch/config.go`, `pathswitch/grow.go`, `pathswitch/frame.go`, `pathswitch/trace_on.go` |
| `AutoWindow.tla`, `TraceAutoWindow.tla` | a stream's receive window auto-tuned up to `MaxWindow` (the fork's flow controller); the windows quiclink asks for | `peerlink/quiclink/knobs.go`, `peerlink/quiclink/trace_autowin_on.go` |
| `QuicDrain.tla` | quiclink's drain of one connection: GOAWAY, the streams each side opened in flight, pending and served, 'N' and DONE, the close once idle, Drain's return | `peerlink/quiclink/quiclink.go`, `peerlink/quiclink/endack.go` |

## Action map

Each spec action and the code that performs it, and each write of the
code to state a model stands for and the action it implements. An entry
without a counterpart on the other side is a finding (spec/README.md
"Conformance").

**`Link.tla`**: action to code is "Actions and the Go they model" above;
every event the recorder writes (`trace_on.go`'s `traceEvent`, `traceLive`)
is a step of `Trace.tla` or `TraceLive.tla` and each of theirs has a hook
point in the code (`TestSpecTraceEventsMapped`). Code to action: the table
below lists every function that writes a field standing for a model
variable; `TestSpecWritesMapped` (`spec_map_test.go`, go/types over the
package) fails on a writer the table does not list and on one listed that
no longer writes.

<!-- writes: TestSpecWritesMapped -->
| field (model variable) | written by | action |
|---|---|---|
| `Credit.sessions` (`cr.on`) | `Credit.open`, `Credit.dropLocked` | `OpenCheck`/`Open`, `RecvOpen` (open); `Closing`, `RefuseMark`, `Down` (`Credit.forget`); `CloseWriteSend`, `RecvClose` (the second half CLOSE, `Credit.halfClosed`) |
| `Credit.opened` (`Count`) | `Credit.open`, `Credit.dropLocked`, `Credit.cutSessions` | the same, and `Down` |
| `Credit.cut` | `Credit.cutSessions` | `Down` (`CloseConn`'s credit end) |
| `sessionCredit.n` (`cr.n`) | `Credit.acquire`, `Credit.refund`, `Credit.Grant` | `Acquire`, `Refund`, `RecvWindow` |
| `sessionCredit.pend` (`pend`) | `Credit.acquire`, `Credit.sent`, `Credit.refund` | `Acquire`, `SendBuffer`/`SendData`, `Refund` |
| `sessionCredit.held` (`cr.held`) | `Credit.chargeLocked`, `Credit.Consumed` | `RecvData`, `Read` (a grant decided: `gpend`) |
| `sessionCredit.consumed` (`cr.cons`) | `Credit.Consumed` | `Read` |
| `sessionCredit.answered` (`ss.acc`, `Answered`) | `Credit.answered`, `Credit.answering` | `RecvAccept` (and the refusal's `Recv` close 4), `Accept`/`RefuseMark` |
| `Session.ans` | `Session.answer`, `Session.AbortWith` | `Accept`, `RefuseMark` |
| `Session.halfClosed` (`ss.wfin`) | `Session.closeWrite` | `CloseWriteMark` |
| `Session.finSent` (`ss.fin`) | `Session.closeWrite` | `CloseWriteSend` |
| `Session.peerHalf` (`ss.rfin`) | `Mux.serve` | `RecvClose` code 1 |
| `Session.peerClosed` (`ss.pclosed`) | `Mux.serve`, `Mux.close`, `Mux.openChain`, `Session.closeWrite`, `Mux.lastCounted` | `RecvClose` 0, 2, 3; `Down`; `OpenRefused` (the peer never heard of it); `CloseWriteSend` after the peer's FIN (both halves: `Mux.drop`) |
| `Session.closed` (`ss.st = "gone"`) | `Session.ended`, `Mux.serve` | every end: `End`, `RecvClose`, `Down`, `CloseWriteSend` with `rfin` |
| `Mux.sess` (`ss.st`) | `Mux.add`, `Mux.drop`, `Mux.close` | `OpenCheck`, `RecvOpen` (add); every end (drop; `Drop` after a CloseWrite that ended both halves); `Down` |
| `Mux.leaving` | `Mux.goAway` | `GoAway` |
| `Mux.left` | `Mux.leave`, `Mux.closeIdle` | `Leave` (`LeaveWhenDrained`); `closeIdle` is `Pool.Close`'s `Leave` without a GOAWAY (`Pool.tla` `CloseSnap`) |
| `Mux.cutting` | `Mux.cut` | `CutBegin`, `CutWait` (README "The drain's cut") |
| `Mux.done` (`down`) | `Mux.close` | `Down` |
| `Conn.goingAway` (`ga`) | `Conn.goAway`, `Conn.recv`, `Pool.goAway` | `GoAway`, `Recv` of a GOAWAY; `Pool.goAway` marks leaving just before its `Conn.goAway`s (C10), the same `GoAway` |
| `Conn.goAwayAt` (`sentGA`) | `Conn.goAway` | `GoAway` |
| `Conn.lastPing` (the drain barrier's order) | `Conn.pingTime` | `Ping` |
| `Conn.closing` (`wshut`) | `Conn.closeFlushed` | `Leave` |
| `Conn.rxAt` (`Liveness.tla` `rx`) | `Conn.read` | `Liveness.tla` `Recv` |
| `Conn.txAt` (`Liveness.tla` `tx`) | `Conn.frameWaitLocked` | `Liveness.tla` `Send`, a ping in `FireAt` |
| `Pool.dials` (`dials`) | `Pool.pick`, `Pool.maintain`, `Pool.dial`, `Pool.Drain` | `Pick` (room; growth: `gr`), `MaintainCheck`, `DialUp`/`DialFails`, `DrainStart` (the first replacement, under the snapshot's lock: C6) and `DrainDial` (`dial`'s `next`: the next one as this one ends) |
| `Pool.conns` (`cs`) | `Pool.dial` | `DialUp`; its Serve goroutine's removal is `Remove` |
| `Pool.changed` (`mtw`, `opw`) | `Pool.changedLocked` | `Changed` in `DialUp`, `DialFails`, `PeerGoAway`, `DrainGoAway`, `Remove` |
| `Pool.growing` (`gr`) | `Pool.pick`, `Pool.grow` | `Pick`'s growth branch, `GrowDial` (M5) |
| `Pool.refused` | `Pool.dial` | unmodelled (L4: maintain's refused backoff, a delay only) |

**`LinkSession.tla`** has no actions of its own: its `Next` is a
transition constraint every step of `Link` must meet, and its variables
are Link's by the refinement mapping `LS` (`MCLink.tla`), checked by
`Refines`. Its code is Link's.

**`Liveness.tla`** (`Conn.keepAlive`, `Conn.read`):

| action | code |
|---|---|
| `Tick` | time passing (no code) |
| `Arrive` | the peer's bytes reach the socket (no code) |
| `Recv` | `Conn.read`: any bytes read set `rxAt` |
| `Send` | `Conn.frameWaitLocked`: any frame buffered sets `txAt` |
| `Die` | the environment (the peer or path stops) |
| `Sleep`, `Wake` | the environment: the process stops running (starved, a stopped VM) and runs again |
| `FireAt(n, r, s)`, `Fire` | one pass of `keepAlive`'s loop after its timer fired: `liveFire` (now, `rxAt`, `txAt`, `pingAt`, `looked`) decides dead, look, re-arm or ping (`keepAlive` reads the clock, pings, `t.Reset`s) |
| `Stall`, `FireMutant` | mutants only (`reader-writes`, `deadline-from-rx`) |

Code writes: `pingAt`, `looked` and the timer are `keepAlive`'s locals, written only
by `liveFire`'s result (`FireAt`); `rxAt` by `Conn.read` (`Recv`); `txAt`
by `Conn.frameWaitLocked` (`Send`, and `FireAt`'s pings); a pong
answered (`Conn.control`) changes no variable of the model.

**`Pool.tla`** (`pool.go`):

| action | code |
|---|---|
| `MaintainCheck`, `MaintainWake`, `MaintainDial` | `Pool.maintain`: the need check under `p.mu` (its second check reserves: `dials++`), the wait on `p.changed`, `Pool.dial` |
| `DialUp(c)`, `DialFails` | `Pool.dial`'s end under `p.mu`: `dials--`, `changedLocked`, the connection added (closed when `p.ctx` ended) or the error |
| `OpenStart`, `Pick`, `Place`, `OpenDial`, `OpenWake` | `Pool.Open`'s loop: `pick` (best, room, `p.changed` read under `p.mu`), `Mux.openChain` (`ErrGoAway`, `ErrFull`, `net.ErrClosed`: pick again), `dial` (Backoff, or its error), `waitChange` |
| `SessionClose` | the application's `Session.Close` (its end on the Mux) |
| `OpenStart`'s growth, `GrowDial` | `pick`'s `growBG` (`PoolConfig.Grow`, room, one at a time: `growing`), `Pool.grow`'s `dial`; `GrowWait`: the Open takes the new connection |
| `DrainStart`, `DrainDial`, `DrainBack`, `DrainGoAway` | `Pool.Drain`: the snapshot, count and first reservation under one `p.mu`, `dial(ctx, next)` per replacement, a failure's `goAway(reps)`, `goAway(old)` |
| `CloseStart`, `CloseEnd`, `CloseSnap` | `Pool.Close`: `p.cancel`, the snapshot, `Mux.closeIdle` on each |
| `PeerGoAway(c)` | the peer's GOAWAY: `Conn.recv`, then `dial`'s watcher goroutine closes `p.changed` |
| `PathDies(c)`, `CloseConn(c)` | the environment; the connection's end (`Liveness.tla`'s verdict, `Mux.leave` once drained, or `Drain`'s ctx deadline closing it: a path death to the model, L2) |
| `Remove(c)` | `dial`'s Serve goroutine once `Mux.Serve` returned: removed from `p.conns`, `changedLocked` |
| `MaintainReserve`, `OpenTakeLate`, `DrainReserve` | mutants only |

Unmapped code, each decided ("Review r2" L4, L7): `maintain`'s sleep
after refused connections (`refused`: a delay, no state; untimed here,
`TestPoolBacksOffRefusingPeer` guards it) and sessions the peer opens on a
Pool's connection (`Accept`: they count in `takes`; `TestPoolAccept` is
traced, a pick they changed would be rejected). The recorder
(`trace_pool_on.go`, M6) logs each step above but the wakes, with the
Pool's view of its sessions' and connections' ends (`End`, `PeerGoAway`,
`Down`).

**`Join.tla`** (`peerlink/chain.go`'s joint of a plain conn and a link
session):

| action | code |
|---|---|
| `CWrite`, `CFin` | the client (environment) |
| `Copy` | `joint.dir(0)`'s copy: `connWriter.Write` onto the session |
| `CloseWrite` | `joint.ended(0)` -> `joint.sync`: `syncing` set, `Session.CloseWriteSync` (`Conn.sendCloseSync`: the CLOSE, the Sync registered and its ping, under one `wmu`) |
| `SyncPing` | mutant `ping-late` only: the code before, `Session.sync`'s ping after `CloseWrite` |
| `ARecv`, `AFin` | the peer's `Conn.recv` (and `keepAlive`'s pong); the peer's application's `CloseWrite` |
| `RRecv` (FIN) | `joint.dir(1)`'s Pump ends at the peer's FIN: `joint.ended(1)` -> `hold` while syncing, else `closeWrite` on the client (`Eof`) |
| `RRecv` (pong) | `Session.sync` returns: `sync`'s goroutine runs the held end (`fin`) and `finish` |
| `Finish` | `joint.finish` of both directions: the client closed |
| `Crash` | the environment (the link connection ends) |
| `Drain` | `Mux.Drain` / `goAway` on the session's connection (peerlink `Node.Drain` on an accepted one) |
| `Leave` | `Mux.leave` -> `Conn.closeFlushed`, once `Conn.syncPending` is nil |
| `PFlush`, `PeerClose` | the peer's write of a pong it buffered; its close after reading the shut (environment) |
| `ConnEnd` | the receive loop's clean EOF: `Conn.Done` |
| `Lost` | `joint.abort` of the client: from `ended` (Pump's error, a failed write), `sync` (Sync's error), or `watch` (the session's end while the client is idle: Join 2) |

Unmapped code, outside `Join.tla` on purpose: `Forward`'s answer wait
(`pending`, `held`, `answered`: an onward hop, not a plain Join), a write
deadline's abort of both sides, and the peer's whole close (`cleanClose`:
Join 6, decided; modelled since in `JoinClose.tla`, above). The joint's fields are in package `peerlink`, not
covered by `TestSpecWritesMapped`.

## Conformance

The pass that checks the code follows each model exactly (owner
2026-11-04): an action map both ways, the real tests' traces checked,
model-based tests replaying TLC's behaviours on the code, the contract the
layer above may assume, and each divergence decided.

**1. Action map**: "Action map" above, for every model;
`TestSpecTraceEventsMapped` and `TestSpecWritesMapped` (`spec_map_test.go`)
fail when a recorder hook point goes or a modelled field gains a writer
the table does not list. Unmapped, found by the map: `Pool`'s growth (now
modelled, M5), Drain's deadline, refused backoff and peer-opened sessions
(decided: L2, L4, L7); `Session.Abort`'s drop (LinkSession 4, decided:
the interface allows a drop or a cut, `Link.tla` models the cut).

**2. Traces** (`make spec-traces`): the session tests named in
`scripts/spec.sh` (now with the refusals: `TestChainRefuse`,
`TestRefusedOpenReadsReset`, `TestWriteAfterRefuseSendsNoData`,
`TestCloseWriteRacingThePeersFINDropsAfterItsCLOSE`,
`TestMuxOpenSkipsAnIDThePeerTook`: LinkSession 8:
`TestReceiveLoopReadsWhileARefusalWaits`, F7, and
`TestCloseWriteReportsAFailedFIN`, F9), the dead-peer tests,
and peerlink's `TestJoin*`: their joints against `TraceJoin.tla` and their
link connections against `Trace.tla`. The run prints how often the traces
took each event of `Trace.tla` and of `TraceJoin.tla`; every one is taken
(refusals: `Forget`/`Close` code 4). The joint's recorder
(`peerlink/trace_on.go`, Join 4) logs its own steps (`Copy`, `CloseWrite`,
`Fin` held or passed, `Synced`, `Finish`, `Lost`); the client's, the
peer's and the network's (`CWrite`, `CFin`, `ARecv`, `AFin`, `Crash`) are
TLC's to find between them. Fixtures (`make spec-mutants`): `join-ok`
accepted; `join-fin-during-sync` (the peer's FIN passed on while the sync
waits: `no-hold`), `join-finish-before-synced` (`no-sync`),
`join-lost-twice` and `join-unknown-step` rejected. The Pool's recorder
(`trace_pool_on.go`, M6) logs every Pool test's steps (`TracePool.tla`;
the run prints each event's count and each pick's outcome: place, dial,
full, wait, grow, closed all taken); fixtures `pool-ok` accepted,
`pool-past-max` (a dial past Max), `pool-on-leaving` (a pick of a
connection going away), `pool-closed-pick` (a session placed after Close)
and `pool-unknown-step` rejected.

**3. Model-based tests.** `scripts/spec.sh behaviours` has TLC walk the
models at random (`-simulate`, seeded) and write each walk, one state per
line with the action that led to it (`spec/MBTLink.tla`,
`spec/MBTLive.tla`, an action constraint over `TLCExt!Trace`), into
`testdata/mbt/` (committed; `make check` replays them; nightly a fresh,
larger set with `MBT_DIR`). `TestCreditFollowsTheModel` replays the
credit steps of `Link.tla`'s walks (Link, LinkCrash, LinkSess, LinkRefuse,
LinkDrain and Link without closes, `LinkData`) on two `Credit`s: each
change of `cr`, `pend`, `gpend` is the call the code makes for it, which
must succeed as the model's step did, and after every step each Credit's
session, credit, held, consumed and pend must be the model's.
`TestLivenessFollowsTheModel` replays every `Fire` of `Liveness.tla`'s
walks (`Liveness.cfg` and `LivenessStarve.cfg`, `live-*` and
`live-starve-*`) on `liveFire`, keepAlive's decision (extracted for it,
the loop unchanged): the verdict, the timer's deadline, `pingAt`,
`looked`, and whether it pings (a probe, or a keep-alive from a side
that sent nothing for an interval). Code mutants each caught (tried once, by hand): a grant at half a
window, a grant that keeps one byte held, a window update bound one short
(Credit); the ping re-armed at Timeout, an idle check off by one
(liveFire). Ceiling: a charge bound one too loose is not caught (the
model's peer never sends past the window: a faulty peer is the fuzzers');
the frames, the Mux and the write scheduler are checked by the traces, not
replayed (a replay needs a deterministic scheduler the code does not
have).

**4. Layer contract** (what relay-core and peerlink may assume of link,
each checked here):

| guarantee | checked by |
|---|---|
| sessions: an id opens once, only before GOAWAY, ends with a typed reason | `LinkSession.tla` `GSessions`, `GEnds` (`Refines` on every Link configuration) |
| writes and reads: in order, no data after this side's FIN, Close or reset, never past the peer's window | `GWrites`, `GReads`; `Link.tla` `CreditBounds`, `BufferBound`, `Conservation`, `FinBeforeShut`, `NoProtocolError` |
| the connection's end ends every session (`lost`); GOAWAY and the end are final | `GConn` |
| sessions end once both applications ended them; a closed connection goes down on both sides; a drained one closes | `SessionsEnd`, `ConnEnds`, `DrainEnds` (`Link.tla` liveness) |
| a dead peer is declared within Interval + Timeout + 2 x Late of its last bytes, never a live one | `Liveness.tla` `DetectBound` (tight), `NoFalseDead`, `NeverEarly` |
| `peerlink.join`: a clean end to a plain conn only once the peer read its bytes and FIN; a dead link connection ends the conn however idle | `Join.tla` `NoSilentLoss`, `LostEnds` |
| `Join` and `peerlink.join`: a side closed whole by its peer has every byte it sent delivered to the other side before that side's close, and the other side is closed whole in the end | `JoinClose.tla` `TailDelivered`, `AClosedInTheEnd` |
| a session whose peer's FIN was read before it failed reads io.EOF; `Join` passes such a tail and FIN on before the failure, and holds the other direction's abort for it | `RelayedClose.tla` `TailDelivered`, `NoSilentLoss` |
| a Pool: no session on a connection going away, within Max but Drain's make-before-break, Min held, every Open progresses and every waiting Open wakes, ErrFull only with the room full and no dial in flight, nothing left after Close | `Pool.tla` `NoSessionOnLeaving`, `MaxHolds`, `MakeBeforeBreak`, `MinHeld`, `OpensProgress`, `WaitWakes`, `FullOnlyAtMax`, `NoLeak`, `CloseEnds` |

Not a guarantee (stated above, "The session interface"): a session that
ended cleanly at one side had its tail read by the peer; a layer that
needs that syncs (`Session.sync`) or waits for the peer's answer.
`Session.sync`'s own guarantee (its pong answers every frame before its
ping) is assumed by `Join.tla` and guarded by `TestJoin*`, not yet a
property of `Link.tla` (LinkSession 3, Join 7: decided, argued below).

**5. Divergences found by this pass**

| # | found by | which side was wrong | outcome |
|---|---|---|---|
| C1 | `Trace.tla` on peerlink's link traces: a `GoAway` logged after `Down` (a Drain of a connection that had closed) | the model, stricter than the code (`GoAway` needed `~down`); the code's GOAWAY on a closed connection goes nowhere | **fixed in the spec**: `GoAway` any time; Link's invariants and `Refines` hold |
| C2 | the action map: `Join.tla`'s `Lost` resets an idle client once the connection dies; the code noticed only at the client's next write (review r2 Join 2) | the code | **fixed**: `joint.watch` aborts the plain conn once its session ends with an error (new `Session.Err`); `LostEnds`, mutant `no-watch` (the code before), `TestJoinLostWhileTheClientIsIdle` (failed before: Join never returned) |
| C3 | `TestCreditFollowsTheModel`: the model's accepter sends its ACCEPT after its own Abort forgot the credit, where `answering` reports false | neither: `sendAccept` ignores `answering` (the ACCEPT goes, as in the model; the peer then reads the ABORT) | **refuted** (the replay's expectation corrected) |
| C4 | the recorder: a `Close` racing a `Write`'s buffer is logged after `ConnClose` (LINKREVIEW) | the recorder, not the code: such a test closes mid-write | **decided**: the traced tests end their sessions before the connection; a step after `ConnClose` stays a rejection (it found C1), so a test that closes mid-write is not traced |
| C5 | LinkSession 5: data after the peer's FIN flagged by the model, dropped by the code | neither (decided in r2) | **decided**, unchanged: the model's flag catches `write-race`/`turns-no-recheck`, which this side never sends |
| C6 | `TracePool.tla`, splitting `Drain`'s reservation as the code made it: `Drain` took its snapshot under `p.mu` and reserved its first replacement under a second; a connection that ended in between was replaced by maintain too, and the Pool stayed past Max after Drain | the code | **fixed**: the first reservation under the snapshot's lock, the next ones as the previous dial ends (`dial`'s `next`); mutant `drain-reserve-late` (`MaxHolds`), `TestPoolDrainReservesWithItsSnapshot` (failed before: 2 connections, Max 1) |
| C7 | `TracePool.tla`: a failed replacement's `goAway(reps)` is a second step after the dial's end, with its own wake; the model did both at once | the model, coarser than the code | **fixed in the spec**: `DrainBack`; `MaxHolds` exempts it (the Pool is past Max until the GOAWAYs: as during the dials) |
| C8 | `TracePool.tla`: `Pool.Close` cancelled `p.ctx` before taking `p.mu`; a pick in between returned `net.ErrClosed` before Close's snapshot | neither: a pick then fails as after Close | **decided**, the code tightened for the recorder: `p.cancel` under `p.mu`, so a pick or dial sees the Pool open or closed with Close's snapshot (`CloseStart`) |
| C9 | `Trace.tla`, peerlink traces under load: `Leave` (`closeFlushed`) logged after `ConnClose`, and a `CloseWrite`'s CLOSE buffered after `Down` cut its session (it checked the session open just before) | neither: both act on a closed connection, the frame goes nowhere, nothing changes | **decided**: the trace maps both to a stutter when the side is closed (and the session cut), as C1 does `GoAway`; no code change |
| C10 | `TracePool.tla`, `TestPool` (3 of 15 runs rejected): a pick saw a connection leaving (the peer's GOAWAY, or Drain's own between its frames and its `GoAway` line) or ended before the watcher, `Serve` or Drain logged it | neither: the trace's order was not the order the Pool acted on | **decided**, the code tightened (as C8): Drain marks its connections leaving under `p.mu` with its `GoAway` line, before the frames; the recorder logs, before each decision under `p.mu`, the ends and GOAWAYs it sees first (their later lines are stutters). 0 of 15 runs rejected after |
| C11 | `Trace.tla`, `TestReceiveLoopReadsWhileARefusalWaits` (1 of 3 runs rejected): a refusal's `Forget` (code 4) logged after `Down` cut the session: `Mux.refuse`'s goroutine ran after the connection's end | neither: its ABORT goes nowhere, nothing changes | **decided**: as C9, the trace maps a refusal's `Forget` and `Close` (code 4) of a session the peer opened to a stutter when the side is closed and the session cut before its refusal began; no code change. Fixture `link-ok-refuse-after-down` (accepted; rejected before) |
| C12 | `Trace.tla`, `TestChainRefuse` under load (measured 12 of 30 runs with a rejected trace, two shapes): (a) the opener's `SendData` logged after its `Recv` close 4 (the peer's refusal forgot the credit); (b) the refusing side's `Recv` data with credit -1 between its `Forget` 4 and `Close` 4 | (a) code: `Conn.sendData` checked `sendable` under `wmu` once, but the receive loop's `Credit.Forget` does not take `wmu`, so a frame checked before the refusal was read was buffered and logged after it (the peer dropped it: no credit there, WIRE.md section 5); `sendData` promises no data once the credit ended, as the model says. (b) neither: `Conn.sendAbort` forgets the credit, then buffers the ABORT (`wmu` held, the receive loop not stopped: F7), where `End` does both at once; the data goes to no reader either way | **fixed**: (a) `frameWaitLocked` checks every data frame again just before it is buffered and `Credit.sendable` logs its `SendData` under the credit's lock, so a `Forget` is either before the check (nothing buffered, `Refund`) or after the logged step; the receive loop takes no new lock. (b) `Trace.tla`'s `RecvStep` takes data dropped (credit -1) on a session that is `Refusing` (marked, ABORT not yet buffered): the model queues it for a session nothing reads, which `End` drops. Fixtures `link-data-after-refusal` (a's trace, rejected), `link-ok-data-during-refusal` (b's, accepted; rejected before) and `link-data-dropped-while-open` (b's with the `Forget` after the data: dropped on an open session, rejected). `TestChainRefuse` traced 30 of 30 runs accepted under `taskpolicy -b` |
| C13 | `Trace.tla` on `TestSimMux`'s traces (`make sim-traces`, 28 of seeds 1..40 rejected): frames and steps for a session already gone here, which the code takes and the model had no step for: an ACCEPT after the peer's whole CLOSE or reset was read; a Close, Reset or CloseWrite (`Forget`, `Close` 0, 1, 2) after the peer's reset or both halves' CLOSEs ended it; an `Acquire` after `Down` (the Credit keeps the session's credit, the frame then fails: `Refund`); an `Open` whose session `Mux.add` took before `Mux.close`, buffered after `Down`; the cut's ABORT buffered after `ConnClose`; the cut's snapshot taking an Open's session before its OPEN's check, which then fails (this side's GOAWAY went first), its ABORT for an id the peer never heard of | neither: each frame goes nowhere or to a peer that forgot the session (a Mux never reuses an id, so none reaches a later session); each step changes nothing the peer reads | **decided**, no code change: `Trace.tla` maps them to `LateAccept`, `LateClose` (C3's `LateAbort` for every code), `LateAcquire`, a stutter for the `Open` after `Down` and `CutSendClosed` (as C9), and `Opening` in the cut's snapshot. The bound after a cut also named `ABT` only, not the cut's own code (`DDL`): a CloseWrite after the cut's ABORT and `Leave`, its FIN going nowhere, was rejected; `FinBeforeShut`'s trace bound now takes both. Fixtures `link-ok-late-accept`, `link-ok-late-close`, `link-ok-late-closewrite`, `link-ok-late-reset`, `link-ok-late-acquire`, `link-ok-open-after-down`, `link-ok-cut-opening`, `link-ok-cut-after-close`, `link-ok-fin-after-cut` (each a sim trace cut to its session, accepted; rejected before) and `link-accept-twice`, `link-close-never-opened`, `link-acquire-after-forget`, `link-open-after-down-reused`, `link-cut-past-sessions` (rejected: each extension's bound). Seeds 1..80 then accepted 80 of 80. 1000 runs on a Linux VM then rejected 1: a Close of a session the peer opened that the cut aborted before any answer (the cut takes it, `Session.fail`), its CLOSE after the ABORT: `LateClose` takes it too (`CutAborted`); fixtures `link-ok-close-after-cut` (accepted; rejected before), `link-close-unanswered` (the same Close with no cut: rejected) |
| C14 | the recorder, the same traces: (a) an `Open` logged after its side's `Recv` goaway (8 of 40): `sendOpen` checks the GOAWAY, buffers the OPEN and logs it under `wmu`, the receive loop marked and logged the GOAWAY without it; (b) an accepter's `Acquire` or `Forget` with no `Accept` before it: `Credit.answering` marks the answer before its frame, which fails once the connection's writes did (`werr`), and the line was written only for a frame that went | the recorder | **fixed**: (a) in trace builds the receive loop marks and logs the GOAWAY under `wmu`; (b) the answer's line is written whenever it was taken (its frame as one buffered and lost at the close, `CloseAt`). `TestTraceOpenBeforePeersGoAway` and `TestTraceAnswerOnFailedWrites` failed before |
| C15 | `Trace.tla`, every-test trace check (`make spec-traces`): (a) `TestSessionAPIPairs` (write/write, 7 of 40 runs under load): a second `Acquire` while the first Write's frame is not buffered yet; (b) one-sided traces (`TestDeadPeerWorstCaseIdle`, `TestDeadPeerBusy`, peerlink's `TestConformance`, quiclink's `TestChainMiddleHopFaultsMixed`): a test's relay between the two Conns; (c) four unit tests driving a Conn's unexported frame senders or its state by hand | (a) the model, stricter than the code: `Session.Write` calls at once (documented, "Session API pairs") each take their credit, then buffer their frames in any order; Link has one Write in flight per session. (b) the recorder: each side named its file by its own socket pair. (c) neither: no caller of the API takes those steps | (a) **extended in the trace**: `Trace.tla`'s `more` holds each further Write's credit until its frame (`SendMore`) or refund (`RefundMore`); `TraceConservation` counts it. Fixtures `link-ok-writers-at-once` (accepted; rejected before) and `link-writer-frame-untaken` (a frame of more than any Write took: rejected). (b) **fixed**: a relay calls `linkhook.TraceRelay` and the listener's side writes the dialer's file (`TestTraceFileThroughARelay`, failed before). (c) listed in `spec/untraced.txt` with why |
| C16 | `Trace.tla`, `TestChainKillMiddleHop` (1 Linux spec-traces run; 6 of 60 local runs under load, `taskpolicy -b`): a refusal's `Forget` (code 4) of a session the peer opened and closed whole at once, logged after the receive loop read that CLOSE (the session ended here) | neither: `Mux.refuse`'s ABORT goes to a peer that dropped the session already, which ignores it (as C13: a Mux never reuses an id) | **decided**, no code change: `Trace.tla` maps the refusal's `Forget` and `Close` 4 of such a session to `LateAbortForget` and `LateAbortSend` (`LateRefusal`: a session the peer opened, gone here). Fixtures `link-ok-refuse-after-close` (accepted; rejected before) and `link-refuse-own-session` (the same steps on the side that opened it: rejected). The 148 distinct traces of the 60 runs then accepted |
| C17 | `Trace.tla`, quiclink's `TestDirectPairSwitching` (1 Linux spec-traces run, at VM load 56; 0 of 135 local runs): a `SendWait` of a session whose earlier Write's frame was already buffered, its credit the further Write's (`more`, C15) | the model, stricter than the code: `frameWaitLocked`'s turns make a session's next data frame wait while its earlier one is in the buffer and others wait for room; `Trace.tla` mapped a wait only to the one Write in flight (`pend`) | **extended in the trace**: `WaitMore` moves the waiting Write's credit from `more` to `pend`, then `SendCheck`'s wait. Fixtures `link-ok-writer-waits-its-turn` (accepted; rejected before) and `link-writer-waits-without-credit` (a wait no Write's credit is behind: rejected) |
| C18 | quiclink's `TestChainMiddleHopFaultsMixed` (1 of 990 checks rejected in a Linux `spec-traces` run, a Pool trace; 17 rejected when every trace of one local run was checked; 10 of the 2203 distinct traces of another): nine shapes (four more runs, every trace checked: 3 Pool rejects of 155, 1 `Trace.tla` reject of 148, 0 of 348 joints with (a)'s fix). (a) `TraceJoin.tla`: `Lost` after `Synced` (8 of 10; 14 of 17): `joint.sync`'s receipt callback logged `Synced` (the next hop's receipt), then `CloseWriteSyncReceived` failed (the far end's ENDACK never came: the middle hop killed, drained or cut off) and `abort` reset the client; (b) `Trace.tla`: a second `Pong` (n 0) after the first answered the latest ping: keepAlive took two pings of a burst off its channel, the first's pong flushed before the second (`link-ok-pong-burst` had the in-place case only); (c) `Trace.tla`: `Forget`/`Close` 3 (`Session.Abort`) of an answered session the drain deadline's cut aborted already: `Closing`'s ABT guard needs the credit the cut forgot (`CutAborted` covered unanswered sessions only); (d) `TracePool.tla`: `Place` n 1 after the Pool logged `Down` of its connection (2 of 3): `openChain` flushed the OPEN, the connection ended, another Open's pick logged the end, then this Open logged its success and returned a session on the ended connection; and `OpenErr` of an Open waiting on a change (`Pick` wait, 1 of 3): its own ctx ended; (e) `Trace.tla`: a burst's in-place `Pong` (n 1) after this side's `Leave`: the first pong was put nowhere, the write side shut | (d) first shape: **the code** (low): `Pool.Open` handed out a session on a connection the Pool had seen end, which `Pool.tla`'s `Place` forbids (an Open goes back to pick); its first read or write fails. Second shape and (a), (b), (c), (e): the model, stricter than the code: (a) `Join.tla` is one hop, its sync ends at the receipt; the far end's ENDACK after it is `HopHold.tla`'s (`Synced`, then `Acked` or `Lost`), which the joint's trace did not say; (b) a pong of an earlier ping carries its own time (`Conn.synced` closes only waits at or before it); (c) the Abort's ABORT follows the cut's, which the peer drops (as C13) | **extended in the trace**, no code change: (a) the recorder logs the receipt's `Synced` with n 1 (`unhold` from the receipt callback); `TraceJoin.tla`'s `AckLost` takes a `Lost` after such a `Synced` until `Finish`; fixtures `join-ok-ack-lost` (accepted; rejected before) and `join-lost-after-own-sync` (a `Lost` after the sync's own pong, n 0: rejected). (b) `PongAgain`: a pong frame (g 0) while the model's pong is answered, never more pongs than pings read; fixtures `link-ok-pong-burst-flushed` (accepted; rejected before) and `link-pong-unasked` (two pongs for one ping: rejected). (c) `CutAbortClosing`: `Closing` of ABT once the cut's ABORT went (code DDL, credit gone); fixtures `link-ok-abort-after-cut` (accepted; rejected before) and `link-abort-before-cut-frame` (the Abort between the cut's `Forget` and its frame: rejected). `make spec-traces` checks every distinct trace of this test (`TRACE_ALL_EVERY`; the one-per-model sample skipped the rejected ones) and prints each rejected trace (gzip, base64) into the log: the CI's Pool trace was lost with the VM's files. (d) **fixed**: `Open` checks the connection under `p.mu` once the OPEN went and picks again when it ended (`net.ErrClosed`, as a failed OPEN), logging the end it saw before its `Place`; `TestPoolOpenPassesAConnectionThatEndedDuringItsOpen` (failed 3 of 3 before), code mutant `pool-place-on-ended`; fixtures `pool-ok-ended-during-open` (the test's trace, accepted) and `pool-placed-after-down` (the rejected trace to its `Place`). `TracePool.tla`'s `WaitGiveUp` takes the waiting Open's `OpenErr`; fixtures `pool-ok-wait-gives-up` (accepted; rejected before) and `pool-dial-gives-up-unended` (an `OpenErr` of an Open whose dial did not end: rejected). (e) the in-place `Pong` is a stutter once nothing can be sent; fixtures `link-ok-pong-burst-after-leave` (accepted; rejected before) and `link-pong-in-place-behind-a-frame` (in place with a ping after the pong: rejected). Four runs more on the fixed code (every pool, joint and connection trace: 175, 322, 166 distinct) rejected 4, three shapes more, the model stricter each time: (f) `TraceJoin.tla`: the receipt's `Synced` after the client's `Lost` (2): a stutter once the client was reset; fixtures `join-ok-synced-after-lost` (accepted; rejected before) and `join-synced-after-finish` (rejected). (g) `Trace.tla`: a Write's `SendWait` after the peer's ABORT dropped its session (as C12 b: its check under `wmu` came first, the receive loop takes no `wmu`), then `Refund`: `LateWait`; fixtures `link-ok-wait-after-peer-abort` (accepted; rejected before) and `link-data-after-late-wait` (its frame buffered after such a wait: rejected). (h) `Trace.tla`: `Session.nack`'s reset (`Forget` 2) after an Abort whose frame failed on the closed connection (no `Close` line): a stutter once the side is closed; fixtures `link-ok-nack-after-failed-abort` (accepted; rejected before) and `link-nack-before-the-abort-ends` (the same before `ConnClose`: rejected). The Linux `spec-traces` run of all 4782 checks then rejected 1 (its trace printed in the log): (i) `TraceJoin.tla`: `Fin` then `Finish` with no `CloseWrite`: the peer closed the session whole, the joint closed the client, whose direction ended with no FIN of its own (`JoinClose.tla`'s case): the recorder logs such a `Fin` with n 2 (nothing syncing); `FinWhole` takes it and the client's direction then ends by `Finish` (`FinishWhole`) or `Lost` (the next Linux run's 2 rejects, ending both directions at the `Fin` was too strict); fixtures `join-ok-closed-whole`, `join-ok-closed-whole-lost` (accepted; rejected before), `join-finish-without-end` (the CI trace, n 0) and `join-finish-before-whole` (rejected). Four local runs more rejected 2 of 717, two shapes more: (j) `TracePool.tla`: `Place` n 1 after the Pool logged the peer's GOAWAY of its connection (the race of (d), the GOAWAY in place of the end): the model, stricter than the code: `sendOpen` checks the GOAWAY's mark under `wmu` with the OPEN buffered, so an OPEN that went was buffered before the GOAWAY was read, before this side's pong ended the peer's drain barrier, and the peer serves the session; picking again would reset it. **Extended in the trace**: `PlaceAdmitted` takes the `Place` (n 1) of an Open that was placing on the connection when its `PeerGoAway` was logged (`adm`); a new Open still picks only a connection with no GOAWAY. `TestPoolOpenKeepsASessionItsPeerAdmittedBeforeItsGoAway` (the peer drains once the OPEN went: the session echoes on the first connection); fixtures `pool-ok-goaway-during-open` (its trace: accepted; rejected before) and `pool-new-open-after-goaway` (an Open started after the logged GOAWAY placed there: rejected). (k) `Trace.tla`: the peer's second ABORT `Recv` (code 3) after the cut's and an Abort: **the recorder**: the receive loop dropped a refusal's ABORT (code 4) of a session already gone there (the cut's ABORT read first, then `Mux.refuse`'s) with no `Recv` line, so the model kept it ahead of the next ABORT; it is logged now (`TestTraceRecvOfARefusalOfAGoneSession`, failed 3 of 3 before); fixtures `link-ok-refusal-of-a-gone-session-read` (the CI trace with the two lines: accepted) and `link-refusal-read-unlogged` (the CI trace: rejected). A 5931-line trace of this test timed out at 300 s (base spec too): one side stopped reading, 1400 data frames queued, and `Conservation`'s `SumFrom` (operator recursion) took time quadratic in the queue at each state; `TraceConservation` sums by a recursive function (`TraceSumIn`): its kept 5903 lines in 17 s. (l) `Trace.tla`: `Session.nack`'s reset (`Forget` 2) after an Abort (`Forget` 3, no `Close` line) on a side whose write side the drain deadline's cut had shut (its `Leave`), the connection not yet closed (1 of 4252 checks of a Linux `spec-traces` run of 8440ba9; the rerun 0 of 4524): the model, stricter than the code: `closeFlushed` refuses every frame once it begins, so the Abort's ABORT and the nack's reset both went nowhere and the reset's forget found no credit; (h)'s stutter required `closed`, now any side that can send nothing (`~CanSend`). Fixtures `link-ok-nack-after-failed-abort-after-leave` (the CI trace: accepted; rejected before) and `link-nack-after-unsent-abort-before-shut` (the CI trace with the Abort's and the nack's `Forget` moved before the cut's `Leave`, where the ABORT would have gone: rejected); `link-nack-before-the-abort-ends` still rejected. |
| C19 | `TracePool.tla`, quiclink's `TestChainMiddleHopFaultsMixed` (1 trace, `pool-42`, in one Linux `spec-traces` run; other runs on the same code green): an Open's second `Pick` wait (line 50) with no change logged since its first: a pick logged the peer's GOAWAY first (C10's `tracePoolSeen`), the Open then took `p.changed`, and `dial`'s watcher goroutine closed it with its own `PeerGoAway` line, which the trace took as a stutter | the model, stricter than the code: the watcher closes `p.changed` on every peer GOAWAY, so a waiter may wake and pick again (it waits again); nothing reuses or re-dials a connection with a GOAWAY (the `Dial` c 0 lines are failed dials) | **extended in the trace**, no code change: `WatcherWake` takes such a later `PeerGoAway` line as the wake alone (`Changed`). Fixtures `pool-ok-wake-after-seen-goaway` (the CI trace to line 52: accepted; rejected before) and `pool-wake-without-change` (the same without the watcher's line: rejected). The whole 1767-line trace is accepted. |
| C20 | every-test trace check (`make spec-traces`), 16 of 4165 rejected, in tests added with counted resets: (a) `Trace.tla`: a hop's `Close` 3 with no `Forget` before it, then `SendData`; (b) `TraceCreditGrow.tla`: a receiver's `Data` (known) after its `Drop`; (c) `Trace.tla`, `TraceCreditGrow.tla`, `TraceEndAckLeg.tla`, `TraceAutoWindow.tla`: several connections in one file (`TestResetDeliversPrefix`, `TestSimPathLoss`); (d) `TraceAutoWindow.tla`: `Data` with no `Send` (`TestUnreadControlStreamHoldsNoSession`), and updates with no `Read` (`TestSimPathLoss`) | (a) the model: a hop's reset goes ahead of the bytes it counts ("A reset's prefix"), a session's credit living at both ends until the last of them; (b) the recorder: `chargeLocked` ended the credit, logging `Drop`, before the last data frame's own line, one step under `c.mu`; (c), (d) the harness: a network's names reused by each run, one seed for the ids and keys of every cell, a raw quic-go peer that records nothing, sockets without ports | (a) **extended in the trace**: `Ahead` (`AheadStart`, `AheadSend`, `AheadData`, `AheadRecv`, `AheadRecvData`): no byte past the count, no write by the reset side, no end before the last counted byte. Fixtures `link-ok-reset-ahead` (accepted), `link-reset-ahead-data-past-count`, `-ends-at-once`, `-lost-tail`, `-without-count`, `link-write-after-reset-ahead` (rejected); code mutant `hop-ahead-ends-at-once`. (b) **fixed**: the `Drop` follows the line. (c), (d) **fixed** in the tests; an `AutoWindow` file is written only when both ends are Nodes. (e) Found on the way: `Trace.tla` tried every subset of the sessions at a `Cut` (39 sessions: stopped after 9 min, past `TRACE_ALL_TLC_TIMEOUT`, no verdict); `CutSets` tries those of the logged size that hold the sessions the cut aborts later: 2 s. The reset tests joined `spec-traces-ci`'s |

## Environment assumptions

What the models take of the world below link, and where that is stated.

| assumption | models | source |
|---|---|---|
| a connection is one ordered, reliable byte stream each way until it ends; a frame either arrives whole and in order or the stream ends | `Link`, `Join` (FIFOs), `Pool` | RFC 9293 section 3.1 (TCP); RFC 8446 section 5 (TLS records over it); RFC 9000 section 2.2 (a QUIC stream, quiclink) |
| a connection that ends loses what is on the way: any suffix of the frames sent (`CloseAt`'s `k`, `Crash`) | `Link`, `Join` | RFC 9293 section 3.6 (an abort: RST discards queued data); WIRE.md section 1 |
| a process that dies or a path that breaks ends nothing by itself: the peer learns only by silence (the liveness bound) | `Liveness`, `Pool` (`dead`) | RFC 9293 section 3.8.4 (keep-alives are optional, off by default); WIRE.md section 8 |
| timers fire at or after their deadline, late by a bounded amount on a loaded machine (`Late`) | `Liveness` | Go `time.Timer` docs ("at least duration d"); `TraceLive.tla` checks the real fires |
| a process may not run at all for any time (starved, a stopped VM: `Sleep`); its timers and its receive loop then wait and the peer's bytes wait in the socket; once a goroutine blocks on a timer, the runtime polls the network and runs the goroutines it readies before the process stops again (A1) | `Liveness` (`LivenessStarve.cfg`) | Go runtime: `findRunnable` polls the network before it parks a P idle; the OS scheduler (any process may be descheduled); the measured stalls of 5.1-7.3 s |
| the monotonic clock never goes back (`now`, `rxAt`, ping times) | `Liveness`, `Link` (drain barrier) | Go `time` package docs, "Monotonic Clocks" |
| a goroutine may pause between any two steps (the scheduler): steps under one lock are atomic, nothing else is | every model | Go memory model (sync.Mutex, sync/atomic: sequentially consistent) |
| a dial may fail or hang; the peer may refuse (end a connection early) or send GOAWAY at any time | `Pool` | `pool.go` (`Dial`), WIRE.md section 9 |
| a process may vanish (killed, its host gone) and nothing tells its peer: a direct QUIC path idles out only after its idle timeout (30 s), a relayed stream when the relay sees the agent link end | `DirectPath` (`Vanish`) | RFC 9000 section 10.1 (idle timeout); quic-go `Config.MaxIdleTimeout` (default 30 s) |
| each path stream is an authenticated channel that delivers in order or is cut (a forged, dropped or reordered byte is a channel error: that epoch's end, never a changed frame): an nf1 session's epoch 0 is its own TLS, a direct epoch the QUIC connection, each relayed re-attach a fresh TLS 1.3 to the pinned key; an organisation session's frames are under its end-to-end TLS. No new action: a channel error is a path death (`PathDies`), and an attach's handshake before its OPEN is the token check `Attach` already abstracts | `DirectPath` | relay `spec/proverif/direct_once.pv` (queries 1-10), `e2ee_tcp.pv` 21-28; RFC 8446 section 5.2 (record AEAD), RFC 9001 section 5 (QUIC packet protection) |
| a live peer answers a closing end within `Config.Linger` (an ACK, a byte, its END or FIN): a peer silent that long is taken as gone, as TCP's user timeout takes unacknowledged data (`LingerOut` fires only once the peer vanished) | `DirectPath` (`LingerOut`) | RFC 5482 (TCP User Timeout); pathswitch `Config.Linger` |
| a host's own address or route change is reported by its OS as it happens: Linux sends rtnetlink link, address and route messages to a bound group socket (a full socket buffer drops them with ENOBUFS, read as a change); macOS and the BSDs write RTM_NEWADDR, RTM_DELADDR, RTM_IFINFO and route messages to every route socket; elsewhere (Windows) a poll of the interface addresses sees one within 2 s. A change of the source address the route toward a peer leaves from ends that path: TCP is bound to its address, and a QUIC server does not migrate | `DirectPath` (`NetChange`, `ReCheck`; `Expire` when none reports it) | rtnetlink(7), netlink(7) (ENOBUFS); route(4) (FreeBSD, macOS); RFC 9000 section 9 (only the client migrates); relay `client/agent/netmon*.go` |
| a peer may send any frame at any time, a BLOCKED among them: the receiver's growth rule holds against any peer, not only an honest one (`Block`'s second branch) | `CreditGrow` | WIRE.md section 7; RFC 9000 section 19.13 (STREAM_DATA_BLOCKED is advisory) |

## Review findings (2026-11-02)

The independent review of this model against the code
found the model weaker than the
code in four places: check and send were one step (the write
scheduler's waits not modelled), one session at a time, no
`max_sessions`, ids that could not be reused. The model now has them
(`wt`, `LinkSess.cfg`: two sessions of one side, `MaxSess` 1, opens
racing Close and `Session.Abort`), and TLC finds each finding as a
counterexample of the code before its fix (`make spec-mutants`):

| finding | severity | mutant (the code before) | caught | fix |
|---|---|---|---|---|
| F1 a Write parked for its turn sends after the FIN | high | `turns-no-recheck` | data after FIN, 10 states | `frameWaitLocked` checks again before the frame is buffered (`TestWriteParkedForItsTurnSendsNothingAfterFIN`) |
| F2 an OPEN parked for its turn goes after the drain's pong | medium | `open-no-recheck` (`LinkDrain.cfg`) | open after GOAWAY, 10 | the GOAWAY checked again: `ErrGoAway`, credit undone (`TestOpenParkedPastPeerGoAwayIsNotSent`) |
| F3 an Abort racing an Open at max_sessions ends the connection | medium | `abort-forget-early` (`LinkSess.cfg`) | open past max_sessions, 8 | `sendAbort` forgets under wmu (`TestAbortAtMaxSessionsRacingOpenKeepsTheConnection`) |
| F4 the Mux capped both directions at 1024 | medium | (no state machine: a constant) | | the cap removed, the Conn's per-direction counts rule (`TestMuxHonoursConfigMaxSessions`) |
| F5 an open of an id in use restarted the session | medium | `reopen-known` (`LinkSess.cfg`) | open of an id in use, 7 | a protocol error (`ErrFrame`), `SendOpen` refuses it; WIRE.md section 5 says so (`TestOpenOfAnOpenIDIsRefused`) |
| F6 no invariant said why the receive loop never waits | low | `release-early` | `QueueWithinHeld`, 9 | the invariant |
| F7 the receive loop wrote refusals inline | low | `reader-writes` (`Liveness.tla`) | `NoFalseDead`, 9 | `Mux.refuse`: a goroutine sends them, the queue bounded by max_sessions (`TestReceiveLoopReadsWhileARefusalWaits`); `Liveness.tla`'s assumption now holds |
| F8 a grant was bounded loosely | low | (a faulty peer: not modelled) | | `Grant` counts a Write's credit not yet sent (`TestGrantCountsCreditInAWrite`) |
| F9 `CloseWrite` returned nil when its CLOSE could not be written | low | (a return value: no state changes, so no mutant; `CloseWriteSend` is the same step either way) | | **decided: returned**, as `Write` returns its bytes' failure and `grpclink`/`quiclink` return theirs: `io.ErrClosedPipe` wrapping the connection's end, so a caller knows the peer will never read its `io.EOF`; nil still means buffered, not delivered (`Sync`) (`TestCloseWriteReportsAFailedFIN`) |

Each test failed on the code before its fix. F7 re-checked (
after a review read "the code today" in the mutant's note as
the code now): no step of `Mux.Serve`'s loop (`Conn.recv`, `Mux.data`,
`Mux.serve`) waits on the network: a pong goes through `keepAlive`, a
refusal through `Mux.refuse`, `Mux.leave`'s close through `closeFlushed`'s
goroutine, a window update from the reader's `Consumed`; what runs on the
loop are `OnGrant` and `Observer` callbacks, documented as not to block.
`TestReceiveLoopReadsWhileARefusalWaits` fails with the refusal sent
inline again, and its trace is checked (`make spec-traces`). Left open then: F7's related
note, the slow frame (fixed: "The Pool and liveness"), and
a `Mux` refusing a peer's open of an id of its own parity (decided, below).

**Witnesses.** Every invariant has a witness that
`make spec-mutants` requires TLC to violate, so the case the invariant
guards is reached: `NoProtocolError` `WitnessOpenAtMax` (an OPEN on its
way to a side at max_sessions, `LinkSess.cfg`), `CreditBounds`
`WitnessNoCredit` (a writer out of credit), `BufferBound`
`WitnessWindowFull`, `QueueWithinHeld` `WitnessQueueHeld`, `Conservation`
`WitnessInFlight` (data and a window update of one session on the wire
at once), all on `Link.cfg` but the first; `Liveness.tla` `WitnessDead`,
`WitnessLateAlive` (a live peer's timer fired late), `WitnessTight`
(`DetectBound` reached exactly); `Pool.tla` `WitnessBesideLeaving`
(`NoSessionOnLeaving`: a session placed while a connection going away is
up), `WitnessAtMax` (`MaxHolds`); `Join.tla` `WitnessCleanDown`
(`NoSilentLoss`: a clean end, then the connection gone).

## Review r2 (2026-11-03)

The round-2 reviews of `LinkSession.tla` and `Join.tla`
and the leftovers of LINKREVIEW, LINKPOOL and LINKIFACE. Each fixed one has
a test that failed on the code before and a mutant that `make spec-mutants`
requires TLC to catch.

| item | severity | outcome |
|---|---|---|
| Join 1: the peer's FIN during the sync ended the session whole and reached the client outside the hold | high | **fixed** (`done-skips-hold`, `TestJoinPeerFinDuringSyncIsHeld`; "Join's clean end") |
| LinkSession 1: the peer's FIN applied between `CloseWrite`'s `halfClosed` and its CLOSE dropped the session; a leaving connection then shut its write side before the CLOSE, and the peer read a graceful end as lost | medium | **fixed**: `CloseWriteMark`/`CloseWriteSend`, the drop on `finSent` (Dekker with `peerHalf`); invariant `FinBeforeShut` (`LinkDrain.cfg`), mutant `drop-on-mark`, witness `WitnessFinRace`; `TestCloseWriteRacingThePeersFINDropsAfterItsCLOSE` |
| LinkSession 2: a `Refuse` racing a `Write` sent data before any answer; the opener ended the whole connection (`ErrFrame`) | medium | **fixed**: `sendData` sends only on credit `sendable` (an ACCEPT went for a session the peer opened); `RefuseMark` and `Refusing` in `Link.tla`, `LinkRefuse.cfg` (invariants, liveness and `Refines` in CI, seconds), mutant `refuse-then-write`, witness `WitnessRefusing`; `TestWriteAfterRefuseSendsNoData` |
| LinkSession 3: the interface states no answer, no Sync guarantee, no liveness | medium | **decided**: liveness is `SessionsEnd`/`ConnEnds`/`DrainEnds` and the answer is `Link.tla`'s (`RefuseMark`, `Accept`, traced); Sync's guarantee (its pong answers every frame sent before its ping) follows from what `Link.tla` checks, frames in order on one connection (`GWrites`, `Conservation`) and a pong sent only after the ping is read, and holds with a pong replaced by a later one, since pings carry strictly growing times and `Sync` takes any pong at or past its own. It stays `Join.tla`'s assumption; `TraceJoin.tla` checks the joint takes `Synced` only from a pong. A `Sync` action in `Link.tla` would add ping identities to its largest state space for this argument |
| LinkSession 4: an application's `Abort` modelled as `Mux.cut`'s (kept open) | low | **decided**: a refusal drops (`End`); `Session.Abort`'s drop of an accepted session is the interface's either-or (drop or cut, `GEnds`), and `Link.tla` checks the cut, the one with more steps after it |
| LinkSession 5: data after the peer's FIN is a protocol error in the model, dropped (and its charge kept) in the code | low | **decided**: keep both. The model's flag is how `write-race` and `turns-no-recheck` are caught (this side never sends it); the code tolerates a faulty or older peer (link before the F1 fix could send it in a race) rather than end every session on the connection; the charge it keeps is on a session whose reads have ended |
| LinkSession 6: `GReads` allowed bytes at a side whose session is `none` | low | **fixed**: `GReads` requires the session not `none` |
| LinkSession 7: configurations miss a listener-opened session, crossed opens, data both ways | low | **done**: `LinkBoth.cfg` (a session of each side opened at once, a byte each way on each, a FIN each way; invariants and `Refines`) in `make spec-nightly-wide` |
| LinkSession 8: traces cover no answers (refusal code 4, `Drop`) | low | **done**: `Trace.tla` maps code 4 (W5-LINK); the refusal tests are traced, 29 refusals accepted ("Conformance") |
| Join 2: a dead link connection does not end the joint while the client is idle | medium | **fixed**: `joint.watch`, `LostEnds`, mutant `no-watch`, `TestJoinLostWhileTheClientIsIdle` |
| Join 3: `link.join` (two sessions, a forwarding hop) passes a FIN on without a sync | medium | **decided**: a clean end is per link: `Join.tla` models one link, `link.join`'s doc says so; end to end over several hops needs the far end's answer (an application acknowledgement), not a sync per hop |
| Join 4: no trace recorder for the joint | medium | **done**: `peerlink/trace_on.go`, `TraceJoin.tla`, in `make spec-traces`; fixtures in `make spec-mutants` |
| Join 5: steps the code takes that `Join.tla` does not model | low | **done**: listed in "Action map" (Forward's answer wait, a write deadline, the peer's whole close: outside the model on purpose); the traced `TestJoin*` take none |
| Join 6: a peer's whole close during the client's tail ends the client cleanly | low | **decided**: as WIRE.md section 5 says, a whole close (code 0) is "neither sends nor reads more": bytes after it are dropped by the peer's choice, not lost; `NoSilentLoss` is stated for a peer that reads to the FIN |
| Join 7: Sync's guarantee assumed, not tied to `Link.tla` | low | **decided** with LinkSession 3 |
| LINKREVIEW: one frame slower than Interval + Timeout read as a dead peer | low | **fixed** (`Conn.read`, `TestSlowFrameIsNoDeadPeer`; "The Pool and liveness") |
| LINKREVIEW: a `Mux` takes a peer's open of an id of its own parity | low | **decided and fixed**: a `Conn` peer picks its own ids (WIRE.md section 5), so the `Mux` keeps taking them and `Open` skips an id the peer took instead of failing (`TestMuxOpenSkipsAnIDThePeerTook`, failed before: `session id in use`) |
| LINKREVIEW: the model's OPEN waits for no pending close, stricter than the code's ticket order | low | **decided**: a sound reduction. The code's OPEN may check while a close waits its turn, but that close's ticket is earlier, its credit is already forgotten (the count the check reads is the same) and it goes out first: the same frames in the same order. A trace with `OpenWait` between a `Forget` and its `Close` would be rejected (a false alarm, never a missed bug); no test logs one |
| LINKREVIEW: the recorder logs steps the model lacks when a test closes mid-write | low | **decided**: such tests are not traced; a step after `ConnClose` stays a rejection |
| LINKPOOL L1: two Drains at once replace the same connections twice | low | **decided**: one at a time; `Pool.Drain`'s doc says so (a second Drain while one runs holds both sets of replacements beside the old ones) |
| LINKPOOL L5: `Pool.cfg` is the smallest shape only | low | **done**: `PoolWide.cfg` (two Opens racing for the last of Max 2, Min 1) in `make spec-nightly-wide`. It found that `OpensOpen` does not hold with two Opens: one that closes and opens again can take the room the other picked each time, and the other re-picks forever. **Decided**: the Pool promises progress, not fairness among Opens (`OpensProgress`); a queue of Opens is the fix if a starved Open is ever seen |
| LINKPOOL M5: background growth not modelled | medium | **done**: `gr`, `Pick`'s growth, `GrowDial`; `PoolGrow.cfg` in `make spec`, mutant `grow-past-max` |
| LINKPOOL M6: no trace recorder for the Pool | medium | **done**: `trace_pool_on.go`, `TracePool.tla`, the Pool tests in `make spec-traces`, fixtures `pool-*` in `make spec-mutants`; it found C6 |
| LINKPOOL L2: Drain's wait and deadline cut | low | **decided**, then **superseded** (2026-11-09): the cut as one connection's end hid CONNDRAINFLAKE's race (Drain returned while the other call's ABORTs were unsent, fixed in 7dabd5e); the cut is now modelled in its steps with Drain's return (`DrainReturnsAfterCut`, "The drain's cut") |
| LINKPOOL L3: Open re-picks at once while `takes` and the Conn disagree | low | **decided**: a short spin, not a hang (the Conn agrees once the dropped session's CLOSE is buffered); `Place`'s retry is fair and `OpensProgress` holds |
| LINKPOOL L4: refused backoff not modelled | low | **decided**: a delay without state; `TestPoolBacksOffRefusingPeer` |
| LINKPOOL L6: slot shortage turns a dial into a wait the code never does | low | **decided**: a model artifact of a finite `Ids`; the trace check sizes slots from the trace, one spare, so no traced dial waits on it |
| LINKPOOL L7: peer-opened sessions not modelled | low | **decided**: outside the model; `TestPoolAccept` traced |
| LINKIFACE: a small crash config in CI | | **done** before this lane (`LinkCrash.cfg`) |
| LOADTESTS: nfltr's `TestRelayDrain` saw `connection lost` instead of the drain deadline's ABORT | | **decided**: link's guarantee is the interface's: a session cut at the drain deadline ends `reset` (the ABORT read) or `lost` (the connection's end) (`GEnds`). `Mux.cut` writes the ABORTs, half-closes and closes within 2 s: a deadline must end, and a peer too starved to read for 2 s reads the end of the connection instead. The test (nfltr) should accept `lost` past the drain's deadline; no link change |

## Trace validation

With `-tags linktrace` and `LINKTRACE=<dir>`, each `Conn` appends one JSON
line per action to `<dir>/<pair>.ndjson` under one process-wide lock, at
the point where the state changed and under the lock that changed it, so
the file's order is an order the two sides could have taken. `pair` is the
dialer's local address, then the listener's: the dialer's alone named two
connections when Linux reused an ephemeral port towards another listener
(a keepAlive trace rejected in the nightly of 2026-11-17;
`TestTraceFileNamesTheConnection`). Each line has the side, the action, the session id
(hex), sizes and the credit after the step, which `Trace.tla` compares with
the model's. `LINKTRACE_FILE=<file>` puts every connection in one file
instead, for one test whose two sides have different addresses (the
dead-peer tests' proxy). A window update is logged when its grant is
spent, also when a closed connection drops the frame. Without the tag the
recorder is a constant `false` and every call is compiled away.

`make spec-traces` runs the tests named in `scripts/spec.sh` (slow-reader
flow control, half close, reset, GOAWAY drain, crossed OPEN, sessions cut
with their connection, many concurrent sessions, and the dead-peer tests'
fast preset) and checks every connection's trace with `Trace.tla`, one TLC
per trace. `TraceLog.tla` holds the parsed file: TLC evaluates an
extended module's constants first, so the file is read once (defined in
`Trace.tla` itself, it was read again for each reference, quadratic).
A constant a checker's .cfg replaces with a definition over the trace
(`Owner <- TraceOwner`) is evaluated again at each use, so each such
`Trace*` definition only names a constant definition (`TraceOwnerV`),
which TLC evaluates once: a trace of 1025 sessions went past 300 s on
`Owner`'s lookups alone and takes 42 s (LINKTRACE2). A session's reads
are checked in runs, not bytes (`scripts/read-squash.pl`):
`SessionRead.tla` gives each byte an id, and a read trace of a few MB
never finished; every read fixture keeps its verdict and the line it is
rejected at, and `RTRACE_BYTES=1` checks byte by byte.
The session reads (`LINKTRACE_READ`, `TraceSessionRead.tla`), credit's
waiters (`LINKTRACE_WAIT`, `TraceCreditWaiters.tla`) and session writes
(`LINKTRACE_WRITE`, `TraceSessionWrite.tla`) have recorders of their own,
one file per session, checked in the same target ("Session reads",
"Credit's waiters", "Session writes"); `TestSpecReadWaitEventsMapped`
keeps their events and the three modules' steps the same both ways. A
joint's (`LINKTRACE_JOIN`, `TraceJoinClose.tla`, one file per joint):
"A joint's side closed whole"; a relayed path's Close (`LINKTRACE_RELAYED`,
`TraceRelayedClose.tla`, one file per test): "A relayed session's Close";
two peerlink joints' holds (`LINKTRACE_HOPHOLD`, `TraceHopHold.tla`, one
file per test): "Two joints' holds".

Recorders per spec (2026-11-20):

| spec | recorder | checked |
|---|---|---|
| `Link.tla` | `Trace.tla`, `trace_on.go` (`LINKTRACE`) | yes |
| `Liveness.tla` | `TraceLive.tla` (`.ndjson.live`) | yes |
| `Pool.tla` | `TracePool.tla`, `trace_pool_on.go` | yes |
| `Join.tla` | `TraceJoin.tla`, `peerlink/trace_on.go` | yes |
| `JoinClose.tla` | `TraceJoinClose.tla`, `trace_join_on.go`; peerlink's joint `peerlink/trace_on.go` | yes |
| `SessionRead.tla`, `SessionWrite.tla`, `CreditWaiters.tla` | `TraceSessionRead.tla`, `TraceSessionWrite.tla`, `TraceCreditWaiters.tla` | yes |
| `CreditGrow.tla` | `TraceCreditGrow.tla`, `trace_grow_on.go` (`LINKTRACE_GROW`, FeatureGrow on) | yes |
| `RelayedClose.tla` | `TraceRelayedClose.tla`, `trace_relayed_on.go`: every step but `AWrite`, `D1Copy`, `CWrite`, `CRead`, `CEnd` (TLC's, unlogged) | yes |
| `HopHold.tla` | `TraceHopHold.tla`, `peerlink/trace_on.go` (`LINKTRACE_HOPHOLD`); `AppRead` by `peerlink/quiclink/trace_on.go` through `internal/linkhook` (`SeqApp = {"R"}`) | yes |
| `DirectPath.tla` | `TraceDirectPath.tla`, `pathswitch/trace_on.go` | yes |
| `AutoWindow.tla` | `TraceAutoWindow.tla`, `peerlink/quiclink/trace_autowin_on.go` (`LINKTRACE_AUTOWIN`, both ends' qlog events) | yes |
| `QuicWatch.tla` | none: `MBTWatch.tla` drives quiclink's watch from TLC's behaviours (`watch_mbt_test.go`) | MBT |
| `LinkSession.tla` | none: an interface; `Link.tla` refines it (`Refines`) | refinement |
| `EndAnswer.tla` | none: its steps are single flag reads and writes of one session, below what a recorder orders; `TestResetWhileTheSecondHalfCloseEndsTheSession` forces its two orders | test |
| `EndAckLeg.tla` | `TraceEndAckLeg.tla`, `peerlink/quiclink/trace_on.go` (`LINKTRACE_ENDACK`, Kind quic); its link leg is `RelayedClose.tla`'s A-J and J-C legs (recorded); gRPC and TCP legs are relay-core's and the relay SDK's | yes (quic) |

## Design of the fixes (2026-11-02)

Findings 1, 3 and 5 below are fixed by this design; it landed before the
code.

**A Write ends at this side's FIN (finding 1).**

- Invariant: no data frame of a session is buffered after this side's
  CLOSE of it (code 1, 0 or 2) or its ABORT, and a `Write` reports only
  the bytes it buffered before that frame: for the rest it returns
  `io.ErrClosedPipe` (wrapping why the session was cut, `writeErr`), never
  a nil error.
- Where: `Conn.sendData`, under `wmu`, before the frame is buffered. It
  sends nothing when the session's write side is closed (`halfClosed`,
  which `CloseWrite` sets before it takes `wmu` to buffer its CLOSE) or
  its credit is gone (`Credit.forget`, which `sendClose` runs under `wmu`
  before it buffers the CLOSE, `sendAbort` before it takes `wmu`, and
  `Mux.drop` and the receive of the peer's CLOSE/ABORT run too). Every
  CLOSE and ABORT is buffered under `wmu` after one of the two, so a
  frame that passes the check is ahead of it on the wire. Lock order:
  `wmu`, then `Credit.mu` (as `sendClose` already takes them); no new
  lock.
- The `Write` then gives its credit back (`Credit.refund`, as a write
  deadline does) and returns `io.ErrClosedPipe` with the bytes buffered
  before. A `Write` waiting for credit when `CloseWrite` runs keeps
  waiting until credit comes (the peer reads to the FIN, so it returns
  its window), its deadline passes or the session ends; then it returns
  the same. `Close`, `Reset` and the drain's abort forget the credit,
  which wakes it at once.
- Model: `SendData` needs `~wfin /\ cr.on`; a new `Refund(p, s)` gives a
  taken credit back without sending (any time: a deadline's refund is the
  same step); `CloseWrite` and `Closing` may run while a `Write` holds
  credit. The old behaviour is the mutant `write-race` (`make
  spec-mutants`: TLC finds data after the FIN).
- Test: `TestWriteRacingCloseWriteSendsNothingAfterFIN`: a `Write` of a
  window + 1000 bytes waits for credit, `CloseWrite` runs, the peer reads
  to EOF. The `Write` must return the window and `io.ErrClosedPipe`, the
  peer exactly the window. It fails on the old code (263144, nil).

**Data for a session whose credit is gone is dropped (finding 3).**
WIRE.md section 5 is right and the code changes: a receiver that keeps
no credit for a session neither charges nor acknowledges its data, so
queueing it would buffer bytes outside every window bound; and the bytes
are past a close or an abort this side sent, so no reader should see
them. `Conn.next` marks a data frame of a session the Credit does not
know, and `Mux.data` drops it as it drops one of a session it does not
know. Model: `RecvData` drops (no queue, no `dlv`), and the FIN check of
`RecvClose` applies while the receiver's credit lives.

**Only a ping buffered after the GOAWAY is the drain barrier's (finding
5).** The ping's time is read under `wmu` (`Conn.control`), and once
`goAwayAt` is set (also under `wmu`, when the GOAWAY is buffered) it is at
least `goAwayAt + 1`; a pong counts when its time is past `goAwayAt`
(`>`, not `>=`). A ping buffered before the GOAWAY was timed at or before
`goAwayAt`, one after it past it: the order of the buffer, not the
clock's resolution, decides. Test: `TestPingBeforeGoAwayIsNotTheBarrier`
puts a ping and the GOAWAY on the wire with the same clock reading
(`goAwayAt` set to the ping's time) and checks that its pong does not
close `Drained`, and that the next ping's does.
On a clock that has not moved since the connection began (a test
bubble's) the GOAWAY's reading is 0, the field's "not yet sent", and the
pings before it carry times ahead of the clock: `Conn.goAway` stores at
least 1 and at least the last ping's time, so the model's `GoAway` (a
GOAWAY sent is sent, whatever the clock) holds there too. Before, every
drain in a bubble waited its whole deadline for a pong that had already
come. Tests: `TestDrainOnAClockThatHasNotMoved`,
`TestGoAwayIsTimedAtOrPastEveryPingBeforeIt`; code mutants
`goaway-at-zero`, `goaway-before-ping-time`.

## Findings

What writing the model and checking it against the code found (the pilot
of 2026-11-01). 1, 3, 4 and 5 are fixed (2026-11-02, "Design of the
fixes"); 2 stays, modelled.

1. **A Write racing a CloseWrite sends data after the FIN** (code; TLC,
   `WriteRace`). `Session.Write` checks `halfClosed` in `acquire`, then
   takes credit and buffers the frame without looking again; a
   `CloseWrite` from another goroutine in between buffers its CLOSE
   (code 1) first. The peer drops the bytes (its queue is closed) and
   still charges them, while the `Write` returns their count and no error.
   `net.Conn` lets Write and CloseWrite run at once; TCP's answer to that
   race is EPIPE, not a silent loss. Reproduced deterministically: a
   `Write` of a window + 1000 bytes waits for credit, `CloseWrite` runs,
   the peer reads: the `Write` returns 263144, nil; the peer reads 262144
   bytes, then a clean `io.EOF`. (The waiting `Credit.acquire` returns ok
   when credit comes, and `Session.acquire` does not look at `halfClosed`
   again.) `Close` has the same window (the
   bytes go to a session the peer forgot), where losing them is what
   closing means. A fix would check `halfClosed` under `wmu` in
   `sendData`, or let `CloseWrite` wait for a running Write. **Fixed**:
   the first ("Design of the fixes"); the model's `write-race` mutant.
2. **The credit ends before the CLOSE is buffered** (model; a rejected
   trace of `TestMuxSessions`). `Conn.sendClose` and `Conn.sendAbort`
   forget the credit, then buffer the frame, which may wait for room in
   the write buffer; window updates and data that arrive meanwhile meet an
   unknown session (ignored, and queued uncharged by the `Mux`). Harmless:
   the session is ending and the peer's sends stay within its credit. The
   model has the two steps (`Closing`, `End`).
3. **Data for a session whose credit is gone is still queued** (model,
   first counterexample). `Mux.data` queues by `Mux.sess`, not by the
   Credit: after an abort (`Mux.cut`) or during 2, received bytes are
   readable though never charged or acknowledged. Bounded by the peer's
   credit; WIRE.md section 5 says such data is dropped, which holds only
   once the Mux dropped the session. **Fixed** in the code: dropped, as
   WIRE.md says ("Design of the fixes").
4. **`Credit.Consumed`'s comment says half a window** ("a window update
   goes out once half a window has"); the code and WIRE.md section 7 use a
   quarter. **Fixed**: the comment says a quarter.
5. **A liveness ping can count as the drain barrier's** (review while
   mapping `Ping`). `Conn.recv` takes a pong as the barrier's when the
   ping's time is `>= goAwayAt`. A keepAlive ping timed just before
   `GoAway` buffers its frame can carry the same clock reading (the
   monotonic clock's resolution: about 42 ns on Apple silicon, 100 ns on
   Windows) and be buffered before the GOAWAY; its pong then marks the
   peer drained before the peer read the GOAWAY, and an OPEN the peer
   sends after it would be refused. Deciding under `wmu` whether a ping
   follows the GOAWAY (a counter of pings buffered, say), not by clock
   readings, closes it. Low odds; not seen in a trace. **Fixed**: the
   ping's time is read under `wmu` and past `goAwayAt` only after the
   GOAWAY ("Design of the fixes").

## Measurements (2026-11-01)

On a 10-core arm64 laptop already at load 10 to 16 from other work, every
run under `taskpolicy -b` (background priority), 4 TLC workers:

| target | result | time |
|---|---|---|
| `make spec`, `Link.cfg` | 2,362,156 states, 678,327 distinct, depth 35; invariants and liveness hold | 6 min 42 s (invariants alone: 31 s) |
| `make spec`, `LinkDrain.cfg` | 1,755,547 states, 485,277 distinct, depth 31; invariants and liveness hold | 8 min 49 s (invariants alone: 16 s) |
| `make spec-mutants` | 4 of 4 caught (`WriteRace` then a finding, not a mutant), 7 to 9 states deep | 6 s |
| `make spec-traces` | 13 traces (8 to 1,209 lines), 13 accepted | 55 s |

After the fixes (2026-11-02, same laptop, load 7 to 11, 4 TLC workers,
background priority; `make spec-traces` ran beside the second check):

| target | result | time |
|---|---|---|
| `make spec-invariants` | `Link.cfg` 4,230,188 states, 1,130,912 distinct (the closes during a Write and `Refund` add them), depth 35; `LinkDrain.cfg` as before | about 1 min (GitHub's runner: 24 s + 9 s, the job 44 s) |
| `make spec`, `Link.cfg` | 4,230,188 states, 1,130,912 distinct, depth 35; invariants and liveness hold | 12 min 57 s |
| `make spec`, `LinkDrain.cfg` | 1,755,547 states, 485,277 distinct, depth 31; invariants and liveness hold | 21 min 41 s |
| `make spec-mutants` | 5 of 5 caught, 7 to 9 states deep (`write-race`: data after FIN, 8) | 6 s |
| `make spec-traces` | 14 traces (8 to 15,695 lines), 14 accepted | 16 min 20 s |

A dead-peer trace's length depends on how much the sessions moved
before the cut: 115 to 15,068 lines seen; TLC checks about 40 lines a
second at background priority (400 at normal priority), one state per
line.

## The Pool and liveness (2026-11-02)

Two more models, each small enough for CI (`make spec-invariants` checks
both in full, liveness included; `make spec-mutants` their mutants).

**`Pool.tla`** (`pool.go`): the connections a Pool keeps to one peer, the
sessions `Open` places on them, `maintain`'s Min, `Drain`, and what the
peer and the network do (GOAWAY, a dead path, a failed dial). Sessions
are modelled only by what `Link.tla` guarantees: a connection that ends
ends its sessions with an error, `openChain` refuses once either side
sent GOAWAY (`ErrGoAway`) or the connection closed, and the side that
sent GOAWAY closes the connection once its sessions ended. A dead path is
detected eventually (the bound is `Liveness.tla`'s). `p.changed` is a wake
flag per waiter (`maintain`, each `Open`'s `waitChange`), not a counter,
so the state space is finite. `Pool.cfg`: Min 1, Max 1, one `Open`
racing `maintain`, three connection slots, two environment events; about
7 s.

- Invariants: no session goes on a connection going away or closed
  (`NoSessionOnLeaving`); concurrent `Open`s and `maintain` never dial
  past Max, only `Drain`'s replacements do until its GOAWAYs (`MaxHolds`).
- Liveness (weak fairness on the Pool's goroutines and the connections'
  ends, none on the application or the environment, so a session may
  stay open forever): once the environment stops, the Pool has Min
  connections that take sessions (`MinHeld`); every `Open` ends with a
  session (`OpensOpen`).
- Mutants: `no-wake-on-goaway` (finding P1, the code before),
  `drain-past-max` (finding P2, the code before), `open-on-goaway`
  (`openChain` without its GOAWAY check), `maintain-no-recheck`
  (`maintain` reserves its dial on what it decided before letting go of
  `p.mu`: an `Open` dialled meanwhile, past Max), `wait-takes-late`
  (finding H1: `Pick`'s wait split from the step that takes `p.changed`),
  `no-wake-on-dial-fail` (finding H2: a failed dial leaves `p.changed`
  open). An `Open` whose dial failed picks again (Backoff) or returns the
  dial's error (Backoff nil, its ctx ended); `OpensOpen` counts both.
- now (review r2 M1-M4) the model has a session cap per
  connection (`Cap`, the peer's max_sessions: a full connection counts
  against Max but takes no session; `Open` fails `ErrFull` when such ones
  hold the room), `Close` (cancel `p.ctx`, then close a snapshot of the
  connections; a dial ending after the cancel closes its own) and these
  checks: `MakeBeforeBreak` (a Drain whose old connections counted against
  Max has a replacement before its GOAWAYs), `NoLeak` (no connection open
  once `Close` returned), `CloseEnds` (after `Close` every connection ends
  and is dropped); `MinHeld` holds until `Close`. Mutants
  `drain-counts-takes` (M1), `drain-fail-keeps` (M2, on `PoolDrain.cfg`:
  Min = Max = 2, no `Open`, invariants only, full run in `make spec`),
  `dial-no-closed-check`, `snapshot-before-cancel` (M3), `place-after-close`
  (link audit L5: an Open whose OPEN went once Close cancelled `p.ctx`
  returned its session on a connection Close shuts; `NoSessionOnLeaving`).
  A dial in flight at `Close` ends with it (`connect` runs on the caller's
  ctx and `p.ctx`; code mutant `pool-dial-outlives-close`): the model
  cannot show that one, as every dial in it ends (a peer that never
  answers is outside its environment). Witnesses, each
  violated by TLC (`make spec-mutants`): `WitnessOpen`, `WitnessWait`,
  `WitnessReplaced`, `WitnessPastMax`, `WitnessClosed`. `-coverage 1` on
  `Pool.cfg`: every action taken but the mutants' own (`MaintainReserve`,
  `OpenTakeLate`, `DrainReserve`) and `GrowDial` (Max 1: no room to
  grow). `PoolGrow.cfg` (Min 1, Max 2, in `make spec`): background growth
  (M5), mutant `grow-past-max` caught by `MaxHolds`. `drain-reserve-late`
  (C6, the code before) caught by `MaxHolds` on `Pool.cfg`. Decided, not
  modelled: concurrent Drains (L1), the refused backoff (L4), sessions the
  peer opens (L7).
- A client past its peer's max_sessions (tcp-connect's
  data connections, the relay's 1,024 sessions each): `FullOnlyAtMax`, an
  action property on every Pool config: an `Open` fails `ErrFull` only
  with the room full (every connection that counts against Max at its Cap,
  no slot to dial one more). `PoolClient.cfg` (Min 0, Max 2, Cap 1, two
  `Open`s, under a second; in `make spec`, and with a third slot and an
  environment event, 487 thousand states, in `make spec-nightly-wide`): mutant
  `full-below-max` (a full connection fails the `Open`: one connection
  only, the code before) caught by `FullOnlyAtMax`; witness
  `WitnessActFull` (an `ErrFull` is reached; `WitnessAct*` are action
  properties, checked as a `PROPERTY`) on `PoolClientWake.cfg`, since
  (below) two `Open`s no longer fill `PoolClient.cfg`'s room. Min 0 leaves `maintain`'s and
  `Drain`'s reservations untaken there: `Pool.cfg` covers them.
- A burst of opens past one connection's sessions (:
  tcp-connect at 2,000 new connections at once failed hundreds with
  `ErrFull` while its second connection was being dialled):
  `FullOnlyAtMax` also requires no dial in flight, so an `Open` beside a
  full connection waits on `p.changed` for the dials that hold the rest of
  the room. Mutant `full-with-dials` (the code before: `ErrFull` with a
  full connection beside dials in flight) caught by `FullOnlyAtMax` on
  `PoolClient.cfg` (an `Open` holds the full connection, a growth dial
  the rest of the room); witness `WitnessWaitBesideFull`. `WaitWakes`
  (every config with `Open`s): an `Open` that waits wakes, each dial
  ending up or failed (`DialFails`: a failed or cancelled dial) closing
  `p.changed`; per `Open`, where `OpensProgress` is met by another's
  session. `PoolClientWake.cfg` (`PoolClient.cfg` at Max 1 with one
  environment event, `WaitWakes` alone; `make spec-mutants`): mutant
  `no-wake-on-dial-fail` caught by `WaitWakes` (an `Open` waiting on
  another's dial that fails).
  `TestPoolOpenWaitsForADialBesideAFullConnection` (the dial up, and
  failed: the waiter dials one itself).

**`Liveness.tla`** (`Conn.keepAlive`) in discrete time: the last frame
received (`rxAt`), the last frame sent (`txAt`), the ping waiting for an
answer (`pingAt`), the one
timer, which fires at its deadline or up to `Late` ticks after (a starved
process: the Go timer and the goroutine that reads it), a peer that
answers a ping within `Rtt < Timeout` while alive and goes silent at any
time. `Liveness.cfg`: Interval 2, Timeout 4, Late 1, Rtt 3, Gap 1; under a
second. `LivenessStarve.cfg`: the same with a process that stops running
up to twice for as long as it may (Rtt 1); seconds ("Starvation" below).

- `NoFalseDead`: a peer that answers within Timeout is never taken for
  dead, however late the timer fires. The verdict is anchored at the
  ping (`now - pingAt >= Timeout`), not at the last frame: a ping that
  went out late still gets its full Timeout.
- `NeverEarly`: never sooner than Interval + Timeout after the last frame.
- `HeardEvery`: a running side buffers a frame at least every Interval +
  Late, though its peer's bytes keep arriving: a side that sent nothing
  for an interval pings (no ping then waits for an answer: the verdict
  stays anchored at `rxAt`, the bound and `NeverEarly` as before). The
  code before pinged only once nothing arrived for an interval: a side
  that only received (its peer sent 1.5 MB at once; it read at 1 KiB/s)
  sent nothing, and the peer, whose own ping waited behind those
  megabytes, heard nothing for Interval + Timeout and ended a live,
  moving connection (`ErrDeadPeer` at 15 s at `default`). This is what
  makes the model's `Rtt` hold for the peer: a live peer is heard from
  within Interval + Late whatever waits in this side's direction. Not
  once a look found nothing read since the ping: the peer is then silent
  (its path dead or jammed). Wire effect: one ping per Interval from a
  side that only receives.
- `DetectBound`: a silent peer is declared dead by Interval + Timeout +
  2 x Late after its last frame, and that bound is tight (TLC finds a
  behaviour that needs all of it). Only two fires add their lateness:
  the ping's (each earlier fire re-arms at `rxAt + Interval`, anchored at
  the frame, so their lateness does not add up) and the verdict's
  (anchored at the ping).
- Mutants: `recv-idle-only` (the code before: a ping only after nothing
  arrived for an interval, `HeardEvery` breaks), `rearm-timeout` (after
  the ping the timer looks again Timeout on, not Interval: the next ping
  goes late, `DetectBound` and `HeardEvery` break),
  `deadline-from-rx` (the verdict at `rxAt + Interval + Timeout` whatever
  the ping's time: `NoFalseDead` breaks once a fire is late),
  `reader-writes` (finding F7 of the spec review, the code before: the receive loop waits on a write, `NoFalseDead` breaks).
- Assumption: the receive loop never waits on the network, so a live
  peer's frames are read as they arrive. True since
  (review F7, "Review findings"): `Mux.serve` hands an OPEN's refusal to
  `Mux.refuse`, whose goroutine buffers and flushes it; the queue is
  bounded by `max_sessions` (a refused session keeps its credit, and
  counts, until its refusal is buffered; an OPEN past the max ends the
  connection, `ErrFull`). The slow frame (fixed): `rxAt`
  was set per frame header, so one frame slower to arrive than Interval +
  Timeout (64 KiB from a `Mux`, up to 1 MiB on the wire, on a slow path)
  read as a dead peer. Now every read of the connection that returns bytes
  sets it (`Conn.read`): the model's "a frame arrives" is any bytes
  arriving, so `Liveness.tla` is unchanged. Test:
  `TestSlowFrameIsNoDeadPeer` (failed before: both a read-ahead and a
  straight read declared the peer dead mid-frame).

**`TraceLive.tla`** checks keepAlive's recorded steps against
`Liveness.tla`: with `-tags linktrace` each connection also writes
`<trace>.ndjson.live`, one line at keepAlive's start (`Live`: Interval,
Timeout), one per timer fire (`Fire`: now, `rxAt`, `pingAt`, `looked`, as read) and
one when it ends the connection (`Dead`), times in microseconds since the
Conn's `t0`, floored (a deadline fires at or after it, so every
comparison keeps its outcome). Each side's steps must be `FireAt` steps
of the model: no fire before the model's deadline, the model's `pingAt`
at each, `Dead` exactly when the model ends the connection, and
`NeverEarly`. `make spec-traces` checks every `.live` file the traced
tests write (the dead-peer tests' take each `FireAt` branch);
`make spec-mutants` checks the fixtures in `spec/traces/`: `live-ok`
accepted, `live-dead-early` (dead before Timeout after the ping) and
`live-fire-early` (a fire before its deadline) rejected; and the session
trace `link-ok` (TestSessionCleanEnd's), `link-ok-refuse-after-down`
(C11), `link-ok-data-during-refusal` (C12), the ten `link-ok-*` of C13 and `link-ok-pong-burst`
(`TestStarvedProcessKeepsALivePeer`'s: pings read in a burst, keepAlive
answers both, the second pong in place of the first) accepted by Trace.tla, each
`link-*` beside it rejected: a bug put in per invariant of Link
(`link-credit-not-taken` CreditBounds, `link-charge-past-window`
BufferBound, `link-read-past-queue` QueueWithinHeld,
`link-grant-from-nothing` Conservation, `link-reused-id`
NoProtocolError, `link-fin-after-shut` FinBeforeShut,
`link-data-after-fin` GWrites, `link-data-after-refusal` DataOK (C12: data
buffered after the peer's refusal was read), `link-data-dropped-while-open`
RecvStep's credit (C12: data dropped on a session not refusing), `link-unknown-step` an unmodelled
event). The Pool has no recorder yet (left: `maintain`, `Open`'s pick and dial, `Drain`).

### What this means for the tests (finding P3)

The product promises detection within Interval + Timeout of the peer's
last frame, on a process that runs when its timers are due. The
dead-peer tests (`deadpeer_test.go`) measure from the last frame the
connection received (`rxAt`), check `NeverEarly` exactly, and allow
`DetectBound`'s lateness as measured during the run: a probe goroutine
sleeps in short steps beside the connection and records how late its own
timers fire; the bound is Interval + Timeout + 3 x that (the ping's fire,
the verdict's, and the wake of the goroutine that observes the end) +
a fixed allowance for the frames and wakeups of the path. On a starved
machine the probe is late too, so the test fails only when the mechanism
is wrong: a ping that never went out, a verdict anchored wrong, a timer
never re-armed. `TestDeadPeerBusy` failed in promote with
`dialer 15.517s, bound 15s` on a loaded Mac under `-race`: the
mechanism's own lateness, not a fault.

### Findings

- **P1. A Pool stays below Min while a connection the peer sent GOAWAY on
  carries sessions** (TLC, `MinHeld`; medium). `maintain` sleeps on
  `p.changed`, which closes when a connection is added or removed, not
  when one stops taking sessions; a connection going away no longer
  counts toward Min (nor against Max), so with a session that runs on
  (a tunnel open for days) the Pool keeps fewer than Min connections,
  and each `Open` dials in its own time. **Fixed**: the Pool closes
  `p.changed` when the peer's GOAWAY arrives on one of its connections
  and after `Drain` sent its GOAWAYs. Test:
  `TestPoolMinReplacesAConnectionGoingAway` (fails before: no second
  connection in 5 s).
- **P2. `Drain` dials past Max** (TLC, `MaxHolds`; low). It dialled
  max(Min, 1) replacements whatever the old connections were: when they
  were already going away (they count against nothing) or fewer than
  Min, the replacements and the dials in flight ended above Max for as
  long as they lived. **Fixed**: `Drain` replaces the connections that
  take sessions, at most one replacement each (`maintain` brings the
  Pool back to Min); it still sends GOAWAY on, and waits for, every old
  connection. Test: `TestPoolDrainStaysWithinMax` (fails before: 3 dials,
  2 connections at Max 1).
- **P3. The dead-peer tests failed on a starved machine** (test; see
  above). **Fixed** in the tests; `keepAlive` is unchanged (`Liveness.tla`
  holds for it).
- **H1. `Open` could wait forever after a dial it waited for had ended**
  (review r2 of `Pool.tla`, TLC `OpensOpen` with `wait-takes-late`; high).
  `pick` decided to wait under `p.mu`, let it go, and `waitChange` took
  `p.changed` later: a dial ending in between closed the channel before,
  so `Open` waited on the next one (with a background ctx, for ever). The
  model took the channel in `Pick`'s step, so it was stronger than the
  code. **Fixed**: `pick` returns the `p.changed` it read under `p.mu`
  and `Open` waits on that one. Test: `TestPoolOpenWaitsOnTheChangeItsPickSaw`.
- **H2. A failed dial woke no one** (review r2, TLC `MinHeld` and
  `OpensOpen` with `no-wake-on-dial-fail`; high). `dial` closed
  `p.changed` only when a connection came up. `maintain`, waiting because
  an `Open`'s (or a growth) dial counted toward Min, stayed below Min
  once that dial failed and its `Open` returned; an `Open` waiting for
  `maintain`'s dial never failed with the dial's error (Backoff nil) and
  waited for its ctx. The model hid it: a failed `Open` dial always picked
  again. **Fixed**: every dial's end closes `p.changed`. Tests:
  `TestPoolOpenFailsWithTheDialErrorWhileMaintainDials`,
  `TestPoolMinRedialsAfterAnOpensDialFails`.
- **M1. `Drain` broke before it made when the old connections were full**
  (review r2, `MakeBeforeBreak` with `drain-counts-takes`; medium). It
  counted replacements by `takes`, which excludes a connection at its most
  sessions, yet such one counts against Max and got its GOAWAY: a busy
  Pool got no replacement. **Fixed**: replacements are counted by what
  counts against Max. Test: `TestPoolDrainReplacesAFullConnectionFirst`.
- **M2. A `Drain` failing halfway left the Pool above Max** (review r2,
  `MaxHolds` on `PoolDrain.cfg` with `drain-fail-keeps`; medium). The
  replacements already dialled stayed beside the old connections.
  **Fixed**: they get GOAWAY. Test: `TestPoolDrainFailingHalfwayStaysWithinMax`.
- **M3. `Close` was not modelled** (review r2; medium): now `NoLeak` and
  `CloseEnds`; the code held (no change).
- **M4. `Open`'s error exits were not modelled** (review r2; medium): an
  `Open` now ends with its dial's error, `ErrFull` or `net.ErrClosed`.

## Starvation (2026-11-04)

**Finding S1** (medium, fixed). A process that does not run for longer
than its Timeout (5.1-7.3 s measured under two GOMAXPROCS=1 low-priority
test processes with build loops,; link's `falsedead` cell at
0.1 CPU with `fast`) took a live peer for dead. The pong it waited for was
in the socket; when the process ran again, `keepAlive`'s timer (long
overdue) ran before the receive loop and saw `rxAt` older than the ping.
quiclink's `watch` and quic-go's idle timeout judge silence the same way
(wall clock, before the queued packets are read).

**Invariant.** A peer is declared dead only after silence that this
process observed while it was able to run, and a running process still
declares a silent peer dead within the preset's bound: Interval + Timeout
after the later of its last read and the moment it ran again, plus the
lateness of the two fires that decide it (`DetectBound`). Time the process
did not run is not observed silence.

**Failure model.** The process may stop running between any two steps for
any time (`Sleep`), up to twice in the model; its timers fire late by that
much and the peer's bytes wait unread. A1 (Environment assumptions): once
`keepAlive` blocks on its timer, the runtime runs the receive loop on what
arrived before the process can stop again. A live peer's pong comes
within an Interval of the ping (`Rtt < Iv`, `LivenessStarve.cfg`); on a
process that keeps running any `Rtt < Timeout` holds as before
(`Liveness.cfg`).

**Design.** The verdict needs a look. A fire that finds nothing read since
the ping is a look (`looked`); the peer is dead only at a later fire that
again finds nothing read and is at least Timeout after the ping. A look
re-arms at `max(pingAt + Timeout, now + Interval/4)`: after a starvation
the first fire is always a look, the receive loop then reads what waited,
and the verdict comes a quarter interval later at the earliest. On a
running process the look is the fire at `pingAt + Interval` that the loop
already took, so detection is unchanged whenever `Interval/4 <=
Timeout - Interval - lateness` (every preset: Timeout >= 2 x Interval);
with Timeout = Interval the verdict comes Interval/4 later.

quiclink's `watch` (no model: it samples, it has no verdict state beyond
`seen`) applies the same rule as a discount: a tick that comes more than
1.25 periods after the one before (the process did not run) moves `seen`
on by that gap, so the silence it measures is time it was able to run, and
the tick after it judges with what quic-go read meanwhile. quiclink sets
quic-go's own idle timeout to a backstop (4 x (Interval + Timeout)) so the
watch is the one judge; against a peer that advertises a smaller idle
timeout quic-go uses that (QUIC takes the smaller of the two).

Checked: `Liveness.cfg` and `LivenessStarve.cfg` (`-coverage 1`: every
action taken; `Sleep`/`Wake` only in the second); mutants
`verdict-unlooked` (the code before: `NoFalseDead`, 12 states, the
measured shape: a pong waiting, the process back, the timer first) and
`look-no-gap` (the look re-armed at `pingAt + Timeout`, already past)
caught on `LivenessStarve.cfg`, both hold on `Liveness.cfg` (no false
dead without starvation); `never-dead` caught by `DetectBound`; witness
`WitnessStarved` (a live peer's fire due with its ping unread for Timeout:
reachable only with `Sleep`). Trace fixtures: `live-dead-starved` (dead at
a late first fire) rejected, `live-ok-starved` (the look, then the read)
accepted. Test: `TestStarvedProcessKeepsALivePeer` (failed before).

**The 15 s detection with busy sessions** (`part`, `netchange`): link's
bound is Interval + Timeout from the last frame read (15 s at `default`,
4.5 s at `fast`), and a busy connection's last frame is the moment the
path broke, so it is reached in full. Idle connections measured 13 s
(their last frame is a ping or pong before the break). The worst case is
15 s, link's documented bound; this lane does not change it.

**Superseded** by "quiclink's watch" below (QW3): the hypothesis that
follows is refuted. The two RCFOLLOW failures with at most 1.7 s of stall (A's 10 s
watch fired, B silent for 10 s while its process ran) are not explained by
the starvation: no fire in them was late past a period. A cause in the
same code, not proven: QUIC's idle timeout was the smaller preset's
Timeout (3 s, negotiated down from A's 10 s), it judges by the clock
alone, and an idle timeout closes silently (RFC 9000 section 10.1: no
CONNECTION_CLOSE), so B's connection could end on a short stall plus a
lost or late packet and A would hear nothing until its own watch. With the
idle timeout now a backstop (4 x (Interval + Timeout), the watch closing
first with CONNECTION_CLOSE) that path is gone if that was the cause; a
qlog of both ends would settle it.

## quiclink's watch (QuicWatch.tla, 2026-11-04)

`conn.watch` and quic-go beneath it, in quarter ticks (G = Timeout/4 = 4,
Interval 8, Timeout 16: the shape of every preset, Timeout = 2 x
Interval). quic-go processes packets (`Recv`: `lastPacketReceivedTime`,
`PacketsReceived`), sends its keep-alive PING K after the last one
(`KeepAlive`; K = max(Interval, 1.5 PTO), quic-go's `nextKeepAliveTime`),
and closes silently once nothing came for B (`IdleClose`, by the clock,
possibly before it processes what waits in the socket: its run loop's
timer case). The watch ticks (`WatchAt`, `watchState.tick`): a new packet
moves `seen`; a tick more than 1.25 G after the one before moves `seen` on
by the gap; otherwise no packet for Quiet = K + Timeout/2, and none for
Timeout/2 since quic-go's idle timer started (`IdleStart`: the keep-alive's
send, else the last packet; `ConnectionStats.IdleTimeoutStart` of nfltr's
quic-go, finding QW2), is the verdict; its second look, D = Timeout/16
later (`Look`, `watchState.look`, after quic-go's run loop had its turn),
closes (CONNECTION_CLOSE, `CodeDeadPeer`) unless a packet came since
(finding QW4).
The peer answers the keep-alive within Rtt (`Rtt + Late < Timeout/2`); the
process may stop (`Sleep`, `Wake`), and between two stops runs a moment,
long enough for its run loop's due work (`Tick`'s guard: the packet
waiting, the keep-alive due).

| property | statement |
|---|---|
| `NoFalseDead` | a live peer is never closed, by the watch or the backstop, for any keep-alive period K and any stop of MinSleep..MaxSleep |
| `DetectBound` | a running process closes a silent connection within Quiet + Timeout/2 + D + 2 Late of the later of its last packet and its last start (Interval + 17/16 Timeout + 2 Late when K = Interval; `WitnessTight`: reached) |
| `LoadBound` | a starved process (every tick late, `QuicWatchLoad.cfg`) closes a dead peer's connection within LoadTicks x (G + MaxSleep + Late) + D + MaxSleep + Late of its last packet |
| `WatchFirst` | on a running process the watch closes before the idle timeout: the peer is told (CONNECTION_CLOSE), it does not wait out its own bound |
| ASSUMEs | B > K + Timeout + D + 3 Late (the backstop past the watch's bound); MaxSleep + K + Rtt + Late < B: a stop longer than B - (K + Rtt + Late) lets the backstop close a live peer silently, the ceiling (with B = 4 x (Interval + Timeout): about 18 s at `fast`, 60 s at `default`) |

Configurations (`make spec`, seconds): `QuicWatch.cfg` (K = Interval, a
running process), `QuicWatchPTO.cfg` (K = 12 > Interval: a path whose
probe timeout stretches the keep-alive), `QuicWatchStarve.cfg` (one stop
of 6..12, B = 30: smaller than the code's but within the ASSUMEs, so that
the backstop's close is reached; every action taken there, `-coverage
1`; the first two take no `Sleep`, `Wake`, discounted gap or `IdleClose`),
`QuicWatchStops.cfg` (two stops of 0..5, each unseen in the tick gaps, Rtt
6, the code's backstop; `make spec` only, about 12 s: its mutants are CI's;
no `IdleClose`), `QuicWatchLoad.cfg` (DIRECTBACK, 2026-12-12: a starved
process, up to 8 stops of 2..3, each tick late past 1.25 G; the peer dies
by G, the state constraint `DiesEarly`; `LoadBound`: the watch closes
within LoadTicks = ceil(Quiet/G) + 2 ticks of the last packet, each at most
G + MaxSleep + Late apart, plus its second look; at `fast` with ticks up to
500 ms late about 8.2 s, before the 18 s backstop), `QuicWatchAcks.cfg` (the
verdict on the peer's ACKs, below).

What the peer acknowledges (2026-12-26): a direct path stopped carrying the
large packets of one side in the middle of a transfer. The peer's keep-alives
arrived all along, so no side was silent, and the transfer stood still for
good. The watch now takes a second verdict by the same rule and the same
code, `watchState.tickAcks`: something waited for its ACK all of Quiet and
none came (`TCP_USER_TIMEOUT`, RFC 5482). In the model `Acks` turns the module
into that verdict: `ka` is the first packet still waiting (quic-go's
`UnackedSince`; -1: none, and a tick then starts anew), sent at any time,
`Arrive` an ACK of it, `alive` that the path carries this side's packets.
`NoFalseDead`: a path that carries them is never left, however the process
stops; `DetectBound`: counted from the packet that waits; `Waited`: a verdict
has a packet that waited Quiet. Mutants on `QuicWatchAcks.cfg`: `never-close`
(the code before: `DetectBound`) and `judges-nothing-sent` (a tick with
nothing waiting judged: `NoFalseDead`); witness `WitnessSentLate` (the verdict
on a packet first sent after a silence past Quiet). Code mutants
`qwatch-acks-unjudged`, `qwatch-acks-nothing-sent`; test
`TestPathThatCarriesOnlySmallPackets`.

DIRECTBACK (UNDERLOAD's finding, nfltr's direct path under load: a 6 s
blackout never read as one, the transfer stalled 35 s): a late tick moved
`seen` on by its whole gap and took no verdict, so a process whose every
other tick came 1.25 G late saw a dead peer only at the backstop (18 s at
`fast`), past a 6 s blackout: the connection lived, QUIC's backed-off
probes stalled it. A late tick now discounts the gap less the tick's own
G and judges: a stop's silence is still not the peer's (`NoFalseDead` on
every configuration), and late ticks add up to a verdict. The ASSUME
`Late <= G/4` stays: what is later is a stop. Sim:
`peerlink/quiclink/sim_blackout_test.go` (`TestSimBlackout`,
`FuzzSimBlackout`: two Nodes in a synctest bubble, a seeded blackout and
tick lateness; seed 12 fails the code before).

Mutants (`make spec-mutants`): `quiet-ignores-pto` (Quiet = Interval +
Timeout/2 without the idle start, the code before QW1: `NoFalseDead` on
`QuicWatchPTO.cfg`, 22 states; the idle start alone implies K while quic-go
sends its keep-alive, Quiet's K bounds a side that sends none), `count-gap` (no discount, the code before S1: `NoFalseDead` on
`QuicWatchStarve.cfg`), `backstop-low` (the idle timeout at Timeout, the
code before LIVESTARVE: `WatchFirst`), `never-close` (`DetectBound`),
`ignores-idle-start` (the code before QW2: `NoFalseDead` on
`QuicWatchStops.cfg`), `one-look` (the code before QW4: the verdict closes
at once) and `look-at-once` (D = 0: a second look with no time for quic-go's
run loop), both `NoFalseDead` there; `whole-gap` (the code before
DIRECTBACK: `LoadBound` on `QuicWatchLoad.cfg`; code mutant
`qwatch-whole-gap`).
Witnesses: `WitnessWatch`,
`WitnessTight` (both configurations), `WitnessStarvedLive` (a live peer's
tick due with nothing processed for Quiet: only with `Sleep`),
`WitnessIdle` (the backstop's close), `WitnessLateKeepAlive` (a live
peer's tick with Quiet passed, no gap seen, the keep-alive sent late: the
verdict the idle start withholds, `QuicWatchStops.cfg`),
`WitnessSecondLook` (a verdict the second look took back, there),
`WitnessLoadClose` (the watch closes after 3 stops, `QuicWatchLoad.cfg`).

**Action map.**

| action | code |
|---|---|
| `Tick`, `Arrive`, `Die`, `Sleep`, `Wake` | the environment (time, the peer, the path, the scheduler) |
| `Recv` | quic-go's `handlePackets` (`lastPacketReceivedTime`, `connStats.PacketsReceived`) |
| `KeepAlive` | quic-go's run loop, `nextKeepAliveTime` (`keepAlivePingSent`) |
| `IdleClose` | quic-go's run loop, `nextIdleTimeoutTime` (`ErrIdleTimeout`, no CONNECTION_CLOSE) |
| `WatchAt` | `conn.watch`'s tick: `watchState.tick` (its verdict: the first look) |
| `Look` | `conn.watch`, g/4 after a verdict: `watchState.look` (dead: `CloseWithError(CodeDeadPeer)`) |

| field (model variable) | written by | action |
|---|---|---|
| `watchState.last` (`fresh`) | `watchState.tick` | `WatchAt` |
| `watchState.seen` (`seen`) | `conn.watch` (start), `watchState.tick`, `watchState.look` | `Init`, `WatchAt`, `Look` |
| the verdict's first look (`look`) | `conn.watch` (the g/4 wait after a verdict) | `WatchAt`, `Look` |
| `watchState.prev` (`prev`) | `conn.watch` (start), `watchState.tick` | `Init`, `WatchAt` |
| the ticker (`due`) | `time.NewTicker(Timeout/4)` | `WatchAt` (the first multiple of G after the tick: a Go Ticker drops what it could not deliver) |
| `Quiet` | `keepAliveAfter` + Timeout/2, per tick from `ConnectionStats` | (a constant per configuration) |
| `IdleStart` (`ka`, `rx`) | quic-go's `setIdleStart` (`idleTimeoutStartTime`), read per tick as `ConnectionStats.IdleTimeoutStart` | `Recv`, `KeepAlive` |
| `MaxIdleTimeout` (`B`) | `New` (`idleBackstop`) | `IdleClose` |

No trace recorder: the watch's state is three fields, and the
model-based test below replays its every step. `TestWatchFollowsTheModel`
(peerlink/quiclink/watch_mbt_test.go) replays every `WatchAt` of the TLC
walks in `testdata/mbt/qwatch-<cfg>-*.ndjson` (`scripts/spec.sh
behaviours`, 16 walks per configuration) on `watchState.tick` and compares
`seen`, `prev` and the verdict, with the model's idle start (`idle`), and
every `Look` on `watchState.look`; it counts the verdicts the idle start
withholds and the second looks, and fails when there are none. Random walks
never reach a verdict the second look takes back (none in 200000
`QuicWatchStops.cfg` walks: the live peer's own packets keep coming);
`TestWatchSecondLookTakesBack` replays TLC's walk to `WitnessSecondLook`.

**Finding QW1** (medium, fixed). The watch allowed Interval + Timeout/2 of
silence, taking quic-go's keep-alive to come every Interval; quic-go sends
it no sooner than 1.5 PTO after the last packet (PTO = srtt + 4 x rttvar
+ max_ack_delay). On a path with a round trip of 0.8 s (under `fast`'s
Timeout/2) the first sample's rttvar (half the RTT) makes PTO about 2 s,
the keep-alive 3 s, and the watch closed a live idle peer 3 s in
(`TestSlowPathKeepsALiveIdlePeer`, failed before; mutant
`quiet-ignores-pto`). Fix: Quiet = `keepAliveAfter` + Timeout/2, the
keep-alive period computed per tick from `ConnectionStats` as quic-go
does; the dead-peer bound on such a path is 1.5 PTO + Timeout, not
Interval + Timeout (`DeadAfter`'s doc). The same holds under load: RTT
samples taken while a process is starved inflate rttvar.

**Finding QW2** (low, fixed). A stop shorter than 1.25 ticks
does not show in the tick gaps, yet it delays quic-go's keep-alive and
counted as silence: two such stops (TLC: 5 and 2 quarter ticks, the
keep-alive due in the first) ended a live peer on a running process. The
margin was Timeout/2 - Rtt - Late; with `fast` on loopback 1.5 s of short
stops in one Quiet window. Fix: nfltr's quic-go exposes its idle timer
start (`ConnectionStats.IdleTimeoutStart`, the later of the last packet
received and the first ack-eliciting packet sent after it,
`TestConnectionStatsIdleTimeoutStart` there), and the watch's verdict also
needs Timeout/2 since it: a keep-alive a stop delayed moves the verdict
with it. The detection bound stays (`DetectBound`: the keep-alive goes out
K after the last packet on a running process). Mutant
`ignores-idle-start` on `QuicWatchStops.cfg`; `TestWatchFollowsTheModel`
failed before (a tick 7 after a keep-alive sent one late: the code closed,
the model did not).

**Finding QW4** (low, fixed). The other half of a short stop: one that
starts after the peer's answer reached the socket and ends at the verdict
tick, which runs before quic-go reads the answer (the run loop and the
watch's ticker wake together). The idle start cannot see it (the
keep-alive went out on time). TLC: unreachable while Rtt + Late + 1.25 G
<= Timeout/2 (`QuicWatchStops.cfg`, Rtt 2), reached at Rtt 3 (mutant
`Rtt = 3`, one stop of 5). With `fast` (Timeout 3 s): a round trip over
about 0.4 s plus such a stop. Fix: the verdict is looked at again
Timeout/16 later (`Look`; the process ran since, so quic-go processed what
waited: `Tick`'s guard, and a process that woke runs a moment before it
stops again), and a packet since takes it back. `QuicWatchStops.cfg` now
holds at Rtt 6 (the ASSUME's largest); mutants `one-look` and
`look-at-once`; the dead-peer bound grows by Timeout/16 + Late. A later
look (another stop between the two) adds nothing in the model: a
"late-look-decides" variant that closes then is not caught, so the code
has no such branch.

**Finding QW3** (the open item of "Starvation", refuted). That B's 3 s
idle timeout closed B silently while A (`default`, 10 s) heard nothing
until its own watch cannot be: QUIC's idle timeout is the smaller of the
two endpoints' (RFC 9000 section 10.1), so A's was 3 s too and A ends by
its own idle timer (`TestIdleTimeoutIsBothSides`: 5.2-5.8 s, "no recent
network activity"), never by a 10 s watch. Consistent with the two
failures instead: QW1 under load. A's watch at 10 s fires only when A's
idle timer (max(3 s, 3 PTO)) has not, so A's PTO was over 3.3 s there; B's
keep-alive was then 1.5 PTO, over 5 s, past B's `fast` watch (3 s), which
closed a live A; its one CONNECTION_CLOSE, sent as both sides came back
from the stall, lost (A's socket full of the bulk transfer). Not
reproduced (a qlog of both ends would settle it); the QW1 fix removes
that path.


## Direct paths (DirectPath.tla, 2026-11-11)

A design, checked before any code (AGENTS.md "Engineering Quality Bar"). An end-to-end encrypted
session (organisation-mode tcp first) starts relayed and may move to a
direct QUIC path between the two machines (hole punched under quiclink),
and back, with the relayed path as the fallback that always works. The
layer that moves it sits between the session's byte stream (the end-to-end
TLS records, opaque to it) and the paths: package `pathswitch`, whose trace recorder `make spec-traces` checks against this
model (`TraceDirectPath.tla`, below).

One direction of one session: S hands bytes `0..Total-1` to the path
layer, R delivers them. The other direction is the same model with the
decider's side swapped, so `decider` is chosen at Init: the client (the
side that dials) is the only side that opens path streams, S on the
client-to-agent direction, R on the other.

| variable | meaning |
|---|---|
| `st[e]` | epoch `e`'s stream: its path (`relay`, `direct`), its holder (`peer`, or `rogue`: whoever the relay pointed at), `dead` |
| `d[e]`, `k[e]` | frames on stream `e`, S to R (`open`, `data`, `end`, `abort(n)`) and R to S (`resume(n)`, `ack(n)`, `abort`) |
| `sEp`, `sWait`, `hi`, `nxt`, `acked` | S's stream; S opened it and waits for R's RESUME; bytes the application handed it; the next it sends; every byte below `acked` freed |
| `rEp`, `rcvd`, `rEnds`, `rAck`, `out` | R's stream (the only one it reads); bytes delivered; ENDs taken; the count last told S; the bytes delivered |
| `ab`, `sGone`, `rGone` | who reset the session (`none`, `S`, `R`); each end knows the reset |
| `lost`, `sAbOn`, `rAbAt` | the end that lost the session (`Lose`: its process restarted); the stream S last sent its ABORT on; the count of the ABORT R took |
| `relayUp`, `dir` | the relayed path is up; the direct path (`none`, `probing`, `up`, `down`) and its holder |

The protocol: each attach opens a fresh stream (an epoch) on one path. R
opens one with `RESUME(rcvd)` (decider R), or answers S's `OPEN` with it
(decider S); from then on R reads only that stream. S sends from `n` of
the RESUME it took and frees a byte only when R's `ACK` or `RESUME` covers
it, so it keeps at most `W` bytes R may lack. A stream's data carries no
offsets: whatever arrives next is byte `rcvd`. A path dies by losing every
frame in flight on it; the decider then falls back to a path that works
(`Fallback`); a move on a live stream (`Move`, the policy) is bounded. The
relay may withhold candidates (no `Offer`) or offer one whose holder is
not the peer (a forged QAD address or candidate); `Verify` (the peer's
organisation certificate and the session's exporter token, relay
`spec/proverif/e2ee_tcp.pv` queries 21-24) takes only the peer's.

| invariant | what |
|---|---|
| `InOrder` | R delivers bytes 0, 1, 2, ... once each, in order: none lost, duplicated or reordered, at a switch or ever |
| `NoLoss` | `acked <= rcvd`: S never frees a byte R lacks |
| `BufferBound` | `hi - acked <= W`: at most W bytes kept per direction of a session |
| `OnlyPeer` | no stream to whoever the relay pointed at |
| `EndAfterData` | R ends the direction only after its last byte: an END never overtakes data |
| `EndOnce` | R takes the END once, however often it was sent |
| `AllDelivered` (liveness) | every byte and the END arrive and S frees them all, or the reset reached both ends (paths die at most `MaxDie` times; TLC with `-deadlock`, so a stuck state violates it) |
| `ResetReaches` (liveness) | a reset, across any switch, reaches both ends |
| `ResetCounted` | R takes S's ABORT only holding exactly its count (the END too if taken), and the count of S's own reset is every byte its application wrote before it: none lost, none past it |

A direction's end and a session's reset (gap G1): after
its `Total` bytes S sends `END`, which takes position `Total`: retained,
resent from a RESUME and acknowledged like a byte (R's counts include it
once taken). Either end may reset the session (`AbortBy`, `MaxAbort` 1)
at any time before the direction ended cleanly. The reset is counted, as
link's (WIRE.md section 5, QUIC's RESET_STREAM_AT; 2026-12-22: the
direct path's reset dropped the bytes not yet sent, so the same reset
meant different things relayed and direct): the aborter writes no more,
sends every byte written before it (`SDrain`; resent from a RESUME like
any, across any switch), then `ABORT(hi)` (`SSendAbort`), and R takes
an ABORT only holding exactly its count (`ResetCounted`; pathswitch:
any other count is a protocol error). The end semantics are relayed
sessions': every byte accepted before a non-abort close reaches the peer before the peer sees the end; a reset comes only from a flagged abort or a failure; both ends terminate. It keeps answering every stream
the session opens (R: `RESUME` then `ABORT`, `RAnswer`; S: the rest of
its bytes and its ABORT) (the decider aborting opens one when its stream
ended, `Lingers`) until the peer took it, so an ABORT sent on a stream
the peer left, or lost with a path, is sent again on the next. The end
that is not the decider may lose the session (`Lose`: its process
restarted; its streams end): its acceptor refuses every stream the
session opens with an ABORT counting what the peer holds (`SRefuse`,
pathswitch `Refuse`), the rest lost with it.

The session's close (after relay's leakcheck found an
agent's `Close` waiting out the 30 s detach bound after a relayed
fallback: the client had left once its last ACK, of the agent's END, was
written, and a stream dropped on the client's `Done` lost it, while only
the client can open another stream). An end whose view of the direction
is complete (S: the END acknowledged, `SDone`; R: the END taken and its
last ACK sent, `RDone`) ends its stream with FIN after its last frame
(`SFin`, `RFin`) and leaves (`sLeft`, `rLeft`: `Close` returned and
`Done`). The end that is not the decider (the agent) leaves at its FIN:
whatever it still lacked would have to come on a stream only the decider
opens. The decider waits for that FIN (`STakeFin`, `RTakeFin`), which says
the peer has everything, and only then sends its own and leaves: it ends
last. Until it took the FIN a stream that ends makes it open another
(`Fallback` stays enabled), and an end that left answers that stream's
OPEN with its count and FIN (`RLeftAnswer`, `SLeftAnswer`: a refusal would
reset a session both ends had ended cleanly). A move (the decider's
policy, `Move`) may open that stream too: the decider cannot know the peer
left until it takes its FIN (2026-12-14: the model allowed `Move` only
with both ends present, and rejected `pathswitch` `TestSimPaths` seed
20633011, the share path's direct path verified during its close; guard
`TestMoveAfterPeerLeftEndsClean`, code mutant `left-no-answer`, fixture
`path-ok-move-after-left`). Each end's other direction
is taken as already complete, the worst case: an end may leave as soon as
this direction lets it. Invariant `LeaveLast` (the decider leaves only
once the direction is clean); liveness `CloseEnds` (both ends leave, with
no reset, across any switch and death: no end waits out a bound while
both live); `AllDelivered` and `ResetReaches` count an end that left as
done. A reset needs both ends present (`AbortBy` only before either left).

`DirectPath.cfg` (3 bytes, window 2, each path dies once, one candidate,
two moves, either decider, no reset): 438,679 distinct states, depth 48
(333,496 and 47 before the close), 3 min with the liveness
properties, invariants only in `make spec-invariants`. `DirectPathReset.cfg`
(2 bytes, window 2, each path dies once, one candidate, one move, a
reset): 372,626 distinct states, depth 39, 1.7 min with the liveness
properties (`make spec`). `DirectPathWide.cfg` (`DirectPath.cfg` with two
candidates, the rogue's then the peer's): 2,896,776 distinct states,
depth 50, 2 min, invariants, in `make spec` only. `-coverage 1` takes every
action on `DirectPathReset.cfg` and `DirectPath.cfg` (but `AbortBy`,
`Lose`, `STakeAbort`, `SSendAbort`, `SRefuse` there: no reset); the three that only a
mutant enables (`SendStale`, `RecvStale`, `SendEndEarly`) take none.

The agent's proof (2026-11-13: sessions opened after their pair was direct reset at the
agent's 10 s TLS bound): the token is made with the key of the session's
TLS, which the agent has only once its handshake ended, so its caller
takes an OPEN only once R holds the client's first `Proof` bytes (decider
S: `Proved` guards `TakeOpen`). A move leaves the bytes S has not sent
yet to the new stream (S sends nothing on it before the RESUME), so a
move right after the client's handshake, its last flight still in the
send buffer, waited for an OPEN the agent could not take: the session
stalled. The client therefore moves only once S's bytes below `Proof`
are acknowledged (`Move`'s guard; `pathswitch` `Conn.WaitAcked`, which
relay `client/agent` `DirectSession.loop` calls before its first move).
A path death or a reset before R holds the proof is the handshake's
failure (a TLS error, the agent's bound), not this layer's: `Die` and
`AbortBy` need `Proved`. `DirectPathProof.cfg` (2 bytes, `Proof` 1, one
candidate, one move, each path dies once): 33,535 distinct states, 14 s
with the liveness properties; `WitnessDirect` holds there too (a move
does happen). The other configurations and the trace check have `Proof`
0 (the path layer alone has no gate).

Mutants (`make spec-mutants`), each caught:

| mutant | the bug | caught by |
|---|---|---|
| `free-on-send` | S frees a byte once sent (the path's transport ack), not when R has it: lost at a switch | `NoLoss` |
| `send-before-resume` | S sends on a stream it opened before R's RESUME, from its own place | `InOrder` |
| `write-stale` | S still sends on a stream it left (a stale path kept) | `InOrder` |
| `resume-from-acked` | S resends from what it freed, not from R's RESUME: duplicates | `InOrder` |
| `read-stale` | R still reads a stream it left | `InOrder` |
| `no-bind` | the direct handshake takes whoever answers at the address: the relay redirects | `OnlyPeer` |
| `keep-dead-path` | a dead direct path is kept, no fallback | `AllDelivered`, `CloseEnds` |
| `end-early` | S sends END once the application closed, before its last bytes went | `EndAfterData` |
| `ack-on-receipt` (`DirectPathClose.cfg`) | R counts the END once taken, before its application read it: S's Close clean while R's program may still fail (pathswitch before) | `EndTruth` |
| `close-took-end` (`DirectPathClose.cfg`) | a Close counts the END whatever it dropped (the prototype) | `EndTruth` |
| `ack-end-unsent` (`DirectPathClose.cfg`) | R's ACK counts an END it took on a stream it left, before S sent it again on the new one (its RESUME had no END): S's take is a protocol error, the session reset (pathswitch at: "ACK(2797), sent 2796") | `AckSent` |
| `leave-at-complete` | the decider (the client) leaves at its own FIN, not after the peer's: its last ACK lost with a path, the agent waits for a stream nobody opens (the code before) | `LeaveLast`; `CloseEnds` without it |
| `move-before-proof` | the client moves before the agent acknowledged its handshake's bytes: they wait on the new stream, which the agent takes only after them (relay `client/agent` before) | `AllDelivered`, `CloseEnds` (`DirectPathProof.cfg`) |
| `total-bound` | S's Close gives up a fixed time after it began, whatever the progress: a live, slowly acknowledged tail is reset (pathswitch `Conn.Close` before: `waitHeard(Detach)` with no stall bound, every frame heard extending the silence; now `Detach` with no acknowledgement advancing, as `WaitAcked`) | `CloseKeepsLive` |
| `handover-total-bound` | the end waiting for the decider's next stream (its own died) gives up a fixed time after, whatever the progress: a live, slow handover is reset (pathswitch's detach bound before `Conn.Progress`: the share's direct-to-relay move at 20 % relay loss, the OPEN behind the relay's backlog past 30 s) | `CloseKeepsLive` |
| `abort-not-resent` (`DirectPathReset.cfg`) | the ABORT goes once, on the aborter's stream: lost with a path or on a stream the peer left | `ResetReaches` |
| `reset-drops-prefix` (`DirectPathReset.cfg`) | the aborter stops its data at once and sends `ABORT(hi)`: the bytes not yet sent, or lost in flight with a path, never arrive (pathswitch before) | `ResetCounted` |
| `close-no-wake` (`DirectPathClose.cfg`) | a Close leaves a Read waiting in it (relay `client/agent` `psConn.Close` before: until the peer's end, or 30 s) | `CloseWakes` |
| `close-waits-gone-peer` (`DirectPathClose.cfg`) | a closed end whose peer vanished waits for it (pathswitch `Close` and `WaitAcked` before: until the detach bound, 30 s) | `CloseBounded` |
| `reset-drops-taken` (`DirectPathClose.cfg`) | a reset drops the bytes R took but its application had not read (pathswitch `Read` before; relay PIPEMATRIX defect 1: the listener's stop after its clean Close cut the dialler's tail) | `TakenRead` |
| `exit-at-fin` (`DirectPathClose.cfg`) | the program of the end that left first exits once its last ACK and FIN are written, not once the decider's FIN came: its connection closes, a lost ACK is never sent again, and the decider's Close fails though its peer held every byte (relay `client/agent` `directServer.stop` before: its connections closed 1 s later, pipe `TestPipeLastAckLost`) | `CloseEnds` |

Witnesses (each violated): `WitnessDirect` (all delivered, the last on
the direct path), `WitnessFallback` (direct, then back on the relay, all
delivered), `WitnessResent` (a byte sent on two streams, delivered once),
`WitnessRogue` (another holder offered and refused), `WitnessFull` (the
window full), `WitnessWithheld` (no candidate, a relay death, all
delivered relayed), `WitnessEndResent` (the END sent on two streams,
taken once), `WitnessLeftAnswer` (both ends left, the decider after an
end that had left answered its new stream); on `DirectPathReset.cfg`: `WitnessResetAcross` (the ABORT
sent again on a newer stream, known to both), `WitnessResetDirect` (the
reset reached both ends on the direct path), `WitnessResetPrefix` (R
took S's reset after every byte, on a stream after the first),
`WitnessResetRacedSwitch` (the same, the ABORT sent on two streams); on `DirectPathClose.cfg`:
`WitnessCloseWake` (R's application closed while a Read waited),
`WitnessLingerOut` (a closed end's peer vanished, the close bound ended
it), `WitnessResetRead` (R took the reset and its application read every
byte), `WitnessExit` (the end that left first exited, both ends clean).

The applications and the close bound (2026-11-20,
after nfltr: `nfltr cat pipe` on an organisation session
exited 30 s after SIGINT; and a relay defect: on lossy
direct sessions the dialler exited 6 with a partial stream, the listener
0). With `AppSteps`, R's application reads what R took (`AppRead`: `got`),
waits in a Read when there is nothing (`ReadBlock`, `ReadEnd`) and may
close its end at any time (`RClose`). Invariant `CloseWakes`: a closed end
has no Read waiting (pathswitch `Close` and `CloseRead` wake it with
`net.ErrClosed`; R then takes and drops the peer's bytes, acknowledging
them, so the peer's direction still ends cleanly). Liveness `TakenRead`:
R's application reads every byte R took, after a reset too (S freed them
on R's ACK: S's Close returned, its application holds them delivered).
With `MaxVanish` 1 an end's process may vanish (`Vanish`): it takes no
step from then on. `LingerOut` is the close bound (`Config.Linger`:
nothing heard from the peer for that long): an end whose application
closed (S: its last byte written; R: `RClose`) and whose peer vanished
resets and is done. Liveness `CloseBounded`: such an end is done; never
the detach bound (30 s). The bound is untimed here: it fires only once the
peer vanished, the environment's assumption that a live peer answers
within it, so a close with both ends present still delivers everything
(`AllDelivered`, `CloseEnds`: a vanish counts as their end). A reset
after this direction is Clean (for the other direction) is outside the
one-direction model (`AbortBy` needs `~Clean`); the code follows the rule
where an end can know it: `Abort` of a session clean at its end (both
directions ended and acknowledged) is the clean end, never an ABORT
(`TestAbortAfterCleanKeepsTheTail`, traced); a session reset with one
direction clean keeps that direction readable to its END
(`TestResetKeepsACleanDirection`, not traced: the trace of the clean
direction would show the reset the model excludes).
`DirectPathClose.cfg` (2 bytes, window 2, the relay dies once, no direct
path, a reset or a lost session, a vanish, the exit of the end that left
first): 202,083 distinct states, depth 29 (124,504 before the lost session), about 1 min
with the liveness properties; `-coverage 1` takes every action but the
direct path's, the rebind's and the mutant-only ones.

Trace validation (`TraceDirectPath.tla`): with
`-tags linktrace` a session's two `pathswitch.Conn`s write one line per
model step to one file (`pathswitch/trace_on.go`; a step on k bytes is k
lines, the model's frames being bytes), the test's in-memory paths the
network's (`Offer`, `Verify`, `Die`, `Revive`: a kill holds both ends'
locks, so a frame read before it but taken after is dropped as the
model's `Kill` drops it). `make spec-traces` checks each file twice, once
per direction (`Dir` `c2a`: the client is S; `a2c`: R), with `Total`, `W`
and the bounds counted from the file (TLC would evaluate them per state).
The physical OPEN carries both directions' steps: S's OPEN of `c2a` and
R's RESUME of `a2c`; the server's `Attach` is R's `TakeOpen` of `c2a` and
S's `Resume` (or, lingering, `SAnswerAbort`) of `a2c`; a server that
left answers with `Attach` x `left`, `RLeftAnswer` of `c2a` and
`SLeftAnswer` of `a2c`. An end's `Fin` is `SFin` of the direction it
sends and `RFin` of the other; the client's `TakeFin` is `STakeFin` of
`c2a` and `RTakeFin` of `a2c` (the close tests
`TestCloseAfterReattachEndsBeforeTheBound`,
`TestCloseAfterReattachPathDiesBeforeTheFIN`,
`TestCloseLeftAnswersAReattach` are traced too: an
application's `Read` per byte is `AppRead` of the direction it reads, the
first `Close` or `CloseRead` its `RClose`, `TestAbortAfterCleanKeepsTheTail`
and `TestCloseReadDropsAndAcknowledges` traced: it is
`TestCloseReadDropsAndResets`, and `TestEndAckedOnlyOnceRead` is traced,
`ReadEOF` its `AppEOF`: `TestEndReadAfterMove` is
traced). Not in the model:
the ABORT a peer sends back on taking one (it ends the aborter's linger
early). A server that lost the session (the harness's `lose`, logged
`Lost`: its end's reset, `AbortBy`, whose ABORT dies with its stream)
answers the client's OPEN through `Refuse`, logged as the server's
`Attach` (`TestRefusedOpenResetsTheClient`); `Refuse` sends its ABORT
with the stream's FIN, not a reset that loses it (the code before: the
client opened stream after stream, `TestRefusedOpenEndsAtTheFirstStream`).
Fixtures `spec/traces/path-*` (`make spec-mutants`): four recorded runs
accepted (`path-ok-read-after-reset`: R reads its taken bytes after the
reset; `path-ok-lost`), a client that resumes on a stream the lost
server refused (`path-lost-resumes`), an
END taken twice, data sent before the RESUME, a reset after the direction
was clean (`path-abort-after-clean`: PIPEMATRIX defect 1, the code before), a Read after the end closed (`path-read-after-close`)
and the END acknowledged with no read of it (`path-end-acked-unread`:
`TestEndAckedOnlyOnceRead/read_to_EOF` without its `ReadEOF`, the code
before), and an ACK of an END taken on the stream left,
before the sender sent it again (`path-end-ack-unsent`:
`TestEndReadAfterMove/server_reads_to_EOF` with the code before, its ACK(2) after the RESUME(1)) rejected. `path-ok-move-after-left` is `TestMoveAfterPeerLeftEndsClean`: a move
after the peer left, answered by it (rejected by the model before).
`path-ok-end-resent` is
`TestEndOnceResentAcrossSwitch` recorded again: the one
recorded before acknowledged the END at receipt.

The agent's address changes. The
agent is the QUIC server of the direct connection, and QUIC migrates only
its client, so the path to the old address dies (`Rebind`: the agent's
`addr` goes up, and a connection or punch toward the old one dies with
every frame on it). The client then punches once at once on a fresh
exchange (`RePunch`), whose candidate is the agent's address now (`dir.a`).
A verified connection keys its streams' tokens (`tok`: the address of the
connection the client's token key comes from, kept per stream as `c`
beside the connection it runs on, `a`). `blocked` (chosen at Init when
`MaxRebind` > 0) is a new network that lets no punch through: the session
stays relayed. Otherwise a punch of the agent's address passes
(`Refuse` is not taken for it), and the re-punch and its handshake are
fair. Invariant `TokenFresh`: a direct stream's tokens are made for its
connection. Liveness `DirectAgain`: after the change, the pair is direct
again at the new address unless `blocked`. `DirectPathRebind.cfg` (2
bytes, window 2, no other path death, one candidate, two moves, one
change): 163,121 distinct states, depth 37, about 2 min with liveness.
`-coverage 1` takes every action except `Die` and `Revive` (none here:
`DirectPath.cfg` takes them), the reset's (`DirectPathReset.cfg`) and the
mutant-only ones. Mutants, each caught there: `stale-token` (the client
keeps the first connection's token key after a re-punch: `TokenFresh`, 7
states deep), `repunch-cached` (it punches the candidates of its last
exchange, the old address: `DirectAgain`, 18), `no-repunch` (no punch
after the change: `DirectAgain`, 17), `write-stale` (data on both paths:
`InOrder`, 10). Witnesses `WitnessRedirect` (direct, the change, relayed,
direct again on the new address, every byte delivered: 13 states) and
`WitnessRebindRelayed` (blocked: relayed after the change, clean: 15).
The time bound, direct again within one exchange of the fallback, is the
relay client SDK's test (`TestDirectAgentRebindDirectAgain`). Traced:
`TestDirectAgainAfterRebind` (`Rebind`, `RePunch` events).

The client's own address changes (the NAT lab row
`nfltr-netchange`: bytes stopped 15.1 s). Every flow of the client's
sockets now leaves from a new address or router mapping, so both paths die
at once with every frame on them, and a punch in flight with them
(`NetChange`: `cnet` up, `noticed` FALSE, `lostDir` whether a direct
connection or punch died). Until the client notices, it neither falls back
nor redials (`Fallback` and `Revive` need `noticed`). Its network monitor
(`Monitor`) re-checks at once (`ReCheck`, once per change: `checked`): it
redials the relay and, when the change killed a direct connection,
punches once more on a fresh exchange (`netpunched`); a punch of the
agent's address passes unless `blocked` (the client's new network then
lets none through). Without a monitor the liveness timers notice
(`Expire`); `Timers` makes them fair. Invariant `NetPunchBound`: at most
one re-punch per change (no storm; the time bound, one punch per 2 s per
pair, is the relay client SDK's `TestDirectNetChangeFlapBounded`).
Liveness `NetDirectAgain`: after a change that killed the direct
connection the pair is direct again unless `blocked`, and with `Timers`
FALSE no timer may fire, so the monitor alone must heal the session
(`AllDelivered`, `CloseEnds` too). `DirectPathNetChange.cfg` (2 bytes,
window 2, one candidate, two moves, one change, the monitor, unfair
timers): 405,363 distinct states, depth 37, 30 s with liveness.
`DirectPathNetChangeTimers.cfg` (no monitor, fair timers; `AllDelivered`
and `CloseEnds`): 148,452 states, depth 37. `-coverage 1` takes every
action except `Die`, `Rebind` and `RePunch` (`DirectPath.cfg`,
`DirectPathRebind.cfg` take them), the reset's, the application's and the
mutant-only ones (`ReCheck` too on the timers configuration). Mutants,
each caught on `DirectPathNetChange.cfg`: `no-recheck` (no monitor
reaction: `NetDirectAgain`, 20 states deep; with that property left out,
`AllDelivered` and `CloseEnds`, 22: the session is stuck),
`recheck-relay-only` (it redials but punches no more: `NetDirectAgain`),
`recheck-storm` (a punch on every re-check: `NetPunchBound`, 6).
Witnesses `WitnessNetRedirect` (direct, the change, relayed, direct
again, every byte delivered: 13 states), `WitnessNetRelayed` (blocked:
relayed after the change, clean: 13) and, on the timers configuration,
`WitnessNetTimers` (13). The time bounds are the relay client SDK's
(`TestDirectNetChangeReChecks`: relayed 0.1 s, direct again 2.0 s after
the change) and the NAT lab's (`nfltr-netchange`). Traced:
`TestNetChangeReCheck` (`NetChange`, `ReCheck`, `Verify`) and
`TestNetChangeTimers` (`NetChange`, `Expire`, `Revive`): the harness
holds the client's fallback until the notice.

The window auto-tuned (2026-11-22; the design before
any code). pathswitch's window was fixed (`Config.Window`; relay
`client/agent` `directMaxWindow`, 64 MiB): a sender keeps up to W bytes
its peer did not acknowledge, and a receiver acknowledges what it took
while its application holds at most W/2 unread (`ackDue`), so a slow
reader's session held up to W at its sender and 1.5 W at its receiver (64
and 96 MiB), plus W per switch while the reader lagged (below). The
design, with no wire change: S alone grows its window w from W to
`MaxW` (`Config.MaxWindow`), doubling it at an ACK that frees bytes while
S was window-limited (its application waiting on w) and the ACK came
fast (a window's bytes acknowledged within a few round trips; the
environment's choice here, as `AutoWindow.tla`'s; in the code
(`pathswitch/grow.go`) a whole window acknowledged within 4 round trips
of the transport's: `RoundTripper`, quiclink `Session.MinRTT`, since a
round trip timed from this layer's gated ACKs is the reader's pace and
grew a slow reader's window; a stream with no round trip, a relayed one,
keeps its window); w never falls. R's gate stays its own `Config.Window` / 2, not
the sender's grown window (`AckGate`): R acknowledges only while its
reader keeps up, so a slow reader's sender neither frees nor grows, and
the growth signal (ACKs arriving fast) is the reader's pace, not the
path's. A Close drops what the application did not read (`Held` 0), so a
closed end acknowledges at once. Prior art: quic-go's receive-window
auto-tuning (`flow_controller_base.go` `maybeAdjustWindowSize`, the design
doc linked there: double when a window is consumed within 4 RTT x its
fraction, cap, never shrink; `AutoWindow.tla`), Linux's receive-buffer
auto-tuning (DRS, `tcp_rcv_space_adjust`), RFC 9000 section 4.1 (a limit
advertised is never lowered), RFC 7323 section 2 (window scaling: a
window grown past its initial size).

Invariants: `BufferBound` (S keeps at most w: `hi - acked <= w`, across
every switch: w is not restarted by a RESUME), `WindowBound` (`W <= w <=
MaxW`), `WindowMonotone` (an action property: w never falls), `HeldBound`
(R's application holds at most `W \div 2 + w * Len(st)` unread: the gate
plus a window, plus a window per stream after the first); `InOrder`,
`NoLoss`, `EndOnce` and the liveness properties unchanged. `HeldBound`'s
per-stream term is the code's today too (W per switch before): a RESUME
tells S every byte R took (S resends from there and frees below it),
gate or not, so a switch while the reader lags lets S send another
window. Withholding it would need a RESUME that does not free (a wire
change: an old receiver would never acknowledge those bytes again) or a
receiver that answers an OPEN only once its reader caught up (both
directions share the OPEN: a reader blocked in its own Write would
deadlock); left as it is, named. `DirectPathGrow.cfg` (4 bytes, W 1
growing to 2, AppSteps, no path death, one candidate, one move): 44,072
distinct states, depth 39, 12-28 s with the liveness properties (`make
spec`); with each path dying once 869,372 states, 6.5 min (not in a
gate). The other configurations have `MaxW = W` (w fixed: their state
counts unchanged), the gate active where `AppSteps` is (`DirectPathClose.cfg`,
the trace check: the code's `ackDue` gate, now modelled). Mutants
(`DirectPathGrow.cfg`), each caught:

| mutant | the bug | caught by |
|---|---|---|
| `grow-past-cap` | w doubles past `MaxW` | `WindowBound` (13 states deep) |
| `shrink` | a slow ACK halves w | `WindowMonotone` (13) |
| `resume-resets` | a RESUME restarts w at W (auto-tuning per path): below what S keeps | `WindowMonotone` (11); `BufferBound` without it |
| `gate-at-cap` | R's gate at `MaxW` / 2 (the receiver taking the sender's cap for its window): a slow reader holds more | `HeldBound` (9) |
| `close-keeps-held` | a closed end still counts what it dropped: it never acknowledges again, the session stalls | `AllDelivered`, `CloseEnds` (8) |

Witnesses: `WitnessGrown` (w grew to `MaxW` and S kept that much: 9
states), `WitnessGated` (R's ACK waited on its reader: 4).
Code guards: `TestWindowGrowsWithTheReader` (64 KiB to 1 MiB over a
20 ms path), `TestSlowReaderKeepsTheWindow` (a reader at a sixteenth of
the path's rate: the window, the sender's bytes and the receiver's held
bytes stay within W, W and W/2 + W; fails with the gate at `MaxWindow`
/ 2), `TestWindowFixedWithoutRoundTrip`; traced (`make spec-traces`):
`TestWindowGrowsTraced` (a window of 64 bytes growing to 256 over a 20 ms
path, 2 KiB: 8,213 lines, accepted both directions; the same trace with
`MaxW` = W is rejected at its first Write past 64 bytes). The trace check
takes `MaxW` from the Init line (`x`, `Config.MaxWindow`).

The share path in the simulation (2026-12-14): `pathswitch` `TestSimPaths`
ends each seed as relay-core `core/anonshare` `Stripe.Close` does (each
end `WaitAcked(Written())`, then `Close`) with the current path stalled
and the seed's faults still acting; both Closes must be clean within the
detach bound. `make sim-traces-paths` (in `sim-traces`: 4 seeds a day in
make ci, 40 nightly) checks each seed's trace both ways against this
model; trace mutants `sim-window-overrun` and `sim-readeof-flag-dropped`
(the oracle passes, the trace check rejects).

Not modelled: the peer vanishing while both ends' applications are open
(link's and quiclink's liveness end the session: `Liveness.tla`,
`QuicWatch.tla`; a closed end's bound is `LingerOut`); the hole punch itself (an
`Offer` that becomes `up` or `down`); revocation (nfltr
`spec/enrol/Enrol.tla` `RevocationBound` cuts the session on every path:
the direct connection carries the same organisation certificates).
