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
faults are not in it. They belong to a datagram path: see "Datagram
paths" below.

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
- `TestSimChainBound` (`peerlink/sim_bound_test.go`): a chain of 2 or 3
  links, each hop a `peerlink.Join`, whose far end never reads while the
  origin writes all it can; the seed picks the window (128 or 256 KiB),
  whether it grows (to 4 windows or the default 16 MiB) or stays fixed,
  the steps and the stalls. `TestSimChainBoundWitness` plants the bound
  stated before window growth (fixed windows) and must see a seed fail
  it.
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

## Datagram paths

`simnet.Datagrams` (`internal/simnet/datagram.go`, standard library only)
is a seeded in-memory UDP network: each `Socket` is a `net.PacketConn`, so
quic-go runs over it unchanged, inside a `testing/synctest` bubble (a
packet's delay is a timer on the bubble's clock). Each packet draws its
faults from its socket's own source, seeded by the network's seed and the
socket's name, so its fate depends only on the seed and how many packets
that socket sent before it (`DatagramFaults`):

- loss: dropped with a probability;
- delay and jitter: a one-way delay plus up to Jitter more, so a later
  packet may overtake an earlier one (reordering);
- duplication: the packet arrives twice;
- blackout: a packet starts a burst in which its direction drops every
  packet for up to BlackoutMax (`SetDown` is the driver's own blackout);
- a starved receiver: a socket's reader pauses for up to ReadStallMax
  while its buffer of Buffer packets fills, and drops the rest.

`TestSimPathLoss` (`peerlink/quiclink/sim_pathloss_test.go`) drives it: a
pathswitch session moving between a relayed and a direct path, each a QUIC
connection over its own lossy network (0, 1, 3 or 10 % loss, 40 ms round
trip), from the relay to the direct path and back to the relay when the
direct connection dies, both mid-transfer. The seed also draws the
payload, where the move comes, the jitter, the bursts, a starved
receiver, a reader that pauses after its reads, late calls of the
harness's streams and fallback (a loaded machine), and whether the relayed
leg is a lossless link connection instead. Each run is a bubble on one P
with crypto/rand seeded (`testing/cryptotest`), so a failing seed replays:
it prints the command (`LINKSIM_SEED=<seed> LINKSIM_STEPS=1 go test -run
'^TestSimPathLoss$/^<cell>$' .` in `peerlink/quiclink`). It checks every
byte both ways, the path at the end, that the move is taken within 3 s
(bubble time, from the Move or the direct path's death to the agent's
Attach of the new stream) and that no read waits 15 s for its next bytes
(a hang: QUIC's own recovery at 10 % loss with bursts and a starved
receiver took up to 5.3 s in 54,400 runs). A run takes about 25 ms of
wall time, so a long bound costs nothing: `make sim-pathloss SEED=<first> PATHLOSS_SEEDS=<n>`
sweeps n seeds a cell and reports every failing one. make ci runs 4 seeds
a cell (check-quiclink). `TestPathSwitchUnderLoss` is the same session on
real UDP sockets and the wall clock, a smoke only (`make smoke-pathloss`,
on the VMs). `make smoke-pathloss-starved` runs many copies of it at once
on a starved machine (one or two CPUs beside CPU hogs, small socket
buffers, the process stopped now and then) with a qlog of every cell,
printed when a cell fails. A move to the direct path that takes exactly
500 ms in the simulator is QUIC's handshake recovering both first flights
lost in a burst of drops: a 200 ms probe timeout on each side (quic-go's
before any RTT sample) plus the path's delay, not a fixed wait in link.

A "stall" of this smoke on a loaded macOS was the test process itself not
scheduled for 5 to 15 s (a background process there): both ends' qlogs
go silent at the same instant for the same time and their timers fire
seconds late. The smoke therefore measures the process's own stops
(`processStops`) and judges a read's wait without them.

A harness in a bubble must not pause or wait on a `sync.Mutex` while
another goroutine waits for the clock: a goroutine blocked on a mutex is
not durably blocked, so the bubble's clock stops and the run hangs on the
wall clock (the first sweeps hung this way on a pause inside a stream's
Reset, which pathswitch calls under its lock).

Its first finding was quic-go's, not link's: a Read waiting for a
RESET_STREAM_AT's reliable bytes was never woken by CancelRead, and the
stream left the streams map, so the reading goroutine (pathswitch's
readLoop of a stream it left) blocked forever (seed 2, to-relay/loss-0,
replayed 5 of 5; fixed in the fork with
`TestReceiveStreamCancelReadWakesReadWaitingForReliableBytes`).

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
| a chain's origin writes at most `chainbound.InFlight` toward a far reader that reads nothing, at every step and at the quiet end (the run logs the seed nearest it) | README.md "Chaining", spec/CreditGrow.tla NoGrowthAhead |

## Running it

    make sim                          # 1M steps of TestSimMux, TestSimRelayed and TestSimChainBound, 1000 TestSimPaths seeds, from seed 1
    make sim RUN=TestSimMux SEED=290 STEPS=1000 REPEAT=20
    make sim-ci                       # make ci's job: 1M steps each, seeds move daily
    make sim-chainbound-long          # 100M steps of TestSimChainBound, 4 seed ranges at once (a CI slot, about 100 s)
    make sim-traces SEED=41           # 20 TestSimMux runs, each trace checked by TLC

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
again on 20 of 20 tries. `Mux.cut` and `Mux.close` visit the sessions
in id order, not the map's, and the run's own loops do too: two passes of
1M steps log the same outcome hash (TestSimMux logs it), and of 200
traced runs (`make sim-traces`, seed 1) 197 wrote the same trace byte for
byte. The other 3 differ in the order of two steps at a drain's deadline
(its timer and Drain's context fall due at the same instant).
TestSimPaths runs each seed the same way: a bubble on one P, the driver
waiting before each step until the session settled (a fallback's move, the
acceptor's Attach), the stalls and the detach bound on the bubble's clock.
Before that, a step's choice read the path while the fallback raced it,
and the stalls ended on the wall clock, so one seed took different
schedules: seed 20793000409 failed once in sim-ci on a Linux VM (both
ends ErrDetached) and took 6 event lists and 1 failure in 2000 replays
there (1 in 8000 more). The failure was the harness's: its fallback
picked the direct path, a rebind killed it before the fallback's move,
and the move gave up, leaving the session without a stream. The fallback
now picks and moves under one hold. TestSimPathsReplay runs 20 seeds
twice each and fails when a seed's schedule hash (its events, the path at
each step, what each end read) differs. TestSimRelayed runs each seed the
same way too: a bubble on one P, the driver waiting after each step until
A, J and C settled, C's read pauses on a channel, not a sleep. Before
that its goroutines interleaved as Go scheduled them, and a failing seed
failed on some tries, not all (0 to 16 of 20 on the defects below).
TestSimRelayedReplay runs 20 seeds twice each and fails when a seed's
schedule hash (what C read and its error after each step, the run's
outcome) differs; the earlier harness failed it 3 of 3 times. On 7a2b6fc
(the reset-after-FIN defect below) the bubbled harness fails 13 of 200
seeds, and each of 4 of them failed 20 of 20 tries with one hash.
TestSimChainBound runs each seed the same way: a bubble on one P, the
driver waiting after each step until the origin, the hops and the
handshakes settled. Before that it yielded with runtime.Gosched, and a
seed's run differed between tries: the witness's first failing seed was
6, 8 or 21. TestSimChainBoundReplay runs 20 seeds twice each and fails
when a seed's schedule hash (what the origin wrote after each step, the
faults, the run's outcome) differs; the earlier harness failed it 3 of 3
times. 1M steps now take about 3 s, not 12 s. On 7e4a356, 100M steps
(`make sim-chainbound-long`, seeds 20793005000..20793104999) failed none
in 100 s on a Linux VM; the nearest runs wrote exactly their bound
(1 MiB of 1 MiB), none past it.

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

`make sim-traces` records TestSimMux's runs with `-tags linktrace`, after
the recorder's own tests (`TestTrace*`). It checks each connection's trace
against spec/Trace.tla, as `make spec-traces` does for the scripted tests,
TLC_JOBS traces at once. make ci runs `make sim-traces-ci` (40 runs, seeds
moving daily); `make sim-traces-nightly` runs 1000.

On seeds 1..40 Trace.tla first rejected 28 traces. Each kind is sorted
(spec/README.md, findings C13 and C14):

| kind | which side | outcome |
|---|---|---|
| an Open logged after its side's Recv of the peer's GOAWAY | the recorder: the receive loop logged the GOAWAY without wmu, under which sendOpen checks it, buffers the OPEN and logs it | fixed: logged under wmu (TestTraceOpenBeforePeersGoAway) |
| an accepter's Acquire or Forget with no Accept before it | the recorder: the answer is taken before its frame, which fails once the connection's writes did; nothing was logged | fixed: logged when taken (TestTraceAnswerOnFailedWrites) |
| an Accept, Close, Reset or CloseWrite of a session already gone here | the model: the frame goes to a peer that forgot the session, which drops it | Trace.tla LateAccept, LateClose |
| an Acquire after the connection's end (Down) | the model: the Credit keeps the credit, the frame then fails (Refund) | Trace.tla LateAcquire |
| an Open, or the cut's ABORT, buffered after the connection closed | the model: the frame goes nowhere (as C9) | Trace.tla stutter, CutSendClosed |
| the cut's ABORT of an Open's session whose OPEN's check then failed | the model: Mux.add comes before the check, so the cut's snapshot has it | Trace.tla Opening |
| a Close of a session the peer opened, after the cut aborted it before any answer | the model: the cut takes the answer; the CLOSE follows its ABORT | Trace.tla LateClose (CutAborted) |
| a CloseWrite after the cut's ABORT and the write side's shut | the model: FinBeforeShut's bound named the abort's code, not the cut's | Trace.tla takes both |

None was a product defect. After them seeds 1..80 were accepted, 80 of 80.

TestSimPaths's traces (`LINKTRACE=<dir>`, `-tags linktrace`, then
`scripts/spec.sh dtrace <trace> c2a|a2c`) were accepted for 48 of 50 seeds.
The other two are an Open on the path already in use. The harness's
automatic fallback ignores the stream end's epoch, so it moves again after
a move already happened. DirectPath.tla's decider never does that.
