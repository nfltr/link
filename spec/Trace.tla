-------------------------------- MODULE Trace --------------------------------
(* Trace validation (spec/README.md "Trace validation"): the steps a run of  *)
(* the Go code recorded (-tags linktrace) must be a behaviour of Link. Each  *)
(* line is one action of Link with its arguments; the values the code saw   *)
(* after the step (credit, held, grants) must be the model's. TLC accepts    *)
(* the trace when it reaches the last line (TraceAccepted).                  *)
EXTENDS TraceLog, Link, TLC

\* Link's constants, from the trace.
TraceSidsV == {Log[i].sid : i \in DOMAIN Log} \ {""}
UpOf(p) == Log[CHOOSE i \in DOMAIN Log : Log[i].ev = "Up" /\ Log[i].side = p]
TraceWinV == [p \in Sides |-> UpOf(p).n]
TraceOwnerV == [s \in TraceSidsV |->
    IF \E i \in DOMAIN Log : Log[i].ev \in {"Open", "OpenWait"} /\ Log[i].sid = s
    THEN Log[CHOOSE i \in DOMAIN Log : Log[i].ev \in {"Open", "OpenWait"} /\ Log[i].sid = s].side
    ELSE "?"]

\* The constants a .cfg replaces with these (Owner <- TraceOwner): TLC
\* evaluates such a definition at each use, but a module's constant
\* definitions once; each only names its value (*V), so a step reads it
\* instead of going over the trace again.
TraceOwner == TraceOwnerV
TraceSids == TraceSidsV
TraceWin == TraceWinV

\* ah, want: a hop's reset ahead of the bytes it counts (AheadStep, below).
VARIABLES l, more, ah, want
traceVars == <<vars, l, more, ah, want>>

E == Log[l]
P == E.side
S == E.sid

\* A received frame: the peer's next one is of the logged type, sid and n.
RecvStep ==
    LET f == Head(out[Peer(P)]) IN
    /\ out[Peer(P)] # <<>>
    /\ f.t = E.t
    /\ E.t \in {"open", "data", "win", "accept", "close"} => f.s = S
    /\ E.t \in {"data", "win"} => f.n = E.n
    /\ E.t = "goaway" => f.n = E.n                \* the reason read is the one sent
    \* 4: a refusal's ABORT; 3: an ABORT, Mux.cut's (DDL) or Session.Abort's
    /\ E.t = "close" => f.n \in (CASE E.n = 4 -> {ABT} [] E.n = 3 -> {ABT, DDL} [] OTHER -> {E.n})
    /\ Recv(P)
    /\ E.t \in {"data", "win"} /\ E.credit >= 0 =>
        cr'[P][S].on /\ cr'[P][S].n = E.credit /\ (E.t = "data" => cr'[P][S].held = E.held)
    \* A refusal's Credit.forget (its Forget 4) comes before its ABORT is
    \* buffered, End here: data read between is dropped, not charged; the
    \* model queues it for a session nothing reads and End drops (C12).
    /\ E.credit < 0 => ~cr[P][S].on \/ (E.t = "data" /\ Refusing(P, S))

\* Frames for a session already gone here, which the peer drops (Recv of
\* a session gone there, or never opened there). Trace.tla only, as
\* LateAbort; the code is right, each is a frame the peer forgot already
\* (spec/README.md C13). A Mux never reuses an id, so none reaches a later
\* session of the same id.
\* LateAccept: Session.answer after the peer's whole CLOSE or reset was read
\* (the session's Drop): Conn.sendAccept looks at nothing.
LateAccept(p, s) == Owner[s] # p /\ ss[p][s].st = "gone" /\ ~ss[p][s].acc
LateAcceptSend(p, s) ==
    /\ LateAccept(p, s)
    /\ ss' = [ss EXCEPT ![p][s].acc = TRUE]
    /\ Send(p, Frame("accept", s, 0))
    /\ UNCHANGED <<cr, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt>>
\* LateClose: Session.Close, Reset or CloseWrite of a session the peer's
\* reset or both halves' CLOSEs ended here: its frame goes (Conn.sendClose
\* looks at nothing), its Forget is LateAbortForget's. Or of a session
\* the peer opened that a drain deadline's cut aborted before any answer
\* (CutAborted: the cut took the answer, Session.fail): its Forget
\* forgets nothing more, its frame follows the cut's ABORT.
CutAborted(p, s) == ss[p][s].code = DDL /\ ~cr[p][s].on /\ ss[p][s].closing = 0 /\ ~Answered(p, s)
LateClose(p, s, code) ==
    /\ LateAbort(p, s) \/ CutAborted(p, s)
    /\ SendClose(p, s, code)
    /\ UNCHANGED <<cr, ss, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt>>
\* LateAcquire: a Write after the connection's end cut its session (Down)
\* takes credit (Session.acquire looks at the session's own close only,
\* the Credit keeps the session's), then its frame fails (Refund).
LateAcquire(p, s, n) ==
    /\ closed[p] /\ ss[p][s].st = "gone" /\ pend[p][s] = 0
    /\ cr[p][s].on /\ n > 0 /\ cr[p][s].n >= n
    /\ cr' = [cr EXCEPT ![p][s].n = @ - n]
    /\ pend' = [pend EXCEPT ![p][s] = n]
    /\ UNCHANGED <<out, ss, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt>>
\* LateRefusal: Mux.refuse of a session the peer opened whose whole CLOSE
\* (or reset) the receive loop read first, ending it here: its Forget
\* and ABORT go as LateAbort's, to a peer that dropped the session (C16).
LateRefusal(p, s) == Owner[s] # p /\ LateAbort(p, s)
\* Opening: an Open's session in Mux.sess before its OPEN's check (Mux.add
\* comes first): a drain deadline's cut takes it in its snapshot, the check
\* then fails (this side's GOAWAY went first), and the cut's ABORT goes for
\* an id the peer never heard of. No Open line names its owner ("?").
Opening(p) == {s \in Sids : Owner[s] \in {p, "?"} /\ ss[p][s].st = "none" /\ wt[p][s] = "no"}

\* PongAgain: keepAlive took two pings of a burst off its channel, the
\* first's pong no longer last in the write buffer (flushed): the second
\* is a frame of its own (C18). The model's one pong answered the latest;
\* this one an earlier ping, g 0 (no drain barrier: a ping's g only grows).
\* Never more pongs than pings read.
Lines(p, ev, t) == Cardinality({i \in 1..(l - 1) : Log[i].side = p /\ Log[i].ev = ev /\ (t # "" => Log[i].t = t)})
PongAgain(p) ==
    /\ pong[p] = 0 /\ Lines(p, "Pong", "") < Lines(p, "Recv", "ping")
    /\ Send(p, Frame("pong", NoSid, 0))
    /\ UNCHANGED <<cr, ss, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt>>
\* LateWait: a Write's check passed under wmu (Conn.sendData), then the
\* receive loop, which does not take wmu, read the peer's ABORT and dropped
\* the session, then the Write's wait was logged; its recheck fails before
\* any frame (Refund) (C18, as C12 b).
LateWait(p, s) ==
    /\ pend[p][s] > 0 /\ wt[p][s] = "no" /\ ~cr[p][s].on /\ ss[p][s].st = "gone"
    /\ wt' = [wt EXCEPT ![p][s] = "data"]
    /\ UNCHANGED <<out, cr, ss, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err>>
\* CutAbortClosing: Session.Abort (a joint's AbortWith) of a session the
\* drain deadline's cut aborted (its ABORT buffered: code DDL), answered
\* (CutAborted: unanswered): the cut forgot the credit, so Closing's ABT
\* guard (credit on) does not hold; the Abort's own ABORT follows the
\* cut's, which the peer drops (C18, as C13). Not before the cut's frame.
CutAbortClosing(p, s) ==
    /\ ss[p][s].st = "open" /\ ss[p][s].closing = 0 /\ ss[p][s].code = DDL /\ ~cr[p][s].on
    /\ ss' = [ss EXCEPT ![p][s].closing = ABT + 1, ![p][s].own = Own(p, s, ABT)]
    /\ UNCHANGED <<out, cr, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt>>

\* Session.Write calls at once (the Write/Write pair, spec/README.md
\* "Session API pairs", C14): each takes its credit (Credit.acquire, its
\* own pend), then buffers its frame, in any order. Link has one Write in
\* flight per session (pend); a trace holds each further one's credit in
\* more until its frame (SendMore) or its refund (RefundMore). The code
\* is right: a session's bytes are charged once and each Write's frame
\* is whole. A writer waiting for its turn (SendWait) is Link's one.
Remove(seq, i) == SubSeq(seq, 1, i - 1) \o SubSeq(seq, i + 1, Len(seq))
AcquireMore(p, s, n) ==
    /\ pend[p][s] > 0 /\ ss[p][s].st = "open" /\ Answered(p, s)
    /\ cr[p][s].on /\ n > 0 /\ cr[p][s].n >= n
    /\ cr' = [cr EXCEPT ![p][s].n = @ - n]
    /\ more' = [more EXCEPT ![p][s] = Append(@, n)]
    /\ UNCHANGED <<out, ss, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt, cut>>
SendMore(p, s, n) ==
    /\ \E i \in DOMAIN more[p][s] : more[p][s][i] = n /\ more' = [more EXCEPT ![p][s] = Remove(@, i)]
    /\ wt[p][s] = "no" /\ DataOK(p, s)
    /\ Send(p, Frame("data", s, n))
    /\ sent' = [sent EXCEPT ![p][s] = @ + (IF CanSend(p) THEN n ELSE 0)]
    /\ UNCHANGED <<cr, ss, pend, gpend, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt, cut>>
RefundMore(p, s, n) ==
    /\ \E i \in DOMAIN more[p][s] : more[p][s][i] = n /\ more' = [more EXCEPT ![p][s] = Remove(@, i)]
    /\ cr' = IF cr[p][s].on THEN [cr EXCEPT ![p][s].n = @ + n] ELSE cr
    /\ UNCHANGED <<out, ss, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt, cut>>
\* A further Write waiting for its turn (frameWaitLocked's turns: its
\* session's frame, an earlier Write's, already in the buffer while
\* others wait for room): it becomes Link's one in flight, its credit
\* moved from more to pend, then SendCheck's wait (C17).
WaitMore(p, s) ==
    /\ pend[p][s] = 0 /\ wt[p][s] = "no" /\ DataOK(p, s)
    /\ \E i \in DOMAIN more[p][s] :
        /\ pend' = [pend EXCEPT ![p][s] = more[p][s][i]]
        /\ more' = [more EXCEPT ![p][s] = Remove(@, i)]
    /\ wt' = [wt EXCEPT ![p][s] = "data"]
    /\ UNCHANGED <<out, cr, ss, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, cut>>
MoreStep ==
    CASE E.ev = "Acquire" -> AcquireMore(P, S, E.n) /\ cr'[P][S].n = E.credit
      [] E.ev = "SendWait" -> WaitMore(P, S)
      [] E.ev = "SendData" -> SendMore(P, S, E.n)
      [] E.ev = "Refund" -> RefundMore(P, S, E.n) /\ (E.credit >= 0 => cr'[P][S].n = E.credit)
      [] OTHER -> FALSE
\* Conservation with the credit more holds.
SumSeq(q) == LET F[i \in 0..Len(q)] == IF i = 0 THEN 0 ELSE F[i - 1] + q[i] IN F[Len(q)]
\* Link's SumIn by a recursive function: SumFrom's operator recursion took
\* time quadratic in the queue (a trace whose peer stopped reading queued
\* 1400 frames: past 300 s, its first 3000 lines 2 s).
TraceSumIn(seq, t, s) ==
    LET F[i \in 0..Len(seq)] == IF i = 0 THEN 0 ELSE F[i - 1] + (IF seq[i].t = t /\ seq[i].s = s THEN seq[i].n ELSE 0)
    IN F[Len(seq)]
\* (The data and window frames picked once per side, as Conservation's:
\* a sum over the whole queue per session is O(sessions x queue) a state.)
TraceConservation ==
    \A p \in Sides :
        LET q == Peer(p)
            dp == SelectSeq(out[p], LAMBDA f : f.t = "data")
            wq == SelectSeq(out[q], LAMBDA f : f.t = "win")
        IN \A s \in Sids :
        (cr[p][s].on /\ cr[q][s].on /\ ~closed[p] /\ ~closed[q] /\ ~wshut[p] /\ ~wshut[q]) =>
            cr[p][s].n + pend[p][s] + SumSeq(more[p][s]) + TraceSumIn(dp, "data", s)
              + cr[q][s].held + gpend[q][s] + TraceSumIn(wq, "win", s) = Win[q]

LinkStep ==
    CASE E.ev = "Up" -> UNCHANGED vars
      [] E.ev = "OpenWait" -> OpenCheck(P, S)
      \* An OPEN buffered after Conn.Close is logged, then undone (its Flush fails).
      \* One whose session Mux.add took before Mux.close (Down) is buffered
      \* after it: the frame goes nowhere, the session was cut (C13, as C9).
      [] E.ev = "Open" -> IF wt[P][S] = "open" THEN OpenBuffer(P, S) \/ (closed[P] /\ OpenRefused(P, S))
                          ELSE IF down[P] /\ ss[P][S].st = "none" THEN UNCHANGED vars
                          ELSE Open(P, S)
      [] E.ev = "OpenRefused" -> OpenRefused(P, S)
      [] E.ev = "Accept" -> IF LateAccept(P, S) THEN LateAcceptSend(P, S) ELSE Accept(P, S)
      [] E.ev = "Acquire" -> (Acquire(P, S, E.n) \/ LateAcquire(P, S, E.n)) /\ cr'[P][S].n = E.credit
      [] E.ev = "SendWait" -> SendCheck(P, S) \/ LateWait(P, S)
      [] E.ev = "SendData" -> pend[P][S] = E.n /\ IF wt[P][S] = "data" THEN SendBuffer(P, S) ELSE SendData(P, S)
      [] E.ev = "Refund" -> pend[P][S] = E.n /\ Refund(P, S) /\ (E.credit >= 0 => cr'[P][S].n = E.credit)
      \* A refusal (code 4): the answer taken (RefuseMark, not logged), its ABORT forgets.
      \* Mux.refuse's goroutine may run after the connection's end cut the
      \* session: its ABORT goes nowhere (finding C11, as C9).
      \* A drain's refusal (RecvOpen marked it): its forget is End's here.
      [] E.ev = "Forget" /\ E.n = 4 -> IF (closed[P] /\ Owner[S] # P /\ ss[P][S].st # "open" /\ ss[P][S].closing = 0)
                                          \/ RefusalDue(P, S)
                                       THEN UNCHANGED vars
                                       ELSE IF LateRefusal(P, S) THEN LateAbortForget(P, S) ELSE RefuseMark(P, S)
      [] E.ev = "Close" /\ E.n = 4 -> IF closed[P] /\ Owner[S] # P /\ ss[P][S].st # "open" /\ ss[P][S].closing = 0
                                      THEN UNCHANGED vars
                                      ELSE IF LateRefusal(P, S) THEN LateAbortSend(P, S)
                                      ELSE ss[P][S].closing = ABT + 1 /\ End(P, S)
      \* A joint's Abort of a session already gone here (LateAbort).
      \* A Close or Reset of a session already gone here (LateClose).
      \* A second end's forget (Session.nack's reset after an Abort) while the
      \* first's frame failed on the closed connection or after its write
      \* side shut (Leave; closeFlushed refuses frames first): nothing goes (C18 h, l).
      [] E.ev = "Forget" /\ E.n \notin {4, DDL} -> IF ~CanSend(P) /\ ss[P][S].closing # 0 THEN UNCHANGED vars
                                                ELSE IF LateAbort(P, S) THEN LateAbortForget(P, S)
                                                ELSE IF CutAborted(P, S) THEN UNCHANGED vars
                                                ELSE IF E.n = ABT /\ ss[P][S].code = DDL /\ ~cr[P][S].on THEN CutAbortClosing(P, S)
                                                ELSE Closing(P, S, E.n)
      \* FinBeforeShut at a trace's grain (the mark is not logged): no FIN goes
      \* after this side's write side shut while the peer still reads, but
      \* after an abort (Mux.cut).
      \* A CLOSE buffered after the connection's end cut the session (CloseWrite
      \* checked it open just before): the frame goes nowhere (finding C9).
      [] E.ev = "Close" /\ E.n = Half -> IF closed[P] /\ ss[P][S].st # "open" THEN UNCHANGED vars
                                         ELSE IF LateAbort(P, S) \/ CutAborted(P, S) THEN LateClose(P, S, Half)
                                         ELSE CloseWrite(P, S)
                                         \* (DDL: the cut's ABORT, sent as Mux.cut's code since
                                         \* CodeDrainDeadline; the bound named ABT only, C13)
                                         /\ (wshut[P] => ss[P][S].code \in {ABT, DDL} \/ ss[Peer(P)][S].st # "open")
      [] E.ev = "Close" /\ E.n \notin {Half, 4, DDL} -> IF E.n = ABT /\ LateAbort(P, S) THEN LateAbortSend(P, S)
                                                      ELSE IF LateAbort(P, S) \/ CutAborted(P, S) THEN LateClose(P, S, E.n)
                                                      ELSE ss[P][S].closing = E.n + 1 /\ End(P, S)
      \* Mux.drop: a session whose CLOSE ended both halves leaves the Mux
      \* (Drop); the other drops follow a step that already ended it here.
      [] E.ev = "Drop" -> IF Dropping(P, S) THEN Drop(P, S) ELSE UNCHANGED vars
      [] E.ev = "Read" -> Read(P, S, E.n) /\ cr'[P][S].held = E.held /\ gpend'[P][S] = E.grant
      [] E.ev = "Window" -> gpend[P][S] = E.n /\ SendWindow(P, S)
      [] E.ev = "GoAway" -> GoAway(P, E.n)
      [] E.ev = "Ping" -> Ping(P, E.n)
      \* keepAlive took a ping off its channel before the receive loop handed
      \* it the next (pings read in a burst): it answers both, the second in
      \* place of the first, still last in the write buffer; the model's one
      \* pong already answered the latest (link-ok-pong-burst).
      \* After this side's write side shut (Leave) or its close no frame
      \* goes: the first pong of the burst was put nowhere (C18).
      [] E.ev = "Pong" -> IF E.n = 1 /\ pong[P] = 0 /\ (~CanSend(P) \/ (out[P] # <<>> /\ out[P][Len(out[P])].t = "pong"))
                          THEN UNCHANGED vars
                          ELSE IF E.n = 0 /\ pong[P] = 0 THEN PongAgain(P) ELSE Pong(P, E.n = 1)
      [] E.ev = "Recv" -> RecvStep
      \* closeFlushed after Conn.Close (a Node or Pool closing a connection
      \* that ended meanwhile): nothing left to shut (finding C9).
      [] E.ev = "Leave" -> IF closed[P] THEN UNCHANGED vars ELSE Leave(P)
      [] E.ev = "ConnClose" -> \E k \in 0..Len(out[P]) : CloseConn(P, k)
      [] E.ev = "Down" -> Down(P)
      [] OTHER -> Print(<<"unknown event", E>>, FALSE)

\* Mux.cut's steps (Link.tla "Mux.cut"): its snapshot (Cut, n: the
\* sessions in it), the second call (CutWait), each ABORT (Forget and
\* Close 5), closeFlushed (Leave), cutEnded closed (CutEnd), each call's
\* return (CutRet).
\* The cut's ABORT buffered after the connection closed (Conn.Close does
\* not stop a frame's buffering; its flush fails): it goes nowhere (C13).
CutSendClosed(p) ==
    /\ cut[p].st \in {"run", "done"} /\ closed[p]
    /\ cut' = [cut EXCEPT ![p].w = NoSid]
    /\ UNCHANGED lvars
CutReady == cut[P].st = "run" /\ cut[P].q = {} /\ cut[P].w = NoSid /\ ~closed[P]
CutEv == E.ev \in {"DrainAsk", "Cut", "CutWait", "CutEnd", "CutRet"} \/ (E.ev \in {"Forget", "Close"} /\ E.n = DDL)
\* The snapshots of n sessions: each holds every session the cut aborts
\* later (CutForget takes no other), then any of the rest; not each subset
\* of all of them (39 sessions, 2^39: past TRACE_ALL_TLC_TIMEOUT).
RECURSIVE KSubsets(_, _)
KSubsets(k, A) ==
    IF k = 0 THEN {{}} ELSE IF Cardinality(A) < k THEN {}
    ELSE LET x == CHOOSE y \in A : TRUE
         IN KSubsets(k, A \ {x}) \cup {r \cup {x} : r \in KSubsets(k - 1, A \ {x})}
CutSets(p, n) ==
    LET cand == CutCand(p) \cup Opening(p)
        cutLater == {Log[i].sid : i \in {j \in l..Len(Log) : Log[j].side = p /\ Log[j].ev = "Forget" /\ Log[j].n = DDL}}
    IN IF cutLater \subseteq cand /\ Cardinality(cutLater) <= n
       THEN {cutLater \cup r : r \in KSubsets(n - Cardinality(cutLater), cand \ cutLater)}
       ELSE {}
CutTrace ==
    CASE E.ev = "DrainAsk" -> DrainAsk(P)
      [] E.ev = "Cut" -> \E q \in CutSets(P, E.n) : CutBegin(P, q)
      [] E.ev = "CutWait" -> CutWait(P)
      [] E.ev = "Forget" -> CutForget(P, S)
      [] E.ev = "Close" -> cut[P].w = S /\ (CutSend(P) \/ CutSendClosed(P))
      [] E.ev = "CutEnd" -> CutEnd(P)
      [] E.ev = "CutRet" -> CutReturn(P)
\* A hop's reset ahead (WIRE.md section 5, Session.abortAhead; the design is
\* RelayedClose.tla's JAhead, whose joint Link has no part of; README
\* "A reset's prefix"). ah[p][s]: the reset p sends on s before bytes it
\* counts: at, the count; left, the bytes of it p has still to buffer (0:
\* none sent ahead, or all went); due: its ABORT is not buffered yet.
\* want[p][s]: the count p read in such a reset (0: none). The session
\* and its credit live at both ends until the last counted byte: then, not
\* before, each ends, and p buffers no byte past it. Only where resets
\* carry a count (FeatureResetAt; Up's held): join.go sends none ahead to
\* a peer without it.
Counted == UpOf("d").held = 1
AheadStart(p, s, n, left) ==
    /\ Counted /\ ss[p][s].st = "open" /\ ss[p][s].closing = 0 /\ cr[p][s].on
    /\ ah[p][s].left = 0 /\ ~ah[p][s].due /\ left > 0
    /\ CanSend(p) => sent[p][s] + left = n
    /\ ah' = [ah EXCEPT ![p][s] = [at |-> n, left |-> left, due |-> TRUE]]
    /\ UNCHANGED <<vars, want>>
AheadSend(p, s) ==
    /\ Send(p, [Frame("close", s, ABT) EXCEPT !.at = ah[p][s].at])
    /\ ah' = [ah EXCEPT ![p][s].due = FALSE]
    /\ UNCHANGED <<cr, ss, pend, gpend, sent, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt, cut, want>>
AheadData(p, s, n) ==
    /\ pend[p][s] = n /\ n > 0 /\ n <= ah[p][s].left /\ DataOK(p, s)
    /\ Buffer(p, s)
    /\ wt' = [wt EXCEPT ![p][s] = "no"]
    /\ ah' = [ah EXCEPT ![p][s].left = @ - n]
    /\ IF n = ah[p][s].left
       THEN cr' = Forget(p, s) /\ ss' = [ss EXCEPT ![p][s].st = "gone", ![p][s].code = ABT]
       ELSE UNCHANGED <<cr, ss>>
    /\ UNCHANGED <<gpend, dlv, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, cut, want>>
\* p reads the peer's next frame f, a step of RecvStep's.
Reads(p, f) ==
    /\ ~down[p] /\ out[Peer(p)] # <<>> /\ f = Head(out[Peer(p)])
    /\ out' = [out EXCEPT ![Peer(p)] = Tail(@)]
    /\ UNCHANGED <<pend, gpend, sent, ga, sentGA, gaPinged, peerGA, gaWhy, drained, pong,
                   pings, wshut, closed, down, appDone, crashes, err, wt, cut, ah>>
AheadRecv(p, s, n) ==
    /\ Reads(p, [Frame("close", s, ABT) EXCEPT !.at = n])
    /\ ss[p][s].st = "open" /\ cr[p][s].on /\ want[p][s] = 0 /\ n > dlv[p][s]
    /\ want' = [want EXCEPT ![p][s] = n]
    /\ UNCHANGED <<cr, ss, dlv>>
AheadRecvData(p, s, n) ==
    LET c == cr[p][s] IN
    /\ Reads(p, Frame("data", s, n))
    /\ ss[p][s].st = "open" /\ ~ss[p][s].rfin /\ n <= Win[p] - c.held /\ dlv[p][s] + n <= want[p][s]
    /\ E.credit = c.n /\ E.held = c.held + n
    /\ dlv' = [dlv EXCEPT ![p][s] = @ + n]
    /\ IF dlv[p][s] + n = want[p][s]
       THEN /\ cr' = Forget(p, s)
            /\ ss' = [ss EXCEPT ![p][s].q = @ + n, ![p][s].st = "gone", ![p][s].pclosed = TRUE, ![p][s].got = ABT]
       ELSE /\ cr' = [cr EXCEPT ![p][s].held = @ + n]
            /\ ss' = [ss EXCEPT ![p][s].q = @ + n]
    /\ UNCHANGED want
\* Counted bytes still to go or to come: neither end may drop the session.
AheadOwed(p, s) == /\ ss[p][s].st = "open" /\ cr[p][s].on /\ CanSend(p)
                   /\ want[p][s] > 0 \/ (ah[p][s].left > 0 /\ ~ah[p][s].due)
AheadEv ==
    \/ E.ev = "Ahead"
    \/ E.ev = "Close" /\ E.n = ABT /\ ah[P][S].due
    \/ E.ev = "SendData" /\ ah[P][S].left > 0
    \/ E.ev \in {"Acquire", "SendData"} /\ want[P][S] > 0
    \/ E.ev = "Recv" /\ E.t = "ahead"
    \/ E.ev = "Recv" /\ E.t = "data" /\ want[P][S] > 0 /\ cr[P][S].on
    \/ E.ev = "Drop" /\ AheadOwed(P, S)
AheadStep ==
    CASE E.ev = "Ahead" -> AheadStart(P, S, E.n, E.held)
      [] E.ev = "Close" -> AheadSend(P, S)
      [] E.ev \in {"Acquire", "SendData"} /\ want[P][S] > 0 -> FALSE   \* the peer takes no more
      [] E.ev = "Drop" -> FALSE
      [] E.ev = "SendData" -> AheadData(P, S, E.n)
      [] E.t = "ahead" -> AheadRecv(P, S, E.n)
      [] E.t = "data" -> AheadRecvData(P, S, E.n)

\* closeFlushed: the cut's once its ABORTs are buffered, or Mux.leave's.
Step ==
    \/ AheadEv /\ AheadStep /\ UNCHANGED more
    \/ ~AheadEv /\ MoreStep /\ UNCHANGED <<ah, want>>
    \/ /\ ~AheadEv /\ UNCHANGED <<more, ah, want>>
       /\ IF CutEv THEN CutTrace
          ELSE IF E.ev = "Leave" /\ CutReady THEN CutFlush(P) \/ (LinkStep /\ UNCHANGED cut)
          ELSE LinkStep /\ UNCHANGED cut

TraceInit == Init /\ l = 1 /\ more = [p \in Sides |-> [s \in Sids |-> <<>>]]
             /\ ah = [p \in Sides |-> [s \in Sids |-> [at |-> 0, left |-> 0, due |-> FALSE]]]
             /\ want = [p \in Sides |-> [s \in Sids |-> 0]]
TraceNext == l <= Len(Log) /\ Step /\ l' = l + 1
TraceSpec == TraceInit /\ [][TraceNext]_traceVars

\* The longest behaviour TLC found took every line.
TraceAccepted ==
    LET d == TLCGet("stats").diameter IN
    IF d - 1 = Len(Log) THEN TRUE
    ELSE Print(<<"trace rejected at line", d, Log[d]>>, FALSE)
=============================================================================
