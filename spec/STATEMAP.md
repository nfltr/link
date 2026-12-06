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
| `link.Conn.err` | field | `Link.tla`: err |
| `link.Conn.errMu` | field | none: a lock, no protocol state |
| `link.Conn.features` | field | `Link.tla`: Chain |
| `link.Conn.goAwayAt` | field | `Link.tla`: sentGA |
| `link.Conn.goingAway` | field | `Link.tla`: ga |
| `link.Conn.hop` | field | `HopHold.tla`: heldEver |
| `link.Conn.id` | field | none: peer identity from handshake |
| `link.Conn.inBuf` | field | none: write buffer turn bookkeeping abstracted |
| `link.Conn.lastData` | field | none: write scheduling fairness heuristic |
| `link.Conn.lastPing` | field | `Link.tla`: gaPinged |
| `link.Conn.live` | field | `Liveness.tla`: alive |
| `link.Conn.maxSessions` | field | `Link.tla`: Count |
| `link.Conn.mixed` | field | none: write scheduling fairness heuristic |
| `link.Conn.muteEndAck` | field | `EndAckLeg.tla`: RMute |
| `link.Conn.nc` | field | none: underlying net conn transport |
| `link.Conn.peerFeatures` | field | `Link.tla`: Chain |
| `link.Conn.peerGoAway` | field | `Link.tla`: peerGA |
| `link.Conn.peerGoAwayOnce` | field | none: once guard for channel close |
| `link.Conn.peerMaxSessions` | field | `Link.tla`: Count |
| `link.Conn.pong` | field | `Link.tla`: pong |
| `link.Conn.pongEnd` | field | none: write buffer coalescing offset |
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
| `link.Conn.smu` | field | none: a lock, no protocol state |
| `link.Conn.spare` | field | none: waiter reuse pool |
| `link.Conn.syncs` | field | `Link.tla`: pings |
| `link.Conn.t0` | field | `Liveness.tla`: now |
| `link.Conn.ticket` | field | none: write ticket queue order |
| `link.Conn.turns` | field | none: write scheduling turns |
| `link.Conn.tx` | field | none: stats counter |
| `link.Conn.waiters` | field | none: goroutine parking bookkeeping |
| `link.Conn.wbuf` | field | `Link.tla`: out |
| `link.Conn.werr` | field | `Link.tla`: err |
| `link.Conn.wmu` | field | none: a lock, no protocol state |
| `link.Conn.writing` | field | none: write in flight flag |
| `link.Credit.blocked` | field | `CreditGrow.tla`: Block |
| `link.Credit.budget` | field | `CreditGrow.tla`: Thr |
| `link.Credit.closed` | field | none: channel waking waiters |
| `link.Credit.cut` | field | `Link.tla`: cut |
| `link.Credit.flush` | field | none: flush hook callback |
| `link.Credit.grant` | field | `Link.tla`: SendWindow |
| `link.Credit.grown` | field | `CreditGrow.tla`: grown |
| `link.Credit.grows` | field | `CreditGrow.tla`: Thr |
| `link.Credit.growths` | field | none: stats counter |
| `link.Credit.gt` | field | none: trace hook |
| `link.Credit.mu` | field | none: a lock, no protocol state |
| `link.Credit.obs` | field | none: observer callback |
| `link.Credit.once` | field | none: once guard for close |
| `link.Credit.opened` | field | `Link.tla`: Count |
| `link.Credit.openedN` | field | none: stats counter |
| `link.Credit.peerWindow` | field | `Link.tla`: Win |
| `link.Credit.queued` | field | `Link.tla`: dlv |
| `link.Credit.sessions` | field | `Link.tla`: cr |
| `link.Credit.tr` | field | none: trace hook |
| `link.Credit.waitNanos` | field | none: stats counter |
| `link.Credit.waits` | field | none: stats counter |
| `link.Credit.winMax` | field | `CreditGrow.tla`: Thr |
| `link.Credit.window` | field | `Link.tla`: Win |
| `link.Mux.acks` | field | `EndAckLeg.tla`: sw |
| `link.Mux.c` | field | none: owning connection pointer |
| `link.Mux.cutEnded` | field | `Link.tla`: CutEnded |
| `link.Mux.cutting` | field | `Link.tla`: CutBegin |
| `link.Mux.done` | field | `Link.tla`: down |
| `link.Mux.ids` | field | `Link.tla`: Owner |
| `link.Mux.leaving` | field | `Link.tla`: GoAway |
| `link.Mux.left` | field | `Link.tla`: Leave |
| `link.Mux.mu` | field | none: a lock, no protocol state |
| `link.Mux.refusals` | field | `Link.tla`: Refusing |
| `link.Mux.refused` | field | none: channel for refusal goroutine end |
| `link.Mux.refusing` | field | `Link.tla`: Refusing |
| `link.Mux.sess` | field | `Link.tla`: ss |
| `link.Mux.shut` | field | `Link.tla`: wshut |
| `link.Mux.used` | field | `Pool.tla`: sess |
| `link.Pool.cancel` | field | none: context cancel func |
| `link.Pool.cfg` | field | none: configuration, fixed at start |
| `link.Pool.changed` | field | `Pool.tla`: Changed |
| `link.Pool.conns` | field | `Pool.tla`: cs |
| `link.Pool.ctx` | field | none: a cancellation context, no protocol state |
| `link.Pool.dials` | field | `Pool.tla`: dials |
| `link.Pool.drainSnapped` | field | none: test hook |
| `link.Pool.ended` | field | none: stats counters |
| `link.Pool.growing` | field | `Pool.tla`: gr |
| `link.Pool.mu` | field | none: a lock, no protocol state |
| `link.Pool.refused` | field | none: a redial backoff delay, which Pool.tla abstracts (README L4) |
| `link.Pool.tr` | field | none: trace hook |
| `link.Session.accepter` | field | `Link.tla`: Owner |
| `link.Session.ack` | field | `EndAckLeg.tla`: sw |
| `link.Session.ackMu` | field | none: a lock, no protocol state |
| `link.Session.acked` | field | `EndAckLeg.tla`: eackSent |
| `link.Session.ans` | field | `Link.tla`: ss |
| `link.Session.ansOnce` | field | none: once guard |
| `link.Session.answered` | field | `Link.tla`: Answered |
| `link.Session.answers` | field | `Link.tla`: Chain |
| `link.Session.chain` | field | `Link.tla`: Chain |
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
| `link.Session.got` | field | `Link.tla`: sent |
| `link.Session.halfClosed` | field | `Link.tla`: CloseWriteMark |
| `link.Session.header` | field | none: opaque open payload |
| `link.Session.heldAck` | field | `HopHold.tla`: heldEver |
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
| `link.Session.wd` | field | `SessionWrite.tla`: past |
| `link.Session.wdCh` | field | `SessionWrite.tla`: ch |
| `link.Session.wdGen` | field | `SessionWrite.tla`: Set |
| `link.Session.wdMu` | field | none: a lock, no protocol state |
| `link.Session.wdTimer` | field | `SessionWrite.tla`: armed |
| `link.Session.wrote` | field | `EndAckLeg.tla`: EmptyClosed |
| `link.Session.wtr` | field | none: trace hook |
| `link.abortRefuse` | state | `Link.tla`: Refuse |
| `link.abortReset` | state | `Link.tla`: ABT |
| `link.ackWait.done` | field | `EndAckLeg.tla`: sw |
| `link.ackWait.empty` | field | `EndAckLeg.tla`: EmptyClosed |
| `link.ackWait.err` | field | `EndAckLeg.tla`: ErrTruth |
| `link.closeFull` | state | `Link.tla`: Full |
| `link.closeHalf` | state | `Link.tla`: Half |
| `link.closeReset` | state | `Link.tla`: RST |
| `link.featureGrow` | state | `CreditGrow.tla`: Thr |
| `link.featureReset` | state | `Link.tla`: RST |
| `link.finRecv` | state | `Link.tla`: RecvClose |
| `link.finSent` | state | `Link.tla`: CloseWriteSend |
| `link.joint.chain` | field | none: chain metadata for observer |
| `link.joint.cut` | field | `RelayedClose.tla`: Cut |
| `link.joint.done` | field | none: completion callback |
| `link.joint.err` | field | `Join.tla`: crashed |
| `link.joint.first` | field | none: observer timing |
| `link.joint.held` | field | `HopHold.tla`: heldEver |
| `link.joint.jtr` | field | none: trace hook |
| `link.joint.left` | field | `Join.tla`: ceof |
| `link.joint.moved` | field | none: stats counter |
| `link.joint.mu` | field | none: a lock, no protocol state |
| `link.joint.n` | field | none: stats counter |
| `link.joint.obs` | field | none: observer callback |
| `link.joint.over` | field | `Join.tla`: cend |
| `link.joint.pending` | field | `HopHold.tla`: inRcv |
| `link.joint.s` | field | `Join.tla`: cw |
| `link.joint.taking` | field | `RelayedClose.tla`: JAck |
| `link.joint.whole` | field | `JoinClose.tla`: whole |
| `link.sessionCredit.answered` | field | `Link.tla`: Answered |
| `link.sessionCredit.bsent` | field | `CreditGrow.tla`: bsent |
| `link.sessionCredit.by` | field | `Link.tla`: Owner |
| `link.sessionCredit.consumed` | field | `Link.tla`: cr |
| `link.sessionCredit.epoch` | field | `CreditGrow.tla`: epoch |
| `link.sessionCredit.fins` | field | `Link.tla`: ss |
| `link.sessionCredit.granted` | field | `EndAckLeg.tla`: Took |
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
| `link.statusBound` | state | `Trace.tla`: Up |
| `link.statusRefused` | state | gap: the hello handshake (admission) is not modelled; the spec starts at Up |
| `link.typeAbort` | frame | `Link.tla`: Refuse |
| `link.typeAccept` | frame | `Link.tla`: RecvAccept |
| `link.typeChainOpen` | frame | `Link.tla`: RecvOpen |
| `link.typeClose` | frame | `Link.tla`: RecvClose |
| `link.typeData` | frame | `Link.tla`: RecvData |
| `link.typeEndAck` | frame | `EndAckLeg.tla`: SRecv |
| `link.typeGoAway` | frame | `Link.tla`: GoAway |
| `link.typeMsg` | frame | gap: message frames are not modelled (README "What is abstracted"); a Mux drops them |
| `link.typeOpen` | frame | `Link.tla`: RecvOpen |
| `link.typePing` | frame | `Link.tla`: Ping |
| `link.typePong` | frame | `Link.tla`: Pong |
| `link.typeWindow` | frame | `Link.tla`: RecvWindow |
| `pathswitch.Conn.ab` | field | `DirectPath.tla`: ab |
| `pathswitch.Conn.acked` | field | `DirectPath.tla`: acked |
| `pathswitch.Conn.buf` | field | none: send buffer abstracted |
| `pathswitch.Conn.cfg` | field | none: configuration, fixed at start |
| `pathswitch.Conn.client` | field | `DirectPath.tla`: decider |
| `pathswitch.Conn.closed` | field | `DirectPath.tla`: SFin, sFin |
| `pathswitch.Conn.cond` | field | none: condition variable |
| `pathswitch.Conn.cur` | field | `DirectPath.tla`: Cur, sEp, rEp |
| `pathswitch.Conn.detach` | field | none: detach timer |
| `pathswitch.Conn.done` | field | none: wake channel |
| `pathswitch.Conn.ep` | field | `DirectPath.tla`: sEp, rEp |
| `pathswitch.Conn.err` | field | `DirectPath.tla`: sGone, rGone |
| `pathswitch.Conn.gone` | field | `DirectPath.tla`: sLeft, rLeft |
| `pathswitch.Conn.grow` | field | `DirectPath.tla`: Limited, NewW |
| `pathswitch.Conn.heard` | field | `DirectPath.tla`: LingerOut, vanished |
| `pathswitch.Conn.hi` | field | `DirectPath.tla`: hi |
| `pathswitch.Conn.mu` | field | none: a lock, no protocol state |
| `pathswitch.Conn.nxt` | field | `DirectPath.tla`: nxt |
| `pathswitch.Conn.old` | field | `DirectPath.tla`: st |
| `pathswitch.Conn.rAck` | field | `DirectPath.tla`: rAck |
| `pathswitch.Conn.rEOF` | field | `DirectPath.tla`: rEOF |
| `pathswitch.Conn.rEnd` | field | `DirectPath.tla`: rEnds |
| `pathswitch.Conn.rEndHere` | field | `DirectPath.tla`: rEndHere |
| `pathswitch.Conn.rLost` | field | `DirectPath.tla`: rShut, RCloseReset |
| `pathswitch.Conn.rShut` | field | `DirectPath.tla`: rShut |
| `pathswitch.Conn.rbuf` | field | none: receive buffer abstracted |
| `pathswitch.Conn.rcvd` | field | `DirectPath.tla`: rcvd |
| `pathswitch.Conn.sWait` | field | `DirectPath.tla`: sWait |
| `pathswitch.Conn.tr` | field | none: trace hook |
| `pathswitch.Conn.w` | field | `DirectPath.tla`: w |
| `pathswitch.abLocal` | state | `DirectPath.tla`: ab |
| `pathswitch.abNone` | state | `DirectPath.tla`: ab |
| `pathswitch.abPeer` | state | `DirectPath.tla`: ab |
| `pathswitch.fAbort` | frame | `DirectPath.tla`: Abort |
| `pathswitch.fAck` | frame | `DirectPath.tla`: Ack |
| `pathswitch.fData` | frame | `DirectPath.tla`: Send |
| `pathswitch.fEnd` | frame | `DirectPath.tla`: Fin |
| `pathswitch.fOpen` | frame | `DirectPath.tla`: Open |
| `pathswitch.fResume` | frame | `DirectPath.tla`: Resume |
| `pathswitch.flagAbort` | state | `DirectPath.tla`: Abort |
| `pathswitch.growth.a0` | field | `DirectPath.tla`: NewW |
| `pathswitch.growth.t0` | field | `DirectPath.tla`: NewW |
| `pathswitch.growth.waiting` | field | `DirectPath.tla`: Limited |
| `pathswitch.pstream.ctrl` | field | `DirectPath.tla`: d, k |
| `pathswitch.pstream.dead` | field | `DirectPath.tla`: st |
| `pathswitch.pstream.ended` | field | `DirectPath.tla`: st |
| `pathswitch.pstream.epoch` | field | `DirectPath.tla`: sEp, rEp |
| `pathswitch.pstream.fin` | field | `DirectPath.tla`: sFin, rFin |
| `pathswitch.pstream.path` | field | `DirectPath.tla`: st |
| `pathswitch.pstream.r` | field | none: bufio reader |
| `pathswitch.pstream.s` | field | `DirectPath.tla`: st |
| `peerlink.joint.c` | field | none: conn plumbing |
| `peerlink.joint.chain` | field | none: chain metadata |
| `peerlink.joint.done` | field | none: completion callback |
| `peerlink.joint.err` | field | none: error report |
| `peerlink.joint.fin` | field | `Join.tla`: d1 |
| `peerlink.joint.first` | field | none: stats timestamp |
| `peerlink.joint.held` | field | `JoinClose.tla`: whole |
| `peerlink.joint.left` | field | `Join.tla`: d0, d1 |
| `peerlink.joint.moved` | field | none: byte stats |
| `peerlink.joint.mu` | field | none: a lock, no protocol state |
| `peerlink.joint.n` | field | none: byte stats |
| `peerlink.joint.obs` | field | none: observer hook |
| `peerlink.joint.over` | field | `Join.tla`: d0, d1 |
| `peerlink.joint.pending` | field | `JoinClose.tla`: whole |
| `peerlink.joint.syncing` | field | `HopHold.tla`: syncing |
| `peerlink.joint.tr` | field | none: trace hook |
| `peerlink.session.Session` | field | none: embedded session |
| `peerlink.session.done` | field | none: drain callback |
| `peerlink.session.once` | field | none: once guard |
| `quiclink.Session.aDone` | field | gap: chain answer read state not modeled; quiclink chain answers have no spec |
| `quiclink.Session.aErr` | field | gap: chain answer error not modeled; quiclink chain answers have no spec |
| `quiclink.Session.abuf` | field | none: answer read buffer |
| `quiclink.Session.accepter` | field | none: role flag |
| `quiclink.Session.amu` | field | none: a lock, no protocol state |
| `quiclink.Session.ans` | field | gap: chain answer sent flag not modeled; quiclink chain answers have no spec |
| `quiclink.Session.ansOnce` | field | none: once guard |
| `quiclink.Session.c` | field | none: conn pointer |
| `quiclink.Session.chain` | field | none: chain metadata |
| `quiclink.Session.closed` | field | `EndAckLeg.tla`: ret |
| `quiclink.Session.ends` | field | `EndAckLeg.tla`: ret, back |
| `quiclink.Session.once` | field | none: once guard |
| `quiclink.Session.over` | field | none: datagram teardown flag |
| `quiclink.Session.pathLen` | field | none: chain metadata |
| `quiclink.Session.reset` | field | `EndAckLeg.tla`: sreset, rfail |
| `quiclink.Session.stream` | field | none: quic stream handle |
| `quiclink.Session.wrote` | field | `EndAckLeg.tla`: sw |
| `quiclink.conn.active` | field | none: drain session count |
| `quiclink.conn.chain` | field | none: negotiated option |
| `quiclink.conn.ctl` | field | none: control stream handle |
| `quiclink.conn.dOnce` | field | none: once guard |
| `quiclink.conn.dg` | field | none: datagram receivers |
| `quiclink.conn.done` | field | `Join.tla`: pclosed |
| `quiclink.conn.ec` | field | none: stream id registry |
| `quiclink.conn.endack` | field | `EndAckLeg.tla`: Kind |
| `quiclink.conn.gone` | field | `Join.tla`: dr |
| `quiclink.conn.idle` | field | none: wake channel |
| `quiclink.conn.n` | field | none: node pointer |
| `quiclink.conn.peer` | field | none: peer name |
| `quiclink.conn.q` | field | none: quic conn handle |
| `quiclink.ctlAbort` | frame | `EndAckLeg.tla`: back, sfail |
| `quiclink.ctlClean` | frame | `EndAckLeg.tla`: rclosed, EmptyClosed |
| `quiclink.ctlEndAck` | frame | `EndAckLeg.tla`: eackSent, back |
| `quiclink.ctlReceipt` | frame | `EndAckLeg.tla`: AtReceipt |
| `quiclink.endState.ackMu` | field | none: a lock, no protocol state |
| `quiclink.endState.acked` | field | `EndAckLeg.tla`: eackSent |
| `quiclink.endState.eOnce` | field | none: once guard |
| `quiclink.endState.end` | field | `EndAckLeg.tla`: ret, back |
| `quiclink.endState.endErr` | field | `EndAckLeg.tla`: sfail |
| `quiclink.endState.eof` | field | `EndAckLeg.tla`: eof |
| `quiclink.endState.gOnce` | field | none: once guard |
| `quiclink.endState.grantF` | field | none: grant callback |
| `quiclink.endState.grants` | field | `EndAckLeg.tla`: SIdle, idled |
| `quiclink.endState.held` | field | `HopHold.tla`: st, HoldFin |
| `quiclink.endState.rOnce` | field | none: once guard |
| `quiclink.endState.rcv` | field | `EndAckLeg.tla`: AtReceipt |
| `quiclink.watchState.last` | field | `QuicWatch.tla`: fresh |
| `quiclink.watchState.prev` | field | `QuicWatch.tla`: prev |
| `quiclink.watchState.seen` | field | `QuicWatch.tla`: seen |
