---------------------------- MODULE RelayedClose ----------------------------
(* A relayed session's Close (spec/README.md "RelayedClose.tla", lane      *)
(* RELAYCLOSE): an agent A writes K bytes on a session of its link to the  *)
(* relay, closes it and its program exits; the relay's joint J (link.Join) *)
(* passes the bytes and the end to the client C on C's own connection.     *)
(* Bytes are counts; each connection is one FIFO.                          *)
(*                                                                         *)
(* The design (FeatureEndAck, WIRE.md section 13). A's Close              *)
(* (CloseWriteSync) returns clean once the far end acknowledged its end:  *)
(* C's Mux received the FIN after every byte, and C sent an endack; J,    *)
(* whose onward CloseWriteSync onto C returns at that endack, sends its    *)
(* own endack to A only then. An error once the session failed or A's     *)
(* connection ended first, never a wait past it: C's cut ends J's onward  *)
(* wait and J's other direction aborts A's session. After a clean Close A *)
(* may exit or reset: C already has everything. A session whose peer's    *)
(* FIN was read before the session failed reads its bytes, then io.EOF,   *)
(* at J as at C (LinkSession.tla GEnds), and J passes the tail, the FIN,  *)
(* then the failure (an ABORT); J's direction C -> A, whose write onto A's *)
(* failed session fails, leaves C's abort to the other direction while    *)
(* that one runs (held), so the abort never overtakes the tail; so does   *)
(* its end: C's FIN, whose sync onto A's failed session fails (CFin).     *)
(* J is any joint: link.Join, or peerlink.Join's copy joint, whose sides  *)
(* may be link sessions behind wrappers, quiclink sessions or plain conns *)
(* (spec/README.md "RelayedClose.tla": which of its rules each kind      *)
(* takes). Every byte accepted before a non-abort close reaches the peer  *)
(* before the peer sees the end; a reset arrives after exactly the bytes  *)
(* written before it; a reset comes only from a flagged abort or a        *)
(* failure; both ends terminate.                                          *)
(*                                                                         *)
(* A reset delivers its prefix (WIRE.md section 5, QUIC RESET_STREAM_AT):  *)
(* a reset frame carries the count of bytes its sender wrote before it.   *)
(* J, reading A's reset with bytes still to pass on (C's window W full: C *)
(* reads slowly or never), sends its own reset to C at once, ahead of     *)
(* them, with the count of bytes C gets in all, and keeps passing them on *)
(* as C's window opens. C's session fails at once; its reads take exactly *)
(* the counted bytes, then the failure. A count below what arrived is a   *)
(* protocol error.                                                        *)
(*                                                                         *)
(* Chained (RelayedCloseReset.cfg): A is itself a hop whose reset may go  *)
(* ahead of bytes it still sends, counting them; its connection may die   *)
(* before they all reach J. J's copy then ends short of the count it sent *)
(* C, and J sends a second reset lowering the count to the bytes it sent  *)
(* (QUIC: a later RESET_STREAM_AT lowers the reliable size), so C's reads *)
(* end (PrefixEnds) instead of waiting for bytes that never come (link    *)
(* before: the chain drain test's hang).                                  *)
(*                                                                         *)
(* The far end's program: C acknowledges the end only once   *)
(* its application read it (CEnd's io.EOF), or closed the session whole   *)
(* after reading every byte (ackAtClose); never at its Mux's receipt of   *)
(* the FIN, after which C's application may still fail (CReset: pipe      *)
(* TestReceiverStopsAfterArrival, docs/reliability.md defect 5).          *)
(*                                                                         *)
(* Progress bound (V1READY's finding): a far end that    *)
(* answers the link's pings but never acknowledges (mute) holds no wait   *)
(* past the idle bound: a wait (A's Close, J's onward one) gives up N s   *)
(* after its last progress (the session's bytes acknowledged advancing),  *)
(* whatever the connection's liveness says. Time is abstract: the idle    *)
(* timer may fire while no acknowledgement is under way (Stalled).        *)
EXTENDS Integers, Sequences

CONSTANTS
    K,       \* A's bytes
    W,       \* C's window: A's bytes J may have on the way to C or unread there
    Chained, \* A may be a hop: its reset may go ahead of bytes it still sends
    Mutant   \* "none"; "ack-on-receipt": C's Mux acknowledges the FIN it
             \* received, before C's application read it (link's far end
             \* before); "close-before-ack": Close returns once the FIN is
             \* buffered (the code before: an accepted relayed Conn's Close
             \* returned at once); "relay-read-ack": J acknowledges A's end
             \* once its own Mux read it (a Sync's pong, the
             \* first fix: pipe TestRelayedEndDropAfterLastByte);
             \* "ack-lost-hang": Close waits for the endack only, not for
             \* the connection's end; "sync-hang": J's onward wait ignores
             \* C's connection's end;
             \* "fail-drops-fin": a failure after the peer's FIN makes
             \* the reads end with the error (the code before: C read every
             \* byte, then a reset); "abort-at-write-fail": J's failed write
             \* toward A aborts C at once, before the tail (the code before;
             \* peerlink's joint before when A's side was a session it saw
             \* through no Unwrap: the relay's budgeted leg);
             \* "abort-at-sync-fail": J's sync of C's end onto A's failed
             \* session aborts C at once, before the tail (peerlink's
             \* joint.sync before);
             \* "liveness-counts-as-progress": the idle timer restarts at
             \* every frame heard (pings), so it never fires on a live
             \* connection (relay psConn.Close before: V1READY's 600 s hang);
             \* "reset-keeps-endack-wait": A's own reset while its Close
             \* waits leaves the wait for an endack that never comes (link
             \* v0.12.19: Session.Reset kept the ENDACK wait; nfltr connect's
             \* Pump, EOF then a local failure, waited the 30 s idle bound);
             \* "close-after-reset-waits": a Close after A's own reset
             \* (its other direction failed first: a CloseWrite racing the
             \* Reset) waits for an endack (link v0.12.19: closeWrite
             \* registered the wait after the Reset had ended the waits);
             \* "close-acks": a whole close ends a wait for the end clean
             \* (link's closeAckErr before: C's close before
             \* A's FIN reached it ended J's onward wait nil, and J's Close
             \* of A's session acknowledged an end it never passed on);
             \* "close-resets": J's clean close of A's session (C closed
             \* whole first) fails A's Close also when A wrote nothing
             \* (closeAckErr, closedFirst after: relay-core
             \* TestConnIsANetConn/BasicIO;
             \* RelayedCloseEmpty.cfg);
             \* "reset-after-fin-closes": d1 read A's FIN, then A's session
             \* failed (A's reset after its end, its connection's end), and J
             \* passes the FIN, then a clean whole close of C's session, not
             \* the abort (link joint.ended before: a session ended by a reset
             \* after its FIN taken for one closed whole; C's next write failed
             \* io.ErrClosedPipe, the peer's whole close, and C's program
             \* reported success for bytes A never took: pipe
             \* TestReceiverStopsEarly/relayed);
             \* "reset-overtakes-data": C's reads end at the reset that
             \* went ahead, before the bytes it counts (a reset without a
             \* count: link before the count);
             \* "stuck-reader-blocks-reset": J sends no reset ahead, only
             \* after the last byte, which waits for C's window (link
             \* before: a far end that never reads never learns of the reset);
             \* "relay-drops-prefix": J drops the bytes it had not passed
             \* on at A's reset and counts only those it had;
             \* "ahead-never-cut": J's copy ends short of the count its
             \* reset ahead carried (A's connection died with the rest)
             \* and J sends nothing more (link before: one reset only, C
             \* waited for the rest for ever);
             \* "join-misses-early-reset": a reset J's Mux read before J
             \* started its two directions is never told to the joint, so
             \* no reset goes ahead (link before: Join answers a session,
             \* then starts its directions; a reset in between went on only
             \* after the last byte, which a far end that never reads
             \* never takes)

VARIABLES
    aw,      \* bytes A wrote
    ret,     \* A's Close: "no" (not called), "wait", "clean", "err"
    rst,     \* A reset the session (its stop after its Close returned, or
             \* its other direction's failure while its Close waits)
    exited,  \* A's program exited
    toJ,     \* frames A -> J: "d", "fin", "rst"
    fromJ,   \* frames J -> A: "eack" (endack), "abort", "close" (J's
             \* clean whole close of A's session: C closed it whole)
    afail,   \* A's session failed (J's abort, or its close)
    aclosed, \* J closed A's session whole, cleanly
    lost1,   \* A's connection to the relay ended
    gone,    \* the relay crashed
    jq,      \* A's bytes J's Mux read, not yet written to C
    jfin,    \* J's Mux read A's FIN
    jfail,   \* A's session failed at J (A's reset, its connection's end)
    d1,      \* J: A -> C, "run", "sync" (C's endack awaited), "done"
    d0,      \* J: C -> A, "run", "held" (its abort of C waits for d1), "done"
    cw,      \* C wrote a byte (toward A)
    cfw,     \* C ended its writes (its FIN toward A: J syncs it onto A's session)
    cabort,  \* J aborted C's session: J's writes onto it fail
    toC,     \* frames J -> C: "d", "fin", "abort"
    cq,      \* bytes C's Mux read, not yet read by C
    cfin,    \* C's Mux read the FIN
    cfail,   \* C's session failed (the abort, its connection's end)
    crd,     \* bytes C read
    cend,    \* how C's reads ended: "", "eof", "err", "closed" (C closed
             \* the session whole before its reads ended), "reset" (C's
             \* application failed and reset the session)
    fromC,   \* frames C -> J: "eack", "close" (C's whole close), "abort" (its reset)
    ccut,    \* C's connection to the relay ended
    cclosed, \* J closed C's session whole, cleanly (no failure: C's writes
             \* then fail io.ErrClosedPipe, the peer's whole close)
    mute,    \* C answers pings but never acknowledges (broken or hostile)
    jrst,    \* J read A's reset frame
    jsent,   \* A's bytes J wrote onto C
    cahead,  \* J sent C its reset ahead of bytes still to pass on (one reset)
    jcnt,    \* the count that reset carries: the bytes C gets in all
    ccnt,    \* the count C read with a reset ahead; -1: none
    stuck,   \* C's reader stopped reading (for ever)
    aahead,  \* A's reset went ahead of bytes it still sends (A a hop), counting K
    jac,     \* the count of A's reset as J read it
    jin,     \* A's bytes J's Mux read
    jrun,    \* J started its two directions (Join: its copies, its reset hook)
    jtold    \* how the joint learned of A's reset: "no", "recv" (its Mux
             \* read it while the directions ran), "start" (read before
             \* they started: the joint asks for it when it starts)

vars == <<aw, ret, rst, exited, toJ, fromJ, afail, lost1, gone, jq, jfin, jfail, d1, d0,
          cw, cfw, cabort, toC, cq, cfin, cfail, crd, cend, fromC, ccut, mute, aclosed, cclosed,
          jrst, jsent, cahead, jcnt, ccnt, stuck, aahead, jac, jin, jrun, jtold>>
aVars == <<aw, ret, rst, exited, afail, aclosed, aahead>>

\* J's clean whole close of A's session loses nothing of a stream that
\* carried no byte (as a TCP close(2) in FIN_WAIT_2 still ACKs a bare
\* FIN): A's Close reads it clean, and errs with a byte written (C may
\* not have taken it).
EmptyClosed == aclosed /\ aw = 0 /\ ~rst /\ Mutant # "close-resets"
jVars == <<jq, jfin, jfail, d1, d0, cabort, jrst, jsent, cahead, jcnt, jac, jin, jrun, jtold>>
jNew == <<jrst, jsent, cahead, jcnt, jac, jin, jrun, jtold>>
cVars == <<cw, cfw, cq, cfin, cfail, crd, cend, fromC, ccut, mute, cclosed, ccnt, stuck>>

Init ==
    /\ aw = 0 /\ ret = "no" /\ rst = FALSE /\ exited = FALSE /\ afail = FALSE /\ aclosed = FALSE
    /\ toJ = <<>> /\ fromJ = <<>> /\ lost1 = FALSE /\ gone = FALSE
    /\ jq = 0 /\ jfin = FALSE /\ jfail = FALSE /\ d1 = "run" /\ d0 = "run"
    /\ cw = FALSE /\ cfw = FALSE /\ cabort = FALSE /\ toC = <<>>
    /\ cq = 0 /\ cfin = FALSE /\ cfail = FALSE /\ crd = 0 /\ cend = ""
    /\ fromC = <<>> /\ ccut = FALSE /\ mute = FALSE /\ cclosed = FALSE
    /\ jrst = FALSE /\ jsent = 0 /\ cahead = FALSE /\ jcnt = 0 /\ ccnt = -1 /\ stuck = FALSE
    /\ aahead = FALSE /\ jac = 0 /\ jin = 0 /\ jrun = FALSE /\ jtold = "no"

\* A reader's end once its queue drained: io.EOF when the peer's FIN came
\* (before any failure: frames are read in order), else the failure.
ReadsEof(fin, fail) == fin /\ (Mutant # "fail-drops-fin" \/ ~fail)

\* ---- A ----

AWrite ==
    /\ aw < K /\ ~lost1 /\ ~afail /\ ((ret = "no" /\ ~rst) \/ aahead) \* a reset ahead: A sends what it counted
    /\ aw' = aw + 1 /\ toJ' = Append(toJ, "d")
    /\ UNCHANGED <<ret, rst, exited, afail, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED <<aclosed, aahead>>

\* Close: the FIN (CloseWriteSync), then wait for J's endack; on a failed
\* session at once an error.
AClose ==
    /\ (aw = K \/ afail \/ rst) /\ ret = "no" /\ ~lost1
    /\ IF afail \/ rst
       THEN /\ ret' = IF rst /\ ~afail /\ Mutant = "close-after-reset-waits" THEN "wait"
                       ELSE IF EmptyClosed THEN "clean" ELSE "err"
            /\ UNCHANGED toJ
       ELSE /\ toJ' = Append(toJ, "fin")
            /\ ret' = IF Mutant = "close-before-ack" THEN "clean" ELSE "wait"
    /\ UNCHANGED <<aw, rst, exited, afail, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* J's endack ends the wait clean; its abort fails the session.
ARecv ==
    /\ fromJ # <<>> /\ ~lost1
    /\ fromJ' = Tail(fromJ)
    /\ CASE Head(fromJ) = "eack"
           -> ret' = (IF ret = "wait" THEN "clean" ELSE ret) /\ UNCHANGED <<afail, aclosed>>
         [] Head(fromJ) = "close"
           -> /\ afail' = TRUE /\ aclosed' = TRUE
              /\ ret' = (IF ret = "wait" THEN (IF aw = 0 /\ ~rst /\ Mutant # "close-resets" THEN "clean" ELSE "err") ELSE ret)
         [] OTHER -> afail' = TRUE /\ ret' = (IF ret = "wait" THEN "err" ELSE ret) /\ UNCHANGED aclosed
    /\ UNCHANGED <<aw, rst, exited, toJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aahead

\* The connection's end ends the wait (c.Done; a dead relay is found by
\* the link's liveness).
ADown ==
    /\ lost1 /\ ret = "wait" /\ Mutant # "ack-lost-hang"
    /\ ret' = "err"
    /\ UNCHANGED <<aw, rst, exited, afail, toJ, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* No acknowledgement is under way: the far end is mute and none is in
\* flight. The idle timer fires only then (N s with no progress); with
\* the mutant only once the connection is gone (pings restart it). An
\* abort in flight is no acknowledgement: a wait may give up while J's
\* abort travels to A (waitAck counts only the session's acknowledged
\* bytes; TraceRelayedClose.tla found it: JIdle, then AIdle).
Stalled(alive) == (mute \/ stuck) /\ fromC = <<>> /\ (\A i \in DOMAIN fromJ : fromJ[i] # "eack")
                  /\ (Mutant = "liveness-counts-as-progress" => ~alive)
\* A's idle bound: its Close gives up (resets the session).
AIdle ==
    /\ ret = "wait" /\ ~lost1 /\ Stalled(~gone)
    /\ ret' = "err" /\ toJ' = Append(toJ, "rst")
    /\ UNCHANGED <<aw, rst, exited, afail, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead
\* The agent's stop resets the session after its Close returned.
AReset ==
    /\ ret \in {"clean", "err"} /\ ~rst /\ ~lost1
    /\ rst' = TRUE /\ toJ' = Append(toJ, "rst")
    /\ UNCHANGED <<aw, ret, exited, afail, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* A's other direction fails while its Close waits (a local side that
\* took the EOF, then failed): A resets the session, which ends its own
\* wait with an error (Session.Reset ends the ENDACK wait).
AResetWaiting ==
    /\ ret = "wait" /\ ~rst /\ ~lost1
    /\ rst' = TRUE /\ toJ' = Append(toJ, "rst")
    /\ ret' = IF Mutant = "reset-keeps-endack-wait" THEN ret ELSE "err"
    /\ UNCHANGED <<aw, exited, afail, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* A's other direction fails before its Close: A resets the session; the
\* Close after it (a CloseWrite racing the Reset) waits for nothing.
AResetFirst ==
    /\ ret = "no" /\ ~rst /\ ~lost1
    /\ rst' = TRUE /\ toJ' = Append(toJ, "rst")
    /\ UNCHANGED <<aw, ret, exited, afail, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* A, a hop (Chained), passes on its own peer's reset ahead of bytes it
\* still sends: the reset counts all K, the rest follow it.
AResetAhead ==
    /\ Chained /\ aw < K /\ ret = "no" /\ ~rst /\ ~lost1 /\ ~afail
    /\ rst' = TRUE /\ aahead' = TRUE /\ toJ' = Append(toJ, "rst")
    /\ UNCHANGED <<aw, ret, exited, afail, fromJ, lost1, gone, aclosed>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars

\* The program exits once Close returned: its connection ends, the frames
\* J had not read are lost.
Exit ==
    /\ ret \in {"clean", "err"} /\ ~exited
    /\ exited' = TRUE /\ lost1' = TRUE /\ toJ' = <<>> /\ fromJ' = <<>>
    /\ UNCHANGED <<aw, ret, rst, afail, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* The network cuts A's connection.
Cut ==
    /\ ~lost1
    /\ lost1' = TRUE /\ toJ' = <<>> /\ fromJ' = <<>>
    /\ UNCHANGED <<aw, ret, rst, exited, afail, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<toC>> /\ UNCHANGED cVars /\ UNCHANGED aclosed /\ UNCHANGED aahead

\* ---- J ----

JRecv ==
    /\ ~gone /\ toJ # <<>>
    /\ toJ' = Tail(toJ)
    /\ CASE Head(toJ) = "d"    -> jq' = jq + 1 /\ UNCHANGED <<jfin, jfail, fromJ>>
         [] Head(toJ) = "fin"  -> /\ jfin' = TRUE /\ UNCHANGED <<jq, jfail>>
                                  /\ fromJ' = IF Mutant = "relay-read-ack" THEN Append(fromJ, "eack") ELSE fromJ
         [] Head(toJ) = "rst"  -> jfail' = TRUE /\ UNCHANGED <<jq, jfin, fromJ>>
    /\ jrst' = (jrst \/ Head(toJ) = "rst")
    /\ jin' = IF Head(toJ) = "d" THEN jin + 1 ELSE jin
    \* the frame's count: A's bytes before a plain reset, all K before one ahead
    /\ jac' = IF Head(toJ) = "rst" THEN (IF aahead THEN K ELSE aw) ELSE jac
    \* the joint's hook takes a reset read while its directions run
    /\ jtold' = IF Head(toJ) = "rst" /\ jrun /\ jtold = "no" THEN "recv" ELSE jtold
    /\ UNCHANGED aVars /\ UNCHANGED <<lost1, gone, d1, d0, cabort, toC, jsent, cahead, jcnt, jrun>> /\ UNCHANGED cVars

\* J starts its two directions (Join, after the sessions were answered:
\* A may have written, ended or reset its session already). A reset its
\* Mux read before is told to the joint now, as one read later is at its
\* receipt (JRecv): either way it goes ahead (JAhead).
JStart ==
    /\ ~gone /\ ~jrun
    /\ jrun' = TRUE
    /\ jtold' = IF jrst /\ Mutant # "join-misses-early-reset" THEN "start" ELSE jtold
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jq, jfin, jfail, d1, d0, cabort, toC, jrst, jsent, cahead, jcnt, jac, jin>> /\ UNCHANGED cVars

\* J's Mux finds A's connection ended (every frame left was lost).
JDown ==
    /\ ~gone /\ lost1 /\ toJ = <<>> /\ ~jfail
    /\ jfail' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jq, jfin, d1, d0, cabort, toC>> /\ UNCHANGED jNew /\ UNCHANGED cVars

\* After the reset that went ahead J sends C another only to lower its
\* count to the bytes it sent, when its copy ended short of it ("rstcut").
abortC == IF cabort THEN UNCHANGED <<toC, cabort>>
          ELSE IF cahead
          THEN IF jsent < jcnt /\ Mutant # "ahead-never-cut"
               THEN toC' = Append(toC, "rstcut") /\ cabort' = TRUE
               ELSE UNCHANGED <<toC, cabort>>
          ELSE toC' = Append(toC, "abort") /\ cabort' = TRUE

\* A's bytes on the way to C (C's window holds them and those unread).
DataToC == Len(SelectSeq(toC, LAMBDA f : f = "d"))

\* d1: a byte of A onto C, on C's credit; after C's abort the write fails
\* (lost). A reset that went ahead does not stop it.
D1Copy ==
    /\ ~gone /\ jrun /\ d1 = "run" /\ jq > 0
    /\ jq' = jq - 1
    /\ IF cabort THEN d1' = "done" /\ UNCHANGED <<toC, jsent>>
       ELSE /\ cq + DataToC < W
            /\ toC' = Append(toC, "d") /\ jsent' = jsent + 1 /\ UNCHANGED d1
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jfin, jfail, d0, cabort, jrst, cahead, jcnt, jac, jin, jrun, jtold>> /\ UNCHANGED cVars

\* The joint was told of A's reset (no FIN before it: a reset after the end passes the
\* tail, the FIN, then the failure, D1End): its reset goes to C at once,
\* ahead of the bytes not yet passed on, counting every byte C gets.
JAhead ==
    /\ ~gone /\ jrun /\ jtold # "no" /\ ~jfin /\ ~cahead /\ ~cabort /\ d1 = "run"
    /\ Mutant # "stuck-reader-blocks-reset"
    /\ cahead' = TRUE /\ toC' = Append(toC, "rstat")
    \* jac: the bytes J read and those still to come, all C's in the end
    /\ IF Mutant = "relay-drops-prefix"
       THEN jcnt' = jsent /\ jq' = 0
       ELSE jcnt' = jac /\ UNCHANGED jq
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jfin, jfail, d1, d0, cabort, jrst, jsent, jac, jin, jrun, jtold>> /\ UNCHANGED cVars

\* d1's end: A's reads ended. A clean end passes the FIN on and, with A
\* still there, awaits C's endack (the onward CloseWriteSync); with A's
\* session failed (or d0's abort held) it passes the FIN, then the failure
\* as C's abort, never as a clean whole close (ResetIsAbort). A failed end
\* aborts C.
D1End ==
    /\ ~gone /\ jrun /\ d1 = "run" /\ jq = 0 /\ (jfin \/ jfail)
    /\ (~jrst \/ jin = jac \/ lost1) \* a reset ahead: after its counted bytes, or A's connection's end
    /\ IF ReadsEof(jfin, jfail)
       THEN IF cabort
            THEN d1' = "done" /\ UNCHANGED <<toC, cabort>>
            ELSE IF jfail \/ d0 = "held"
            THEN /\ toC' = toC \o <<"fin", IF jfail /\ Mutant = "reset-after-fin-closes" THEN "close" ELSE "abort">>
                 /\ cabort' = TRUE /\ d1' = "done"
            ELSE /\ toC' = Append(toC, "fin") /\ UNCHANGED cabort /\ d1' = "sync"
       ELSE d1' = "done" /\ abortC
    /\ d0' = IF d0 = "held" /\ d1' = "done" THEN "done" ELSE d0
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jq, jfin, jfail>> /\ UNCHANGED jNew /\ UNCHANGED cVars

\* What J's close of A's session (C closed whole first) sends A: its clean
\* whole close, or, once both halves of A's session passed (C's end went
\* to A, A's FIN came: no CLOSE goes), an answer to A's end: a reset, or
\* for an end that carried no byte its acknowledgement (link Session.Close
\* on a hop, Session.got).
CloseAnswers ==
    IF Mutant = "close-acks" THEN {"eack"}
    ELSE IF ~jfin THEN {"close"}
    ELSE {"close", IF aw = 0 /\ Mutant # "close-resets" THEN "eack" ELSE "abort"}

\* C's endack: J's onward wait returns; J acknowledges A's end (when A's
\* connection is still there), then passes a failure since (A's, or d0's
\* held one) as C's abort. C's whole close before it held A's end: J's
\* onward wait (or its copy onto C, whose writes now fail) ends with an
\* error, and J ends A's session so that A's Close says so: an error,
\* never an acknowledgement (link closeAckErr, Session.Close
\* on a hop).
JAck ==
    /\ ~gone /\ jrun /\ fromC # <<>>
    /\ fromC' = Tail(fromC)
    /\ IF Head(fromC) \in {"close", "abort"} /\ d1 \in {"run", "sync"}
       THEN /\ d1' = "done"
            /\ \E x \in (IF Head(fromC) = "abort" THEN {"abort"} ELSE CloseAnswers) :
                   fromJ' = IF lost1 THEN fromJ ELSE Append(fromJ, x)
            /\ cabort' = TRUE /\ UNCHANGED toC
            /\ d0' = IF d0 = "held" THEN "done" ELSE d0
       ELSE IF Head(fromC) = "eack" /\ d1 = "sync"
       THEN /\ d1' = "done"
            /\ fromJ' = IF lost1 \/ Mutant = "relay-read-ack" THEN fromJ ELSE Append(fromJ, "eack")
            /\ IF jfail \/ d0 = "held" THEN abortC ELSE UNCHANGED <<toC, cabort>>
            /\ d0' = IF d0 = "held" THEN "done" ELSE d0
       ELSE UNCHANGED <<d1, d0, fromJ, toC, cabort>>
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, lost1, gone, jq, jfin, jfail>> /\ UNCHANGED jNew
    /\ UNCHANGED <<cw, cfw, cq, cfin, cfail, crd, cend, ccut, mute, cclosed, ccnt, stuck>>

\* J's idle bound: its onward wait gives up; J aborts A's session.
JIdle ==
    /\ ~gone /\ d1 = "sync" /\ Stalled(~ccut)
    /\ d1' = "done"
    /\ fromJ' = IF lost1 THEN fromJ ELSE Append(fromJ, "abort")
    /\ abortC
    /\ d0' = IF d0 = "held" THEN "done" ELSE d0
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, lost1, gone, jq, jfin, jfail>> /\ UNCHANGED jNew /\ UNCHANGED cVars
\* C's connection ended: the onward wait fails (link: the session's end).
JSyncFail ==
    /\ ~gone /\ d1 = "sync" /\ ccut /\ fromC = <<>> /\ Mutant # "sync-hang"
    /\ d1' = "done"
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jq, jfin, jfail, d0, cabort, toC>> /\ UNCHANGED jNew /\ UNCHANGED cVars

\* d0 reads C's failure (its connection's end) and aborts A's session.
D0CFail ==
    /\ ~gone /\ jrun /\ ccut /\ d0 \in {"run", "held"}
    /\ d0' = "done"
    /\ fromJ' = IF lost1 THEN fromJ ELSE Append(fromJ, "abort")
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, lost1, gone, jq, jfin, jfail, d1, cabort, toC>> /\ UNCHANGED jNew /\ UNCHANGED cVars

\* d0: C's byte onto A's failed session fails, or C's end, whose sync onto
\* it fails (how); C's abort waits for d1 while d1 still copies (run). Once d1 passed the FIN on (sync), the abort
\* goes at once, behind the FIN, and ends d1's onward wait (link joint.ended:
\* cutLater holds only while the other direction runs;,
\* the recorder's TestEndAckCutThenTheFarEndWrites).
D0Fail ==
    /\ ~gone /\ jrun /\ d0 = "run" /\ jfail
    /\ \E how \in (IF cw THEN {"write"} ELSE {}) \cup (IF cfw THEN {"sync"} ELSE {}) :
       IF d1 = "run" /\ ~(how = "write" /\ Mutant = "abort-at-write-fail")
                    /\ ~(how = "sync" /\ Mutant = "abort-at-sync-fail")
       THEN d0' = "held" /\ UNCHANGED <<toC, cabort, d1>>
       ELSE d0' = "done" /\ abortC /\ d1' = IF d1 = "sync" THEN "done" ELSE d1
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jq, jfin, jfail>> /\ UNCHANGED jNew /\ UNCHANGED cVars

\* The relay crashes: both its connections end.
RelayGone ==
    /\ ~gone
    /\ gone' = TRUE /\ lost1' = TRUE /\ toJ' = <<>> /\ fromJ' = <<>> /\ toC' = <<>> /\ cfail' = TRUE
    /\ fromC' = <<>> /\ ccut' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED jVars /\ UNCHANGED <<cw, cfw, cq, cfin, crd, cend, mute, cclosed, ccnt, stuck>>

\* ---- C ----

CWrite ==
    /\ ~cw /\ cend = "" /\ ~ccut
    /\ cw' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars
    /\ UNCHANGED <<cfw, cq, cfin, cfail, crd, cend, fromC, ccut, mute, cclosed, ccnt, stuck>>

\* C ends its writes (CloseWrite, after its byte or none): J passes the FIN
\* onto A's session and syncs it (peerlink joint.sync).
CFin ==
    /\ ~cfw /\ cend = "" /\ ~ccut
    /\ cfw' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars
    /\ UNCHANGED <<cw, cq, cfin, cfail, crd, cend, fromC, ccut, mute, cclosed, ccnt, stuck>>

\* A count C cannot hold to: more bytes came than a reset counts.
Proto == \/ Head(toC) = "d" /\ ccnt >= 0 /\ cq + crd + 1 > ccnt
         \/ Head(toC) = "rstat" /\ cq + crd > jcnt

CRecv ==
    /\ toC # <<>>
    /\ toC' = Tail(toC)
    /\ cend \notin {"closed", "reset", "proto"}
    /\ CASE Head(toC) = "d"     -> cq' = cq + 1 /\ UNCHANGED <<cfin, cfail>>
         [] Head(toC) = "fin"   -> cfin' = TRUE /\ UNCHANGED <<cq, cfail>>
         [] Head(toC) \in {"abort", "rstat", "rstcut"} -> cfail' = TRUE /\ UNCHANGED <<cq, cfin>>
         [] Head(toC) = "close" -> UNCHANGED <<cq, cfin, cfail>>
    \* "rstcut" counts what J sent: every byte before it on the FIFO
    /\ ccnt' = CASE Head(toC) = "rstat" -> jcnt [] Head(toC) = "rstcut" -> cq + crd [] OTHER -> ccnt
    /\ cend' = IF Proto THEN "proto" ELSE cend
    \* with the mutant the far end's Mux acknowledges the FIN on receipt
    \* (in order: it holds every byte before it), unless mute or failed
    /\ fromC' = IF Mutant = "ack-on-receipt" /\ Head(toC) = "fin" /\ ~cfail /\ ~mute THEN Append(fromC, "eack") ELSE fromC
    /\ cclosed' = (cclosed \/ Head(toC) = "close")
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED <<cw, cfw, crd, ccut, mute, stuck>>

CRead ==
    /\ cq > 0 /\ cend = "" /\ ~stuck
    /\ cq' = cq - 1 /\ crd' = crd + 1
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars /\ UNCHANGED <<cw, cfw, cfin, cfail, cend, fromC, ccut, mute, cclosed, ccnt, stuck>>

\* C's reads end: at io.EOF C's application took the end, which C
\* acknowledges now (Session.end, readEnd), unless mute or failed.
CEnd ==
    /\ cend = "" /\ cq = 0 /\ (cfin \/ cfail) /\ ~stuck
    \* a reset that went ahead: its counted bytes first (or the connection's end)
    /\ ccnt < 0 \/ crd = ccnt \/ ccut \/ gone \/ Mutant = "reset-overtakes-data"
    /\ cend' = IF ReadsEof(cfin, cfail) THEN "eof" ELSE "err"
    /\ fromC' = IF ReadsEof(cfin, cfail) /\ ~cfail /\ ~mute /\ Mutant # "ack-on-receipt" THEN Append(fromC, "eack") ELSE fromC
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars /\ UNCHANGED <<cw, cfw, cq, cfin, cfail, crd, ccut, mute, cclosed, ccnt, stuck>>
\* C closes the session whole before A's FIN reached it (an app that ends
\* the session early): J reads its close; C's Mux drops what comes after.
\* After every byte and the FIN (C's reader knows the stream's length:
\* ackAtClose) its close acknowledges the end first.
CClose ==
    /\ cend = "" /\ ~cfail /\ ~ccut /\ ~gone
    /\ cend' = "closed"
    /\ fromC' = IF cfin /\ cq = 0 /\ ~mute /\ Mutant # "ack-on-receipt" THEN fromC \o <<"eack", "close">> ELSE Append(fromC, "close")
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars /\ UNCHANGED <<cw, cfw, cq, cfin, cfail, crd, ccut, mute, cclosed, ccnt, stuck>>
\* C's application fails before its reads ended (it took bytes, maybe the
\* whole stream, and stops: pipe's dialler whose stdout broke) and resets
\* the session.
CReset ==
    /\ cend = "" /\ ~cfail /\ ~ccut /\ ~gone
    /\ cend' = "reset" /\ fromC' = Append(fromC, "abort")
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars /\ UNCHANGED <<cw, cfw, cq, cfin, cfail, crd, ccut, mute, cclosed, ccnt, stuck>>
\* What comes for C's session after its close is dropped.
CDrop ==
    /\ toC # <<>> /\ cend \in {"closed", "reset"}
    /\ toC' = Tail(toC)
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone>> /\ UNCHANGED jVars /\ UNCHANGED cVars

\* C turns mute (a broken or hostile far end): its connection stays up.
CMute ==
    /\ ~mute
    /\ mute' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars
    /\ UNCHANGED <<cw, cfw, cq, cfin, cfail, crd, cend, fromC, ccut, cclosed, ccnt, stuck>>

\* C's reader stops for good (a far end that never reads): its window
\* fills; nothing it does not read can hold a reset back.
CStuck ==
    /\ ~stuck /\ cend = ""
    /\ stuck' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, toC>> /\ UNCHANGED jVars
    /\ UNCHANGED <<cw, cfw, cq, cfin, cfail, crd, cend, fromC, ccut, mute, cclosed, ccnt>>

\* The network cuts C's connection: its unread frames are lost both ways,
\* C's session fails, J's writes onto it fail.
CCut ==
    /\ ~ccut /\ ~gone
    /\ ccut' = TRUE /\ toC' = <<>> /\ fromC' = <<>> /\ cfail' = TRUE /\ cabort' = TRUE
    /\ UNCHANGED aVars /\ UNCHANGED <<toJ, fromJ, lost1, gone, jq, jfin, jfail, d1, d0>>
    /\ UNCHANGED <<cw, cfw, cq, cfin, crd, cend, mute, cclosed, ccnt, stuck>> /\ UNCHANGED jNew

Next ==
    \/ AWrite \/ AClose \/ ARecv \/ ADown \/ AIdle \/ AReset \/ AResetWaiting \/ AResetFirst \/ AResetAhead \/ Exit \/ Cut
    \/ JRecv \/ JStart \/ JDown \/ D1Copy \/ JAhead \/ D1End \/ JAck \/ JIdle \/ JSyncFail \/ D0CFail \/ D0Fail \/ RelayGone
    \/ CWrite \/ CFin \/ CRecv \/ CRead \/ CEnd \/ CCut \/ CMute \/ CStuck \/ CClose \/ CReset \/ CDrop

\* A, J and C take their own steps; the program's exit, its stop's reset,
\* A's reset before or while its Close, the network's cuts, the relay's
\* crash, C's write, C's end, C's whole close, C turning mute and C's reader stopping are the environment's (no
\* fairness); the idle timers are A's and J's.
Fairness ==
    /\ WF_vars(AWrite) /\ WF_vars(AClose) /\ WF_vars(ARecv) /\ WF_vars(ADown)
    /\ WF_vars(JRecv) /\ WF_vars(JStart) /\ WF_vars(JDown) /\ WF_vars(D1Copy) /\ WF_vars(JAhead) /\ WF_vars(D1End) /\ WF_vars(D0Fail)
    /\ WF_vars(JAck) /\ WF_vars(JSyncFail) /\ WF_vars(D0CFail) /\ WF_vars(AIdle) /\ WF_vars(JIdle)
    /\ WF_vars(CRecv) /\ WF_vars(CRead) /\ WF_vars(CEnd) /\ WF_vars(CDrop)

Spec == Init /\ [][Next]_vars /\ Fairness

TypeOK ==
    /\ aw \in 0..K /\ ret \in {"no", "wait", "clean", "err"} /\ aclosed \in BOOLEAN
    /\ d1 \in {"run", "sync", "done"} /\ d0 \in {"run", "held", "done"} /\ cw \in BOOLEAN /\ cfw \in BOOLEAN
    /\ cend \in {"", "eof", "err", "closed", "reset", "proto"} /\ crd \in 0..K /\ jq \in 0..K /\ cq \in 0..K /\ mute \in BOOLEAN /\ cclosed \in BOOLEAN
    /\ jrst \in BOOLEAN /\ jsent \in 0..K /\ cahead \in BOOLEAN /\ jcnt \in 0..K /\ ccnt \in -1..K /\ stuck \in BOOLEAN
    /\ aahead \in BOOLEAN /\ jac \in 0..K /\ jin \in 0..K
    /\ jrun \in BOOLEAN /\ jtold \in {"no", "recv", "start"}

\* C reads io.EOF only after every byte A wrote.
NoSilentLoss == cend = "eof" => crd = K

\* A's Close returns clean only once C holds every byte and the FIN (its
\* Mux received them; C's reads need no network then): a program that
\* exits then loses nothing it wrote (pipe spec/Pipe.tla CleanExit).
CloseTruth == ret = "clean" => ((cfin /\ crd + cq = K) \/ (aw = 0 /\ cend = "closed"))

\* A clean Close only once C's application took the whole stream: it read
\* every byte and io.EOF, or closed whole after reading every byte; C's later failure cannot make it a lie.
ReadTruth == ret = "clean" => ((cfin /\ crd = K /\ cend \in {"eof", "closed"}) \/ (aw = 0 /\ cend = "closed"))

\* J's clean close fails no Close of an empty stream: an error there only
\* from A's reset, a cut, the idle bound or the relay's crash.
NoFalseReset == (ret = "err" /\ cend = "closed" /\ aw = 0) => (rst \/ lost1 \/ mute \/ stuck \/ ccut \/ gone)

\* A's session's failure reaches C as an abort, never as J's clean whole
\* close, also after A's FIN (a reset after the end, a cut): C's writes
\* then fail with the reset, not io.ErrClosedPipe (the peer's whole close),
\* so C reports no success for bytes A never took (pipe
\* TestReceiverStopsEarly/relayed). A's own whole close is outside this
\* model (spec/README.md), so no clean whole close reaches C here.
ResetIsAbort == cclosed => ~(jfail \/ rst \/ lost1)

\* Witness (RelayedCloseEmpty.cfg): an empty stream's Close clean at J's close.
WitnessEmptyClosed == ~(ret = "clean" /\ cend = "closed")

\* Once J read A's FIN, C reads every byte and io.EOF whatever A does
\* next (exit, a cut, a reset), unless C's connection or the relay ended
\* or C closed the session first.
TailDelivered == jfin ~> ((cend = "eof" /\ crd = K) \/ gone \/ ccut \/ stuck \/ cend \in {"closed", "reset"})

\* A reset delivers exactly its prefix (ResetDeliversPrefix): A reset
\* before its FIN, with its connection, C's and the relay up, C's reads
\* end with the failure only after every byte A wrote, never earlier.
\* A reset ahead (Chained) counts all K: A sends them all on a live connection.
ResetDeliversPrefix == (cend = "err" /\ rst /\ ~jfin /\ ~lost1 /\ ~ccut /\ ~gone) => crd = IF aahead THEN K ELSE aw

\* No count C reads is a lie: never more bytes than a reset counts.
CountHolds == cend # "proto"

\* A reader that never reads cannot hold a reset back: C's session
\* fails (its Done, its Err) while J still holds bytes for it.
ResetTakesEffect == (rst /\ ret = "no" /\ ~lost1) ~> (cfail \/ cend # "" \/ ccut \/ gone \/ lost1)

\* C's reads end once its session failed: a count J cannot fill (A's
\* connection died with the rest) is lowered, never waited for, unless C
\* stopped reading or its connection or the relay ended.
PrefixEnds == cfail ~> (cend # "" \/ stuck \/ ccut \/ gone)

\* A Close ends: never a wait past its connection's or the far end's end,
\* nor past the idle bound when the far end is mute.
CloseEnds == (ret = "wait") ~> (ret \in {"clean", "err"})

\* J's onward wait ends (unless the relay crashed).
SyncEnds == (d1 = "sync") ~> (d1 = "done" \/ gone)

\* Witnesses (make spec-mutants: TLC must violate each): a clean Close,
\* the program's exit, and C's clean end; C's FIN then its abort read as
\* io.EOF; d0's abort held for d1; a Close that ends with an error
\* because C's connection ended (pipe's TestRelayedEndDropAfterLastByte).
WitnessExitThenEof == ~(ret = "clean" /\ exited /\ cend = "eof")
WitnessFinThenAbort == ~(cfin /\ cfail /\ cend = "eof" /\ ~gone)
WitnessHeld == d0 # "held"
WitnessCloseErr == ~(ret = "err" /\ ccut /\ ~lost1)
\* A Close that gives up at the idle bound on a live connection.
WitnessIdle == ~(ret = "err" /\ mute /\ ~lost1 /\ ~ccut /\ ~gone /\ ~afail)
\* A Close that ends with an error at A's own reset while it waits.
\* A Close after A's own reset, ended at once with an error.
WitnessResetFirst == ~(ret = "err" /\ rst /\ aw < K /\ ~mute /\ ~lost1 /\ ~ccut /\ ~gone /\ ~afail)
WitnessResetWaiting == ~(ret = "err" /\ rst /\ ~mute /\ ~lost1 /\ ~ccut /\ ~gone /\ ~afail)
\* A Close that ends with an error because C closed the session whole
\* before A's FIN reached it, on live connections.
WitnessCClose == ~(ret = "err" /\ cend = "closed" /\ ~rst /\ ~mute /\ ~lost1 /\ ~ccut /\ ~gone)
\* C's Mux held the whole stream, its application reset the session
\* before io.EOF: A's Close errs (pipe TestReceiverStopsAfterArrival).
WitnessResetAfterArrival == ~(ret = "err" /\ cfin /\ cend = "reset" /\ ~rst /\ ~mute /\ ~lost1 /\ ~ccut /\ ~gone)
\* C read every byte, then closed whole: A's Close clean (ackAtClose).
WitnessReadThenClose == ~(ret = "clean" /\ cend = "closed" /\ aw > 0)
\* ResetIsAbort's case: A reset after J read its FIN; C read the FIN, then
\* the abort, on live connections.
WitnessResetAfterFin == ~(jfin /\ rst /\ cfin /\ cfail /\ ~lost1 /\ ~ccut /\ ~gone)
\* J's reset went ahead of bytes; C read them all, then the failure.
WitnessAhead == ~(cahead /\ cend = "err" /\ crd = K /\ K > 0 /\ ~ccut /\ ~gone)
\* A stuck reader's session failed while J held A's bytes for it.
WitnessStuckReset == ~(stuck /\ cfail /\ rst /\ jq + DataToC > 0 /\ ~ccut /\ ~gone)
\* A's reset ahead, its connection died with bytes it counted: C read
\* fewer than K, then the failure (PrefixEnds' case).
WitnessCutAhead == ~(aahead /\ cahead /\ lost1 /\ cend = "err" /\ crd < K /\ ~ccut /\ ~gone)
\* A reset J's Mux read before the joint started still went ahead: a
\* stuck reader's session failed while J held A's bytes for it.
WitnessEarlyReset == ~(jtold = "start" /\ cahead /\ stuck /\ cfail /\ jq + DataToC > 0 /\ ~ccut /\ ~gone)
=============================================================================
