----------------------------- MODULE QuicDrain -----------------------------
(* quiclink's drain of one QUIC connection between two Nodes, A and B     *)
(* (spec/README.md "quiclink's drain"; peerlink/quiclink quiclink.go,      *)
(* endack.go). A draining Node sends GOAWAY ('G') on its control stream    *)
(* (the peer opens nothing more there), then, once it has no session left  *)
(* on the connection and none of the peer's being accepted, 'N' with the   *)
(* count of streams it opened there and DONE ('D'). A Node holding the     *)
(* peer's DONE closes the connection (CONNECTION_CLOSE, code 0) once it    *)
(* has no session there, none being accepted (pending) and every stream    *)
(* the peer opened arrived (accepted >= peerOpened). The control stream    *)
(* and each session's stream are independent QUIC streams: a stream the   *)
(* drainer opened, wrote and closed may arrive after its DONE. A stream's  *)
(* Close returns once its FIN is queued, before the peer read it: a        *)
(* CONNECTION_CLOSE then drops it whole (the link audit, L2, 4c19c6f).     *)
EXTENDS Naturals, Sequences

CONSTANTS
    MaxA,     \* sessions A opens at most
    MaxB,     \* sessions B opens at most
    Mutant    \* "none";
              \* "no-pending": the close waits for no stream still being
              \*   accepted (pending: its preamble read, not yet counted);
              \* "no-opened": the close waits for no 'N' count: it closes
              \*   on DONE once idle, a stream still on its way (the code
              \*   before 4c19c6f had both)

Side == {"A", "B"}
Other(s) == IF s = "A" THEN "B" ELSE "A"
MaxOpen == IF MaxA > MaxB THEN MaxA ELSE MaxB
\* a stream: its opener and its index
Ids == ({"A"} \X (1..MaxA)) \cup ({"B"} \X (1..MaxB))

VARIABLES
    o,          \* the opener's view of each stream: "none", "picked" (Open
                \*   counted it, OpenStreamSync in flight), "open",
                \*   "closed" (its Close returned nil), "failed" (its Close
                \*   failed), "nostream" (its Open failed before a stream)
    d,          \* the receiver's view: "none" (on its way), "arrived"
                \*   (AcceptStream returned it: pending), "counted"
                \*   (addLocked: a session served), "done" (read to its
                \*   end, closed), "refused" (reset: draining), "cut"
    active,     \* conn.active per side: its sessions on the connection
    accepted,   \* conn.accepted: the peer's streams AcceptStream returned
    pending,    \* conn.pending: accepted, not yet counted or refused
    opened,     \* conn.opened: the streams this side opened
    peerOpened, \* conn.peerOpened: the peer's 'N'
    ctl,        \* each side's control stream to the other: a FIFO of
                \*   [t |-> "G"], [t |-> "N", n |-> k], [t |-> "D"]
    gone,       \* conn.gone: the peer's GOAWAY read
    done,       \* conn.done: the peer's DONE read
    draining,   \* Node.draining
    sentD,      \* Drain's goroutine sent 'N' and 'D'
    closing,    \* run's waitIdle returned true: CloseWithError next
    closed,     \* the connection closed (CONNECTION_CLOSE)
    closedBy,   \* "", "done" (CodeDone) or "cut" (CodeDrainDeadline)
    returned,   \* Drain returned (nil, or ctx's error after the cut)
    lost        \* history: streams whose Close returned nil the close dropped

vars == <<o, d, active, accepted, pending, opened, peerOpened, ctl, gone,
          done, draining, sentD, closing, closed, closedBy, returned, lost>>

OState == {"none", "picked", "nostream", "open", "closed", "failed"}
DState == {"none", "arrived", "counted", "done", "refused", "cut"}
Msg == [t : {"G", "D"}] \cup [t : {"N"}, n : 0..MaxOpen]

TypeOK ==
    /\ o \in [Ids -> OState] /\ d \in [Ids -> DState]
    /\ active \in [Side -> 0..2 * MaxOpen]
    /\ accepted \in [Side -> 0..MaxOpen] /\ pending \in [Side -> 0..MaxOpen]
    /\ opened \in [Side -> 0..MaxOpen] /\ peerOpened \in [Side -> 0..MaxOpen]
    /\ ctl \in [Side -> Seq(Msg)]
    /\ gone \in [Side -> BOOLEAN] /\ done \in [Side -> BOOLEAN]
    /\ draining \in [Side -> BOOLEAN] /\ sentD \in [Side -> BOOLEAN]
    /\ closing \in [Side -> BOOLEAN] /\ returned \in [Side -> BOOLEAN]
    /\ closed \in BOOLEAN /\ closedBy \in {"", "done", "cut"}
    /\ lost \subseteq Ids

Init ==
    /\ o = [i \in Ids |-> "none"] /\ d = [i \in Ids |-> "none"]
    /\ active = [s \in Side |-> 0] /\ accepted = [s \in Side |-> 0]
    /\ pending = [s \in Side |-> 0] /\ opened = [s \in Side |-> 0]
    /\ peerOpened = [s \in Side |-> 0] /\ ctl = [s \in Side |-> <<>>]
    /\ gone = [s \in Side |-> FALSE] /\ done = [s \in Side |-> FALSE]
    /\ draining = [s \in Side |-> FALSE] /\ sentD = [s \in Side |-> FALSE]
    /\ closing = [s \in Side |-> FALSE] /\ returned = [s \in Side |-> FALSE]
    /\ closed = FALSE /\ closedBy = "" /\ lost = {}

\* waitIdle: Drain's (peer FALSE: before 'N' and 'D') and run's after the
\* peer's DONE (peer TRUE).
Idle(s, peer) ==
    /\ active[s] = 0
    /\ Mutant = "no-pending" \/ pending[s] = 0
    /\ ~peer \/ Mutant = "no-opened" \/ accepted[s] >= peerOpened[s]

------------------------------------------------------------------------------
\* The opener: Open picks the connection and counts the session (pick,
\* addLocked: not while draining, not after the peer's GOAWAY), opens the
\* stream (OpenStreamSync, conn.opened), writes; the app's Close sends
\* the FIN and returns (c.end).
Pick(i) ==
    LET s == i[1] IN
    /\ o[i] = "none" /\ ~closed /\ ~draining[s] /\ ~gone[s]
    /\ o' = [o EXCEPT ![i] = "picked"]
    /\ active' = [active EXCEPT ![s] = @ + 1]
    /\ UNCHANGED <<d, accepted, pending, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

OpenStream(i) ==
    LET s == i[1] IN
    /\ o[i] = "picked" /\ ~closed
    /\ o' = [o EXCEPT ![i] = "open"]
    /\ opened' = [opened EXCEPT ![s] = @ + 1]
    /\ UNCHANGED <<d, active, accepted, pending, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

\* Open fails on a connection that closed (OpenStreamSync's error).
OpenFail(i) ==
    LET s == i[1] IN
    /\ o[i] = "picked" /\ closed
    /\ o' = [o EXCEPT ![i] = "nostream"]
    /\ active' = [active EXCEPT ![s] = @ - 1]
    /\ UNCHANGED <<d, accepted, pending, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

\* The app closes its session: nil while the connection is up (the FIN
\* queued, nothing read yet), an error once it closed.
Close(i) ==
    LET s == i[1] IN
    /\ o[i] = "open"
    /\ o' = [o EXCEPT ![i] = IF closed THEN "failed" ELSE "closed"]
    /\ active' = [active EXCEPT ![s] = @ - 1]
    /\ UNCHANGED <<d, accepted, pending, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

------------------------------------------------------------------------------
\* The receiver: AcceptStream returns the stream (its first frame came,
\* in any order with the control stream's), accepted and pending; its
\* preamble read, addLocked counts it, or refuses it while draining;
\* the app reads it to its FIN and closes it.
Arrive(i) ==
    LET r == Other(i[1]) IN
    /\ o[i] \in {"open", "closed"} /\ d[i] = "none" /\ ~closed
    /\ d' = [d EXCEPT ![i] = "arrived"]
    /\ accepted' = [accepted EXCEPT ![r] = @ + 1]
    /\ pending' = [pending EXCEPT ![r] = @ + 1]
    /\ UNCHANGED <<o, active, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

Count(i) ==
    LET r == Other(i[1]) IN
    /\ d[i] = "arrived" /\ ~closed /\ ~draining[r]
    /\ d' = [d EXCEPT ![i] = "counted"]
    /\ pending' = [pending EXCEPT ![r] = @ - 1]
    /\ active' = [active EXCEPT ![r] = @ + 1]
    /\ UNCHANGED <<o, accepted, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

\* Refused while draining (CodeRefused: the opener reads the reset), or
\* its preamble read failed on the closed connection.
Refuse(i) ==
    LET r == Other(i[1]) IN
    /\ d[i] = "arrived" /\ (draining[r] \/ closed)
    /\ d' = [d EXCEPT ![i] = IF closed THEN "cut" ELSE "refused"]
    /\ pending' = [pending EXCEPT ![r] = @ - 1]
    /\ UNCHANGED <<o, active, accepted, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

\* The served session read to its FIN (or failed: the connection closed)
\* and closed (c.end).
End(i) ==
    LET r == Other(i[1]) IN
    /\ d[i] = "counted" /\ (o[i] = "closed" \/ closed)
    /\ d' = [d EXCEPT ![i] = IF closed THEN "cut" ELSE "done"]
    /\ active' = [active EXCEPT ![r] = @ - 1]
    /\ UNCHANGED <<o, accepted, pending, opened, peerOpened, ctl, gone, done,
                   draining, sentD, closing, closed, closedBy, returned, lost>>

------------------------------------------------------------------------------
\* Drain: draining (new streams refused), GOAWAY on the control stream.
DrainStart(s) ==
    /\ ~draining[s] /\ ~closed
    /\ draining' = [draining EXCEPT ![s] = TRUE]
    /\ ctl' = [ctl EXCEPT ![s] = Append(@, [t |-> "G"])]
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, peerOpened, gone,
                   done, sentD, closing, closed, closedBy, returned, lost>>

\* Drain's goroutine, once idle: 'N' with conn.opened, then 'D'.
SendDone(s) ==
    /\ draining[s] /\ ~sentD[s] /\ ~closed /\ Idle(s, FALSE)
    /\ sentD' = [sentD EXCEPT ![s] = TRUE]
    /\ ctl' = [ctl EXCEPT ![s] = @ \o <<[t |-> "N", n |-> opened[s]], [t |-> "D"]>>]
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, peerOpened, gone,
                   done, draining, closing, closed, closedBy, returned, lost>>

\* control(): the peer's next control message, in order.
Recv(s) ==
    LET r == Other(s)
        m == Head(ctl[s]) IN
    /\ ctl[s] # <<>> /\ ~closed
    /\ ctl' = [ctl EXCEPT ![s] = Tail(@)]
    /\ gone' = IF m.t = "G" THEN [gone EXCEPT ![r] = TRUE] ELSE gone
    /\ peerOpened' = IF m.t = "N" THEN [peerOpened EXCEPT ![r] = m.n] ELSE peerOpened
    /\ done' = IF m.t = "D" THEN [done EXCEPT ![r] = TRUE] ELSE done
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, draining, sentD,
                   closing, closed, closedBy, returned, lost>>

\* run's goroutine: the peer's DONE held, waitIdle(ctx, true) returns.
CloseCheck(s) ==
    /\ done[s] /\ ~closing[s] /\ ~closed /\ Idle(s, TRUE)
    /\ closing' = [closing EXCEPT ![s] = TRUE]
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, peerOpened, ctl,
                   gone, done, draining, sentD, closed, closedBy, returned, lost>>

\* A stream its receiver would still have read: served, or on its way to
\* (or being accepted by) a receiver not draining (a draining one refuses
\* it, and its opener reads the reset).
Unread(i) == \/ d[i] = "counted"
             \/ d[i] \in {"none", "arrived"} /\ ~draining[Other(i[1])]

\* CloseWithError(CodeDone): whatever is on its way is dropped.
CloseConn(s) ==
    /\ closing[s] /\ ~closed
    /\ closed' = TRUE /\ closedBy' = "done"
    /\ lost' = {i \in Ids : o[i] = "closed" /\ Unread(i)}
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, peerOpened, ctl,
                   gone, done, draining, sentD, closing, returned>>

\* Drain returns once its sessions ended and the connection closed.
DrainReturn(s) ==
    /\ draining[s] /\ ~returned[s] /\ closed /\ active[s] = 0
    /\ returned' = [returned EXCEPT ![s] = TRUE]
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, peerOpened, ctl,
                   gone, done, draining, sentD, closing, closed, closedBy, lost>>

\* Drain's ctx ends: it closes the connection (CodeDrainDeadline) and
\* returns ctx's error at once.
Cut(s) ==
    /\ draining[s] /\ ~returned[s] /\ ~closed
    /\ closed' = TRUE /\ closedBy' = "cut"
    /\ returned' = [returned EXCEPT ![s] = TRUE]
    /\ UNCHANGED <<o, d, active, accepted, pending, opened, peerOpened, ctl,
                   gone, done, draining, sentD, closing, lost>>

------------------------------------------------------------------------------
\* The environment's steps (unfair): an app's Open, a Drain, a ctx's end.
Env == \/ \E i \in Ids : Pick(i)
       \/ \E s \in Side : DrainStart(s) \/ Cut(s)

\* The code's and the network's steps, and the apps' Close and reads of
\* the sessions they hold (fair: the Drain waits for them, as documented).
Sys(s, i) == \/ OpenStream(i) \/ OpenFail(i) \/ Close(i)
             \/ Arrive(i) \/ Count(i) \/ Refuse(i) \/ End(i)
             \/ SendDone(s) \/ Recv(s) \/ CloseCheck(s) \/ CloseConn(s)
             \/ DrainReturn(s)

Next == Env \/ \E s \in Side, i \in Ids : Sys(s, i)

Spec == Init /\ [][Next]_vars
             /\ \A s \in Side, i \in Ids : WF_vars(Sys(s, i))

------------------------------------------------------------------------------
\* No session data lost: the connection never closed on a DONE while a
\* stream whose Close returned nil was still to be read (Unread).
NoSessionLost == lost = {}

\* Each counter is what the streams say.
Cnt(S) == LET f[T \in SUBSET Ids] == IF T = {} THEN 0
                                      ELSE LET x == CHOOSE x \in T : TRUE IN 1 + f[T \ {x}]
          IN f[S]
CountsMatch ==
    \A s \in Side :
        /\ opened[s] = Cnt({i \in Ids : i[1] = s /\ o[i] \in {"open", "closed", "failed"}})
        /\ accepted[s] = Cnt({i \in Ids : i[1] = Other(s) /\ d[i] # "none"})
        /\ pending[s] = Cnt({i \in Ids : i[1] = Other(s) /\ d[i] = "arrived"})
        /\ peerOpened[s] <= opened[Other(s)]

\* Drain returns, unless its ctx ended first (Cut returns too).
DrainEnds == \A s \in Side : draining[s] ~> returned[s]

\* Non-vacuity: each must be violated (scripts/spec.sh witness).
WitnessClosedOnDone == closedBy # "done"
WitnessDoneBeforeArrival ==
    ~\E s \in Side : done[s] /\ \E i \in Ids : i[1] = Other(s) /\ o[i] = "closed" /\ d[i] = "none"
WitnessPendingAtDone == ~\E s \in Side : done[s] /\ pending[s] > 0
WitnessBothDone == ~(done["A"] /\ done["B"])
WitnessDrainReturned == ~\E s \in Side : returned[s] /\ closedBy = "done"
=============================================================================
