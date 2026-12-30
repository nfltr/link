# State map: the code's frames and states, and the spec that stands for each

Checked by `make check-spec-map` (`TestSpecStateMap`, spec_statemap_test.go):
every frame type, every constant naming a session's, path's or stream's
state and every field of the structs holding that state (link,
pathswitch, peerlink, quiclink) has one row here. The third column names
the spec module and the actions, variables or constants that stand for
it (each must be an identifier of that module), or `none:` and why it is
not protocol state (a lock, a configuration, a statistic, a buffer the
model abstracts), or `gap:` and what the spec lacks. A frame is never
`none:`. A new frame, state or field without a row fails the check; so
does a row whose code or spec name is gone. `SPEC_MAP_DUMP=1 go test -run
TestSpecStateMap -v .` lists the code's rows.

Open gaps (the spec does not have them yet): every `gap:` row below.

| code | kind | spec |
|---|---|---|
| `link.Conn.abandoned` | field | none: write ticket bookkeeping for waiting senders |
| `link.Conn.aborted` | field | none: stats counter |
| `link.Conn.cause` | field | none: error cause reported to caller |
| `link.Conn.closing` | field | `Link.tla`: wshut |
| `link.Conn.credit` | field | `Link.tla`: cr |
| `link.Conn.dialer` | field | `Link.tla`: Owner |
| `link.Conn.downOne` | field | none: once guard for teardown |
| `link.Conn.drained` | field | `Link.tla`: drained |
| `link.Conn.drainedOnce` | field | none: once guard for close |
| `link.Conn.endAckIdle` | field | `EndAckLeg.tla`: SIdle |
| `link.Conn.err` | field | `Liveness.tla`: dead |
| `link.Conn.errMu` | field | none: a lock, no protocol state |
| `link.Conn.features` | field | none: feature bits; the required ones are checked at the handshake (checkFeatures), FeatureReset picks close code 2 |
| `link.Conn.gaOut` | field | `Link.tla`: sentGA, CutForget |
| `link.Conn.gaOutOnce` | field | none: once guard for close |
| `link.Conn.goAwayAt` | field | `Link.tla`: sentGA |
| `link.Conn.goingAway` | field | `Link.tla`: ga |
| `link.Conn.hop` | field | none: configuration (Config.Hop), assigned once and never read in package link |
| `link.Conn.id` | field | none: peer identity from handshake |
| `link.Conn.inBuf` | field | none: write buffer turn bookkeeping abstracted |
| `link.Conn.lastData` | field | none: write scheduling fairness heuristic |
| `link.Conn.lastPing` | field | `Link.tla`: pings, gaPinged |
| `link.Conn.live` | field | `Liveness.tla`: Iv, To |
| `link.Conn.maxSessions` | field | `Link.tla`: MaxSess |
| `link.Conn.mixed` | field | none: write scheduling fairness heuristic |
| `link.Conn.muteEndAck` | field | `EndAckLeg.tla`: RMute |
| `link.Conn.nc` | field | none: underlying net conn transport |
| `link.Conn.peerFeatures` | field | none: feature bits; the required ones are checked at the handshake (checkFeatures), FeatureReset picks close code 2 |
| `link.Conn.peerGA` | field | `Link.tla`: gaWhy |
| `link.Conn.peerGoAway` | field | `Link.tla`: peerGA |
| `link.Conn.peerGoAwayOnce` | field | none: once guard for channel close |
| `link.Conn.peerMaxSessions` | field | `Link.tla`: MaxSess |
| `link.Conn.pong` | field | `Link.tla`: pong |
| `link.Conn.pongEnd` | field | `Link.tla`: Pong |
| `link.Conn.rbig` | field | none: read buffer pool |
| `link.Conn.rbuf` | field | none: read-ahead buffer |
| `link.Conn.rerr` | field | none: read-ahead error carry |
| `link.Conn.rfull` | field | none: read-ahead heuristic |
| `link.Conn.rhdr` | field | none: header scratch buffer |
| `link.Conn.rlong` | field | none: read-ahead heuristic |
| `link.Conn.rsmall` | field | none: read buffer |
| `link.Conn.rx` | field | none: stats counter |
| `link.Conn.rxAt` | field | `Liveness.tla`: rx |
| `link.Conn.serving` | field | none: write ticket queue order |
| `link.Conn.sentGA` | field | `Link.tla`: gaWhy |
| `link.Conn.smu` | field | none: a lock, no protocol state |
| `link.Conn.spare` | field | none: waiter reuse pool |
| `link.Conn.syncs` | field | `Join.tla`: d0 |
| `link.Conn.t0` | field | `Liveness.tla`: now |
| `link.Conn.ticket` | field | none: write ticket queue order |
| `link.Conn.turns` | field | none: write scheduling turns |
| `link.Conn.tx` | field | none: stats counter |
| `link.Conn.txAt` | field | `Liveness.tla`: tx |
| `link.Conn.waiters` | field | none: goroutine parking bookkeeping |
| `link.Conn.woken` | field | none: a count of parkLocked's wakes, read by a test |
| `link.Conn.wbuf` | field | `Link.tla`: out |
| `link.Conn.werr` | field | none: sticky transport write error, the net conn's failure (abstracted like nc) |
| `link.Conn.wmu` | field | none: a lock, no protocol state |
| `link.Conn.writing` | field | none: write in flight flag |
| `link.Credit.blocked` | field | `CreditGrow.tla`: Block |
| `link.Credit.budget` | field | `CreditGrow.tla`: G |
| `link.Credit.closed` | field | `Link.tla`: closed |
| `link.Credit.cut` | field | none: observer bookkeeping (cutSessions already reported SessionClose) |
| `link.Credit.flush` | field | none: flush hook callback |
| `link.Credit.grant` | field | `Link.tla`: SendWindow |
| `link.Credit.grown` | field | `CreditGrow.tla`: grown |
| `link.Credit.grows` | field | gap: FeatureGrow negotiation is not modelled (CreditGrow.tla assumes it on, Link.tla off); cannot lose/dup/reorder/hang: set once at the handshake from features&peerFeatures (conn.go:272), the same on both ends; each mode is checked (CreditGrow.tla on, Link.tla off) and no session sees a switch |
| `link.Credit.growths` | field | none: stats counter |
| `link.Credit.gt` | field | none: trace hook |
| `link.Credit.mu` | field | none: a lock, no protocol state |
| `link.Credit.obs` | field | none: observer callback |
| `link.Credit.once` | field | none: once guard for close |
| `link.Credit.opened` | field | `Link.tla`: Count |
| `link.Credit.openedN` | field | none: stats counter |
| `link.Credit.peerWindow` | field | `Link.tla`: Win |
| `link.Credit.queued` | field | none: stats counter (the sum of Link.tla dlv, read only by Stats) |
| `link.Credit.sessions` | field | `Link.tla`: cr |
| `link.Credit.tr` | field | none: trace hook |
| `link.Credit.waitNanos` | field | none: stats counter |
| `link.Credit.waits` | field | none: stats counter |
| `link.Credit.winMax` | field | `CreditGrow.tla`: Max |
| `link.Credit.window` | field | `Link.tla`: Win |
| `link.Mux.acks` | field | `EndAckLeg.tla`: ret |
| `link.Mux.c` | field | none: owning connection pointer |
| `link.Mux.cutEnded` | field | `Link.tla`: cut, CutEnd |
| `link.Mux.cutting` | field | `Link.tla`: cut |
| `link.Mux.done` | field | `Link.tla`: down |
| `link.Mux.ids` | field | `Link.tla`: Owner |
| `link.Mux.owed` | field | `HopHold.tla`: Leave, told |
| `link.Mux.leaving` | field | `Link.tla`: sentGA, LeaveWhenDrained |
| `link.Mux.left` | field | `Link.tla`: Leave |
| `link.Mux.mu` | field | none: a lock, no protocol state |
| `link.Mux.refusals` | field | `Link.tla`: RefusalDue |
| `link.Mux.refused` | field | none: channel for refusal goroutine end |
| `link.Mux.refusing` | field | `Link.tla`: RefusalDue |
| `link.Mux.sess` | field | `Link.tla`: ss |
| `link.Mux.shut` | field | `Link.tla`: wshut |
| `link.Mux.used` | field | none: feeds only the redial backoff (Pool.refused), which Pool.tla abstracts (README L4) |
| `link.Pool.cancel` | field | none: context cancel func |
| `link.Pool.cfg` | field | none: configuration, fixed at start |
| `link.Pool.changed` | field | `Pool.tla`: Changed |
| `link.Pool.conns` | field | `Pool.tla`: cs |
| `link.Pool.ctx` | field | `Pool.tla`: pc |
| `link.Pool.dials` | field | `Pool.tla`: dials |
| `link.Pool.drainSnapped` | field | none: test hook |
| `link.Pool.ended` | field | none: stats counters |
| `link.Pool.growing` | field | `Pool.tla`: gr |
| `link.Pool.mu` | field | none: a lock, no protocol state |
| `link.Pool.refused` | field | none: a redial backoff delay, which Pool.tla abstracts (README L4) |
| `link.Pool.tr` | field | none: trace hook |
| `link.Session.accepter` | field | `Link.tla`: Owner |
| `link.Session.ack` | field | `EndAckLeg.tla`: ret |
| `link.Session.ackMu` | field | none: a lock, no protocol state |
| `link.Session.acked` | field | `EndAckLeg.tla`: eackSent |
| `link.Session.owed` | field | `HopHold.tla`: Leave, told |
| `link.Session.ans` | field | `Link.tla`: Answered, Refusing |
| `link.Session.ansOnce` | field | none: once guard |
| `link.Session.answered` | field | `Link.tla`: Answered |
| `link.Session.chain` | field | none: open metadata (trace id, hop count), informational |
| `link.Session.closed` | field | `Link.tla`: ss |
| `link.Session.copiers` | field | `SessionRead.tla`: Copiers |
| `link.Session.cur` | field | `SessionRead.tla`: cur |
| `link.Session.dbg` | field | none: debug hook |
| `link.Session.dlGen` | field | `SessionRead.tla`: Clear |
| `link.Session.dlMu` | field | none: a lock, no protocol state |
| `link.Session.dlPast` | field | `SessionRead.tla`: dl |
| `link.Session.dlTimer` | field | `SessionRead.tla`: Fire |
| `link.Session.done` | field | `Link.tla`: ss |
| `link.Session.endOnce` | field | none: once guard |
| `link.Session.err` | field | `Link.tla`: ss |
| `link.Session.finRead` | field | `RelayedClose.tla`: ReadsEof |
| `link.Session.finSent` | field | `Link.tla`: ss |
| `link.Session.got` | field | `RelayedClose.tla`: EmptyClosed |
| `link.Session.halfClosed` | field | `Link.tla`: CloseWriteMark |
| `link.Session.header` | field | none: opaque open payload |
| `link.Session.heldAck` | field | `RelayedClose.tla`: JAck |
| `link.Session.id` | field | `Link.tla`: Sids |
| `link.Session.m` | field | none: owning mux pointer |
| `link.Session.once` | field | none: once guard |
| `link.Session.pathLen` | field | none: ACCEPT hop count informational |
| `link.Session.peerClosed` | field | `Link.tla`: RecvClose |
| `link.Session.peerHalf` | field | `Link.tla`: RecvClose |
| `link.Session.pump` | field | `SessionRead.tla`: pumped |
| `link.Session.pumping` | field | `SessionRead.tla`: PumpOn |
| `link.Session.q` | field | `SessionRead.tla`: q |
| `link.Session.rest` | field | `SessionRead.tla`: rest |
| `link.Session.rmu` | field | `SessionRead.tla`: lock |
| `link.Session.rt` | field | none: trace hook |
| `link.Session.shut` | field | `EndAckLeg.tla`: SClose |
| `link.Session.aheadOut` | field | `RelayedClose.tla`: cahead |
| `link.Session.onReset` | field | `RelayedClose.tla`: JAhead |
| `link.Session.resetN` | field | `RelayedClose.tla`: jtold |
| `link.Session.readN` | field | none: a joint's count base (the bytes a Read took before the join), not protocol state |
| `link.Session.wd` | field | `SessionWrite.tla`: past |
| `link.Session.wdCh` | field | `SessionWrite.tla`: ch |
| `link.Session.wdGen` | field | `SessionWrite.tla`: Set |
| `link.Session.wdMu` | field | none: a lock, no protocol state |
| `link.Session.wdTimer` | field | `SessionWrite.tla`: armed |
| `link.Session.wrote` | field | `EndAckLeg.tla`: EmptyClosed |
| `link.Session.wtr` | field | none: trace hook |
| `link.abortRefuse` | state | `Link.tla`: Refusing, RefusalDue |
| `link.abortReset` | state | `Link.tla`: ABT |
| `link.ackWait.done` | field | `EndAckLeg.tla`: ret |
| `link.ackWait.empty` | field | `EndAckLeg.tla`: EmptyClosed |
| `link.ackWait.err` | field | `EndAckLeg.tla`: ret |
| `link.closeFull` | state | `Link.tla`: Full |
| `link.closeHalf` | state | `Link.tla`: Half |
| `link.closeReset` | state | `Link.tla`: RST |
| `link.closeWait` | state | none: a constant, the bound of the socket's own close |
| `link.featureGrow` | state | `CreditGrow.tla`: SendCap |
| `link.featureResetAt` | state | `RelayedClose.tla`: jcnt |
| `link.featureReset` | state | `Link.tla`: RST |
| `link.finRecv` | state | `Link.tla`: RecvClose |
| `link.finSent` | state | `Link.tla`: CloseWriteSend |
| `link.joint.chain` | field | none: chain metadata for observer |
| `link.joint.cut` | field | `RelayedClose.tla`: d0 |
| `link.joint.done` | field | none: completion callback |
| `link.joint.err` | field | `RelayedClose.tla`: cabort |
| `link.joint.first` | field | none: observer timing |
| `link.joint.held` | field | gap: Forward's wait for the onward answer (direction 0's failure held until it comes) is not modelled; cannot lose/hang: held only defers direction 0's same ended() call until answered(), which every Forward path calls once (join.go answered(true) / answered(false) after each error case); Answered ends with in, out or AnswerTimeout |
| `link.joint.jtr` | field | none: trace hook |
| `link.joint.left` | field | `JoinClose.tla`: d0, d1 |
| `link.joint.moved` | field | none: stats counter |
| `link.joint.mu` | field | none: a lock, no protocol state |
| `link.joint.n` | field | none: stats counter |
| `link.joint.obs` | field | none: observer callback |
| `link.joint.over` | field | `JoinClose.tla`: d0, d1 |
| `link.joint.pending` | field | gap: Forward's wait for the onward answer before direction 1 starts is not modelled; cannot lose/hang: cleared under j.mu by answered(), called once on every Forward path; held runs after it, so direction 0's end is decided once |
| `link.joint.s` | field | none: handles of the two joined sessions |
| `link.joint.taking` | field | `RelayedClose.tla`: d1 |
| `link.joint.whole` | field | `JoinClose.tla`: whole |
| `link.sessionCredit.answered` | field | `Link.tla`: Answered |
| `link.sessionCredit.bsent` | field | `CreditGrow.tla`: bsent |
| `link.sessionCredit.by` | field | `Link.tla`: Owner |
| `link.sessionCredit.consumed` | field | `CreditGrow.tla`: cons |
| `link.sessionCredit.epoch` | field | `CreditGrow.tla`: epoch |
| `link.sessionCredit.fins` | field | `Link.tla`: ss |
| `link.sessionCredit.granted` | field | `EndAckLeg.tla`: Stalled |
| `link.sessionCredit.tx` | field | `RelayedClose.tla`: jsent |
| `link.sessionCredit.rstIn` | field | `RelayedClose.tla`: ccnt |
| `link.sessionCredit.rstAt` | field | `RelayedClose.tla`: ccnt |
| `link.sessionCredit.outAt` | field | `RelayedClose.tla`: cahead |
| `link.sessionCredit.rstOut` | field | `RelayedClose.tla`: jcnt |
| `link.sessionCredit.gs` | field | none: trace hook |
| `link.sessionCredit.held` | field | `CreditGrow.tla`: held |
| `link.sessionCredit.n` | field | `Link.tla`: cr |
| `link.sessionCredit.onGrant` | field | none: observer callback |
| `link.sessionCredit.owed` | field | `CreditGrow.tla`: owed |
| `link.sessionCredit.pend` | field | `Link.tla`: pend |
| `link.sessionCredit.rcvd` | field | `CreditGrow.tla`: rcvd |
| `link.sessionCredit.wake` | field | `CreditWaiters.tla`: woken |
| `link.sessionCredit.win` | field | `CreditGrow.tla`: win |
| `link.sessionCredit.wt` | field | none: trace hook |
| `link.sessionCredit.wtr` | field | none: trace hook |
| `link.statusBound` | state | gap: the hello handshake (admission) is not modelled; the spec starts at Up; cannot lose: the handshake ends before any Conn or session exists, so no session byte can be in flight |
| `link.statusRefused` | state | gap: the hello handshake (admission) is not modelled; the spec starts at Up; cannot lose: refusal is ErrRefused before any Conn exists (handshake.go readReplyV2), so there are no sessions to lose |
| `link.typeAbort` | frame | `Link.tla`: ABT, Closing |
| `link.typeAccept` | frame | `Link.tla`: RecvAccept |
| `link.typeChainOpen` | frame | `Link.tla`: RecvOpen |
| `link.typeClose` | frame | `Link.tla`: RecvClose |
| `link.typeData` | frame | `Link.tla`: RecvData |
| `link.typeEndAck` | frame | `EndAckLeg.tla`: SRecv |
| `link.typeGoAway` | frame | `Link.tla`: GoAway |
| `link.typeMsg` | frame | gap: message frames are not modelled (README "What is abstracted"); a Mux drops them; cannot lose session data: message frames carry no session bytes and take no credit; a Mux drops them by contract (sendMsg doc) |
| `link.typeOpen` | frame | `Link.tla`: RecvOpen |
| `link.typePing` | frame | `Link.tla`: Ping |
| `link.typePong` | frame | `Link.tla`: Pong |
| `link.typeWindow` | frame | `Link.tla`: RecvWindow |
| `pathswitch.Conn.ab` | field | `DirectPath.tla`: ab |
| `pathswitch.Conn.ackAt` | field | none: when the last ACK went; one held back is `Ack` not yet taken |
| `pathswitch.Conn.ackTimer` | field | none: a timer runs for the ACK held back |
| `pathswitch.Conn.acked` | field | `DirectPath.tla`: acked |
| `pathswitch.Conn.buf` | field | none: send buffer abstracted |
| `pathswitch.Conn.cfg` | field | none: configuration, fixed at start |
| `pathswitch.Conn.clk` | field | none: the clock its waits' bounds read (a test's is fake) |
| `pathswitch.Conn.client` | field | `DirectPath.tla`: decider |
| `pathswitch.Conn.closed` | field | `DirectPath.tla`: hi, Sendable |
| `pathswitch.Conn.cond` | field | none: condition variable |
| `pathswitch.Conn.cur` | field | `DirectPath.tla`: sEp, rEp |
| `pathswitch.Conn.detach` | field | none: detach timer |
| `pathswitch.Conn.done` | field | none: wake channel |
| `pathswitch.Conn.ep` | field | `DirectPath.tla`: sEp, rEp |
| `pathswitch.Conn.err` | field | `DirectPath.tla`: sGone, rGone |
| `pathswitch.Conn.gone` | field | `DirectPath.tla`: sLeft, rLeft |
| `pathswitch.Conn.grow` | field | `DirectPath.tla`: Limited, NewW |
| `pathswitch.Conn.heard` | field | `DirectPath.tla`: LingerOut |
| `pathswitch.Conn.hi` | field | `DirectPath.tla`: hi |
| `pathswitch.Conn.mu` | field | none: a lock, no protocol state |
| `pathswitch.Conn.nxt` | field | `DirectPath.tla`: nxt |
| `pathswitch.Conn.old` | field | `DirectPath.tla`: st |
| `pathswitch.Conn.rAck` | field | `DirectPath.tla`: rAck |
| `pathswitch.Conn.rEOF` | field | `DirectPath.tla`: rEOF |
| `pathswitch.Conn.rEnd` | field | `DirectPath.tla`: rEnds |
| `pathswitch.Conn.rEndHere` | field | `DirectPath.tla`: rEndHere |
| `pathswitch.Conn.rLost` | field | `DirectPath.tla`: got, EndRead, RCloseReset |
| `pathswitch.Conn.rShut` | field | `DirectPath.tla`: rShut |
| `pathswitch.Conn.rbuf` | field | none: receive buffer abstracted |
| `pathswitch.Conn.rcvd` | field | `DirectPath.tla`: rcvd |
| `pathswitch.Conn.sWait` | field | `DirectPath.tla`: sWait |
| `pathswitch.Conn.tr` | field | none: trace hook |
| `pathswitch.Conn.w` | field | `DirectPath.tla`: w |
| `pathswitch.abLocal` | state | `DirectPath.tla`: ab |
| `pathswitch.abNone` | state | `DirectPath.tla`: ab |
| `pathswitch.abPeer` | state | `DirectPath.tla`: ab |
| `pathswitch.fAbort` | frame | `DirectPath.tla`: Abort, SAbort |
| `pathswitch.fAck` | frame | `DirectPath.tla`: Ack |
| `pathswitch.fData` | frame | `DirectPath.tla`: Send |
| `pathswitch.fEnd` | frame | `DirectPath.tla`: Send, SendEndEarly |
| `pathswitch.fOpen` | frame | `DirectPath.tla`: Open |
| `pathswitch.fResume` | frame | `DirectPath.tla`: Resume |
| `pathswitch.growth.a0` | field | `DirectPath.tla`: NewW |
| `pathswitch.growth.t0` | field | `DirectPath.tla`: NewW |
| `pathswitch.growth.waiting` | field | `DirectPath.tla`: Limited |
| `pathswitch.pstream.abSent` | field | `DirectPath.tla`: sAbOn |
| `pathswitch.pstream.ctrl` | field | `DirectPath.tla`: d, k |
| `pathswitch.pstream.dead` | field | `DirectPath.tla`: st |
| `pathswitch.pstream.ended` | field | `DirectPath.tla`: st |
| `pathswitch.pstream.epoch` | field | `DirectPath.tla`: sEp, rEp |
| `pathswitch.pstream.fin` | field | `DirectPath.tla`: sGot, rGot |
| `pathswitch.pstream.path` | field | `DirectPath.tla`: st |
| `pathswitch.pstream.r` | field | none: bufio reader |
| `pathswitch.pstream.s` | field | `DirectPath.tla`: st |
| `peerlink.joint.c` | field | none: conn plumbing |
| `peerlink.joint.chain` | field | none: chain metadata |
| `peerlink.joint.cut` | field | `RelayedClose.tla`: d0 |
| `peerlink.joint.done` | field | none: completion callback |
| `peerlink.joint.err` | field | none: error report |
| `peerlink.joint.fin` | field | `Join.tla`: d1 |
| `peerlink.joint.first` | field | none: stats timestamp |
| `peerlink.joint.held` | field | gap: direction 0's failed end held while Forward awaits the onward answer is not modelled; cannot lose/hang: as link.joint.held; peerlink/chain.go calls answered(true) or answered(false) on every Forward path |
| `peerlink.joint.left` | field | `Join.tla`: d0, d1 |
| `peerlink.joint.moved` | field | none: byte stats |
| `peerlink.joint.mu` | field | none: a lock, no protocol state |
| `peerlink.joint.n` | field | none: byte stats |
| `peerlink.joint.obs` | field | none: observer hook |
| `peerlink.joint.over` | field | `Join.tla`: d0, d1 |
| `peerlink.joint.pending` | field | gap: Forward's wait for the onward answer (which holds direction 0's failure) is not modelled; cannot lose/hang: as link.joint.pending (peerlink/chain.go answered) |
| `peerlink.joint.syncing` | field | `HopHold.tla`: syncing |
| `peerlink.joint.tr` | field | none: trace hook |
| `peerlink.session.Session` | field | none: embedded session |
| `peerlink.session.done` | field | none: drain callback |
| `peerlink.session.once` | field | none: once guard |
| `quiclink.Session.aDone` | field | gap: chain answer read state not modeled; quiclink chain answers have no spec; cannot lose/reorder: the answer is read once under amu, reading at most parseAnswer's need, so no session byte is consumed; a deadline keeps abuf and the read resumes |
| `quiclink.Session.aErr` | field | gap: chain answer error not modeled; quiclink chain answers have no spec; cannot lose: the answer's sticky result under amu; the stream is cancelled only for a refusal (no data follows) |
| `quiclink.Session.abuf` | field | none: answer read buffer |
| `quiclink.Session.accepter` | field | none: role flag |
| `quiclink.Session.amu` | field | none: a lock, no protocol state |
| `quiclink.Session.ans` | field | gap: chain answer sent flag not modeled; quiclink chain answers have no spec; cannot reorder: the accepter's answer is written inside ansOnce before any data (autoAccept); ans is only a fast path, and a racing writer blocks in ansOnce until the answer is written |
| `quiclink.Session.ansOnce` | field | none: once guard |
| `quiclink.Session.c` | field | none: conn pointer |
| `quiclink.Session.chain` | field | none: chain metadata |
| `quiclink.Session.closed` | field | none: local flag typing a Write's error as net.ErrClosed |
| `quiclink.Session.ends` | field | `EndAckLeg.tla`: ret, back |
| `quiclink.Session.once` | field | none: once guard |
| `quiclink.Session.over` | field | none: datagram teardown flag |
| `quiclink.Session.pathLen` | field | none: chain metadata |
| `quiclink.Session.reset` | field | `EndAckLeg.tla`: sreset, rfail |
| `quiclink.Session.stream` | field | none: quic stream handle |
| `quiclink.Session.wrote` | field | `EndAckLeg.tla`: sw |
| `quiclink.conn.active` | field | `QuicDrain.tla`: active, Idle |
| `quiclink.conn.accepted` | field | `QuicDrain.tla`: accepted, Arrive |
| `quiclink.conn.opened` | field | `QuicDrain.tla`: opened, OpenStream, SendDone |
| `quiclink.conn.peerOpened` | field | `QuicDrain.tla`: peerOpened, Recv |
| `quiclink.conn.pending` | field | `QuicDrain.tla`: pending, Arrive, Count, Refuse |
| `quiclink.conn.dOnce` | field | none: once guard |
| `quiclink.conn.dg` | field | none: datagram receivers |
| `quiclink.conn.done` | field | `QuicDrain.tla`: done, CloseCheck |
| `quiclink.conn.ec` | field | none: stream id registry, and the control messages not yet written (`QuicDrain.tla` ctl holds them in order, written or not) |
| `quiclink.conn.gone` | field | `QuicDrain.tla`: gone, Pick |
| `quiclink.conn.idle` | field | none: wake channel |
| `quiclink.conn.n` | field | none: node pointer |
| `quiclink.conn.peer` | field | none: peer name |
| `quiclink.conn.q` | field | none: quic conn handle |
| `quiclink.ctlAbort` | frame | `EndAckLeg.tla`: back, sfail |
| `quiclink.ctlClean` | frame | `EndAckLeg.tla`: back, RClose |
| `quiclink.ctlEndAck` | frame | `EndAckLeg.tla`: eackSent, back |
| `quiclink.ctlOpened` | frame | `QuicDrain.tla`: ctl, SendDone, Recv |
| `quiclink.ctlReceipt` | frame | `HopHold.tla`: rcvd, Recv |
| `quiclink.endState.ackMu` | field | none: a lock, no protocol state |
| `quiclink.endState.acked` | field | `EndAckLeg.tla`: eackSent |
| `quiclink.endState.eOnce` | field | none: once guard |
| `quiclink.endState.end` | field | `EndAckLeg.tla`: ret, back |
| `quiclink.endState.endErr` | field | `EndAckLeg.tla`: sfail |
| `quiclink.endState.eof` | field | `EndAckLeg.tla`: eof |
| `quiclink.endState.gOnce` | field | none: once guard |
| `quiclink.endState.grantF` | field | none: grant callback |
| `quiclink.endState.grants` | field | `EndAckLeg.tla`: SIdle, idled |
| `quiclink.endState.held` | field | `HopHold.tla`: ExitEnd, Release |
| `quiclink.endState.rOnce` | field | none: once guard |
| `quiclink.endState.rcv` | field | `HopHold.tla`: rcvd |
| `quiclink.watchState.last` | field | `QuicWatch.tla`: fresh |
| `quiclink.watchState.prev` | field | `QuicWatch.tla`: prev |
| `quiclink.watchState.seen` | field | `QuicWatch.tla`: seen |
