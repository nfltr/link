------------------------------ MODULE TraceJoin ------------------------------
(* Trace validation of peerlink's joint (spec/README.md "Join's clean     *)
(* end"): the steps a joint of a plain conn and a link session recorded    *)
(* (-tags linktrace, peerlink/trace_on.go) must be steps of Join.tla, in   *)
(* order. The client's, the peer's and the network's steps (CWrite, CFin,  *)
(* ARecv, PFlush, AFin, Crash; a drain's Drain, Leave, PeerClose and       *)
(* ConnEnd) are not logged: TLC takes any of them between two logged      *)
(* steps. N is the number of Copy lines (one model byte each). The trace  *)
(* is accepted when TLC reaches its end: TraceUnfinished violated.         *)
EXTENDS TraceLog, Join, TLC, FiniteSets

TraceNV == Cardinality({i \in DOMAIN Log : Log[i].ev = "Copy"})

\* The constants a .cfg replaces with these (Owner <- TraceOwner): TLC
\* evaluates such a definition at each use, but a module's constant
\* definitions once; each only names its value (*V), so a step reads it
\* instead of going over the trace again.
TraceN == TraceNV

VARIABLE l, ackw, wh \* ackw: a Synced at the next hop's receipt (n = 1), the far end's ENDACK to come; wh: FinWhole taken
traceVars == <<vars, l, ackw, wh>>

E == Log[l]

EnvAny == PFlush \/ AFin \/ Crash \/ Drain \/ Leave \/ PeerClose \/ ConnEnd

\* The far end's ENDACK failed after the next hop's receipt (Synced n = 1:
\* joint.sync's CloseWriteSyncReceived returned an error after its receipt
\* callback): the joint aborts the client, its sync done (C18). Join.tla
\* is one hop, its sync's end the receipt; HopHold.tla has the ENDACK and
\* its Lost after Synced. Not after Finish (cend), nor after the sync's
\* own pong (n = 0: nothing more to fail).
AckLost ==
    /\ ackw /\ d0 = "done" /\ cend = ""
    /\ cend' = "reset" /\ d1' = "done"
    /\ UNCHANGED <<cw, cfin, rcd, d0, toA, toR, afs, arcv, afin, up, ceof, clean>> /\ UNCHANGED dv

\* The peer's FIN of a session the peer closed whole, nothing syncing
\* (Fin n 2): the joint closes the client, whose direction then ends with
\* no FIN of its own: Finish (FinishWhole), or Lost (C18; the whole close
\* is JoinClose.tla's, checked on the same joint by TraceJoinClose.tla).
FinWhole ==
    /\ toR # <<>> /\ Head(toR) = "fin" /\ up /\ d0 \in {"run", "done"}
    /\ toR' = Tail(toR) /\ d1' = "done" /\ Eof /\ wh' = TRUE
    /\ UNCHANGED <<cw, cfin, rcd, d0, toA, afs, arcv, afin, up, cend>> /\ UNCHANGED dv /\ ackw' = ackw
FinishWhole ==
    /\ wh /\ d1 = "done" /\ cend = ""
    /\ cend' = "close" /\ clean' = TRUE /\ d0' = "done"
    /\ UNCHANGED <<cw, cfin, rcd, d1, toA, toR, afs, arcv, afin, up, ceof>> /\ UNCHANGED dv

Step ==
    CASE E.ev = "Copy" -> Copy
      [] E.ev = "CloseWrite" -> CloseWrite
      \* the peer's FIN read: held while the sync waits (n = 1), else passed on
      [] E.ev = "Fin" /\ E.n = 2 -> FinWhole
      [] E.ev = "Fin" -> toR # <<>> /\ Head(toR) = "fin" /\ RRecv /\ ((E.n = 1) = (d1' = "held"))
      \* the receipt after the client's Lost (C18): it ends nothing more
      [] E.ev = "Synced" -> IF cend = "reset" THEN UNCHANGED vars /\ ackw' = ackw
                            ELSE toR # <<>> /\ Head(toR) = "pong" /\ RRecv /\ ackw' = (E.n = 1)
      [] E.ev = "Finish" -> Finish \/ FinishWhole
      [] E.ev = "Lost" -> Lost \/ AckLost
      [] OTHER -> Print(<<"unknown event", E>>, FALSE)

TraceInit == Init /\ l = 1 /\ ackw = FALSE /\ wh = FALSE
\* The unlogged steps only while the next line's step is not enabled, and
\* the peer's reads (ARecv) only before a Synced or Lost line: the trace
\* check is reachability of its end (no invariant), and any behaviour that
\* reaches it can be reordered into one of these (LINKTRACE2; taken at any
\* time, a 1254-line quiclink trace went past 300 s):
\* - an unlogged step e before a line L enabled before it can go after L:
\*   L's effect and e's commute (Copy and CloseWrite append to toA, which
\*   ARecv pops; RRecv pops toR, which AFin and PFlush append to; Crash
\*   comes before no line that needs up but Finish and Lost, which touch
\*   neither queue), and no line disables an unlogged step a later line
\*   needs (toA = <<>> for PeerClose: Copy and CloseWrite need d0 = "run",
\*   which Leave, before PeerClose, needs not to be);
\* - and e disables no line enabled before it but a CWrite's CloseWrite,
\*   never enabled together (~cfin, cfin);
\* - a client's write (CWrite) only before the Copy that takes it, its FIN
\*   (CFin) only before CloseWrite: cw is read by Copy and CloseWrite (a
\*   write never copied only disables CloseWrite), cfin by CWrite and
\*   CloseWrite (all writes are copied before it); moved later each stays
\*   enabled (CFin after every write; neither past Finish or Lost: Copy
\*   and CloseWrite need d0 = "run");
\* - ARecv's effects (toA, arcv, afin, ppong) are read only by PFlush (the
\*   pong of a Synced line), PeerClose and ConnEnd (which only a Lost line
\*   needs), and commute with every append to toA: it can wait for the gap
\*   before the Synced or Lost line that needs it.
Env ==
    /\ l <= Len(Log) /\ ~ENABLED Step
    /\ \/ EnvAny
       \/ E.ev = "Copy" /\ CWrite
       \/ E.ev = "CloseWrite" /\ CFin
       \/ E.ev \in {"Synced", "Lost"} /\ ARecv
TraceNext == (l <= Len(Log) /\ Step /\ l' = l + 1 /\ (E.ev # "Synced" => UNCHANGED ackw)
                                                 /\ (~(E.ev = "Fin" /\ E.n = 2) => UNCHANGED wh))
             \/ (Env /\ UNCHANGED <<l, ackw, wh>>)

\* Violated once every line was taken: the trace is a behaviour of Join.
TraceUnfinished == l <= Len(Log)
=============================================================================
