# Changelog

Releases of `github.com/nfltr/link` (tags `vX.Y.Z`) and of the modules in
it (`peerlink/quiclink/vX.Y.Z`, `pathswitch/vX.Y.Z`, `linkvet/vX.Y.Z`;
`peerlink/grpclink` until v0.13.0). The wire
format is [WIRE.md](WIRE.md); every release since v0.2.0 speaks the same
version 2 unless an entry says otherwise.

## Unreleased

- A drain ends a peer that never reads. A peer that asked for much, stopped reading and went on sending pings left the GOAWAY no room in the write buffer, and the drain's deadline ran only once the GOAWAY was written: `Mux.Drain`, `Mux.DrainReason`, `Pool.Drain` and a Node's `Drain` then waited without end, whatever their context. The deadline now runs from the call, and the connection is closed within two seconds of it. A peer that does read still reads the GOAWAY's reason, then its sessions' aborts, then the end. `Pool.Close` had the same shape for a connection that carries no session: it now closes within twice the liveness timeout. New model configuration spec/LinkDeaf.cfg (`TestDrainEndsAPeerThatNeverReads`).

- Closing a TLS connection whose peer is gone or reads nothing no longer holds the caller for five seconds. crypto/tls writes an alert before it closes and waits that long for room, and `Conn.Close` and `Mux.Close` waited with it before they ended the connection's sessions. The sessions now end first, and the close waits at most a tenth of a second (`TestCloseOfADeafTLSPeer`, failed before). `Pool.Close` and the end of a Node's `Drain` close their connections side by side, so many such peers take no longer than one (`TestClosesDoNotAddUp`). No API or wire change. Migration: none.

- A session reset at the very moment its second half close ends it answers its peer's end. `Reset` and `AbortWith` could find the session neither alive nor ended yet and send nothing: the peer's `CloseWriteSync` then waited for its idle bound (30 to 60 s) and failed with `ErrEndAckIdle` instead of `ErrReset` at once. On a loaded relay this met about one session in 2000 whose client left first, and whoever waits for such sessions to end (a drain, an agent that hands over) waited with it. No byte was lost: the end was never reported as delivered. New model spec/EndAnswer.tla (`TestResetWhileTheSecondHalfCloseEndsTheSession`).

- Tests only: quiclink `TestChainQUICAnswerTimeout` waited for ever on a starved host. The hop's dial to the far end took the whole 200 ms of its `AnswerTimeout` on real sockets, so the far end never had the session the test waited for; the hop's open had returned and the origin had its refusal. It runs in a synctest bubble over the in-memory network now, and a second case holds the hop to that when the onward path never comes up.

- quiclink: a connection whose path carries the peer's packets but not this side's (or not the large ones: a route change, a tunnel on the way) no longer stands still for good. The watch judged only silence, and the peer's keep-alives broke it. It now also closes the connection (`CodeDeadPeer`) once something waited for its ACK for as long as it allows silence and nothing was acknowledged, about 3 to 4.5 s at `LivenessFast`, so its sessions end and pathswitch goes on over the relay (`TestPathThatCarriesOnlySmallPackets`, and `TestPathThatCarriesOnlyReplies` for a NAT that lets only the answers of one side through, where a writer waited minutes for a window update and an open for its answer (`TestOpenOnPathThatCarriesOnlyReplies`); all failed before; spec `QuicWatchAcks.cfg`; code mutants `qwatch-acks-unjudged`, `qwatch-acks-nothing-sent`). The quic-go fork itself recovers when packets of 1200 bytes still pass. No API or wire change. Migration: none.

- quiclink: `ForwardConfig.AnswerTimeout` works when the onward session is a QUIC one. A hop that gave up on the answer asked the onward session for its `PathLen`, which waited for the lock the read of that same answer holds: the origin got no refusal and the far end no abort for as long as the far end stayed silent. `Session.PathLen` no longer waits; it is 0 before the answer (`TestChainQUICAnswerTimeout`, failed before). No API or wire change. Migration: none.

- Model only: spec/AckFrequency.tla has the steady path's larger Ack-Eliciting Threshold that the quic-go fork asks for once a path loses nothing (`AckFrequency.SteadyThreshold`, 30 packets instead of 10). A hole as deep as the Reordering Threshold is still acknowledged at once, so a loss is found as soon (`AckFrequencySteady.cfg`: `PromptLoss`, `LossDeclared`, `SteadyOnlyClean`; mutants `steady-early`, `steady-forever`). No API or wire change here. Migration: none.

- pathswitch: a session that is over holds none of its bytes. Its buffers grow to its window (up to 64 MiB each way) and lived as long as the session did, which its own timers hold for `Config.Detach` (30 s) after a clean end: a program that had just sent a file over four sessions kept some 90 MB for them. The send buffer now goes when the session is over, the receive buffer when its reader closes; bytes a reset leaves readable stay until then (`TestOverSessionHoldsNoBuffer`, failed before). No API or wire change. Migration: none.

- pathswitch: a receiver that keeps up sends one ACK for all it read in the last 10 ms, not one for every 16 KiB DATA frame. Each was a Write on the stream, a packet of its own on a direct QUIC path and a wake of the writer. The first ACK after a pause still goes at once, as do one for a quarter of `Config.Window` and the ACK of the peer's END; one held back goes before an ABORT. A `WaitAcked` can return up to 10 ms later (`TestAcksOfAReaderThatKeepsUp`, failed before; `TestHeldAckGoes`; code mutants `ack-per-read`, `ack-held-forever`, `ack-held-dropped`, `abort-forgets-held-ack`). No API or wire change.

- quiclink: a peer that stops reading a connection's control stream no longer holds the sessions on it. `Reset`, `Close`, `Refuse` and the end of a read each say what became of the session on the control stream, and wrote it themselves under one lock: once the peer left the stream unread (or the path took its bytes slowly) the write waited, and every later one on the connection waited behind it, each with its goroutine, for as long as the peer chose. The messages now go into a queue that one goroutine per connection writes in order, so none of those calls waits for the peer. A peer that leaves more than 1 MiB of them waiting loses the connection, close code 6, `CodeControlUnread` (added); a session queues at most 19 bytes, so only a peer that reads none of them while it opens session after session gets there. `TestUnreadControlStreamHoldsNoSession` (failed before: the 511th reset never returned) and `TestResetsAtOnceDoNotWaitForEachOther` (2,000 sessions of one connection reset at one instant on a slow path; hung before in its bubble, one write and 972 goroutines waiting for its lock); code mutants `ctl-write-in-caller`, `ctl-queue-unbounded`. No wire change. Migration: none.

- peerlink, quiclink: opening a session on a connection the peer dialled in takes the same time however many peers are connected. Each `Node.Open` without `Config.Dial` looked at every accepted connection and copied every peer's name, for an error it seldom returns, while it held the Node's lock: 1.7 ms with 10,000 peers, so a relay opened some 600 sessions a second whatever its CPU. quiclink's looked at every accepted connection too. Both now look at that peer's connections alone (`TestPickLooksAtOnePeersConnections`, `BenchmarkOpenServed` in both; `TestUnreachablePeerNamesTheConnected`). The error of an unreachable peer names the peers connected when it is returned, no longer those at the last change. No API or wire change. Migration: none.

- peerlink: a program that took the other side's end and exited at once no longer makes that side's `CloseWriteSync` fail with a reset. The join that carried the session saw the connection end before it had passed the acknowledgement back, and reset the source (`TestJoinPassesOnAnEndTakenBeforeTheConnectionEnded`, failed before; code mutant `joint-watch-aborts-a-taken-end`). No API or wire change. Migration: none.

- pathswitch: a peer can no longer make the other end hold bytes without a bound. A receiver took every DATA frame whatever its application had read, so a peer that ignored the window filled its memory. A DATA more than 64 MiB past the last count the receiver sent (ACK, OPEN, RESUME) is now a protocol error and resets the session (`TestUnreadDataIsBounded`, failed before; code mutant `data-past-the-window`). A sender keeps at most that much unacknowledged: `Config.Window` and `Config.MaxWindow` over 64 MiB are taken as 64 MiB. An application that reads nothing while its session moves still holds a window from before the move and one from after it (`TestSlowReaderAcrossAMove`). Wire (pathswitch WIRE.md): the limit, no format change. Migration: none, unless a Config asked for more than 64 MiB.

- Tests only: two fuzz targets for a whole peer rather than one decoder, `FuzzPeer` (pathswitch: any bytes on each stream of a session, across moves) and `FuzzPeerStreams` (quiclink: any bytes on a connection's control stream, session streams and datagrams, toward a Node that listens or dials); no crash or hang found in the library (FUZZING.md).

- quiclink: `Demux` (added) serves several classes of connections on one `quic.Transport`, one UDP socket, told apart by ALPN (RFC 7301). A class (`Demux.Class`, `ClassConfig`) is a set of application protocols with a Node of its own (`Config.Class`, in place of `PacketConn` or `Transport`), its certificate and its limits; a connection's class is chosen from its ClientHello (the first protocol it offers that a class serves) and one that offers none fails its handshake with TLS's no_application_protocol, touching no class. One class cannot take another's place: `ClassConfig.MaxConns` and `ClassConfig.Admit` (a class's own budget; its value is the connection's `ClassValue`) count a class's connections from the ClientHello to their end; a connection's receive window grows only as its own class's `Config.ConnWindow` allows; each class has its own accept queue, and a connection its Node does not take is closed `CodeBusy` (added); a Node's `Drain` closes its class and neither the socket nor another class. Each class's session tickets are sealed with a key of its own, so one class's ticket resumes nothing in another (crypto/tls resumes a ticket whatever protocol it was issued under, and `tls.Config.Clone` carries the keys); an address validation token (NEW_TOKEN), which the transport checks before it reads a ClientHello, validates no later connection (the Demux sets `Transport.MaxTokenAge` below zero), and a Retry token buys no admission; stateless resets use the socket's one key and end only their own connection. The transport fixes a connection's QUIC settings before it knows the class, so every class of a Demux sets the same liveness, ACK policy, congestion control, pacing, packet size, datagrams, `MaxSessions` and window maximum (`Demux.Serve` names the one that differs), and connections start at the smallest class's first window. `ErrDemuxClosed`, `ClassStats`, `Class.Stats`, `Demux.Unknown` (added). No wire change; a Node without `Config.Class` is unchanged. Tests, each in a bubble on the in-memory network: `TestDemuxRoutesByALPN`, `TestDemuxRefusesUnknownALPN`, `TestDemuxTicketsStayInTheirClass`, `TestDemuxNewTokenValidatesNoLaterConnection`, `TestDemuxRetryTokenBuysNoAdmission`, `TestDemuxResetEndsOnlyItsConnection`, `TestDemuxFloodOfOneClassLeavesTheOther`, `TestDemuxWindowGrowsWithinItsClass`, `TestDemuxClassThatDoesNotAcceptIsRefused`, `TestDemuxDrainOfOneClassLeavesTheOther`, `TestDemuxRefusesWhatCannotWork`. Migration: none.

- A reset that reaches a session before its joint runs goes on at once, as one that comes later does. `Join` (link's and peerlink's) answers a session, then starts its two directions, and a hop may join a session its peer already reset; such a reset was passed on only after the bytes still to copy, so a far end that never reads never learned of it, and the hop held both sessions for ever. A joint starting a direction is now given the reset its session already read, with its count, and passes it on ahead of those bytes: the far end's session fails at once (`Done`, `Err`) and still reads every byte before the reset (`TestResetBeforeTheJoinReachesAStuckReader`, peerlink `TestRelayedResetBeforeTheJoinReachesAStuckReader`, both failed before). No wire or API change. spec/RelayedClose.tla `JStart`, mutant `join-misses-early-reset` (fails `ResetTakesEffect`), witness `WitnessEarlyReset`; code mutants `hop-early-reset-missed`, `early-reset-count-unkept`. Migration: none.

- Tests only: peerlink's joint reset tests (`TestRelayedResetReachesAStuckReader`, `TestRelayedResetAfterTheFailedDirection`) failed about once in 150 runs under the race detector: `Join` answers a chained session before it starts its two directions, and a reset that reached it in between went on only after the bytes still to copy (fixed by the entry above; the tests no longer wait for the joint to run).

- peerlinktest: `RunIn` (added) is `Run` with each case run by a function of the caller's; `peerlinktest.RunIn(t, synctest.Test, newPair)` runs each case in a `testing/synctest` bubble of its own, for a Pair on an in-memory network. No case calls `t.Run` any more (a bubble refuses it), so `DrainDeadline` is the cases `DrainDeadlineOpener` and `DrainDeadlineAccepter` and `ChainHalfClose` is `ChainHalfCloseOriginFirst` and `ChainHalfCloseFarEndFirst`. Tests only: quiclink's `TestConformance` and `TestConformanceReverse` run that way, not over real UDP: under load `ChainDrainMiddle` failed once in 300 runs (a starved case of 0.2 s took 67 s, past its Drain's minute) and a handshake once idled out ("Open: timeout: no recent network activity"). In a bubble each case must end within 10 s of the path's time, which one that only a timeout ends does not; `ChainDrainMiddle` takes 0.17 s.

- Tests only: quiclink `TestThroughputReorderedPath`, `TestMaxWindowOnALongPath`, `TestAckFrequencyOnReorderingPath` and `TestRefusesPeerWithoutAckFrequency` run in parallel in synctest bubbles over the in-memory network, not real UDP, which now delivers packets in the order sent and can hold every nth one back (reordering). Their times and rates are the path's, not the CPU a loaded runner gave them (under load on real UDP the reordered path judged against a clean one failed 4 of 20 runs). Each now checks what a fixed clock lets it check: the reordered path moves at least half its 10 MB/s bottleneck with BBR and with Reno (quic-go without its spurious-loss detection: 1.6 MB/s with Reno, but 9.6 with BBR, a Node's default, which the old test ran alone and so no longer caught it); 4 MiB over the 10 ms path with a growing window takes at most 200 ms (a window fixed at 128 KiB: 361 ms); the receiver on the ACK-frequency path sends at most a fifth as many packets as the sender (an ACK every 10 packets: 358 of 3362; every 2: 1698); and a listener that never refuses an old peer fails in 10 s of the path's time instead of hanging.

- peerlink: a joint whose sides are not two plain link sessions (a session behind a wrapper, with or without `Unwrap`; a quiclink session) passes a reset after exactly the bytes written before it. A direction whose write, or whose sync of its end, failed onto a side that was cut leaves the abort of its own source to the other direction, which still passes the cut side's bytes first (then its end, when one came); before, it reset that source at once, and its peer read the reset without the bytes (`TestRelayedResetAfterTheFailedDirection`, failed before: nfltr-pipe's relayed version byte was lost about once in 1,200 runs). Between two link sessions it reaches (one wrapped with `Unwrap`), a reset goes on at once, ahead of the bytes still to copy, with their count, as link's own join does: a reader that never reads learns of it (`TestRelayedResetReachesAStuckReader`, failed before). spec/RelayedClose.tla `CFin`, mutant `abort-at-sync-fail`; code mutants `joint-write-fail-aborts-now`, `joint-sync-fail-aborts-now`, `joint-end-sync-fail-aborts-now`, `joint-cut-never-taken`, `joint-reset-not-ahead`. Migration: none.

- A drain on a clock that has not moved since the connection began returns at its GOAWAY's pong: `Mux.Drain` (and a `Pool`'s) in a `testing/synctest` bubble waited its whole deadline when the GOAWAY went out at the connection's first instant, because the GOAWAY's time, 0, read as "no GOAWAY sent" and no pong closed `Drained`. The GOAWAY's time is now at least 1 and at least the time of the last ping buffered before it. No effect on a real clock (it has moved by the end of the handshake), no wire change. `TestDrainOnAClockThatHasNotMoved`, `TestGoAwayIsTimedAtOrPastEveryPingBeforeIt` (both failed before); code mutants `goaway-at-zero`, `goaway-before-ping-time`. Migration: none.

- Tests only: quiclink `TestThroughputAfterBurstTheOtherWay` runs in a synctest bubble over an in-memory network (50 ms each way, a 20 MB/s bottleneck), not real UDP with a 30 s budget: on loaded runners the 8 MiB burst moved at 0.2-0.9 MB/s, the CPU the flows got, and once missed the budget. Its times and rates are now the path's, so it also checks every byte of the burst arrives and that the other direction then moves at least half the bottleneck's rate; a BBR counting app-limited samples toward full bandwidth (mutant) still fails it (a 7.7 KB window, 0.1 MB/s). It runs in parallel and is no longer quarantined.

- pathswitch: a session's reset delivers the bytes written before it, as link's counted reset does (WIRE.md section 5): `Conn.Abort` no longer drops the bytes not yet sent, nor those lost in flight when a path dies after it. The aborting end writes no more, sends every byte its application wrote (resent from the peer's RESUME count on any stream the session opens, relayed or direct), then `ABORT(n)`, n their count; the peer reads all of them, then `ErrReset`, never `io.EOF`, and takes an ABORT holding any other count as a protocol error. Wire (pathswitch WIRE.md): ABORT carries the count; OPEN's flag bit 0 (the client's reset) is gone (an aborting client opens a stream like any other), so every OPEN flag is a protocol error; vectors `abort`, `abort-zero`, `abort-without-count`, `open-flag-0`. A refusal (`Refuse`) counts what the client holds. API (incompatible): `Open.Abort` is deleted, since an OPEN no longer carries a reset. Migration: drop reads of `Open.Abort` and pass every `Open` to `Conn.Attach` (or `Refuse` one for no session you know) as for any other; a client's reset now reaches the server's session after the bytes the client wrote, as `ABORT(n)` on that stream, so the server's `Conn.Read` returns those bytes, then `ErrReset` (where code checked `Open.Abort`, check `errors.Is(err, pathswitch.ErrReset)` from `Read`). A program that closed instead of resetting so that its last bytes arrived on a direct path can reset. `TestResetDeliversThePrefixDirect`, `TestResetDeliversThePrefixAcrossASwitch` (either end, relayed to direct and back), `TestResetDeliversThePrefixUnderLoss` (all failed before), `TestResetCountChecked`; spec/DirectPath.tla `SSendAbort`, `SRefuse`, `Lose`, invariant `ResetCounted`, mutant `reset-drops-prefix`, witnesses `WitnessResetPrefix`, `WitnessResetRacedSwitch`; code mutants `reset-drops-prefix`, `abort-sends-before-resume`, `abort-count-unchecked`.

- Wire: a reset delivers the bytes written before it (QUIC's RESET_STREAM_AT). Close code 2 and the abort frame end with an 8-byte count of the session's bytes the sender buffered before the reset; the peer reads exactly those, then `ErrReset` (or the `*Abort`), never earlier and never a clean end. More bytes received than the count, or data past it, is a protocol error (`ErrFrame`). A hop (`Forward`, `join`) that reads a reset passes it on at once, ahead of the bytes it still holds, with the count of all the onward side gets, and passes those on as that side's credit allows: a reader that never reads learns of the reset at once (its `Done`, `Err`) instead of never, and still reads the whole prefix; its `Close` meanwhile stops the hop. A program that writes a reply and then resets no longer depends on the reset not overtaking the reply. New feature bit 4 (`FeatureResetAt`), negotiated, not required: on a connection where either side lacks it (a link released before it) the frames carry no count and a reset is read as before, so such a peer still connects (WIRE.md sections 5, 6, 12; `TestResetToALinkWithoutCounts`). `TestResetDeliversPrefix` (direct, one hop, two hops, seeded stalls), `TestResetReachesAStuckReader` and `TestResetAheadEndsAtTheFarEndsClose` (both failed before), `TestResetCount`; spec/RelayedClose.tla `JAhead`, `ResetDeliversPrefix`, `CountHolds`, `ResetTakesEffect` (RelayedCloseReset.cfg), mutants `reset-overtakes-data`, `stuck-reader-blocks-reset`, `relay-drops-prefix`; code mutants `reset-count-ignored`, `reset-ahead-drops-credit`, `hop-reset-not-ahead`, `hop-ahead-drops-prefix`, `reset-counts-nothing`. Goldens and vectors re-recorded (vectors `close-reset-count`, `close-reset-ahead`, `close-reset-count-below-received`, `close-reset-without-count`, `close-full-with-count`, `abort-reset-ahead`, `abort-without-count`). A hop whose copy ends before the last byte its reset ahead counted (its connection toward the resetter ended with the rest: a chain's middle hop drained or cut) sends a second reset lowering the count to the bytes it sent, so the reader's reads end with the error instead of waiting for ever; a second reset may lower a count, never raise it (`TestResetAheadCutShortEndsThePrefix`, failed before: `TestChainMiddleHopFaultsIntegrity/drain` hung; spec `PrefixEnds`, `Chained`, mutant `ahead-never-cut`; code mutants `hop-ahead-never-cut`, `reset-count-raised`). Migration: none in the API; a reset's prefix is delivered only where both ends run this link.

- A false dead peer fixed: a side that only received (its peer sent ~1.5 MB at once; it read at 1 KiB/s) and had nothing to send never pinged, since bytes kept arriving, so it sent nothing; its peer's ping waited behind the megabytes, and the peer heard nothing for Interval + Timeout and ended the live, moving connection (`ErrDeadPeer` at 15 s with `LivenessDefault`). A side that sent nothing for an Interval now pings though it receives, so its peer hears from it at least every Interval; that ping waits for no answer, so a dead peer is detected exactly as before (Interval + Timeout after its last frame). Wire effect: one small ping per Interval from a side that only receives; no format change. `TestReceiveOnlySideKeepsItsPeerAlive` (failed before), `TestReceiveOnlySideStillDetectsADeadPeer`; spec/Liveness.tla `tx`, `Send`, invariant `HeardEvery`, mutant `recv-idle-only` (the old rule); code mutant `live-recv-idle-only`; `TestLivenessFollowsTheModel` replays the regenerated `live-*` behaviours. Migration: none.

- pathswitch: `Conn.Progress` (added): a session whose stream died waits for the next one (the detach bound, `Config.Detach`) only while it has no progress; each `Progress` call (the caller's: a record or chunk of bytes the path bringing the next stream delivers for this session before its OPEN, such as a relay's backlog ahead of it) restarts the bound, so the session gives up (`ErrDetached`) after `Detach` with no progress, never a fixed time after its stream died. The anonymous share's direct-to-relay move at 20 % relay loss failed at 30 s although the relay was delivering. A caller that never calls `Progress` keeps the old bound. Abort's and Close's waits are unchanged (`TestHandoverProgressOutlivesDetach`, `TestHandoverNoProgressGivesUp`; spec/DirectPath.tla `HandoverGiveUp`, mutant `handover-total-bound`; code mutant `handover-ignores-progress`). Migration: none.

- simnet (added; test support, outside the v1 API promise): link's seeded in-memory network simulator, until now `internal/simnet`, is the public package `github.com/nfltr/link/simnet`, so the tests of a program built on link can run on the same simulator inside a `testing/synctest` bubble with no real clock: `Pair` (both ends of a stream connection with seeded delivery, delays, cuts and resets, driven by `Net.Step`), `NewDatagrams` (a datagram network of `Socket`s with seeded loss) and `Seeds`. Standard library only. It may change in any release without a major version. Migration: none; no library code changes.

- Wire: `FeatureChain`, `FeatureEndAck` and `FeatureGrow` (bits 1-3) are required (`TestDrainAtItsDeadlineClosesTheConnection` now holds the cut's ABORT in its write, so that its connection close at the 2 s bound stays tested: code mutant `cutend-no-close`). A peer whose hello or reply lacks any of them (a link before v0.14.0) is refused at the handshake with `ErrHandshake`, naming the side and the missing bits; a listener closes without a reply (WIRE.md section 6, `TestHandshakeRefusesAPeerWithoutRequiredFeatures`, vector `hello-without-required-features`). Every connection answers opens, acknowledges ends and grows windows; the paths for a connection without them are deleted: the plain open (frame type 3, now a protocol error), close code 2 in place of a refusal's abort, and `CloseWriteSync` waiting for the next hop only. API: `Session.Answers` and `ErrNoAnswers` are deleted (always true and never returned), and `Answers` leaves `peerlink.ChainSession`. Migration: drop calls to `Answers()`; `Answered` returns nil, an `*Abort`, or the session's end. spec/Link.tla loses its `Chain` constant (every configuration had it TRUE). `testdata/v2_session.golden`, `v2_chain_session.golden` and `wire_vectors.json` are re-recorded with the required bits (the open vectors become chain-opens; `open`, `open-no-header`, `open-header-too-long` and the three `*-without-feature` vectors are deleted). Tests that ran only a connection without the bits (`TestChainMixedLegs`, `TestServerTakesAHelloWithoutFeatures`, the v0.13 case of `TestWindowGrowsOverALongPath`, `FuzzRecvV2`'s check for chaining frames on such a connection) are deleted.
- peerlink/quiclink: `ALPNEndAck` (`peerlink-chain-endack`) is the only application protocol: `ALPN` (`peerlink`) and `ALPNChain` (`peerlink-chain`) are deleted, with the sessions that answered no opens and the `CloseWriteSync` that was `CloseWrite` on them, and `Session.AcksEnds` (always true now). A listener without `NextProtos` offers `ALPNEndAck` only; a dialler sets `NextProtos: []string{quiclink.ALPNEndAck}`. Migration: drop `ALPNChain` and `ALPN` from your `NextProtos`; a peer before end acknowledgements (quiclink v0.7.0) no longer connects. The old-peer tests (`TestChainQUICOldPeer`, `TestEndAckOldPeer`, `TestConformanceWithoutChain`, `TestConformanceWithoutEndAck`) are deleted.
- WIRE.md section 14 records what the wire leaves to the layers above (auth_method 128-255, the auth bytes, open headers, session data, abort codes from 1024, session ids that begin with `_`) and how a credential larger than the hello's 4096 bytes travels: in a session once bound, as the layer above's protocol. No wire change. A dialer whose `Authenticator` returns more than `MaxAuth` bytes still fails before it writes a byte; its error now says so and names that way out (`TestClientRefusesAuthPastMaxAuth`).
- Fuzzing (no library change): `make fuzz-nightly` runs every fuzz target for 3 minutes in one job, a CI runner's nightly pass; a failing target now prints its crasher's input in the log, so a CI log alone is enough to commit it as a seed (`fuzz-short_test.sh`). The v1.0 criteria are now 15 minutes per target on the v1.0 commit and the nightly pass (README, Maturity).
- API record (test only, no library change): `TestAPIGolden` holds the exported declarations of link, peerlink, peerlinktest, quiclink and pathswitch to `api/exported.txt`, so any change to the exported API fails `go test` until the file is updated with it (`LINK_UPDATE_GOLDEN=1 go test -run TestAPIGolden .`); `make check-api` still checks the change since the last release.
- Tests (no library change): `make check-clockpar` (in check-fast and `make ci`) fails on a test calling `time.Sleep`, `time.After`, `time.NewTicker`, `time.NewTimer` or `time.Tick` without `//realclock: <reason>` (a real socket, the kernel or quic-go), and on a `Test` whose first statement is not `t.Parallel()` without `//serial: <reason>`. Today's offenders are listed in `scripts/clockpar-baseline.txt`, which may only shrink.
- quiclink: a Node's listener answers a packet for a connection it no longer holds with a QUIC stateless reset (RFC 9000 section 10.3), so the peer closes at once. A dialer whose handshake finished on its side while its Finished was lost past the listener's handshake timeout held a connection the listener had dropped, until its own liveness bound (15 s at `LivenessDefault`), then fell back with every byte. A Node's own Transport now has a random `StatelessResetKey`, kept for its lifetime; a caller's `Config.Transport` should set one too. quic-go fork `v0.63.1-nfltr.13`: a packet of 42 bytes or less (the dialer's keep-alive PING) is answered with a reset one byte shorter, where none was sent before. `TestDroppedHandshakeResetsTheDialer` (failed before, both without the key and on the fork's `v0.63.1-nfltr.12`). No wire change.
- quiclink and soak: quic-go fork `v0.63.1-nfltr.13` (was a pseudo-version of its fix, and `v0.63.1-nfltr.11` in soak): `CancelRead` wakes a `Read` waiting for the reliable bytes of a RESET_STREAM_AT. No link code change.
- peerlinktest (test tooling only, no library change): `Proxy.Pipes` lists a connection from the Proxy's accept, before it dials the target, so once the target accepted it (a connection whose dial failed is listed ended). It listed it only after the dial returned, so a test's `Pipes` right after its target's `Accept` could read none (`TestProxyPipes`, "pipes []" on Linux CI under -race; `TestProxyPipesListedOnceTargetAccepts` failed every run before). `TestProxyPipes` again requires both directions from its first look.
- Spec traces (no library change; the linktrace build traces each pathswitch `Conn.Close` with what it returned): `spec/TraceDirectPath.tla` checked no line after a reset of a direction already clean (the check jumped to the trace's end), so data, ACKs, a second reset or a nil Close after it went unchecked. It now checks each such line (`PostStep`, `CloseTells`); seven fixtures `spec/traces/path-*-after-reset` (one per property, each accepted before) are rejected, every recorded pathswitch trace still accepted.
- Go version: link and pathswitch need Go 1.25 (was 1.27), quiclink and linkvet 1.26 (their golang.org/x and quic-go dependencies' floor); no module names a `toolchain` any more, so building with an older installed Go no longer downloads a newer one. Each `go` directive carries its reason above it; CI runs every module at its floor and at the newest Go (`scripts/check-go-floor.sh`, `check-go-floor_test.sh`). No code change.
- `Pool.Open` racing `Pool.Close` fails `net.ErrClosed` (link audit L5): an Open whose OPEN went after Close began returned its session with no error on a connection Close had found idle and was shutting, so the session failed at its first use. `Pool.Close` also ends the dials in flight: Open's and Drain's dials ran on their caller's ctx only, so a dial or handshake the peer never finished held its connection and kept the Open or Drain blocked past Close (forever on a ctx with no deadline). `TestPoolOpenRacingCloseFails`, `TestPoolCloseEndsTheDialsInFlight` (both failed before); code mutants `pool-place-after-close`, `pool-dial-outlives-close`; spec/Pool.tla mutant `place-after-close`.
- A data-loss fix (link audit): `Pool.Drain` whose ctx ended closed its old connections at once, so the tail and CLOSE of a session that had ended there, still buffered behind a write in flight, never went out: the peer read `link: connection closed` though the session's Write and Close had returned nil. It now ends them as `Mux.Drain` does (the drain's cut: what is buffered is written first, within 2 s). No wire change (`TestPoolDrainEndKeepsEndedSessionsTails`, code mutant `pool-drain-end-closes`; spec/Link.tla `CutLosesNoEnd` already held for the cut).
- peerlink/quiclink, a data-loss fix (link audit): a draining Node's DONE closed the peer's connection while a session the drainer had opened, written and closed was still being accepted there (or its frames still on the way): the peer read none of it, the opener's Close and Drain returned nil. The peer now counts a stream from the moment it arrives, the drainer sends 'N' and the count of streams it opened before its DONE, and the peer closes only once every one arrived and ended (HTTP/2 and HTTP/3 GOAWAY's last stream ID). Wire: a new control frame 'N' (varint); a peer before this one reads its varint as control bytes. `TestDrainKeepsAnUnacceptedSession` (two stages, failed before). The count is decimal digits and ';', which a peer older than 'N' skips, so it still reads the DONE (as a varint its bytes could read as an answer and swallow the DONE: TestDrainCountIsInvisibleToAnOldPeer).
- pathswitch: `Conn.Close` returns nil only for a clean end (the peer holds every byte and the END), else why not (`ErrReset`, `ErrDetached`, ...): it returned nil after resetting the session (peer gone, peer's reader stalled past Detach, peer aborted), telling the writer its bytes arrived (LOSSAUDIT L1; `TestCloseReportsAReset`, code mutant `close-reset-nil`).
- quiclink: `Config.ConnWindow` (added; nil keeps today's fixed connection window of 16 `Window`s): set, a connection's receive window starts at `Window` and grows to `MaxWindow` as a session's does, each growth asked of the hook first (quic-go's `AllowConnectionWindowIncrease`): a relay's one receive budget over every connection (relay-core's share relay, `spec/QUICBudget.tla` there). Migration: none. `TestMaxWindowAutoTunes`.
- API record (no code change): v2.1.113 tagged v0.14.6 before this round's merge, so `make check-api` now holds the entries below to v0.14.6: `api/link-v0.14.6.txt` lists the GOAWAY reason API (`GoAwayReason` and its codes, `GoAwayError`, `MaxGoAwayText`, `Mux.DrainReason`) and peerlinktest's `Proxy.Pipes` and `PipeStats`, each in its entry below.
- Soak (test tooling only): a run of one config alone (`SOAKONLY`, a replay) no longer counts toward the 24 h: its summary records `only`, and `make check-soak` counts it among the other passing runs (`TestCountsLinuxAndDarwin`).
- Soak (test tooling only, no library change): a run's first dead peer outside a fault window writes its diagnostics beside the summary (`<summary>-silent.txt`, named in the summary's `diagnostics`, printed by `soak-par.sh` with a failed run): goroutine stacks, each session's bytes and last read and write, and the TCP proxy's pipes (SOAK.md "What fails it"; `TestDiagnoseSilent`, in `make check-soak`). peerlinktest: `Proxy.Pipes`, each relayed direction's bytes read and written, last read and write, and state (`TestProxyPipes`).
- Soak (test tooling only): `make check-soak` counts seeded, growing-window passes on macOS as well as Linux toward the 24 h, and prints each counted run with its platform (`TestCountsLinuxAndDarwin`).
- peerlink: a listener no longer takes a dialer whose hello waited unread while the listener's process did not run for a silent one. `Serve` bounded each accepted handshake with a deadline on the connection at the dead-peer bound (`DeadAfter`), which fails a read past it before it looks at the socket, so a process starved past the bound closed a dialer whose hello had arrived, and the dialer read "handshake failed: reading the listener's reply: EOF" (peerlinktest `DeadPeer` on a Linux CI host at load 141-216 on 16 CPUs). As for liveness (spec/README.md "Starvation"), the bound's fire is now a look and the handshake is cut a quarter interval later: a dialer that sends nothing is closed after `DeadAfter` + Interval/4 (4.875 s with `LivenessFast`, 16.25 s with the default; was `DeadAfter`). No wire change (`TestServeHandshakeSurvivesStarvation`).
- Defect (a stated bound broke in a release): since window growth (v0.14.0) a chain's stalled far reader may hold more than the 3.5 MiB that README.md stated for three links at the default windows: a hop's reader keeps up while its onward link has credit, so the windows behind it grow (the soak measured 5.0 MiB, then 7.0 MiB). The bound is now stated as what the growth rule allows: from the far end back, a link's window grows past its size w only once its reader took more than the sizes it has had less w/2, and the hop before it took at most that plus w plus one 256 KiB batch; 7.5 MiB over three links at the defaults (`Window` 1 MiB, `WindowMax` 16 MiB), links x `Window` + hops x 256 KiB with fixed windows (README.md "Chaining", docs/design/chaining.md section 3). No code or wire change. Tests: `internal/chainbound` computes it (`TestInFlight`, `TestChainBoundDefaults` pins 7.5 MiB); the simulator checks it (`TestSimChainBound`, a chain of 2-3 links with growing windows; `TestSimChainBoundWitness` sees the old fixed-window bound fail); `TestChainStalledFarReader` and the soak's chain-3hop check it, and the soak's chain runs growing windows again (`make check-soak` counts only those runs: `chain_windows` "grow").
- Soak (test tooling only, no library change): every fault's time and kind comes from a seed (`make soak SEED= HOURS= EPOCH=`; the summary records the seed and each epoch's plan): cut, fin, path move (QUIC), session reset, stall, delay, throttle, then a black hole or a GOAWAY drain; the chain's middle-link fault, in-flight measure and end too (`TestPlanReplay`). `make soak-nightly` runs several seeds at once (a Linux runner's idle fill); `make check-soak` reports the recorded runs' clean hours (`soak/results`, `scripts/soak-record.sh`). `make soak SOAKTIME=` is now `HOURS=`. peerlinktest: `Proxy.Stall`, `Delay`, `Fin`, `UDPProxy.Stall`, `Delay` (`TestProxyStallDelayFin`, `TestUDPProxyStallDelay`), and `Liveness(t)`: the conformance cases bounded by `DeadAfter` (DeadPeer, Cut, Reconnect) run on `LivenessFast`, the others on `LivenessDefault` (quiclink's StuckReader idle-timed out under -race on a starved VM; `TestLivenessByCase`). Its finding (SOAK.md "Findings") is the defect above, fixed.
- A GOAWAY says why (WIRE.md section 9): its reason field is `0xFF`, a code (`GoAwayReason`: unknown, normal, shutdown, drain, move, replaced, revoked, protocol_error, idle) and up to 256 bytes of UTF-8 text (`MaxGoAwayText`). `Mux.DrainReason(ctx, reason, text)`, new; `Mux.Drain` sends `GoAwayDrain`. After either side's GOAWAY, `Open` fails with a `*GoAwayError` (the peer's reason, `Remote`, else this side's), still `errors.Is(err, ErrGoAway)`. Compatible both ways: an older peer reads the new field as the free text it skipped before; a GOAWAY from an older peer, or with a code not known here, reads as `GoAwayUnknown`, never an error. A wire change: the link soak restarts (spec/Link.tla `GoAwayReasonRead`, mutants `goaway-reason-dropped`, `goaway-reason-mixed`; `TestDrainReasonReachesThePeersOpen`, `TestGoAwayReasonField`, vectors `goaway-why`).
- pathswitch: `PeerEnded`, new: the peer's END came, so `Close` ends the session at once; a caller that ends the transport after its `Close` waits for `Done` first, else its ACK of that END may not go out (nfltr `cat pipe` and nfltr-pipe exited 6, "the peer did not acknowledge the stream's end", when the serving end exited right after its Close; relay's direct conn; `TestPeerEnded`). No wire change.
- Spec and tests only: spec/DirectPath.tla models the client's own network change (`NetChange`: both paths die at once, the client does not know), its monitor's re-check (`ReCheck`: the relay redialled, one re-punch) and the timers' notice without one (`Expire`); `NetPunchBound`, `NetDirectAgain`; `DirectPathNetChange.cfg`, `DirectPathNetChangeTimers.cfg`; mutants `no-recheck`, `recheck-relay-only`, `recheck-storm`; traced by pathswitch's `TestNetChangeReCheck`, `TestNetChangeTimers` (the code is relay's client SDK). No code or wire change.
- pathswitch: an ACK counts the peer's END only once this end took it on the current stream or the OPEN/RESUME that opened the stream counted it. An END taken, then a move before the program read it (its OPEN/RESUME without the END, which the peer sends again there): the ACK once the program read it exceeded what the peer had sent on the new stream, and the session reset ("pathswitch: protocol error: ACK(2797), sent 2796", nfltr `TestGroupDial`'s e2ee dial on the direct path); it now waits for that END. No wire change (spec/DirectPath.tla `AckSent`, mutant `ack-end-unsent`; `TestEndReadAfterMove`).
- A far end acknowledges its peer's end (ENDACK) once its program read it: its reader's io.EOF, or a Close after every byte read; no longer when its Mux receives the FIN, after which the program may still fail. A clean `CloseWriteSync` now says the far program read the whole stream; a far end that resets after the FIN arrived, or closes with a byte unread, ends it with `ErrReset` (nfltr-pipe exited 0 while its peer's receiver failed after arrival: pipe `TestReceiverStopsAfterArrival`, 200 of 200 red on the VM before). A far program that neither reads its end nor closes for the idle bound (30 s) now gets the sender `ErrEndAckIdle`. A hop passes the far end's ENDACK on before its whole close (`TestJoinPassesTheEndAckBeforeTheClose`). No wire change: a peer that acknowledges at receipt (v0.14.0 and older) still ends a new sender's wait, with the weaker guarantee (spec/README.md "The end read by the far program"; spec/EndAckLeg.tla, spec/RelayedClose.tla `ReadTruth`, mutant `ack-on-receipt`).
- pathswitch: the END is acknowledged once the application read it (Read's io.EOF) or closed its reading with every byte read, not at receipt; a Close that dropped bytes never acknowledges it and resets the session; an Abort first sends the acknowledgement due; an END sent again after a RESUME is dropped. `Dropped`, new: the session dropped bytes of the peer's unread and can end only reset (a caller Aborts before ending the transport: relay's direct conn) `WaitAcked(Written()+1)` true now means the peer's program read the stream (spec/DirectPath.tla `EndTruth`, mutants `ack-on-receipt`, `close-took-end`; `TestEndAckedOnlyOnceRead`).
- pathswitch: `Config.MaxWindow`, the most a session's window grows to from `Config.Window` (0: `Window`, fixed, unchanged). A sender doubles its window while its writes wait on it and a whole window comes back acknowledged within 4 round trips of its stream's (`RoundTripper`, new: quiclink `Session.MinRTT`, new); a stream with no round trip (relayed) keeps its window, and the window never falls. A receiver acknowledges only while its application holds at most its own `Config.Window` / 2 unread (was the window, now the sender's to grow), so a slow reader's session holds what `Window` allows, not `MaxWindow`'s 1.5 times. No wire change (spec/DirectPath.tla `DirectPathGrow.cfg`, 5 mutants; `TestWindowGrowsWithTheReader`, `TestSlowReaderKeepsTheWindow`).
- Tests only: quiclink's auto-tuned window has a trace recorder (`-tags linktrace`, `LINKTRACE_AUTOWIN`; a `quic.Config.Tracer` on both ends, nothing in a build without the tag): `make spec-traces` checks `TestMaxWindowOnALongPath`'s streams against spec/AutoWindow.tla (spec/TraceAutoWindow.tla).
- quiclink: quic-go fork `v0.63.1-nfltr.11`: the default send buffer is 256 KiB (`quic.SocketSendBufferWanted`; was 7 MiB, `SocketBufferWanted`, still the receive default) unless `Socket.SendBuffer` (or a Transport's `SendBufferSize`) asks more, so one connection no longer queues ~5,000 packets (40-55 ms) in the host's qdisc, whose CoDel dropped whole GSO batches; `Node.SocketBuffers` reports it (Linux: 512 KiB, its bookkeeping doubled). ACK processing and loss detection cost the packets acknowledged or declared lost, not the packets in flight (50k in flight: 2.5 us -> 0.3 us per packet). No wire change.
- A session's window grows with the path (`FeatureGrow`, feature bit 3; WIRE.md sections 6 and 7): it starts at `Config.Window` and doubles, up to `Config.WindowMax` (new; default 16 MiB) and within the connection's `Config.WindowBudget` (new; default 64 MiB, the growth summed over its sessions), when its sender waits for credit while its reader keeps up. A waiting sender says so with a window frame of increment 0 (BLOCKED, RFC 9000's STREAM_DATA_BLOCKED), once until its next update; the receiver doubles a window on a BLOCKED read with less than half of it unread and a whole window received since it last grew, and sends the growth with the session's next window update (its receive loop sends nothing). A window never shrinks; a session's end gives its growth back. A fixed window moved one window per round trip: 1 MiB at 20 ms 44 MB/s, now 278 MB/s (`BenchmarkRTTThroughput`, one session over a 20 ms userspace delay; 4 MiB 156 -> 386 MB/s). Toward a peer without the bit (v0.13 and older) windows stay fixed and the wire is byte for byte v0.13's. `ConnStats.WindowGrowths` and `WindowGrown` (spec/CreditGrow.tla, 7 mutants; `TestWindowGrowthRule`, `TestWindowGrowsOverALongPath`, `TestStoppedReaderGrowsNothing`).
- quiclink: `Socket.NoECN` (ECN off for the `PacketConn` socket) and jumbo packets: `MaxPacketSize` up to 8952 (a 9000-byte MTU's; was 1452), the largest packet a Node sends and reads; zero values unchanged. quic-go fork `v0.63.1-nfltr.10`: `Transport.DisableECN` replaces `QUIC_GO_DISABLE_ECN`; a host giving less socket buffer than asked is no longer logged (`SocketBuffers` reports it; `QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING` deleted); `Transport.MaxPacketSize` (the largest packet read, 0: 1452) and `Config.MaxPacketSize` up to 8952, with jumbo packet buffers and STREAM frames of their own above 1452. No wire change: max_udp_payload_size was always the transport parameter for it (README "Speed knobs"; `TestJumboPackets`).
- quiclink: `Config.MaxWindow`, the most a session's stream window grows to from `Config.Window` (quic-go's auto-tuning, while the reader keeps up; 0: `Window`, fixed, unchanged). quic-go fork `v0.63.1-nfltr.10`: the congestion window's cap is 65,536 packets (was upstream's 10,000: 14.5 MB at 1452 bytes) and a stream's frame sorter allows as many gaps (was 1000: with the larger cap a loss burst closed the connection, "too many gaps in received data"). One Helsinki -> Singapore connection (260 ms) stopped at 0.35 Gbit/s, 11 MB in flight, whatever its windows (now 0.99, 4 connections 1.20 -> 1.71): the fork's `TestBulkUploadOnLongFatPath` (1 Gbit/s, 260 ms) 349 -> 977 Mbit/s. A connection still buffers 16 Windows at most; a session at most `MaxWindow` unread (spec/AutoWindow.tla `MemoryBound`; `TestMaxWindowAutoTunes`; docs/performance.md "quiclink: one connection on a long fat path").
- quiclink: on a path with more holes open than 64 a late packet is acknowledged, not resent. quic-go fork `v0.63.1-nfltr.10`: an ACK reports first the ranges holding a packet received since the last ACK (also one the 64-range history dropped), then the highest others, 64 in all; a packet arriving below the lowest range kept was dropped at once and never acknowledged, so its sender declared it lost. Helsinki -> Singapore, 4 connections: 0.8-3.3 % of the packets resent -> ~0, send CPU -6 %; the fork's `TestBulkUploadOnReorderingPath/bbr/many-holes/ackfreq` 9,977 -> 3 of 215k declared lost. The fork's `-tags quicacktrace` Ack lines carry their ranges (`rs`), checked by `make spec-traces` (`ackranges`) against spec/TraceAckRanges.tla; a sender loss trace by cause (`QUICLOSSTRACE`). No wire change (spec/AckRanges.tla `ReportedOnce`, mutants top-k, top-first; docs/performance.md "quiclink: ACK ranges on a path with more holes than 64").
- pathswitch: a DATA payload is read in place from the stream's reader, not copied into a frame buffer first (docs/performance.md).
- quiclink: every QUIC speed knob a typed `Config` field (link 1.0 gate item 8c), zero values unchanged: `Congestion` (`CongestionBBR`, the default, or `CongestionReno`), `NoPacing`, `MaxPacketSize` (1200-1452; 0: 1452), `Socket` (`ReceiveBuffer`, `SendBuffer`, `NoGSO`, `NoGRO`, for the `PacketConn` socket; a Transport's or Dial's socket takes the fork's new `quic.Transport` fields), and `Node.SocketBuffers` reports the buffers the host gave. quic-go fork `v0.63.1-nfltr.9`: `Config.DisablePacing`, `Config.MaxPacketSize`, `Transport.ReceiveBufferSize`/`SendBufferSize`/`DisableGSO`/`DisableGRO`; the `QUIC_GO_DISABLE_GSO` and `QUIC_GO_DISABLE_GRO` environment variables are deleted. No wire change (README "Speed knobs").

- quiclink: on a path reordering past the Reordering Threshold the ACK rate stays one per 10 packets. quic-go `v0.63.1-nfltr.8`: once a spurious loss turns a side's packet threshold off (upstream's adaptive reordering), it sends a second ACK_FREQUENCY (sequence 1) asking for Reordering Threshold 0, so its peer stops acknowledging deep-late packets and holes at once; those ACKs sped no loss detection with the threshold off. quiclink v0.8.0's single request left 2 of 3 one-connection transfers Helsinki -> Singapore at 0.30-0.35 ACK packets per data packet and 11.5-13.8 / 14.0-14.3 CPU s per GiB; the fork's `TestBulkUploadOnReorderingPath/bbr/deep-reorder/ackfreq` (up to 40 places late) 0.355 -> 0.096 at the same rate. No wire change (the frame's sequence numbers are the draft's update) (spec/AckFrequency.tla `AckFrequencyDeep.cfg`, mutant `no-update`).
- quiclink (v0.8.0, a wire hard cut): a Node uses QUIC's ACK Frequency extension (draft-ietf-quic-ack-frequency-14, the AckFrequency field of the quic-go fork's `quic.Config`): it asks each peer for `Config.Acks` (`AckPolicy`; zero: `DefaultAckPolicy`, an ACK every 10 packets, none for reordering within 10 places, a quarter of the min RTT) and takes the reordering threshold as its packet threshold. It refuses a peer that does not advertise `min_ack_delay` (close code 4, `CodeNoAckFrequency`, `ErrNoAckFrequency`): no RFC 9000 fallback. The fork's receiver-only decimation acknowledged every packet that arrived below its last ACK, so on a reordering path the ACK rate followed the reordering (Helsinki -> Singapore: 0.15-0.36 M ACKs per GiB, a third of both ends' CPU); the fork's `TestBulkUploadOnReorderingPath` (30 % of packets up to 10 places late) 0.39 -> 0.10 ACK packets per data packet at the same rate. quic-go `v0.63.1-nfltr.7` (also its receiver's trace recorder, `-tags quicacktrace`, checked by `spec/TraceAckFrequency.tla`) (spec/AckFrequency.tla; `TestNodeAsksForAckFrequency`, `TestRefusesPeerWithoutAckFrequency`).
- quiclink: `Config.Conns`, connections per peer (default 1, unchanged): `Open` puts a session on an idle dialled connection, else dials another while there are fewer, else the least loaded; a further dial that fails leaves the session on the one there is. quic-go's loop is per connection, so a bulk transfer over several sessions gets a core per connection at both ends; `BenchmarkConnsCPU` compares one shared socket with a socket each (`TestConnsPerPeer`; link 1.0 gate item 8a).
- Tests only: quiclink `TestThroughputAfterBurstTheOtherWay` judges the sender's congestion window (`ConnectionStats.CongestionWindow`), not its rate against a fresh path's: on a starved host the rates are the CPU each flow got, and two identical fresh paths moving data at once fell below half of each other in 3 of 10 runs under `make test-under-load` on the Mac and 2 of 20 on the build box, whose loaded rates (0.2-0.9 MB/s) overlap a broken sender's. After the other side's burst the window must be at least the fresh one (what the burst's acks did, which a stall delays but does not change); a BBR that counts app-limited samples toward full bandwidth (mutant) leaves 8 KB (0.13 MB/s against 19.6 on a fresh path) and fails it.
- Tests only: quiclink `TestThroughputReorderedPath` and `TestThroughputAfterBurstTheOtherWay` measure their floor (the same path without reordering; a fresh session on an identical path) in the same window as the rate it bounds, both sessions moving data at once: measured seconds apart, a load burst during one measurement alone failed 4 of 20 runs each under `make test-under-load` (`PKGS='-C <module dir> .'` now runs a nested module's packages).
- Tests only: quiclink's test PKI (made once per test binary) is valid for 30 days, as soak's: valid for an hour, it expired in the 62nd minute of a `-count=20` loop under load and every later TLS test failed (`TestPKIOutlivesTheTestBinary`).
- quiclink: quic-go fork `v0.63.1-nfltr.5`: on Linux receive uses UDP GRO (split back into packets in order; `QUIC_GO_DISABLE_GRO` turns it off) and a GSO batch holds up to 44 full-size packets (was 14); `SocketBuffers` reports the socket buffers the host gave.
- pathswitch: the send and receive buffers are rings: no slide of the unacknowledged bytes per acknowledgement (34 % of a 1.8 Gbit/s sender's CPU at a 16 MiB window), one copy in and out per byte whatever the window; bytes and positions unchanged (`TestRingMatchesASlice`; docs/performance.md "pathswitch: the send and receive buffers are rings").
- quiclink: a Node's connections use BBR (quic-go fork `Config.CongestionControl`), not NewReno, whose window a long path's random loss holds at a few packets: the Helsinki -> Singapore direct transfer (260 ms, 0.04 % of datagrams lost) ran at 3-35 Mbit/s and never recovered; simulated (300 Mbit/s, 260 ms, 0.05 % loss, 16 MiB window) 2.9 -> 191 Mbit/s (medians of 6). The fork also stops pacing ACK-only packets, so a receiver on a reordering path sends its MAX_STREAM_DATA (30 % of packets up to 10 places late: 204 -> 293 Mbit/s). quic-go `v0.63.1-nfltr.3.0.20261121073520-3fae9562c1d8` (`TestNodeUsesBBR`; the fork's `TestBulkUploadOnReorderingPath`; docs/performance.md "quiclink: BBR").
- A far end's clean whole close no longer fails the wait for an end of a stream that carried no byte (`CloseWriteSync` returns nil; a hop acknowledges such an end instead of resetting it): nothing of an empty stream can be lost, as a TCP close in FIN_WAIT_2 still ACKs a bare FIN. With a byte written it is still `ErrReset` (ENDACKTRUTH). relay-core `TestConnIsANetConn/BasicIO` read its second Close as a reset since v0.13.1 (spec/EndAckLeg.tla, spec/RelayedClose.tla `NoFalseReset`, mutant `close-resets`).
- quiclink: the same over QUIC. A clean `Close` says 'C' before its 'A' on an `ALPNEndAck` connection's control stream (an older peer skips the 'C' and reads a reset, as before), so `CloseWriteSync` of a stream that wrote no byte returns nil after the peer's clean close, also when the peer's STOP_SENDING (`CodeClosed`) reached it first; `CloseWrite` then returns nil too, and `Close` after the peer's clean close returns nil, as link's (it returned quic-go's "close called for canceled stream": x/net/nettest BasicIO and PingPong failed, `TestSessionIsANetConn`). A `Reset`'s 'A' and a stream with a byte written still read `ErrReset` (spec/EndAckLeg.tla Kind quic `NoFalseReset`, mutant `close-resets`).
- peerlink: a joint's held end (the other side's clean end, held while the joint's sync of its app's FIN waits for the next hop's receipt) runs on its own goroutine once the receipt came, no longer inside `CloseWriteSyncReceived`'s callback. Onto a quiclink session (a QUIC far end acknowledges at its app's read) the held end's `CloseWriteSync` waited for an app that reads only once its own `CloseWriteSync` returned, which waited for this sync to return: the agent's `CloseWriteSync` failed with `ErrEndAckIdle` after 30 s (quiclink `TestEndAckRelayedCloseSequentialApp`; spec/HopHold.tla `HopHoldSeq.cfg` `NoStuck`, mutant `hold-in-receipt`).
- peerlink: a joint of a link session and a conn that syncs its end too (a quiclink session: a QUIC far end) holds the session's end while its app's end syncs onto the session, also before the session ended whole (the joint's own CloseWrite still to come). It passed it with a sync of its own and no hold, so an app reading beside its `CloseWriteSync` could read the peer's EOF while its own FIN was still at the joint (spec/HopHold.tla `HopHoldConc.cfg` `HoldTruth`, mutant `sync-no-hold`; `TestJoinHoldsAnEndOntoASyncingApp`, quiclink `TestJoinHoldsOntoAConcurrentQuicApp`).
- peerlink: `Join` takes a conn with an `Unwrap() net.Conn` method for the link session it wraps (followed through every `Unwrap`): a wrapper that counts or budgets a session's bytes (relay-core's metered conn, a budgeted nf1 leg) no longer hides the session from a joint's rules. Hidden, its end onto a conn that syncs it (a quiclink session) passed unheld (the LINKHOLD2 fix missed it), and its connection's end went unwatched, so an idle client after the peer's FIN waited for ever once the link connection died. Its bytes and its end still go through the wrapper's own methods. No new exported name (`TestJoinHoldsAnEndOntoASyncingApp/wrapped`, `TestJoinLostWhileTheClientIsIdle/wrapped`, quiclink `TestJoinHoldsOntoAConcurrentQuicApp/wrapped`; spec/HopHold.tla unchanged: the bug was the classification, not the design).
- `Session.CloseWriteSync` beside `Session.Close` returns at once (`io.ErrClosedPipe`): it waited out the ENDACK idle bound (30 s, then `ErrEndAckIdle`), Close having ended the session's waits before closeWrite registered its own (`TestCloseWriteSyncRacingCloseReturns`; found by `TestSessionAPIPairs` under `-race`).
- A `WriteTo` (or `io.Copy`) of a session `peerlink.Join` took returns an error and takes nothing, as a `Read` does; a `Join` of a session a `WriteTo` reads ends at once. Both popped the session's queue, so the joined session missed bytes (spec/SessionRead.tla `SessionReadPumpWriteTo.cfg` `PumpAlone`, mutant `writeto-beside-pump`; `TestSessionWriteToBesidePumpRefused`).
- Tests only: every pair of `Session` calls the docs let run at once that no test raced is raced by `TestSessionAPIPairs` (table: spec/README.md "Session API pairs"); `FuzzSessionAPI` drives a session's API from several goroutines against a reference model.
- Tests only: quiclink `TestJoinsHoldOntoASequentialQuicApp`, two joints with a QUIC far end app, recorded for spec/TraceHopHold.tla (`AppRead` logged by quiclink under `-tags linktrace`, `internal/linkhook`; `make spec-traces` `hopholdquic`); no API change.
## v0.13.1 (2026-11-21): a close is no end acknowledgement

- `Session.CloseWriteSync` (FeatureEndAck) never reports a dropped tail
  as delivered: when the peer closes the session whole (close code 0)
  before this side's half close reached it, the wait ends with
  `ErrReset` (before: nil), as quiclink's 'A' does; so does a
  `CloseWriteSync` after such a close (before: a Sync's nil). A hop
  whose onward peer closed first resets the source session instead of
  acknowledging its end (`Session.Close` on a `Config.Hop` connection).
  No API change: the error is behaviour. WIRE.md section 13 (no byte
  changes). An older hop still acknowledges such an end. See spec/RelayedClose.tla `CClose` and spec/EndAckLeg.tla
  `RClose` on link, mutant `close-acks` (`CloseTruth`, `AckTruth`);
  guards `TestEndAckFarEndCloseBeforeFinFails`,
  `TestEndAckFarEndClosedFirstFails`, `TestEndAckPeerClosedWholeFirstFails`.
- `peerlink.Join` closes a session whole only once it passed on the
  ENDACK of that session's own end: the held end of a session both
  halves had closed (two far ends half-closing crossing, one of them
  behind a wrapper as relay-core's metered agent session) closed the
  other session at once, before the joint's other direction passed its
  ENDACK, and since the entry above its peer read that close as a reset
  (nfltr-pipe's relayed listener exited 6 after a clean end). Now it
  half-closes a conn without end acknowledgements and leaves the close
  to the joint's end. See spec/HopHold.tla `CloseAfterAck`,
  mutant `close-at-end`; guard
  `TestHopClosesASessionOnlyOnceItsEndIsAcknowledged`.
- Docs name only what exists (docs/v1-api-review.md "Round 2"): 23 doc comment references and 4
  README and SECURITY.md lines still named what v0.13.0 removed or unexported
  (`Pump`, `Sync`, `WriteBuffers`, `Flush`, `FeatureChain`,
  `Mux.OpenChain`, `Conn.SendMsg`, `link.Join`, `Session.Abort`, ...);
  `TestDocsNameNoGhosts` now fails on a doc comment that names an
  unexported identifier, a member its type lacks, or a name api/*.txt
  records as removed. The package doc's and the README's errors list
  `Session.Answered`, `Session.CloseWriteSync` (`ErrEndAckIdle`) and
  `ErrDrainDeadline`; `Mux`, `Pool` and `peerlink.Node` say they are
  safe from any goroutine and what a second `Close`/`Drain` returns
  (`TestCloseTwice`). No API change.

## peerlink/quiclink v0.7.0 (2026-11-21): end acknowledgements

- End acknowledgements: ALPN
  `peerlink-chain-endack` (`ALPNEndAck`, chaining included), offered
  first by a listener without NextProtos; on it `Session.CloseWriteSync`
  returns nil only once the far end read every byte and the FIN, through
  any `peerlink.Join` (`HoldEndAck`, `AckEnd`; `CloseWriteSyncReceived`
  reports the next hop's receipt, where a join's hold ends), as link's
  FeatureEndAck. The control stream carries 'R', 'E' and 'A' with a
  stream id (README "Wire"). `AcksEnds` reports the negotiation; with an
  older peer `CloseWriteSync` is `CloseWrite`. Migration: a dialler adds
  `quiclink.ALPNEndAck` first to its `NextProtos`. spec/EndAckLeg.tla
  (Kind quic, mutant `close-acks`); `TestEndAck*`.
- `Session` no longer embeds `*quic.Stream`: the
  embedding put the whole stream API of the quic-go fork into quiclink's
  (`CancelRead`, `CancelWrite`, `Context`, `Peek`, `SetPriority`,
  `SetReceiveFinalSizeCallback`, `SetReliableBoundary`,
  `SetSendWindowCallback`, `StreamID`, `TryWriteAll`, `WriteWithLimit`
  and the `Stream` field), so a quic-go upgrade could break quiclink's
  API, and a caller's `CancelWrite` or `Stream.Close` bypassed the
  answer and the end acknowledgement the session keeps. `SetDeadline`,
  `SetReadDeadline` and `SetWriteDeadline` are the session's own now.
  Migration: none for a caller of the net.Conn, peerlink and datagram
  methods (relay, relay-core: no change); a caller of the stream's own
  methods uses the session's (`Reset` for `CancelWrite`/`CancelRead`).
  `SendDatagram`'s doc says what `MaxDatagramPayloadSize` already meant:
  the largest p that fits, the tag taken off. api/quiclink-v0.6.0.txt.
- peerlink: a join ends its hold at the receipt of any conn with
  `CloseWriteSyncReceived` (a quiclink session among them), not only a
  `*link.Session`'s (spec/HopHold.tla `hold-until-ack` over QUIC).

## v0.13.0 (2026-11-20): the v1 API cut

The API link v1.0 will freeze (docs/v1-api-review.md,; done
in). The wire is unchanged: version 2, byte for byte
(`TestWireVectors`, `TestV2Golden`). Incompatible changes, with the
migration:

- `Conn`'s frame API is unexported: `SendData`, `SendOpen`, `SendClose`,
  `SendReset`, `SendMsg`, `SendEndAck`, `Recv`, `Flush`, type `Frame`,
  and `Credit`, `Drained`, `PeerGoAway`, `PeerMaxSessions`, `GoAway`,
  `Err`, `GoingAway`. Its one caller outside link, relay's agent data
  connections, is retired. Carry
  sessions with `Mux`; type `Credit`, `NewCredit`, `AppendWindow`,
  `ParseWindow` and `CheckWindow` stay, for credit over a transport of
  your own. Message frames (type 1) are reserved: link sends none and
  drops one it reads (WIRE.md section 4).
- `Conn.Identity` is deleted: `Server` returns the Identity.
- `MaxSessions` is `DefaultMaxSessions`.
- `Mux.Open(ctx, header)`: ctx carries the session's path
  (`ContextWithChain`; a `Route` passes its ctx on); `Mux.OpenChain` is
  deleted. Migration: `m.Open(h)` is `m.Open(ctx, h)`;
  `m.OpenChain(h, c)` is `m.Open(link.ContextWithChain(ctx, c), h)`, and
  in a Route `onward.Open(ctx, in.Header())`.
- `Join`, `Session.Pump`, `WriteBuffers` and `Sync` are unexported;
  `peerlink.Join` and `peerlink.Forward` splice sessions (peerlink
  reaches link's through an internal package). `CloseWriteSync` stays:
  the relay SDK's conns (`nfnet`, `tlsend`) and relay-core's metrics
  call it through an interface, for the clean end spec/RelayedClose.tla
  checks (the review's "only peerlink calls it" missed them).
  `CloseWriteSyncReceived` stays exported next to it:
  a join's hold ends at the next hop's receipt (spec/HopHold.tla).
- `FeatureChain` and `FeatureEndAck` are unexported (WIRE.md section 6
  names the bits; every link side announces them).
- `Session.Abort(code, msg)` is deleted: `AbortWith(&link.Abort{Code:
  code, Msg: msg})`, the one way (also on `peerlink.ChainSession` and
  quiclink's `Session`).
- The wire limits have constants: `MaxFrame`, `MaxData`, `MaxHeader`,
  `MaxReason`, `MaxSessionsWire` (WIRE.md section 10).
- The presets (`LivenessDefault` and the rest, `LivenessPresets`,
  `NoAuth`, `CertAuth`) are documented do-not-assign; a zero
  `Config.Liveness` and a nil `Config.Auth` are link's own copies, so
  an assignment changes neither.
- WIRE.md: how a version above 2 is negotiated (section 3: a new hello
  version, status 2, a new connection); auth_method 2 is `MethodName`;
  the `ErrV1` vector label is `ErrVersion`; doc.go points to WIRE.md
  instead of repeating it.
- peerlink: `Config.HandshakeError` is deleted (a failed handshake
  closes that connection; nothing reported it but tests).
- peerlinktest: `Within`, `ChainPath` and `NewChainPath` are
  unexported (`Run` and `Pair` are the kit).
- `pathswitch` is a module of its own,
  `github.com/nfltr/link/pathswitch` (v0, tags `pathswitch/vX.Y.Z`), with
  its wire in pathswitch/WIRE.md (no version field: the decision there)
  and test vectors (`pathswitch/testdata/wire_vectors.json`). Migration:
  require it beside link.
- `peerlink/grpclink` is deleted (no consumer); its last release,
  v0.3.3, stays for anyone who pinned it.
- linkvet (v0.1.2): `Mux.Open(ctx, ...)` is not reported for a context
  that never ends (it sends the open and returns; the check is for
  `Pool.Open` and `Node.Open`, which wait).
- quiclink (v0.6.0): `MaxHeader`, `ErrNoDatagrams`, `Probe`,
  `Node.DatagramsDropped` and `Session.TagLen` are unexported, and
  `Session.Abort` deleted (above); its wire is a section of its README.

- pathswitch: a `Conn.Close` waits for a slow, live tail: its wait has no total bound, only `Config.Detach` with
  nothing acknowledged (as `WaitAcked`) and `Config.Linger` with nothing
  heard. Before, it reset the session `Detach` (30 s) after the Close
  whatever the progress, and every frame heard (pings) extended its
  silence. spec/DirectPath.tla mutant `total-bound` (`CloseKeepsLive`);
  guard `TestCloseSlowTailNotReset` (reset at 0.63 s before, clean in
  1.4 s after, Detach 300 ms).

- Two joins whose FINs cross end cleanly: a peerlink
  join held the other direction's clean end until its own
  CloseWriteSync returned at the far end's ENDACK, so with both TCP
  apps half-closing at once each join held the end the other's ENDACK
  waited for, and both apps were reset at the 30 s idle bound
  (`ErrEndAckIdle`) after reading every byte. The hold now ends at the
  next hop's receipt, the ENDACK still waits for the far end; and a held
  end whose session ended meanwhile, passed onto a TCP conn,
  acknowledges it (before, it closed without the ENDACK). New
  `Session.CloseWriteSyncReceived(received func())`: CloseWriteSync that
  runs `received` at the next hop's receipt (a ping with the CLOSE).
  spec/HopHold.tla, mutants `hold-until-ack` and `held-end-no-ack`;
  guard `TestJoinCrossingHalfClosesEnd` (30.1 s reset before, 0.16 s
  after).

- A Read once Pump was called returns an error and takes nothing. Before, Pump's doc alone forbade it: such a Read could
  leave a tail that Pump's next run wrote after newer bytes, out of
  order. A Read that began before Pump ends first, and its tail still
  goes to Pump's writer first. spec/SessionRead.tla
  (`SessionReadPump.cfg`), mutant `read-beside-pump`; guard
  `TestSessionReadAfterPumpRefused`. No exported name: link's only
  caller of Pump (peerlink) never reads a pumped session.
- Trace recorders for `SessionWrite.tla` and `JoinClose.tla`, and Pump
  in `SessionRead.tla`'s: with `-tags linktrace`,
  `LINKTRACE_WRITE` writes a session's writes waiting for credit with a
  write deadline and `LINKTRACE_JOIN` a joint's side closed whole, which
  `make spec-traces` checks (`TraceSessionWrite.tla`,
  `TraceJoinClose.tla`). Without the tag nothing changes.
- Trace recorders for `SessionRead.tla` and `CreditWaiters.tla`: with `-tags linktrace`, `LINKTRACE_READ` and
  `LINKTRACE_WAIT` write each session's read steps and its send credit's
  waits, which `make spec-traces` checks against the models
  (`TraceSessionRead.tla`, `TraceCreditWaiters.tla`). Without the tag
  nothing changes (the hooks compile away). `make bench`: the benchmark set
  nfltr's perf series measures, `-count 6`, for a CI runner's
  `TARGET=bench`.
- `FeatureEndAck` (feature bit 2, frame 11 ENDACK, WIRE.md section 13):
  `CloseWriteSync` to a peer that announced it returns once the far end
  took the session's end, through every join, not once the next hop read
  it (the pong): a far end acknowledges a half close on receipt; a hop
  (`Config.Hop`, a relay) only once its join passed it on and the onward
  peer acknowledged it (`Join`, `peerlink.Join` and both `Forward`s hold
  their sessions' ENDACKs, `HoldEndAck`, and send them, `AckEnd`), and a
  join whose onward peer never took the end aborts the source. Old peers
  and old hops keep the pong. Before, a relayed agent's Close returned
  once the relay had the tail, and a client whose own link stopped
  carrying lost it while the agent exited 0 (pipe
  `TestRelayedEndDropAfterLastByte`).
  spec/RelayedClose.tla, mutants `relay-read-ack`, `sync-hang`; guards
  `TestEndAckWaitsForTheFarEnd`, `TestEndAckFailsWhenTheFarEndIsCut`.
  A peer's clean whole close (code 0) ends the wait with nil (it takes
  no more, as a TCP peer's close); relay-core `TestConnIsANetConn`.
- A wait for the far end gives up once nothing of the session was
  acknowledged for its idle bound, whatever the connection's pings say:
  `CloseWriteSync`'s ENDACK wait after 30 s with no credit returned
  (`ErrEndAckIdle`, the session reset), and `pathswitch.Conn.WaitAcked`
  after `Config.Detach` with no acknowledgement advancing (before, a
  peer that kept answering held it to the caller's bound: the relay
  SDK's direct Close, 10 min; the
  `TestNF1DirectModelBindings` hang).
  spec/RelayedClose.tla `AIdle`, `JIdle`, mutant
  `liveness-counts-as-progress`; guards
  `TestEndAckGivesUpWithoutProgress`,
  `TestWaitAckedLivePeerWithoutProgress`.
- A session whose peer's FIN was read before it failed (the peer's
  reset or abort, its connection's end, this side's own reset) reads its
  bytes, then io.EOF, as spec/LinkSession.tla GEnds and Link.tla always
  said ("a FIN then a reset reads io.EOF"); `Err` and writes still carry
  the failure. `Join` and `peerlink.Join` pass such a tail and half close
  on before the failure (an abort, so the other side's writes fail), and
  a write onto a session that was cut no longer aborts the other side
  while the direction from that session still writes its tail (nor does
  peerlink's watch). Before, a relayed agent that exited (or whose stop
  reset its session) right after the relay held its tail and FIN left
  the client with every byte, then a reset, or a cut tail. See spec/RelayedClose.tla, mutants `fail-drops-fin`,
  `abort-at-write-fail` (and the relay SDK's `close-before-ack`,
  `ack-lost-hang`); guards `TestFinThenFailureReadsEOF`,
  `TestJoinFailureAfterFinDeliversTheTail`,
  `TestPeerFailureAfterFinDeliversTheTail` (each red before). Local
  behaviour only: the wire is unchanged.
- `peerlink`: `EndNotifier` and `SyncsEnd`: `Join` tells a source conn
  with an `EndDelivered` method once its clean end, passed onto a link
  session (`SyncsEnd`), was read by the session's peer
  (`CloseWriteSync`). The relay SDK's accepted relayed conn returns from
  `Close` then (spec/RelayedClose.tla `CloseTruth`);
  guard `TestPeerEndDelivered`.
- A Read beside WriteTo (io.Copy(dst, sess) while another goroutine
  reads) or Pump on one session no longer hands the unread tail of a Read
  out twice, cuts a tail a Read left after it, or reads a buffer already
  back in the pool: WriteTo, its OwnedWriter path and Pump take the tail
  under the session's read lock (`takeRest`). Before, outside `-tags
  linkdebug` nothing stopped it: duplicated or lost bytes, a
  use-after-release, or a panic. See spec/SessionRead.tla
  (`SessionReadWriteTo.cfg`), mutant `writeto-no-lock`; guard
  `TestSessionReadBesideWriteTo` (red every run before, without -race).
- `pathswitch`: `Close` (and the new `CloseRead`)
  wakes a Read waiting in it at once (`net.ErrClosed`, as `net.Conn`'s
  Close); the peer's bytes are then taken, acknowledged and dropped, so
  its direction still ends cleanly, and `Close` waits for that end. A
  `Close` or `WaitAcked` whose peer is gone (nothing heard from it for
  the new `Config.Linger`, 5 s by default, as TCP's user timeout) gives up
  then, not at the detach bound (30 s). Bytes an end took stay readable
  after a reset, then io.EOF if the peer's END came first (before, a
  reset after the sender's successful Close dropped them: relay
  PIPEMATRIX defect 1, the dialler's tail cut on lossy direct sessions).
  `Abort` of a session clean at its end (both directions ended and
  acknowledged) is the clean end, never an ABORT. `waitFor`'s bound now
  ends the wait from its timer: a deadline read after the timer started
  could still be ahead at its one wake, and `WaitAcked(5, 50ms)` hung 10
  min under `-race` (link 9a31a62). Local behaviour only: the wire is
  unchanged. spec/DirectPath.tla `CloseWakes`, `TakenRead`,
  `CloseBounded` (DirectPathClose.cfg), mutants `close-no-wake`,
  `close-waits-gone-peer`, `reset-drops-taken`, trace fixtures
  `path-abort-after-clean`, `path-read-after-close`; guards
  `TestCloseWakesABlockedRead`, `TestCloseGonePeerWithinLinger`,
  `TestWaitAckedGonePeerWithinLinger`, `TestAbortAfterCleanKeepsTheTail`,
  `TestResetKeepsACleanDirection`, `TestWaitAckedBoundHoldsOnAnIdleConn`.

- A session this side resets, aborts or refuses now ends its own reads
  and writes with that end (an `*Abort`, `errors.Is` `ErrReset`; `Err`
  too), never a clean end: before, its Read returned io.EOF and its
  WriteTo nil, so a reader on another goroutine, or a join passing the
  session's end on, took a cut stream for a complete one (a relay
  revoking a credential closed the joined agent leg cleanly). A join
  passes such an abort on as it is (Hops unchanged). Local state only:
  the wire is unchanged. See spec/LinkSession.tla `GEnds`
  ("here"), mutant `local-abort-eof`, witness `WitnessHere`; guards
  `TestLocalAbortReadsTyped`, `TestChainMiddleHopAbortsItsInbound`.

- `pathswitch`: a client whose clean Close waited for the server's FIN
  no longer leaks its writer goroutine when its stream dies before the
  FIN: releasing a stream now wakes its writer (it waited on the Conn's
  cond for a FIN that stream would never carry). The woken writer leaves Done to the server's FIN on
  another stream or the detach bound, as before. Guard
  `TestCleanCloseThenStreamDiesEndsTheWriter` (red every run before),
  also checked against spec/TraceDirectPath.tla by `make spec-traces`.

- A `Session.Write` already waiting for credit when the session's first
  write deadline was set now sees it: it waited on a channel that did not
  exist yet (nil until a first `SetWriteDeadline`), so a past deadline
  never woke it and it hung until a grant (found by
  nettest's PresentTimeout through relay's `client/nfnet`). writeWait
  makes the channel. spec/SessionWrite.tla (invariant `NoStrandedWriter`,
  mutant `nil-channel`); guard
  `TestSessionWriteWaitingForCreditSeesFirstDeadline` (red every run
  before).
- `peerlink/quiclink`: datagrams of a session (nfltr's
  datagram services on direct paths): `Config.Datagrams` offers QUIC
  DATAGRAM frames (RFC 9221); `Session.SendDatagram`, `Session.OnDatagram`,
  `Session.TagLen`, `Node.DatagramsDropped`, `ErrNoDatagrams`. A frame
  carries its session's QUIC stream id and reaches only that session's
  peer end while it runs. Additive: without `Datagrams` nothing changes.
  Guards `TestSessionDatagrams`, `TestSessionDatagramsNeedBothEnds`; rate
  `BenchmarkSessionDatagrams`.
- `pathswitch`: `Conn.Current`, the path stream the session is on now
  (nil once it ended), so a caller checks per datagram that a stream is
  still the session's. Guard `TestCurrent`.
- `Session.Read` from several goroutines at once (net.Conn allows it): each byte goes to one reader. Two readers took the same
  unread tail, so bytes went twice or never and a buffer went back to the
  pool twice. Read now holds a lock of the session's own (`rmu`).
- A read deadline that fired while `SetReadDeadline` cleared or moved it
  no longer ends a live session's Read with `io.EOF`: the queue says why
  it gave up (the deadline or its end), decided under its lock in one
  look. spec/SessionRead.tla (invariants `Once`, `NoForgedEOF`; mutants
  `no-read-lock`, `flag-outside-lock`); guards
  `TestSessionConcurrentReads`, `TestSessionReadDeadlineClearedNeverEOF`.

- `pathswitch`: `Conn.Written` and `Conn.WaitAcked`:
  a client whose peer takes a `Move` only once it holds the session's
  first bytes (its TLS handshake: the token's key) waits until the peer
  acknowledged them, since a `Move` leaves bytes not yet sent to the new
  stream. spec/DirectPath.tla: constant `Proof`, `DirectPathProof.cfg`,
  mutant `move-before-proof`; guard `TestWaitAckedThenMove`.
- New package `pathswitch`: the path layer of nfltr's direct paths. A
  session's byte stream runs over a sequence of path streams (a link
  session through the relay, a QUIC stream on a direct connection) and
  moves between them, both ways, with no byte lost, duplicated or
  reordered: OPEN, RESUME, ACK, END and ABORT frames, cumulative positions
  (no offsets on data), a send window of `Config.Window` bytes kept until
  the peer acknowledged them, the client the only side that opens streams
  (`Move`), the server taking them (`ReadOpen`, `Attach`, `Refuse`), a
  detach bound. Standard library only. Checked as spec/DirectPath.tla
  (END and ABORT across a switch added first,: invariants
  `EndAfterData`, `EndOnce`, liveness `ResetReaches`; mutants `end-early`,
  `resume-drops-fin`, `abort-not-resent`), with a trace recorder
  (`-tags linktrace`) that `make spec-traces` checks per direction
  against the model (spec/TraceDirectPath.tla). Guards: the tests of
  `pathswitch/conn_test.go`, one per invariant. `Conn.Done`, closed once
  the session is over (a TLS session above it ends
  with it). The end that takes the peer's ABORT ends its stream with a
  FIN after its answer, never a reset that could drop the answer unread
  (the aborter then lingered and opened another stream, a step the model
  has not: `make spec-traces` rejected about 1 run in 3 of
  `TestResetReachesFromClient`); one whose answer's stream died first
  releases the session at once.

- pathswitch: a Close right after a re-attach (a relayed fallback) no
  longer waits out the 30 s detach bound at the agent. The client left
  once its last ACK (of the agent's END) and FIN were written; a caller
  that dropped the stream on `Done` (relay's agent tests, a process
  exiting) could lose that ACK, and only the client can open another
  stream, so the agent's `Close` waited the bound (relay's leakcheck: 20
  goroutines left in 20 loaded runs, `ModelBindings` red on the Linux
  runner). Now the client ends last: its FIN, and `Done`, come only after
  the agent's FIN, which says the agent has everything; a stream that ends
  before it makes the client open another (`OnStreamEnd`, `Move` while
  closing), which an agent that left answers with its count and FIN
  instead of a refusal. No new frame. Checked first in spec/DirectPath.tla
  (actions `SFin`, `RFin`, `STakeFin`, `RTakeFin`,
  `RLeftAnswer`, `SLeftAnswer`; invariant `LeaveLast`, liveness
  `CloseEnds`; mutant `leave-at-complete`), traced (`Fin`, `TakeFin`,
  `Attach` left). Guards `TestCloseAfterReattachEndsBeforeTheBound`,
  `TestCloseAfterReattachPathDiesBeforeTheFIN`,
  `TestCloseLeftAnswersAReattach`.

- quiclink (`peerlink/quiclink`): `Config.Transport`, a `quic.Transport`
  the caller shares (one UDP socket for the agent link to the relay, the
  relay's address answer and direct paths), which `Serve` listens on and
  `Drain` leaves open; `Punch` (dial every candidate at once, the first
  verified handshake wins) and `Probe` (the answering end's datagrams that
  open its NAT): a Node with `Config.Dial` running `Punch` keeps one direct
  connection per machine pair, its `Session`s the path streams of
  `pathswitch`. Guard `TestDirectPairSwitching`.

- An OPEN read once a drain's deadline cut the sessions is refused
  (abort refuse, `CodeDraining`: the opener's `Answered` and reads return
  an `*Abort` matching `ErrOpenRefused`), as HTTP/2's REFUSED_STREAM:
  nothing ran on it, so its opener can open it elsewhere. It became a
  session the cut never aborted, and its opener read the connection's end.
  The check is in `Mux.add` under the lock the cut takes its snapshot
  with, so a session is either aborted by the cut or refused; and the cut
  (and a leaving connection) shuts its write side only once every queued
  refusal is buffered. A crossed OPEN read before the deadline still runs
  to its end, as it has since v0.4.2: a graceful drain loses nothing, so
  it is unchanged. No wire change. Found by the model of the cut
  (spec/README.md "The crossed open's refusal",:
  guarantee `OpensAnswered`, mutants `open-after-goaway-unanswered`,
  `shut-before-refusal`). Guard `TestOpenReadAfterTheCutsSnapshotIsRefused`.

- A drain's deadline that finds no session open writes what is buffered
  before it closes the connection (closeFlushed, within its 2 s): it
  closed at once, so the CLOSE of a session that ended just before the
  deadline, its write behind another, was lost and the peer read the
  connection's end instead of io.EOF. Found by the model of the cut in
  its steps (spec/README.md "The drain's cut",: invariant
  `CutLosesNoEnd`, mutant `cut-closes-at-once`). Guard
  `TestDrainDeadlineKeepsAnEndedSessionsClose`.

- `Mux.Drain` at its deadline returns only once the deadline's cut
  ended (its ABORTs sent, the connection closed), also when the drain's
  own timer began that cut first: Drain's second cut returned at once,
  so a relay let its agents go while a client's ABORT (drain deadline)
  was still unsent, and that client read the agent's lost connection
  instead (nfltr `TestRelayDrain`). Guard
  `TestDrainReturnsAfterTheCutItRaced`.

- `peerlinktest` Fairness counts a session's wait for its turn in the
  bytes the path moved for the others meanwhile (at most half the run),
  not in time (2 s): under load the whole process runs late and fair
  runs failed on time alone. Mutant
  `TestFairnessCatchesAWait`: one session that reads nothing for most of
  the run fails it. Its dead-peer and drain bounds (DeadPeer, Cut,
  Reset, the drains) grow by how late the host ran the suite's own ticks,
  as it runs the implementation's liveness timers late by as much (relay-core
  TestAgentLinkConformanceTCP/DeadPeer, quiclink Cut under load). `make test-under-load PKGS=...`
  (`scripts/test-under-load.sh`, the same file in relay and relay-core):
  packages run on a starved machine.

- `Session.CloseWriteSync`: CloseWrite, then Sync, with Sync's ping
  buffered with the CLOSE; a leaving connection (`Mux.Drain`) closes only
  once every Sync's pong was read. `peerlink` joints use it: a session
  joined across a drained connection could be reset after every byte
  arrived, when the session's end let the connection close before Sync's
  ping was sent (peerlink `ChainDrainMiddle`, Reverse).
  `spec/Join.tla`: the drain (`Drain`, `Leave`, `PeerClose`, `ConnEnd`),
  `DrainNeverResets`, mutants `ping-late` and `leave-ignores-sync`;
  `TestCloseWriteSyncOnALeavingConnection`.

- `Pool.Open` fails `ErrFull` only when no dial in flight can make room:
  beside a connection at its peer's max_sessions, an `Open` waits for the
  dials that hold the rest of Max (another `Open`'s, maintain's, a
  growth's, a Drain's) and picks again when one ends, up or failed. It
  failed at once before, so a burst of opens past one connection's
  sessions lost those that came while the next connection was dialled
  (nfltr tcp-connect). `spec/Pool.tla`: `FullOnlyAtMax`
  requires no dial in flight (mutant `full-with-dials`), `WaitWakes` (a
  waiting `Open` wakes, its dial failed too), witness
  `WitnessWaitBesideFull`; `TestPoolOpenWaitsForADialBesideAFullConnection`.
- `spec/Pool.tla` checks `FullOnlyAtMax` (an `Open` fails `ErrFull` only
  with every connection Max allows at its peer's max_sessions) on every
  Pool config and `PoolClient.cfg` (Min 0, Max 2: a client past one
  connection's sessions, nfltr's tcp-connect); mutant
  `full-below-max`, witness `WitnessActFull`. No code change.
- Several goroutines in `Credit.Acquire` on one session no longer wait
  with credit there: a grant (and a refund) wakes every waiting sender,
  where it woke one, which could take its bytes and leave the rest or
  find too little for itself while the others slept until a grant that
  might never come (relay; `spec/CreditWaiters.tla`, mutants
  `one-slot` and `pass-on`, `TestConcurrentAcquiresShareAGrant`). A
  session's credit makes its wake channel only when a sender waits: one
  allocation fewer per session open.
- A process that did not run for longer than its liveness Timeout (a
  starved or stopped process) no longer takes a live peer for dead:
  `keepAlive` declares the peer dead only at a fire after a look (an
  earlier fire that also found nothing read since the ping), so the
  receive loop reads what waited in the socket first (finding S1,
  `spec/Liveness.tla` `LivenessStarve.cfg`, mutants `verdict-unlooked`
  and `look-no-gap`, `TestStarvedProcessKeepsALivePeer`). Detection on
  a running process is unchanged for every preset. quiclink: its
  liveness check does not count a gap in which it did not run as
  silence, and QUIC's own idle timeout is a backstop of 4 x (Interval +
  Timeout) instead of Timeout (it judged by the clock alone). The trace
  recorder logs `looked` with each `Fire`.
- A Session's data frame is checked against its credit just before it
  is buffered, also when it did not wait: a frame whose check passed
  before the receive loop read the peer's refusal or reset is no longer
  buffered after it (finding C12; the peer dropped it, nothing reached
  a reader). The trace recorder logs `SendData` with that check.
- `Pool.Drain` marks the connections it sends GOAWAY to as leaving
  under the Pool's lock, before the frames go out: an `Open` meanwhile
  sees each of them leaving or not as Drain does (spec/Pool.tla
  DrainGoAway, finding C10); the Pool recorder logs the ends and GOAWAYs
  a decision sees before their own goroutines do.
- `peerlink.Join` resets a plain conn whose link session's connection
  ended, even while the conn is idle; before, it noticed only at the
  conn's next write (review
  r2 Join 2, `spec/Join.tla` `LostEnds`). New
  `Session.Err`: why a session ended, once `Done` is closed.
- `Pool.Drain` counts its first replacement against Max under the lock it
  takes its snapshot under, and each next one as the previous dial ends: a
  connection that ended in between was replaced by maintain too, and the
  Pool stayed past Max after the Drain (finding C6, `spec/Pool.tla`
  mutant `drain-reserve-late`, `TestPoolDrainReservesWithItsSnapshot`).
  `Pool.Close` cancels under the Pool's lock.
- Conformance of the code to the TLA+ models (`spec/README.md`
  "Conformance"): an action map checked by
  `TestSpecTraceEventsMapped` and `TestSpecWritesMapped`, model-based tests
  replaying TLC's behaviours on the credit (`TestCreditFollowsTheModel`)
  and on the keepalive's decision (`TestLivenessFollowsTheModel`;
  `testdata/mbt`), trace recorders for the joint (`TraceJoin.tla`) and the
  Pool (`TracePool.tla`; background growth now modelled), and traced
  refusal tests. No wire change.
- `peerlink.Join` ends a plain conn (a TCP client, an agent's target)
  cleanly only once the peer read the FIN it passed onto the link session:
  it syncs after the session's `CloseWrite` (new `Session.Sync`: a ping
  after the FIN, answered; no wire change) and holds the peer's FIN from
  the conn meanwhile; a connection that dies first resets the conn instead
  of closing it cleanly with its tail lost (relay-core finding 23,
  `spec/Join.tla`). Pings carry strictly growing times.
- `Conn.SendOpen` of an id whose credit its caller opened first
  (`Credit.Open`, the order its doc gives) works again: the id is not in
  use until an OPEN of it is sent or received, and the link takes that
  credit over, bytes acquired of it still counted (it used to start a
  fresh window). The review's F5 check refused it (`errSIDInUse`), which
  broke relay-core's data connections.
- Fixes from the independent review of the TLA+ model (`spec/README.md`
  "Review findings"), each modelled first and caught by
  a mutant: a `Session.Write` parked for its turn in the write scheduler
  no longer sends after a `CloseWrite` (or `Close`, `Reset`, `Abort`)
  that went out meanwhile (it returns `io.ErrClosedPipe`); an `Open`
  parked for its turn returns `ErrGoAway` when the peer's GOAWAY arrived
  meanwhile, instead of sending an OPEN the peer refuses as a broken
  drain; an `Abort` racing an `Open` at the peer's max sessions no longer
  ends the connection (`ErrFull`); a `Mux` takes as many sessions each
  way as `Config.MaxSessions` allows (it capped both directions together
  at 1024); refusals of the peer's opens go out from a goroutine, so the
  receive loop never waits on a write; a window update is bounded by the
  credit a Write took and has not sent yet as well (WIRE.md section 7).
  **Wire:** an open of an id whose session the receiver still keeps credit
  for is now a protocol error (`ErrFrame`, WIRE.md section 5), and
  `Conn.SendOpen` refuses one; it used to restart the session, and the
  old session's bytes in flight were charged to the new one. A `Mux`
  never reuses an id, so only `Conn` callers that reopened a live id see
  the change.
- Fixes in `Pool` (the wire and the API unchanged), found by its TLA+
  model (`spec/Pool.tla`, `spec/README.md` "The Pool and liveness"): a
  Pool whose connection the peer sent GOAWAY on stayed below `Min` for as
  long as a session ran on that connection; it now dials the replacement
  when the GOAWAY arrives. `Drain` dialled `max(Min, 1)` replacements
  whatever the old connections were, past `Max` when they were already
  going away; it now replaces only connections that take sessions, one
  each at most. `keepAlive` is modelled too (`spec/Liveness.tla`): it ends
  a silent peer's connection by Interval + Timeout + twice its timer's
  lateness, never sooner than Interval + Timeout, and never one whose
  peer answers; the dead-peer tests state that bound. With
  `-tags linktrace` each connection also writes keepAlive's timer fires
  (`<trace>.ndjson.live`), which `make spec-traces` checks against that
  model (`spec/TraceLive.tla`).
- Fixes (the wire and the API unchanged), found by the TLA+ model
  (`spec/README.md` "Findings"): a `Session.Write` that waited for credit
  while another goroutine called `CloseWrite` (or `Close`, `Reset`) sent
  its rest after the FIN and returned its whole length with a nil error,
  while the peer dropped those bytes; it now sends nothing after this
  side's CLOSE or ABORT and returns the bytes sent before with
  `io.ErrClosedPipe`. A `Mux` queued data of a session whose credit had
  ended (after its own CLOSE or ABORT was decided), readable though never
  acknowledged; it drops it, as WIRE.md section 5 says. A liveness ping
  with the GOAWAY's clock reading, buffered before it, could pass as the
  drain barrier's ping (`Drained` before the peer read the GOAWAY); a
  ping's time is now read when it is buffered, and only one after the
  GOAWAY counts. `make ci` runs `make spec-mutants` and
  `make spec-invariants`; a weekly job runs `make spec` and
  `make spec-traces`.
- Added (the wire and the API unchanged): a TLA+ model of the session
  protocol (`spec/`, its design in `spec/README.md`), model checked by
  `make spec` and `make spec-mutants`, and trace mode, the build tag
  `linktrace`: with `LINKTRACE=<dir>` each connection writes the steps it
  takes, which `make spec-traces` checks against the model. A build
  without the tag is unchanged (the recorder is a constant false).
- Added (the wire unchanged): `HopEvent.Moved`, on the HopAnswered of an
  open `Forward` accepted (link's and peerlink's), reads the bytes the
  join moved so far each way, which HopEnded's In and Out report only at
  the end: a meter reads a long forwarded session's bytes while it lasts.
  It costs one atomic add per batch a join writes. `HopEvent` is no
  longer comparable (a func field): a minor release (v0.12.0).
- Fix (the wire and the API unchanged): peerlink's `Node.Serve` ended on
  any Accept error of `Config.Listener` but a closed listener's; an
  error such as EMFILE (a process at its file descriptor limit) now is
  retried after a backoff of 5 ms doubling to 1 s, as net/http does. A
  listener closed other than by Drain still ends Serve with its error.
- Fixes (the wire and the API unchanged): two concurrent opens at the
  peer's max sessions both passed its check and sent one OPEN too many,
  which made the peer end the connection with every session on it; a
  Pool's concurrent Opens on an empty (or all-ended) Pool each dialled,
  past `PoolConfig.Max`, and kept the connections; a session's deadline
  timers outlived it until they fired. peerlink's `Node`, and
  peerlink/quiclink's and peerlink/grpclink's, drop a peer's state (its
  Pool, its dialled connection, its `grpc.ClientConn`) once they have no
  connection to it and no session or open toward it, unless it is in
  `Config.Connect`: a peer named by an address that changes (a replica's
  pod IP) left its state until Drain, and with `Pool.Min` a gone peer was
  redialled forever.
- `HopEvent.FirstOut`: on HopEnded, when the far end's first byte was
  written toward the origin (zero when none was), from `Join`, `Forward`
  and peerlink's `Join` and `Forward`. A relay that splices a session
  without copying it can report the session's time to first byte. The
  splice stays zero-copy: one branch per batch toward the origin and one
  lock per session (docs/performance.md, "HopEvent.FirstOut"). The wire is
  unchanged.
- peerlink/quiclink v0.5.3: requires link v0.11.2 (peerlinktest's lighter
  volumes below); nothing else changed.
- peerlink/quiclink v0.5.2: `Session.OnGrant(f)`, as link's: `f(n)` for each window
  update (MAX_STREAM_DATA) the peer sends the session, n more of this
  side's bytes taken by its reader, so a writer whose writes all returned
  sees them still moving over QUIC too. It requires
  `github.com/nfltr/quic-go` with `Stream.SetSendWindowCallback`. The wire
  is unchanged.
- v0.11.2, peerlinktest (and peerlink/quiclink v0.5.2's tests): Large moves 16 MiB each way (was 64), Concurrent 512 KiB
  per session (was 1 MiB), StuckReader 2 MiB per session beside the stuck
  one (was 4 MiB): still many windows each, and past a QUIC connection's
  window. A QUIC pair over loopback on a loaded macOS host pays a wakeup
  per datagram (no batched sends there) at 0.3-1 s a wakeup, and
  quiclink's package, three runs of the suite one after another, outran
  `go test`'s 10 min (20 min without -race at load 25); `make
  check-quiclink` bounds it at 30 min as a hang bound. TestMigration
  rebinds once the echo moved each quarter (it rebound at fixed times and
  failed with nothing moved yet) on the default liveness, and the
  throughput tests' floors follow a rate measured on the same path in the
  same run.
- v0.11.1: `Session.OnGrant(f)`: `f(n)` for each window update the peer
  sends the session, n more of this side's bytes taken by its reader, so
  a writer whose writes all returned sees them still moving (a proxy's
  idle timeout over an upload draining to a slow backend). Called on the
  receive loop, after the credit's lock; nil removes it. The wire is
  unchanged.
- v0.11.0: counters for metrics, read when wanted (a scrape); nothing counts per
  frame and nothing runs between reads. `Conn.Stats()` returns a
  `ConnStats`: `BytesIn` and `BytesOut` (the connection's bytes after the
  handshake, framing included; one atomic add per read or write of the
  connection), `SessionsOpened`, `SessionsAborted`, `CreditWaits` and
  `CreditWait` (how long senders waited for credit), and the gauge
  `QueuedBytes` (received, not yet read by its session).
  `Pool.ConnStats()` sums every connection the Pool had, ended ones
  included, so its counters never go back. 0 allocations per message
  still (`TestSteadyStateAllocs`); the wire is unchanged.
- v0.11.0: `Observer` gains `SessionAbort(Abort, byPeer bool)`: an ABORT sent or
  received (refusals too), with its code, before its `SessionClose`.
  Implementations embed `NopObserver`, which ignores it.
- v0.11.0: `Credit.SetObserver`: a Credit made with `NewCredit` (sessions on a
  transport of the caller's) reports its senders' waits (`CreditWait`)
  too.
- peerlink/quiclink v0.5.0: requires link v0.11.0. `Node.Stats()` returns a `link.ConnStats` with the
  bytes QUIC sent and received on every connection the Node had and the
  sessions opened both ways.
- v0.10.18: senders waiting for room or their turn in a connection's write
  buffer are woken one at a time, the one whose turn it is, instead of
  all of them on every frame. 64 sessions writing 64 KiB at once on one
  TCP connection: 2.4 -> 8.1 GiB/s; 64-byte messages on 64 sessions
  about 20x faster. One session, latency, opens and idle memory
  unchanged; the wire is unchanged. docs/performance.md, P9.
- peerlink/quiclink v0.4.18: requires link v0.10.18; no code change.
- peerlinktest: StuckReader bounds the sessions beside the stuck one on
  progress (nothing echoed for `Within`), not on the time their 32 MiB
  each way takes: a QUIC pair on a starved host moved them in 60-120 s,
  waiting on a wakeup per datagram at a few % CPU, while still moving.
- peerlinktest: the TCP Proxy's Throttle no longer shrinks send buffers.
  At 16 KiB (one segment on macOS loopback) every write waited for the
  receiver's delayed ACK, so a throttled path relayed a tenth to a
  thirtieth of its rate under load and Fairness failed (most sessions
  read nothing for 4 s). The backlog waits in front of the throttle as
  before. Same host, load 62-98, -race: 3 of 30 Fairness runs green
  before, 30 of 30 after.
- v0.10.17: documentation only. Comments, the README, CHANGELOG and
  design notes stand alone (no citation of documents outside this
  repository); a logo in `docs/logo.svg`.
- peerlink/quiclink v0.4.17: requires link v0.10.17.
- peerlink/grpclink v0.3.3: requires link v0.10.17 (was v0.10.7); no
  code change.
- v0.10.16: `peerlink.Forward` returned without closing its incoming
  session when the route failed after that session's opener had already
  ended it; the session was done, but this side never released it, so
  debug mode reported it garbage-collected and never closed (the relay's
  replica link under `-tags linkdebug`) and a Node's Drain could wait
  for it. Forward now closes it. Guard:
  `TestForwardReleasesAnEndedSessionWhenItsRouteFails`.
- v0.10.16, peerlinktest: Fairness counts the longest wait from the run's
  start, as the shares already did. A writer a few ms late on a loaded
  host queued its first chunk behind the others' first windows in the
  kernel buffers in front of the throttle and read nothing for 2-3 s,
  which the test reported as a wait for a turn (2.605 s on the Linux
  runner). Steady-state turns stay 0.4-0.9 s.
- peerlink/quiclink v0.4.15: requires link v0.10.16.
- peerlink/quiclink v0.4.16: requires quic-go v0.63.1-nfltr.2, where a
  send that fails because the path is briefly gone (ENETUNREACH,
  EHOSTUNREACH, EADDRNOTAVAIL, ENETDOWN) is a lost packet instead of a
  closed connection, so a QUIC link survives a NAT rebinding or a host
  changing networks: nfltr's network-faults harness, `nat-rebind` over the
  agent link, sessions' outage 15.3 s -> 0.1-0.4 s.

- Write turns: a session waiting for its turn (its data already in the
  buffer) held no place in line, so senders that never slept filled
  buffer after buffer while it waited to be scheduled, and a large send
  queue in front of a slow path turned those milliseconds into seconds
  at the reader (`peerlinktest` Fairness, 2.1-2.4 s on the Linux runner).
  The write that takes the buffer now gives each waiting session a ticket
  in the order they began to wait. Guard: `TestTurnsKeepTheirPlace`.
- peerlinktest: Unreachable checks that `Open` returned because its ctx
  ended, not the elapsed time measured from after the ctx was made.
- peerlink/quiclink: a Drain that started while a dial was in flight
  (handshake done, the connection not yet the Node's) left that
  connection out of its GOAWAY round, and the dial then closed it bare
  (`CodeDone`): a peer without `Config.Dial` that had opened a session on
  it never saw GOAWAY, and its next `Open` waited for a connection until
  its ctx ended instead of failing with `link.ErrGoAway`
  (`TestOpenTowardDrainingPeer` hung on the Linux runner at a065109).
  Drain now waits for dials in flight and drains their connections with
  the rest; one that lands after a Drain's deadline is closed with
  `CodeDrainDeadline`. Guard: `TestDrainDuringDialSendsGoAway`.
- Test only: `TestPool` opened its session for the Drain step once the
  listener had accepted the replacement connection, which can be before
  the Pool has it and before Drain sent GOAWAY on the old ones; the
  session then landed on an old connection, which never closed, and the
  test hung until its timeout (4 of 117 runs with `-race` under CPU
  contention). It now waits until the replacement is the only connection
  taking sessions: 8,000 runs with `-race`, 4 processes beside 4 busy
  loops on 4 CPUs, clean, and clean with the window held open by a
  100 ms pause in `Pool.dial` (which hung the old test every run). No
  library change.
- Test only: `TestDeadPeerWorstCaseIdle` waited for the armed side's own
  pong, but a side pings only when nothing arrived for Interval and the
  peer's ping counts, so the peer could be the pinger every round and the
  test failed with "no pong" (2 of 150 contended runs). After two
  intervals without one the armed side now pings once itself; its pong is
  still the last frame it hears. `TestPingRTTObserved` watched only the
  dialer for the same reason and now observes both sides. 200 runs each
  with `-race`, quiet and beside 10 busy loops on 10 CPUs (load 84),
  clean. No library change.

## peerlink/quiclink: nfltr's quic-go fork (2026-10-17)

- Requires `github.com/nfltr/quic-go` at a072850 (tag v0.63.1-nfltr.2;
  pseudo-version v0.63.1-nfltr.1.0.20261017085836-a0728504a86f) in place of
  `github.com/quic-go/quic-go`: nfltr's fork, upstream 4b404ee15e68 plus
  four fixes. The API names the fork's types (`*quic.Config`,
  `*quic.Conn` in `Config.Dial`), an incompatible change, first tagged in v0.4.17;
  importers switch their quic-go import to the fork's path. The soak
  module does.
- Bug fix (quic-go): after a burst one way, the other way ran at a
  fraction of the path's rate for the connection's life. HyStart now
  leaves slow start only while the sender uses its window
  (`TestThroughputAfterBurstTheOtherWay`: 100 ms RTT, 20 MB/s
  bottleneck, 0.6-0.7 MB/s before, 16.7-19.6 MB/s now).
- Bug fix (quic-go): `SetReliableBoundary` after the peer's STOP_SENDING
  is a no-op instead of a later panic (`numOutStandingFrames negative`),
  so `Abort` no longer checks for the reset first: the race between that
  check and the call is gone (`TestAbortAfterPeerAbort`; quic-go's
  `TestSendStreamResetStreamAtStopSendingRace`, 10000 iterations under
  -race).
- Bug fix (quic-go): the same miscount had a second way in, a stream
  reset during 0-RTT before the peer's transport parameters enabled
  RESET_STREAM_AT. The send stream's reliable size is now fixed once its
  write side is reset, whatever is called later (the race test also races
  that; it failed at iteration 3-5 before).
- Bug fix (quic-go): a late ACK restores the congestion window also after
  a reordered burst of more than 64 packets (quic-go remembered the last
  64 lost packets only, so the window stayed cut for good). Spurious-loss
  detection got cheaper per ACK on the way (7-12 ns from 140-240 ns).
- `reorderingPath` takes a bottleneck rate.

## v0.10.13 (2026-10-17)

- Test only: `TestDrainDuringHandshake` released the server's handshake
  before the client's open had gone out; when the server's GOAWAY (it
  drains a connection registered during a drain) reached the client
  first, the client rightly opened elsewhere and found the listener
  closed ("connection refused", 4 of 6 runs in a loaded linux/arm64
  container). It now waits for the open first: 3,600 runs with `-race`,
  12 processes at once, clean. No library change.

## linkvet v0.1.0 (2026-10-17)

- New module `github.com/nfltr/link/linkvet`: `go vet` checks
  (`go vet -vettool=$(command -v linkvet) ./...`). link: `sessionclose`
  (a session some path leaves open, from `Open` or an accept handler),
  `readloop` (a read loop with no deadline and no cancel path), `closewrite`
  (a write after `CloseWrite`), `openctx` (`Open` with
  `context.Background()` outside tests). gRPC clients: `grpcrecvselect`,
  `grpcdrain`, `grpcclosesend`, `grpcdeadline`, `grpcdial`. Each with
  `analysistest` cases, negative ones included; over link, relay and nfltr
  it reports no false positive (linkvet/README.md). `make check-linkvet`
  runs it over link's own packages.

## v0.10.12 (2026-10-17)

- Debug mode, the build tag `linkdebug`: a session garbage-collected that
  this side never closed (with the stack that opened it), two Reads or two
  Writes on one session at once (both stacks), and with `LINKDEBUG_IDLE`
  a session open that long with no IO. A build without the tag carries
  none of it: no field, no call, no allocation (`TestDebugOffAddsNothing`;
  `BenchmarkLatency` and `BenchmarkThroughput` unchanged against
  v0.10.11). `make test-linkdebug` is in `make check`. No API change.

## peerlink/quiclink v0.4.12 (2026-10-17)

- Requires link v0.10.11 (Node.Drain during a handshake). No change of its
  own.

## v0.10.11 (2026-10-17)

- peerlink: a session a peer opened on a connection whose handshake ended
  as `Node.Drain` began (Serve had not registered it yet) was reset while
  Drain returned nil. Drain now drains such a connection too and waits for
  every accepted connection, mid-handshake ones included; a connection
  accepted after Drain began is closed before its handshake
  (`TestDrainDuringHandshake`; `ExampleNode_Drain` failed 7 of 300 runs
  under load).
- Test: `TestPoolReplacesConnectionsGoingAway` waits for the background
  growth dial instead of counting connections before it lands.

## peerlink/quiclink v0.4.11 (2026-10-17)

- No change of its own. The soak module (which builds quiclink from this
  tree) requires link v0.10.10 too: at v0.4.10 its `go vet` stopped on
  "updates to go.mod needed", so `make ci` failed at that tag.

## peerlink/quiclink v0.4.10 (2026-10-17)

- Requires link v0.10.10. No change of its own.

## v0.10.10 and peerlink/quiclink v0.4.9 (2026-10-17)

- No library change. `make ci` (what CI runs, also the pre-push gate) and
  docs, tests and the soak since v0.10.9 / quiclink v0.4.8: the first tags
  the model-free Linux CI runner can check, which a release of nfltr requires
  of every tag it pins.

## v0.10.9 (2026-10-17)

Raw speed, same wire and API ([docs/performance.md](docs/performance.md)
has each change, its measurements and its guard):

- The receive loop reads frames ahead: a burst of small frames is one
  read of the connection instead of three per frame (header, sid,
  payload). An idle connection still holds no pooled buffer: it waits in
  a read into a 2 KiB array of its own (per connection, new), and takes
  a 64 KiB pooled buffer only while frames stream. Payloads of 4 KiB or
  more go straight into their own buffer.
- Short payloads of a session whose reader is behind are queued packed
  (appended to its newest buffer, else a pooled 4 KiB chunk): a session
  holds about its bytes, not a buffer per frame (before: up to 16x for
  4 KiB frames, about 40x for 1-byte ones), and a Read returns many small
  frames at once.
- No allocation per message in steady state, either direction
  (`TestSteadyStateAllocs`; before: 2 to 4 per echoed message).
- A Session's Write frames and flushes under one lock, its data frames
  skip a credit-lock check they never needed, and a connection that one
  session writes on no longer yields before each write.
- Measured (TCP loopback, Apple M5): 64-byte messages on 8 sessions 6x
  the throughput, 1 KiB 1.8x, one session +17 to +31 % for 64 B to 4 KiB;
  large messages and latency unchanged or slightly better. Over
  `net.Pipe` small messages 3x.
- New tests: `TestSteadyStateAllocs`, `TestFramesAndReadsPerMessage`,
  `TestIdleConnHoldsNoReadBuffer`, `TestShortFramesQueuePacked`;
  benchmarks `BenchmarkThroughput`, `BenchmarkLatency`,
  `BenchmarkIdleSessions`; `scripts/perf.sh` (A/B and profiles).

## peerlink/quiclink v0.4.8 (2026-10-17)

- Requires link v0.10.9.

## peerlink/quiclink v0.4.7 (2026-10-16)

- Requires link v0.10.8.
- A session that its own Node's `Drain` deadline cut (the connection
  closed `CodeDrainDeadline`) fails with an error that is
  `link.ErrDrainDeadline` on that side, as on a `link.Mux`: a splice
  there (`peerlink.Forward`, `Join`) sends `link.CodeDrainDeadline` on,
  not `link.CodeConnLost` (`TestDrainDeadlineCutIsDrainDeadline`).

## v0.10.8 (2026-10-16)

- New: `ErrDrainDeadline`, which the error of a session a draining Mux's
  deadline cut matches (`errors.Is`) on the side that drained (it was
  unexported).
- Bug fix: `peerlink.Join` and `peerlink.Forward` sent a session that the
  hop's own drain deadline cut on as `CodeConnLost`; `link.Join` sent
  `CodeDrainDeadline`. A relay that drains its replica link and its
  agents' links at one deadline gave the origin either code, by which cut
  came first. Both now send `CodeDrainDeadline`
  (`TestJoinSendsDrainDeadlineOn`).

## peerlink/grpclink v0.3.2 (2026-10-16)

- Requires link v0.10.7.
- Bug fix: a write on a session whose stream was cut (the opener's
  reset, a dead or closed connection; on the opener, the accepter's
  reset) failed with a plain `io.ErrClosedPipe`, which `peerlink.Join`
  takes for the peer's `Close`: the other side was closed cleanly with
  bytes missing. It now fails with the cut (`grpclink: stream ended
  without the peer's close`); plain `io.ErrClosedPipe` only after the
  peer's `Close` or this side's (`TestWriteAfterCutIsNoClose`).

## peerlink/quiclink v0.4.6 (2026-10-16)

- Requires link v0.10.7 (a lost QUIC connection is no clean close to a
  splice: below).
- Bug fix: `Abort` on a session whose write side the peer had already
  reset (its STOP_SENDING, as when both hops beside a dead one abort
  toward each other) crashed the process: quic-go counted the stream's
  frames again after `SetReliableBoundary` and panicked
  (`numOutStandingFrames negative`) as their acks arrived. `Abort` now
  sets the reliable boundary only while the write side is not reset
  (`TestAbortAfterPeerAbort`: a panic in the first of 300 before, none
  after). A STOP_SENDING read in the instant between the check and the
  call still panics: the fix is quic-go's.
- `TestChainMiddleHopFaultsMixed`: link's middle-hop faults (kill,
  drain, partition) on 5 `peerlink.Forward` hops whose links are QUIC
  or TCP at random, echoes of up to 4 MiB in flight: on link v0.10.6
  and quiclink v0.4.5, 15 integrity failures in 30 partition runs and
  the panic above within the first kill or drain run; 0 and none in 69
  runs after.

## v0.10.7 (2026-10-16)

- Bug fix: `peerlink.Join` (and `peerlink.Forward`) took a write that
  failed with an error that is `net.ErrClosed` for the peer's clean
  close and closed the other side cleanly: the session ended upstream
  with `io.EOF` and bytes missing. quic-go's connection errors (idle
  timeout, a dead peer's or a drain's close, a stateless reset) are all
  `net.ErrClosed`, so every hop splicing a `quiclink` session lost bytes
  silently when that QUIC connection died (v0.10.6 fixed `link.Session`'s
  own writes only). A write failure is a clean close now only when it is
  `io.ErrClosedPipe` and not a cut (`TestJoinWriteToLostConnAborts`).

## peerlink/quiclink v0.4.5 (2026-10-16)

- Requires link v0.10.6. No change of its own.

## v0.10.6 (2026-10-16)

- Bug fix: a session joined through `Join` or `Forward` (link's and
  `peerlink`'s) could end cleanly with bytes missing when a hop of its
  path was killed, partitioned or drained: the origin read a short echo
  and `io.EOF`. Seen as 7 integrity failures in 99,469 echoes on a 5-hop
  TCP chain across Kubernetes pods (`soak/cmd/linkhop`, the middle hop
  killed, partitioned or drained every 2 minutes); reproduced in process
  by `TestChainMiddleHopFaultsIntegrity` (kill 4-6, drain 2-17,
  partition 5 integrity failures before; 0 after, also under `-race`). Two causes,
  each a session's end seen before it was recorded:
  - A `Session` write could fail with a plain `io.ErrClosedPipe`, which
    a splice reads as "the peer closed it whole" and passes on as a clean
    `Close`, when the session had in fact been cut: its credit ends when
    the peer's ABORT is read, when the connection closes and when a
    drain's deadline sends its ABORTs, each a moment before the session
    records why. A write now fails with the cause (`*Abort`, `ErrReset`,
    `ErrConnClosed` wrapping the connection's end or the drain deadline;
    a failed network write at once), plain only once the session was
    closed; `Join` passes such a failure on as an abort
    (`TestWriteFailsWithPeerAbort`).
  - A peer's `CloseWrite` was recorded after the session's queue ended,
    so a `Pump`'s done (`Join`) could see a clean end without it and
    close the other side whole instead of half: the answer coming back
    was dropped (`TestPumpEndSeesPeerHalfClose`).

  The abort's hop index was right throughout: when hop k (the origin's
  peer is hop 1) dies, the origin reads `CodeConnLost` with `Hops` k-2
  (the abort comes from hop k-1, chaining.md "Liveness"): `hops=1` for
  the middle of 5 hops, `hops=0` for the middle of 3.

## peerlink/quiclink v0.4.4 (2026-10-16)

- Requires link v0.10.5. No change of its own.

## v0.10.5 (2026-10-16)

- Bug fix: a drain cut at its deadline closes the connection gracefully
  once its ABORTs (`CodeDrainDeadline`) are written: its write side first
  (`CloseWrite`, TLS close_notify), the rest at the peer's close, within
  two seconds at most. It closed at once, and a peer still sending (window
  updates, data) got a TCP reset that dropped the ABORTs before it read
  them: the session ended `connection reset by peer` instead of drain
  deadline (`TestDrainDeadlineAbortsReachABusyPeer`: 1 in 20 failed;
  0 in 200 after). Seen draining a relay's clients' data connections.

## peerlink/quiclink v0.4.3 (2026-10-16)

- Requires link v0.10.4. No change of its own.

## v0.10.4 (2026-10-16)

- Bug fix: a drain cut at its deadline returns `context.DeadlineExceeded`.
  `goAway`'s own timer cuts the open sessions at the deadline and races
  ctx's timer; when the connections' close was seen first, `Mux.Drain`,
  `Pool.Drain` and `peerlink.Node.Drain` returned nil for a drain that cut
  sessions (`TestConformance/DrainDeadline/accepter`: 2/150 under `-race`,
  0/150 after).

## v0.10.3 (2026-10-16)

- Performance fix: `peerlink.Join` copies a conn without `Pump` (a TCP
  conn, a quiclink stream) in link data chunks (`MaxChunk`, 64 KiB, from
  a pool) instead of `io.Copy`'s fresh 32 KiB buffer, which took twice
  the data frames and a buffer of garbage per direction: nfltr-relay's
  visitor-to-replica-link upload, 8 sessions, lost 10 % throughput and
  gained 45 % peak heap moving from its own 64 KiB copy to `Join`
  (2 310-2 440 MB/s, 66-86 MiB; with this fix 2 430-2 760 MB/s, 45-51 MiB,
  its numbers before). Regression test: `TestJoinCopiesInChunks`.

## peerlink/quiclink v0.4.2 (2026-10-16)

- Requires link v0.10.3. No change of its own.

## peerlink/quiclink v0.4.1 (2026-10-16)

- Requires link v0.10.2. No change of its own (its tests ran on v0.10.2:
  `make check-quiclink` replaces link with this tree).

## v0.10.2 (2026-10-16)

- Bug fix: a caller of `Conn` (not `Mux`) on a `FeatureChain` connection
  had no way to answer a session the peer opened, so its first data
  frame on it was `ErrFrame` at the opener, which ended the connection:
  since v0.10.0 every side announces `FeatureChain`, which broke
  frame protocols built on `Conn` between two v0.10 sides (nfltr's relay
  and agents' data connections). The first data or close (`SendData`,
  `SendClose`, `SendReset`) a side sends on a session the peer opened and
  nothing answered now follows an ACCEPT link sends itself, as a
  `Session`'s first `Write` answers; an explicit answer (a `Mux`
  session's `Accept`, `Refuse`) is never repeated. No wire change.
  Regression test: `TestConnSendsAnswerPeerOpens` (`ErrFrame` at the
  opener before the fix).

## peerlink/grpclink v0.3.1 (2026-10-16)

- Requires link v0.10.0. No change of its own: its sessions do not answer
  opens (no `peerlink.ChainSession`); `peerlink.Join` and
  `peerlink.Forward` splice them as plain conns, and the conformance
  suite's chain cases pass on them.

## peerlink/quiclink v0.4.0 (2026-10-16)

- Chaining (`peerlink.ChainSession`), negotiated per connection by ALPN:
  a v0.4.0 listener offers `ALPNChain` (`peerlink-chain`) before `ALPN`
  (`peerlink`) when its TLS names no protocols; a dialler offers
  `NextProtos: []string{quiclink.ALPNChain, quiclink.ALPN}`. On such a
  connection an open carries its `link.Chain` (hops and trace, before
  the header preamble), the accepter answers with a reverse preamble
  (accept with the path's length, or a refusal with code, hops and
  message, then FIN), and a reset carries its code and hops in the stream
  error code (QUIC carries no message). A connection that negotiated
  `ALPN` (a v0.3 peer, or a dialler offering only it) is unchanged:
  `Answers()` is false.
- Resets deliver the bytes written before them where both ends support
  RESET_STREAM_AT (`quic.Config.EnableStreamResetPartialDelivery`, now on
  in a Node's QUIC config).
- A write after the peer's `Close` returns an error matching
  `io.ErrClosedPipe` (still wrapping the `*quic.StreamError`).
- `Open` reads the `link.Chain` its ctx carries (`link.ContextWithChain`).
- New: `FuzzAnswer` (the answer's decoder); tests: paths of 2 to 5 links
  over QUIC and over QUIC and TCP in turn, with refusals at each hop, a
  killed middle hop and aborts (`TestChainQUIC*`), the conformance suite
  with and without `ALPNChain`.
- API: `ALPNChain`; `Session` gains the `peerlink.ChainSession` methods
  (`Answers`, `Accept`, `AcceptPath`, `Refuse`, `Abort`, `AbortWith`,
  `Answered`, `Chain`, `PathLen`) and its own `Read` and `Write`. The
  `Session` struct is no longer comparable (apidiff's one incompatible
  change: sessions are used as pointers, never compared by value).
- Requires link v0.10.0.

## v0.10.0 (2026-10-16)

Chaining ([docs/design/chaining.md](docs/design/chaining.md), README
"Chaining"): sessions joined end to end, with answers and typed aborts.

- Wire: feature bit 1, `FeatureChain`, in version 2 (WIRE.md section
  12): frames accept (8), abort (9: refuse or reset, code, hops,
  message of at most 1024 bytes) and chain-open (10: hops, a 16-byte
  trace, the header). Every v0.10.0 side announces it; a connection
  where either side lacks it is byte for byte v0.9.4's
  (`testdata/v2_session.golden` unchanged). New:
  `testdata/v2_chain_session.golden`, 25 wire vectors.
- New API: `Join(a, b *Session)`; `Forward(Route, ForwardConfig)`,
  `Route`, `ForwardConfig` (`MaxHops`, `AnswerTimeout`, `Observer`),
  `DefaultMaxHops`; `Mux.OpenChain`; `Session.Answered`, `Answers`,
  `Chain`, `PathLen`, `Accept`, `AcceptPath`, `Refuse`, `Abort`,
  `AbortWith`; `Abort` (the error type), `ErrOpenRefused`,
  `ErrNoAnswers`, the `Code*` constants, `MaxAbortMsg`; `Trace`, `Chain`,
  `ContextWithChain`, `ChainFromContext`; `FeatureChain`; `HopEvent`,
  `HopKind` (`HopOpened`, `HopAnswered`, `HopEnded`); `Frame.Chain`,
  `Frame.Accept`, `Frame.Abort`. `Observer` gains `Hop(HopEvent)`
  (implementations embed `NopObserver` and compile unchanged).
- Behaviour on a `FeatureChain` connection: every open is a chain-open
  (`Mux.Open` picks a random trace); the accepter answers before its
  first frame (`Accept`, or its first `Write`, `WriteBuffers`,
  `CloseWrite` or `Close`): an accepter that only reads and never
  answers leaves the opener's `Answered` waiting (call `Accept`). A `Mux`
  refuses an open it does not take with an abort refuse
  (`CodeRefused`; `CodeDraining` after a GOAWAY), which the opener reads
  as an `*Abort` matching both `ErrOpenRefused` and `ErrReset` (v0.9
  callers testing `ErrReset` keep working). A drain's deadline aborts
  the sessions still open with `CodeDrainDeadline` before it closes the
  connection. `Pool.Open` and `peerlink.Node.Open` open with the
  `Chain` their ctx carries.
- `Session.WriteTo` and `Pump` into a writer with `WriteBuffers` (a
  `Session`) write each batch with one flush.
- peerlink: `ChainSession` (an optional interface: `link.Session` and a
  Node's sessions implement it), `Join(a, b net.Conn)` (any two conns:
  `link.Join` for two native sessions, else copies with `Pump` where it
  can, half closes passed on, an error passed on as `AbortWith`, `Reset`
  or a TCP RST), `Route`, `Forward`. `Node` refuses sessions peers open
  on its dialled connections while draining with `CodeDraining` (before
  `Serve`: `CodeRefused`), and passes its `Drain` ctx's deadline to its
  accepted connections, which abort their sessions with
  `CodeDrainDeadline` at it.
- peerlinktest: the chain cases (`ChainAccept`, `ChainRefuse`,
  `ChainAbortFar`, `ChainAbortOrigin`, `ChainHalfClose`,
  `ChainDrainMiddle`) run by `Run` on a path of two Pairs and a
  `peerlink.Forward` hop (`NewChainPath`, `ChainPath`); typed outcomes
  are checked where the sessions answer.
- Tests: N-hop paths (1 to 5 links) over TCP, TLS and both with a
  killed hop, a black-holed link, a stalled far reader (the in-flight
  bound), half closes both ways, refusals at each hop (Route, MaxHops
  loop, drain), resets with codes, a drain at a middle hop, legs without
  `FeatureChain`, a random property test (`TestChain*`); against a
  v0.9.4 peer built from the module cache, both directions
  (`TestChainAgainstV094`); fuzz: `FuzzRecvV2` and `FuzzMuxServeV2`
  also on `FeatureChain` connections, new `FuzzForward`; benchmarks
  `BenchmarkChainThroughput`, `BenchmarkChainLatency`,
  `BenchmarkChainOpen`, `TestChainIdleCost` (README "Chaining").
- soak: the `chain-3hop` config (origin, two Forward hops, an echo;
  cut, in-flight bound, then a hop killed, drained or black-holed in
  rotation) and `cmd/linkhop`, the same roles as separate processes for
  a run across machines or pods (SOAK.md, "Chains").

## peerlink/quiclink v0.3.5 (2026-10-15)

- Requires link v0.9.4. No change of its own.

## v0.9.4 (2026-10-15)

- Bug fix: `Observer.SessionClose` now comes for each session still open
  when its connection ends (with ConnDown's error, before `ConnDown`); it
  came only for a session's own end, so an observer's open-session count
  (`SessionOpen` minus `SessionClose`) kept the sessions of every
  connection that died. Regression test:
  `TestObserverSessionsClosedWithConn`.
- No API or wire change.

## peerlink/quiclink v0.3.4 (2026-10-15)

- Requires link v0.9.3. No change of its own.

## v0.9.3 (2026-10-15)

- Bug fix: `Pool.Open`, when the connection it picked fails the open
  because its writes failed (the peer reset it and its reader has yet to
  see the end), picks again: another connection, or a new one, since a
  connection whose writes failed takes no session and does not count
  against `Max`. It returned the write error (the same defect as v0.9.2's
  in `peerlink.Node.Open`). Regression test:
  `TestPoolOpenPassesABrokenConnection`.
- No API or wire change.

## peerlink/quiclink v0.3.3 (2026-10-15)

- Requires link v0.9.2. No change of its own.

## v0.9.2 (2026-10-15)

- Bug fix: `peerlink.Node.Open` without `Config.Dial`, when the
  connection it picked fails the open because its writes failed (the
  peer reset it and its reader has yet to see the end), passes on to
  another connection, or waits for the peer's next one until ctx ends,
  as for a connection going away. It returned the write error: a peer
  that closed its connection and dialled again got the open on the old
  one (relay client `TestLazyAgentLink`, 29 runs in 40 on Linux with 2
  CPUs). Regression test: `TestOpenServedPassesABrokenConnection`.
- No API or wire change.

## peerlink/quiclink v0.3.2 (2026-10-15)

- Requires link v0.9.1 (its v0.3.1 fix is unchanged), so a build that
  selects link v0.9.1 has no module requiring an older link.

## peerlink/quiclink v0.3.1 (2026-10-15)

- Bug fix: `Node.Open` on a Node without `Config.Dial`, toward a peer
  whose every connection is going away (the peer drains: it sent GOAWAY
  on the connections it dialled in), fails at once with an error that is
  `link.ErrGoAway`. It waited for another connection until its ctx ended,
  and a session the caller had open toward the draining peer could reach
  the peer's drain deadline meanwhile (peerlinktest `DrainAccepter`, about
  1 run in 130 under load). Regression test: `TestOpenTowardDrainingPeer`.
- No API or wire change.

## v0.9.1 (2026-10-15)

- Bug fix: `Pool.Close` closes a connection that carries no session once
  the frames already written on it went out (`CloseWrite`, then the
  peer's close, as a drained connection closes); the others still close
  at once. It closed every connection at once, cutting the tails and
  closes of sessions that had ended: their `Write` and `Close` had
  returned, the bytes still in the link's buffer. `peerlink.Node.Drain`
  closes its pools so once its sessions ended: a peer read the last
  sessions' bytes cut short (peerlinktest `DrainAccepter` on a Node that
  dials, about 1 run in 60 under load). Regression test:
  `TestPoolCloseKeepsEndedSessionsTails`.
- Docs: `Client` and `Server` state that nc should have `CloseWrite`
  (a wrapper of a `*net.TCPConn` or `*tls.Conn` passes it on): without
  it a graceful close closes nc, and a TCP connection closed with bytes
  still arriving resets, losing the bytes in flight to the peer.
- No API or wire change.

## peerlink/quiclink v0.3.0 (2026-10-15)

- Requires link v0.9.0. `Node.Open` returns `peerlink.Session`, and
  `Node.Serve`'s accept takes one (link v0.9.0's peerlink contract).
  Migration: as for link v0.9.0, below.
- No wire change.

## peerlink/grpclink v0.3.0 (2026-10-15)

- Requires link v0.9.0. `Node.Open` returns `peerlink.Session`, and
  `Node.Serve`'s accept takes one (link v0.9.0's peerlink contract).
  Migration: as for link v0.9.0, below.
- No wire change.

## v0.9.0 (2026-10-15)

The API cleanup ahead of v1.0. No wire change: the test vectors
and the golden recording are byte for byte those of v0.8.1.

Breaking changes:

- peerlink: `Link.Open` returns `peerlink.Session`, and `Serve`'s accept
  and `Listener.Handle` take one, so `CloseWrite` and `Reset` need no
  type assertion; a `Session` is still a `net.Conn`.
- `Mux.Open(header []byte)`: the header itself; no caller used the
  session id the callback form passed.
- `Mux.GoAway(deadline time.Time)` is `Mux.Drain(ctx) error`, as
  `Pool.Drain` and `Node.Drain`: it blocks until the connection closed,
  and at ctx's end closes it and returns ctx's error (ctx's deadline goes
  in the GOAWAY).
- `Conn.Credit() *Credit` in place of the embedded `*Credit`: `Conn`'s
  method set no longer carries every `Credit` method (and `Credit.Close`
  no longer hides behind `Conn.Close`).
- `ErrV1` deleted: a version-1 hello reads as `ErrVersion` (not a
  `*VersionError`, which is a hello of a later version).
- `Observer` has an unexported method, which `NopObserver` provides:
  implementations embed `NopObserver`, and `Observer` may gain events in
  minor releases.
- `bytequeue` moved to `internal/bytequeue`: it is the receive path's
  internals.

Fixed and added:

- `Session.SetWriteDeadline` bounds writes (it was a no-op, and
  `SetDeadline` set only the read deadline): a Write returns
  `os.ErrDeadlineExceeded`, with the bytes it sent, once the deadline
  passed while it waited for credit or for room in the connection's
  write buffer; while a deadline is set, the network write runs from a
  goroutine, so no Write waits on the network itself.
- `ErrDeadPeer` is a `net.Error` with `Timeout()` true; `errors.Is` still
  matches it.
- The stability policy (README, package doc): `Observer` may gain
  methods, the interfaces callers call never change, `peerlinktest` may
  add checks, the submodules stay v0 until their transport is v1.
- Godoc no longer names the unexported `FeatureReset` and
  `StatusVersion`; `NewMux` says to run `Serve`.

### Migration

```
// peerlink accept: the session is a peerlink.Session
before: node.Serve(func(peer string, h []byte, s net.Conn) { s.(peerlink.Session).CloseWrite() })
after:  node.Serve(func(peer string, h []byte, s peerlink.Session) { s.CloseWrite() })
// Link.Open: (peerlink.Session, error); a net.Conn variable still takes it
before: var s net.Conn; s, err = node.Open(ctx, peer, h); s.(peerlink.Session).Reset()
after:  s, err := node.Open(ctx, peer, h); s.Reset()
// Listener.Handle has the accept's signature: no change where it is passed to Serve
// Mux.Open
before: s, err := m.Open(func(string) ([]byte, error) { return header, nil })
after:  s, err := m.Open(header)
// Mux.GoAway
before: err := m.GoAway(time.Now().Add(30 * time.Second))
after:  ctx, cancel := context.WithTimeout(ctx, 30*time.Second); defer cancel(); err := m.Drain(ctx) // blocks: go it for the old behaviour
// Conn's credit
before: c.Received(sid, n); cr := c.Credit
after:  c.Credit().Received(sid, n); cr := c.Credit()
// ErrV1
before: errors.Is(err, link.ErrV1)
after:  var ve *link.VersionError; errors.Is(err, link.ErrVersion) && !errors.As(err, &ve)
// Observer
before: type obs struct{}; func (obs) ConnUp(link.Identity) {} // ... all seven
after:  type obs struct{ link.NopObserver }; func (obs) ConnUp(link.Identity) {}
// bytequeue
before: import "github.com/nfltr/link/bytequeue"
after:  keep a copy of the package (it is internal now)
```

## v0.8.1 (2026-10-15)

- Errors say more; `errors.Is` matches what it matched before. A
  handshake TLS refused for a certificate (an unknown CA, a name, expiry,
  the peer's alert) points at the certificates, not at TLS on one end
  only. `ErrRefused` names the dialer's `Config.Auth`. A session cut with
  its connection reads `ErrConnClosed` wrapping why (`ErrDeadPeer`, the
  network's error; the peer's close in its text, never as `io.EOF`) and
  saying to open a new session; a write past that end returns
  `io.ErrClosedPipe` wrapping the same error.
- `examples/mtls` (mutual TLS, a throwaway CA) and `examples/twoproc`
  (the quick start in two processes); `ExampleClient`, `ExampleNewPool`.
- No change to the existing API (the examples are new packages); no wire
  change.

## peerlink/quiclink v0.2.1 (2026-10-14)

- quic-go v0.63.1-0.20261014084224-4b404ee15e68 (its main branch; no
  release has it yet): a reordered packet no longer counts as lost for
  good. v0.63.0 took a packet overtaken by three later ones for a loss and
  cut its congestion window, never restoring it when the packet's ACK
  came: on a long path that reorders a few datagrams a session fell to
  ~1 MB/s and kept falling (200 ms RTT, every 100th datagram 2 ms late:
  1.2 MB/s, now ~54 MB/s). quic-go now disables packet-threshold loss
  detection after a spurious loss, restores the congestion state and
  widens the time threshold. Move to the first quic-go release with them.
- `TestThroughputReorderedPath`: a throughput floor on that path.
- No API or wire change.

## v0.8.0 (2026-10-14)

Developer experience: a quick start, recipes, constructors that check
their configuration, errors that say what to change. No wire change.

Breaking changes, and the migration:

- `link.NewPool` returns `(*Pool, error)`: it refuses a `PoolConfig`
  without `Dial`, with `Min` over `Max`, or with an invalid `Link`.
  Migration: `p, err := link.NewPool(cfg); if err != nil { ... }`.
- `peerlink.New` returns `(*Node, error)`: it refuses a `Config` with
  neither `Dial` nor `Listener`, a `Listener` without `Link.Auth` (every
  handshake failed, silently), `Connect` without `Dial` (was an error from
  `Serve`), or an invalid `Link` or `Pool`. Migration as above.
- `link.Config.Version` removed: version 2 is the only one, and any other
  value was refused. Migration: delete the field.
- `link.StatusBound`, `StatusRefused`, `StatusVersion`, `FeatureReset` and
  `(*Conn).PeerFeatures` unexported: wire details (WIRE.md) no caller
  needs; a reset is sent as one to every peer that reads it, as before.
  Migration: delete the uses.
- `bytequeue.New` panics on a limit under 1 (such a queue blocked its
  first `Push` for good).

Added:

- `link.NameAuth(name)` (a trusted network: the dialer's name is its
  `Identity.Subject`; method `MethodName`) and `link.CertAuth` (mutual
  TLS: the verified client certificate's CommonName, else its first DNS
  name). `NoAuth`'s docs say that every peer it accepts is named `""`.
- `link.Config.Validate` and `link.PoolConfig.Validate`: errors name the
  field and what to set; `Client`, `Server` and `NewPool` use them.
- `link.ErrHandshake`: a hello or reply that did not arrive whole (a TLS
  mismatch either way, a peer that is not link's), on both ends, wrapping
  the network's error and saying to check TLS; it was a bare `io.EOF` or
  `ErrFrame`.
- `peerlink.Listener` (`NewListener`, `Handle`): a `net.Listener` of
  sessions, to serve gRPC or HTTP over a link.
- `peerlink.Session`: the contract's `CloseWrite` and `Reset`, for
  `s.(peerlink.Session)` in place of an anonymous interface.
- `peerlink.Config.HandshakeError`: hears of each accepted connection
  whose handshake failed (they were closed silently).
- `peerlink.ErrPeerUnreachable`'s message lists the peers that are
  connected, so a misspelt peer name shows.
- `peerlink.Node.Open`'s errors toward a peer it dials name the peer
  (`peerlink: open to "b": ...`, wrapping the dial's error).
- The README's quick start (`examples/quickstart`, also
  `go run github.com/nfltr/link/examples/quickstart@latest`), a table of
  the errors with what to change, docs/recipes.md (plaintext and mutual
  TLS, liveness presets, gRPC and HTTP over a link, drain, reconnects,
  metrics), each a runnable Example; every Example self-contained.
- `TestDocCodeBlocksAreCompiled`: every Go block in the Markdown is a
  verbatim excerpt of a Go file. `make check-api` (CI): the API against
  the latest release with apidiff must match what `api/` lists.
- Package docs start with what the package is for, and say where to
  start; lint markers no longer show in them; every exported name is
  documented (`TestExportedNamesDocumented`).

## peerlink/quiclink v0.2.0 (2026-10-14)

- Fix: a dead peer is noticed within `DeadAfter` (Interval + Timeout)
  again. QUIC's idle timer starts at the first packet sent after the last
  one received; a side that could not send when the path went silent
  (writes stalled, congestion window full) timed out late by as long as
  it could not send (the soak measured 4.99 s and 5.22 s against 4.5 s;
  `TestDeadPeerSendStalled`: 5.4 s). Each connection now also closes
  itself once no packet arrived for Interval + Timeout/2, sampled every
  Timeout/4 (`CodeDeadPeer`).
- Breaking: `New` returns `(*Node, error)`: it refuses neither `Dial`
  nor `PacketConn`, a `PacketConn` without `TLS`, `Connect` without
  `Dial` (was an error from `Serve`), and an invalid `Liveness`, `Window`
  or `MaxSessions`. Migration: `n, err := quiclink.New(cfg)`.
- `*Session` implements `peerlink.Session`; the Example is
  self-contained. Requires link v0.8.0.

## peerlink/grpclink v0.2.0 (2026-10-14)

- Breaking: `New` returns `(*Node, error)`: it refuses neither `Dial` nor
  `Listener` and an invalid `Liveness`. Migration:
  `n, err := grpclink.New(cfg)`.
- `Example_grpcOverLink`: a gRPC service served over a link
  (`peerlink.Listener`), the other way round from this package. Requires
  link v0.8.0.

## v0.7.2 (2026-10-14)

Fixes, docs and checks; no wire change, no API change.

- A peer that pings without reading no longer grows this side's write
  buffer: a waiting pong answers the newer ping in its place.
- `Pool` redials `Min` with `Backoff` when the peer refuses connections
  (GOAWAY, or a close within the liveness interval, before any session);
  it redialled such a peer in a tight loop. Other redials are as before.
- Senders waiting for room in the write buffer take turns in order; on a
  slow path one could wait seconds for a turn while the others moved.
- Malformed hellos and replies (a field out of bounds) are `ErrFrame`
  (`errors.Is`); they were untyped errors.
- `peerlinktest.Proxy` relays at its rate on Linux (it relayed a seventh
  of it).
- WIRE.md with test vectors (`testdata/wire_vectors.json`), SECURITY.md,
  FUZZING.md; fuzz targets for `ParseWindow` and quiclink's stream
  preamble; `make fuzz-long`; GitHub Actions CI; examples for `Mux`,
  `Conn`, `peerlink.Node` (both directions) and quiclink; the errors to
  test with `errors.Is` in the package docs.
- `make soak` (the `soak/` module, SOAK.md): link over TCP and quiclink
  over UDP, both directions, under cuts, throttling, black holes and
  rebinds, with integrity, dead-peer and leak checks and a JSON summary.

## peerlink/quiclink v0.1.1 (2026-10-14)

- The stream preamble is read by one function, fuzzed (`FuzzPreamble`);
  a runnable `Example`. No behaviour or wire change.

## v0.7.1 (2026-10-14)

- `peerlinktest.UDPProxy`: black hole, cut, throttle and rebind for
  implementations over UDP.
- The `peerlink/quiclink` module (`peerlink/quiclink/v0.1.0`): a
  `peerlink.Link` over QUIC streams, both directions, passing the suite;
  its connections survive the dialler's address changing.
- No change to link or its wire.

## v0.7.0 (2026-10-12)

The reverse direction.

- `peerlink.Node` without `Config.Dial` opens sessions on the connections
  its peers dialled in (peers behind NAT); `Open` toward a peer with none
  up waits until its context ends, then fails with
  `peerlink.ErrPeerUnreachable`.
- `Config.Connect` keeps a dialler's connections up so that its peers
  open sessions on them; `Serve` takes sessions on dialled connections too
  (it no longer needs a `Listener`).
- `PoolConfig.Accept` takes the sessions a peer opens on a `Pool`'s
  connections (they were refused).
- `peerlinktest`: `Pair.Reverse`, cases `Reconnect` and `Unreachable`.
  `grpclink` does not support the reverse direction.
- No wire change.

## v0.6.1 (2026-10-12)

- `peerlink.Config.ServedPeer` names an accepted connection's peer. No
  wire change.

## v0.6.0 (2026-10-12), peerlink/grpclink v0.1.0

- `peerlink`: the `Link` API (`Open`, `Serve`, `Drain`), its contract, and
  `Node`, an implementation over `Pool` and `Mux`.
- `peerlink/peerlinktest`: the contract's conformance suite (`Run`) and
  the fault-injecting TCP `Proxy`.
- The `peerlink/grpclink` module: `peerlink.Link` over gRPC streams.
- No wire change.

## v0.5.0 (2026-10-11), breaking

Wire version 1 removed; version 2 is the only wire version.

- Removed: `Hello`, `ReadHello`, `Reply`, `Version`, `TokenLen`,
  `NewConn`, `Codec`, `Message`. `NewMux` takes only the connection;
  `Config.Version` is 0 or 2.
- A version-1 hello (a dialer of v0.4 or older) gets the version reply,
  which such a dialer reads as a refusal, and `Server` returns `ErrV1`
  (`errors.Is` `ErrVersion`). A v0.5 dialer to a listener that speaks
  only version 1 is refused after the listener read 37 bytes.
- Version 2 on the wire is unchanged (`testdata/v2_session.golden`).

## v0.4.2 (2026-10-11)

- Liveness detects a dead peer within Interval + Timeout, idle or busy.
- GOAWAY drains keep their tails, and opens that crossed the GOAWAY run
  like any other session (they were refused with a close).
- `Pool` works past going-away connections; background growth
  (`GrowWait`); `Observer.ConnDown` gets the cause.
- No wire format change.

## v0.4.1 (2026-10-11)

- Sessions on a busy connection take turns; a sender writes once.

## v0.4.0 (2026-10-11)

- `Session.Pump`: a session's bytes go to a writer from a goroutine that
  runs only while bytes are queued (an idle session holds none).
- `Session.WriteTo` returns received buffers to the pool after a writev.
- A drained `bytequeue` reuses its array; `bytequeue.TryPopBatch`,
  `Ready`.
- No wire change.

## v0.3.0 (2026-10-11)

- `Session.Reset` (CLOSE code 2, announced by feature bit `FeatureReset`;
  sent as a plain close to v0.2 peers).
- A session cut with its connection reads the connection's error, never
  `io.EOF`; `Session.Done`; session read deadlines (net/http serves
  sessions); `WriteBuffers`. Write deadlines are not supported.

## v0.2.1 (2026-10-11)

- A race at liveness start fixed; credit returns in quarter-window steps.

## v0.2.0 (2026-10-11)

- Wire version 2, negotiated in the hello (version 1 served byte for
  byte): `Client`/`Server` with an `Authenticator`, ping liveness driven
  by the `Liveness` presets, GOAWAY, `Pool`, `Observer`, `Credit` for
  callers with a transport of their own.

## v0.1.0 (2026-10-11)

- Wire version 1, extracted unchanged from an existing TCP data plane.
