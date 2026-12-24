---------------------------- MODULE TraceJoinClose ----------------------------
(* Trace validation of a joint whose side closed whole (spec/README.md     *)
(* "A joint's side closed whole"): the steps a joint      *)
(* (link.Join, Forward) recorded (-tags linktrace, LINKTRACE_JOIN;         *)
(* trace_join_on.go) must be steps of JoinClose.tla, in order. The peers'  *)
(* and the network's steps (BWrite, BHalf, BClose, JRecv, AWrite, ARead)   *)
(* are not logged: TLC takes any of them between two logged steps. K is    *)
(* the number of D1Copy lines (one model byte each); direction 0's copies  *)
(* and clean end, which the model leaves out, are not logged. The trace is *)
(* accepted when TLC reaches its end: TraceUnfinished violated.            *)
EXTENDS TraceLog, JoinClose, TLC, FiniteSets

TraceKV == Cardinality({i \in DOMAIN Log : Log[i].ev = "D1Copy"})

\* The constants a .cfg replaces with these (Owner <- TraceOwner): TLC
\* evaluates such a definition at each use, but a module's constant
\* definitions once; each only names its value (*V), so a step reads it
\* instead of going over the trace again.
TraceK == TraceKV

VARIABLE l
traceVars == <<vars, l>>

E == Log[l]


\* D1Copy: ok unless A was closed; D1End: A's half close after B's, unless
\* direction 0 failed first (whole); D0Fail: A closed now once direction 1
\* ended (or by it already), else left to it.
Step ==
    CASE E.ev = "D1Copy" -> D1Copy /\ ((E.ok = 1) = (d1' = "run"))
      [] E.ev = "D1End" -> D1End /\ ((E.kind = "fin") = (bhalf /\ ~whole))
      [] E.ev = "D0Fail" -> D0Fail /\ ((E.now = 1) = (d1 = "done"))
      [] OTHER -> Print(<<"unknown event", E>>, FALSE)

TraceInit == Init /\ l = 1
\* B's side (its peer's writes and closes, the joint's reads of them) only
\* while the next line's step is not enabled; A's (AWrite, ARead) at any
\* time (taken at any time, a 127-line quiclink trace went past 300 s). The
\* check loses no state the invariants look at: they read A's
\* side only (aend, ard; TypeOK's jq <= K holds anyway), which A's steps
\* and the lines change, and a line's effect there is fixed by the line
\* and A's side (D1Copy: aclosed; D1End: fin or close, checked against
\* kind; D0Fail: checked against now). And it loses no behaviour: a step
\* e of B's side before a line L enabled before it goes after L, leaving
\* every state of A's side as it was. B's steps read only B's variables,
\* which no line writes, so e stays enabled; L reads of them only jq, beof,
\* bgone, bhalf, each of which e leaves as L needs it (JRecv only adds to
\* jq; beof, bgone and bhalf, once set, stay; BHalf comes before the fin
\* that sets beof), and e and L commute; A's steps touch none of B's.
\* Two orders more keep the states linear in the lines (a 304-line trace
\* took 17.6 million, 4 minutes; cubic). B's peer takes a step only once the
\* joint read its last one: a step delayed to just before its frame is read
\* changes no line, since D1End, the only one to read bhalf, needs beof,
\* which that frame (or the close after it) sets. And A's peer reads a frame
\* as soon as it is there: no line and no other step reads toA's head, ard
\* or aend, and the frames before A's end are the same whenever they are
\* read, so TailDelivered fails in this order if it does in any.
Env ==
    \/ AWrite
    \/ l <= Len(Log) /\ ~ENABLED Step
       /\ IF toJ = <<>> THEN BWrite \/ BHalf \/ BClose ELSE JRecv
TraceNext ==
    IF toA # <<>> THEN ARead /\ UNCHANGED l
    ELSE (l <= Len(Log) /\ Step /\ l' = l + 1) \/ (Env /\ UNCHANGED l)

\* Violated once every line was taken: the trace is a behaviour of JoinClose.
TraceUnfinished == l <= Len(Log)
=============================================================================
