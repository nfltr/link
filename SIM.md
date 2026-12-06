# The seeded simulator

link's rare defects are two rare events crossing in a narrow window: a
GOAWAY and a connection's end between an Open's check and its add, a
reset arriving just after a FIN. A test that scripts its fault at a fixed
point finds the window it was written for. The simulator draws every step
from a seed instead, so a long run crosses events at points nobody
scripted, and a failing seed can be run again.

## What a run is

`internal/simnet` is an in-memory stream connection (standard library
only). Nothing a side writes reaches the other until the driver takes a
step. From the seed alone, a step does one of these:

- delivers a prefix of one direction's bytes in flight (a delay, a split
  segment);
- holds one direction for up to 64 steps (a stalled path);
- cuts the connection: both ends fail at once, bytes in flight lost;
- resets it from one end: the other end reads what arrived, then the
  reset.

A stream never reorders or duplicates bytes (TCP does not), so those two
faults are not in it. They belong to a datagram path (pathswitch), which
the simulator does not drive yet.

Between network steps the driver makes the applications' calls, also
chosen by the seed:

- `TestSimMux` (`sim_test.go`): two Muxes. The calls are Open from either
  side, Write, CloseWrite, Close, Reset, a reader's pause and resume, and
  Drain with a deadline. One run in four drains a side while the other
  opens.
- `TestSimRelayed` (`peerlink/sim_test.go`): an agent A's session joined
  at a relay J to a client C's session (`peerlink.Join`, A's session
  wrapped or native), over two connections. A writes, closes its write
  side and may reset. Faults hit A's connection.
- `TestSimPaths` (`pathswitch/sim_test.go`, over pathswitch's test
  harness): a session moving two payloads both ways over a relayed and a
  direct path. After each chunk the client writes, the seed may pick one
  network event: the direct path verified or refused, a move, a path's
  death, a stall it recovers from, the agent's rebind and repunch, or the
  client's own network change with its re-check or expiry. An event is
  taken only where spec/DirectPath.tla allows it, so the run's trace can be
  checked.

`link.SimPoints` (`sim_points_test.go`) holds a goroutine at each race
window that a test hook marks (`testHookOpenChecked`,
`testHookCloseWriteSent`). The seed picks which goroutines are held and for
how many of the driver's steps, so the other events of the run cross the
window there.

## What it checks

At a run's quiet end, every byte is delivered and every reader is resumed.
The run then checks these invariants:

| invariant | source |
|---|---|
| a side reads a prefix of what its peer wrote | spec/LinkSession.tla |
| io.EOF only after the peer's CloseWrite or Close, with every byte its Writes took | spec/LinkSession.tla, spec/RelayedClose.tla ReadsEof |
| an Open the peer's drain refuses fails ErrGoAway, unless a cut (the network's, or the drain's at its deadline, when an OPEN already written may have run) or this side's close ended it | spec/Link.tla, Drain's doc |
| C never sees a clean whole close after A's reset or the cut of A's connection | spec/RelayedClose.tla ResetIsAbort |
| every call returns once both Muxes closed | |
| each path end reads the other's whole payload, then its end, and the run ends | spec/DirectPath.tla |

## Running it

    make sim                          # 1M steps of TestSimMux and TestSimRelayed, 1000 TestSimPaths seeds, from seed 1
    make sim RUN=TestSimMux SEED=290 STEPS=1000 REPEAT=20
    make sim-ci                       # make ci's job: 1M steps each, seeds move daily

A failure prints its seed and the `make sim` line that runs it again.
`LINKSIM_ALL=1` reports every failing seed instead of stopping at the
first.

A seed fixes the schedule: the network's steps, the faults, the calls and
the holds. TestSimMux also fixes the interleaving: each run is a
`testing/synctest` bubble on one P. After each step the driver waits until
every goroutine of the run is blocked, then moves the bubble's clock 10µs,
so Drain's deadlines and keepAlive's timers fire at the same step on every
try. A sim point holds its goroutine on a channel the driver closes at the
chosen step. On 1928587 each of the 7 seeds that failed in 3000 failed
again on 20 of 20 tries. The rest is Go's runtime: `Mux.cut` and
`Mux.close` visit the sessions in map order, which Go randomizes. A run
that cuts or closes with two sessions open can end differently between
tries: of 300 seeds, 3 to 5 runs did, each passing both times, with a
different outcome hash (TestSimMux logs the hash of its runs). With those two loops sorted by id, two passes of 1M
steps logged the same hash. TestSimRelayed and TestSimPaths still
interleave as Go schedules them: a failing seed there fails on some tries,
not all (0 to 16 of 20 on the defects below), so `REPEAT` sets how many
tries a replay gets.

## Defects it finds

Each defect below was run on the commit before its fix. The sim files were
copied in unchanged; the first one also needed the test hook its fix added
(a no-op variable, no behaviour change):

| defect | commit before the fix | failing seeds | after the fix |
|---|---|---|---|
| an Open racing the peer's drain failed net.ErrClosed, not ErrGoAway (3d38eb7) | 1928587 (v0.14.4) | 3 of 2000 | 0 of 30000 |
| a reset after the FIN reached the other end as a clean whole close (a90eef5) | 7a2b6fc | 12 of 200 | 0 of 1000 |

It also found one new defect. On a Linux VM, `make sim-nightly` (10M steps
of each scenario) failed TestSimMux at seed 20793006290 with no network
fault: an Open got "use of closed network connection" while the peer
drained. 3d38eb7 covered an Open that found the Mux closed, but not one
parked for its turn and then woken by the connection's end. dd96f65 fixes
that case; TestOpenParkedPastPeerGoAwayThenClosedFailsGoAway failed before
it. TestSimRelayed's 10M steps in that run were clean. The window is
rare: with dd96f65 taken out, 30M steps on a Mac did not hit it again.
The test is what holds the fix.

The simulator does not yet reproduce two other defects of the same kind:

- a relay client's dial that did not redial on GOAWAY. That code is the
  relay client's, not link's.
- a rejected pathswitch trace in TestWaitAckedThenMove. TestSimPaths
  covers moves, but its traces have not hit that rejection yet.

## Traces

`make sim-traces` records TestSimMux's runs with `-tags linktrace`. It
checks each connection's trace against spec/Trace.tla, as `make
spec-traces` does for the scripted tests. It is not in make ci yet: on
seeds 1..40, Trace.tla rejected 28 traces at 17 kinds of step, all of them
sessions crossing on one connection. Two kinds are understood:

- an Open logged after its side logged the peer's GOAWAY. sendOpen checks
  the GOAWAY and buffers the OPEN under one lock, ahead of the pong that
  ends the peer's drain barrier, so the wire is right. The receive loop
  logs the GOAWAY without that lock, and the Open is logged after its
  check, so the two lines can come out in the wrong order: a recorder
  ordering.
- an Accept logged after the peer's whole close dropped the session.
  Session.answer's ACCEPT goes out whatever the credit says
  (credit_mbt_test.go names the case of an ABORT not yet sent), and the
  peer ignores an ACCEPT for a session it forgot. Link.tla has no step
  for it.

The others (a Close, Forget or Accept after the session's Drop, an
Acquire before the Accept is logged) are not yet sorted into recorder
order or product. Until each is, a sim trace's rejection is a lead to
follow, not a verdict.

TestSimPaths's traces (`LINKTRACE=<dir>`, `-tags linktrace`, then
`scripts/spec.sh dtrace <trace> c2a|a2c`) were accepted for 48 of 50 seeds.
The other two are an Open on the path already in use. The harness's
automatic fallback ignores the stream end's epoch, so it moves again after
a move already happened. DirectPath.tla's decider never does that.
