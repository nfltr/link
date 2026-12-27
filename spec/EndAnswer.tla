------------------------------ MODULE EndAnswer ------------------------------
(* Who answers the peer's end when both halves of a session pass while a   *)
(* join resets it (spec/README.md "The end's answer in a race").           *)
(*                                                                         *)
(* The peer sent its FIN and waits for the end's answer: an ENDACK, a      *)
(* reset or a whole close (CloseWriteSync). RelayedClose.tla, HopHold.tla  *)
(* and EndAckLeg.tla take a hop's answer as one step (JAck). In the code   *)
(* four goroutines take it in several, over three flags of the session     *)
(* that no lock covers together:                                           *)
(*   the receive loop, at the peer's FIN: peerHalf; then, when finSent,    *)
(*     peerClosed and done (Mux.drop);                                     *)
(*   CloseWrite: the CLOSE buffered; finSent; then, when peerHalf,         *)
(*     peerClosed and done;                                                *)
(*   Reset or AbortWith (a join whose other side failed): a reset of its   *)
(*     own while the session lives; once both halves passed the peer has   *)
(*     forgotten the session, but may still wait: the answer is a nack;    *)
(*   Close (the join's end).                                               *)
(* No join acknowledges here (its onward peer never took the end), so one  *)
(* of the last two must answer. Each action is one read or write of the    *)
(* flags.                                                                  *)
EXTENDS Naturals

CONSTANT
    Mutant  \* "none"; "no-late-nack": a reset that finds peerClosed sends
            \* nothing (the code before: the peer waited its idle bound,
            \* 30 to 60 s, about one session in 2000 under load);
            \* "late-nack-on-done": it answers only once done is closed,
            \* which drop does last

VARIABLES
    finSent, peerHalf, peerClosed, done, \* the session's flags
    err,     \* a Reset or AbortWith recorded its failure (endHere)
    once,    \* Session.once: "", "reset" or "close" took it
    ans,     \* what answered the peer's end: "", "nack", "reset", "close"
    rl, cw, rs, cl \* the steps of the four

flags == <<finSent, peerHalf, peerClosed, done>>
vars == <<finSent, peerHalf, peerClosed, done, err, once, ans, rl, cw, rs, cl>>

Init ==
    /\ finSent = FALSE /\ peerHalf = FALSE /\ peerClosed = FALSE /\ done = FALSE
    /\ err = FALSE /\ once = "" /\ ans = ""
    /\ rl = "fin" /\ cw = "send" /\ rs = "nack" /\ cl = "start"

Answer(a) == ans' = IF ans = "" THEN a ELSE ans

\* ---- the receive loop ----
RecvFin ==
    /\ rl = "fin" /\ rl' = "look"
    /\ IF done THEN UNCHANGED peerHalf ELSE peerHalf' = TRUE \* a session gone reads no FIN
    /\ UNCHANGED <<finSent, peerClosed, done, err, once, ans, cw, rs, cl>>
RecvLook ==
    /\ rl = "look"
    /\ IF peerHalf /\ finSent THEN peerClosed' = TRUE /\ rl' = "drop" ELSE rl' = "end" /\ UNCHANGED peerClosed
    /\ UNCHANGED <<finSent, peerHalf, done, err, once, ans, cw, rs, cl>>
RecvDrop ==
    /\ rl = "drop" /\ rl' = "end" /\ done' = TRUE
    /\ UNCHANGED <<finSent, peerHalf, peerClosed, err, once, ans, cw, rs, cl>>

\* ---- CloseWrite ----
\* A session that failed or ended sends no FIN.
CwSend ==
    /\ cw = "send" /\ cw' = IF err \/ done \/ peerClosed THEN "end" ELSE "note"
    /\ UNCHANGED <<flags, err, once, ans, rl, rs, cl>>
CwNote ==
    /\ cw = "note" /\ cw' = "look" /\ finSent' = TRUE
    /\ UNCHANGED <<peerHalf, peerClosed, done, err, once, ans, rl, rs, cl>>
CwLook ==
    /\ cw = "look"
    /\ IF peerHalf THEN peerClosed' = TRUE /\ cw' = "drop" ELSE cw' = "end" /\ UNCHANGED peerClosed
    /\ UNCHANGED <<finSent, peerHalf, done, err, once, ans, rl, rs, cl>>
CwDrop ==
    /\ cw = "drop" /\ cw' = "end" /\ done' = TRUE
    /\ UNCHANGED <<finSent, peerHalf, peerClosed, err, once, ans, rl, rs, cl>>

\* ---- Reset, AbortWith ----
\* A join resets the session only after its FIN: its onward peer refused
\* that end. nack: the session ended here, its end not answered.
RsNack ==
    /\ rs = "nack" /\ peerHalf
    /\ IF done /\ ~(peerClosed /\ ~finSent)
       THEN Answer("nack") /\ rs' = "end"
       ELSE rs' = "once" /\ UNCHANGED ans
    /\ UNCHANGED <<flags, err, once, rl, cw, cl>>
\* endHere: the failure recorded (not on a session that ended).
RsOnce ==
    /\ rs = "once"
    /\ IF once = "" THEN once' = "reset" /\ err' = ~done /\ rs' = "look" ELSE rs' = "end" /\ UNCHANGED <<once, err>>
    /\ UNCHANGED <<flags, ans, rl, cw, cl>>
RsLook ==
    /\ rs = "look"
    /\ rs' = IF peerClosed THEN "late" ELSE "send"
    /\ UNCHANGED <<flags, err, once, ans, rl, cw, cl>>
RsSend ==
    /\ rs = "send" /\ rs' = "end" /\ Answer("reset") /\ done' = TRUE
    /\ UNCHANGED <<finSent, peerHalf, peerClosed, err, once, rl, cw, cl>>
\* lateNack: both halves passed since RsNack looked.
RsLate ==
    /\ rs = "late" /\ rs' = "end" /\ done' = TRUE
    /\ IF peerHalf /\ finSent /\ Mutant # "no-late-nack" /\ (Mutant = "late-nack-on-done" => done)
       THEN Answer("nack") ELSE UNCHANGED ans
    /\ UNCHANGED <<finSent, peerHalf, peerClosed, err, once, rl, cw, cl>>

\* ---- Close, the join's last step (after its reset) ----
ClStart ==
    /\ cl = "start" /\ rs = "end"
    /\ IF once = "" THEN once' = "close" /\ cl' = "look" ELSE cl' = "end" /\ UNCHANGED once
    /\ UNCHANGED <<flags, err, ans, rl, cw, rs>>
ClLook ==
    /\ cl = "look" /\ cl' = "end" /\ done' = TRUE
    /\ IF ~peerClosed THEN Answer("close")
       ELSE IF peerHalf /\ ~err THEN Answer("nack") ELSE UNCHANGED ans
    /\ UNCHANGED <<finSent, peerHalf, peerClosed, err, once, rl, cw, rs>>

Next ==
    \/ RecvFin \/ RecvLook \/ RecvDrop
    \/ CwSend \/ CwNote \/ CwLook \/ CwDrop
    \/ RsNack \/ RsOnce \/ RsLook \/ RsSend \/ RsLate
    \/ ClStart \/ ClLook

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

TypeOK ==
    /\ \A f \in {finSent, peerHalf, peerClosed, done, err} : f \in BOOLEAN
    /\ once \in {"", "reset", "close"} /\ ans \in {"", "nack", "reset", "close"}
    /\ rl \in {"fin", "look", "drop", "end"} /\ cw \in {"send", "note", "look", "drop", "end"}
    /\ rs \in {"nack", "once", "look", "send", "late", "end"} /\ cl \in {"start", "look", "end"}

\* Once the reset returned the peer's end is answered: its CloseWriteSync
\* never waits for its idle bound.
Answered == cl = "end" => ans # ""
\* The join's calls return.
Ends == <>(cl = "end")

\* Witnesses (make spec-mutants: TLC must violate each): the reset answered
\* late with done still open, and one whose nack looked before finSent.
WitnessLateOpen == ~(rs = "late" /\ peerHalf /\ finSent /\ ~done)
WitnessUnnoted == ~(rs = "once" /\ cw = "note" /\ peerHalf)
WitnessNack == ans # "nack"
WitnessReset == ans # "reset"
=============================================================================
