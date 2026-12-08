------------------------------- MODULE HopHold -------------------------------
(* Two joints on one relayed path, both ends plain TCP apps (spec/README.md *)
(* "Two joints' holds"): an agent's joint G (the relay SDK's  *)
(* joinTarget, peerlink.Join of its target T and the agent-link session)    *)
(* and the relay's joint R (peerlink.Join of a TCP visitor V and the agent  *)
(* session). Both apps half-close at about the same time: "up" is T's FIN  *)
(* (T -> G -> R -> V), "down" V's (V -> R -> G -> T). The link between G   *)
(* and R is one FIFO each way.                                              *)
(*                                                                          *)
(* A joint passes its app's FIN onto the session (CloseWrite) and syncs:    *)
(* while it syncs it holds the other direction's clean end from its own    *)
(* app (Join.tla's hold: the app reads no EOF while its own tail may still *)
(* be lost), and that held end includes the ENDACK of it (peerlink         *)
(* joint.hold: closeWrite(dst) then ackEnd(src)). The receiving Mux        *)
(* answers a FIN at once with the receipt (the Sync's pong, WIRE.md 8); the *)
(* ENDACK (WIRE.md 13) comes once the exit joint passed the FIN to its app  *)
(* (a TCP app: its kernel took it).                                         *)
(*                                                                          *)
(* The design: the hold ends at the receipt (the next hop's Mux has the     *)
(* tail and the FIN: Join.tla's sync), never at the ENDACK. The ENDACK     *)
(* waits for the onward end, the hold for nothing but a Mux: no wait-for   *)
(* cycle. now the hold ends at CloseWriteSync's return,  *)
(* the far end's ENDACK (mutant hold-until-ack): with both FINs crossing,  *)
(* G waits for R's ENDACK of down, which R holds until its sync of down    *)
(* returns with G's ENDACK of up, which G holds until its own sync of up   *)
(* returns: a cycle only the idle bound (ErrEndAckIdle, a reset) breaks.   *)
(* Failures (resets, cuts) are RelayedClose.tla's and Join.tla's; here     *)
(* nothing fails, so every end must come cleanly.                           *)
(*                                                                          *)
(* A joint closes its app's conn whole (and the session) only once both of *)
(* its directions ended: its app's end acknowledged (the ENDACK passed on, *)
(* ackEnd) and the other end passed to the app. An app    *)
(* conn may be a link session (a relay SDK end; at the relay, the session  *)
(* toward a joint whose other side syncs too: nfltr-pipe's relayed path),   *)
(* whose peer reads a whole close before its end was acknowledged as a     *)
(* reset (link Session.Close's nack since): the held end  *)
(* of a Done session closed its app at once, before the ENDACK of the     *)
(* app's own end the other direction still had to pass (mutant            *)
(* close-at-end).                                                          *)
(*                                                                          *)
(* An app conn may also be a QUIC far end (SeqApp, HopHoldSeq.cfg, lane     *)
(* HOLDCB): it acknowledges an end only at its app's read (quiclink's 'E'),  *)
(* and a sequential app reads only once its own CloseWriteSync returned    *)
(* (the joint passed its end's ENDACK on: Tell). A held end onto such a    *)
(* conn waits for that read; run inside its sync's receipt callback (the   *)
(* code before: unhold -> fin -> CloseWriteSync), the sync      *)
(* cannot return and pass the app's ENDACK on, so the app never reads      *)
(* (mutant hold-in-receipt: a state with no step, NoStuck, and BothEnd).  *)
(* The held end runs on its own goroutine: the receipt only starts it.      *)
(*                                                                          *)
(* A joint of two syncing conns (R of the link session     *)
(* toward G and a quiclink session, its app a QUIC far end) passes the     *)
(* session's end onto the app conn as an exit end, held while the app's    *)
(* own end syncs onto the session (until that session's Mux receipt),     *)
(* also before the session ended whole: the code before passed it with a  *)
(* sync of its own and no hold while the session's CloseWrite was still   *)
(* to come, so an app reading while its CloseWriteSync waits (ConcApp)    *)
(* read the peer's EOF with its own FIN on the wire (mutant sync-no-hold, *)
(* HoldTruth). The other way never holds: the app's end onto the session  *)
(* waits for no exit end onto the app, whose acknowledgement is the app's  *)
(* read (mutant hold-app-fin: a sequential app's FIN held until its own   *)
(* read, which waits for that FIN's CloseWriteSync: NoStuck).              *)
(*                                                                          *)
(* DrainR (HopHoldDrain.cfg, 2026-12-08): R's app conn is a link           *)
(* session (nfltr pipe, a ConcApp) whose connection R's side drains (a      *)
(* replica's SIGTERM: GOAWAY). The connection leaves (Mux.leave: closes)    *)
(* once the session ended at R's Mux (V's FIN read, up passed and its       *)
(* ENDACK back from V) and no ENDACK is owed: R's ENDACK of V's own end,    *)
(* which R holds until G's comes (HoldEndAck, Tell), may still be to go.    *)
(* The code before closed without it (mutant leave-ignores-held-ack): V's  *)
(* CloseWriteSync read the connection's end, a reset, with every byte      *)
(* delivered (a relayed pipe across a replica's drain: exit 6).            *)
EXTENDS Naturals, Sequences

CONSTANTS
    Mutant   \* "none"; "hold-until-ack": the hold ends at the ENDACK
             \* (peerlink joint.sync since RELAYCLOSE: syncing cleared only
             \* when CloseWriteSync returned); "no-hold": the other
             \* direction's end passes while the sync waits (Join.tla
             \* no-hold); "ack-on-receipt": the exit joint acknowledges an
             \* end once its Mux read it (relay-core's gRPC stream today,
             \* RelayedClose.tla relay-read-ack); "held-end-no-ack": a held end
             \* whose session ended meanwhile (both halves closed) closes the
             \* TCP app without the ENDACK (peerlink joint.ended's Done branch
             \* onto a conn that is no syncer: no ackEnd), so the peer's
             \* CloseWriteSync waits for the idle bound; "close-at-end": a
             \* joint whose own app's FIN went on closes the app's conn
             \* whole as it passes the other end (peerlink joint.ended's
             \* Done branch, dst.Close, before), not once
             \* the app's end was acknowledged too; "hold-in-receipt": the
             \* held end runs inside its joint's receipt callback (peerlink
             \* joint.sync before), so the sync passes no ENDACK
             \* to its app until the held end returned; "sync-no-hold": an exit
             \* end onto a QUIC far end passes while the app's end syncs
             \* (peerlink joint.ended's syncerOf(dst) branch before: the session not yet ended whole); "hold-app-fin": an
             \* app's FIN onto the session is held while an exit end onto that
             \* app waits for the app's read (a hold in that branch for any sync)
    , SeqApp \* the joints whose app conn is a QUIC far end with a sequential
             \* app: its end acknowledged at the app's read, which comes only
             \* once the app's own CloseWriteSync returned
    , ConcApp \* the joints whose app conn is a QUIC far end whose app reads
              \* while its own CloseWriteSync waits (acknowledged at its read too)
    , DrainR  \* R's app conn (a link session, R in ConcApp) is on a connection
              \* R's side may drain; mutant "leave-ignores-held-ack": it
              \* leaves with R's ENDACK of V's end still held

Dirs == {"up", "down"}
Joints == {"G", "R"}
Entry(d) == IF d = "up" THEN "G" ELSE "R"   \* the joint that reads d's FIN from its app
Exit(d) == IF d = "up" THEN "R" ELSE "G"    \* the joint that passes d's FIN to its app
Other(d) == IF d = "up" THEN "down" ELSE "up"  \* the direction the app reading d writes
QuicApp == SeqApp \cup ConcApp  \* app conns that acknowledge an end at the app's read

VARIABLES
    st,       \* [Dirs -> {"open", "fheld", "sent", "at", "held", "passing", "passed"}]:
              \* fheld: the entry joint holds its app's FIN (hold-app-fin); sent: the
              \* entry joint wrote the FIN onto the session (it syncs); at: the
              \* exit joint's Mux has it; held: the exit joint holds it; passing:
              \* written to a QuicApp conn, its app has not read it; passed:
              \* the exit app's kernel (a QuicApp: the app) has it (its reads
              \* end with io.EOF)
    rcvd,     \* [Dirs -> BOOLEAN]: the entry joint has the receipt (pong)
    acked,    \* [Dirs -> BOOLEAN]: the entry joint has the ENDACK
    told,     \* [Dirs -> BOOLEAN]: the entry joint passed it on to its app
              \* (ackEnd: the app's CloseWriteSync returned)
    inRcv,    \* [Joints -> BOOLEAN]: a held end runs inside the joint's
              \* receipt callback (hold-in-receipt only)
    syncing,  \* [Joints -> BOOLEAN]: the joint's hold is on (joint.syncing)
    g2r,      \* the session's frames G -> R: <<kind, d>>
    r2g,      \* R -> G
    early,    \* history: an end passed to an app conn (its reads may end) while
              \* that app's own FIN was on the wire, not yet at the next hop's Mux
    heldEver, \* history: an end was held
    appClosed, \* [Joints -> BOOLEAN]: the joint closed its app's conn whole
    closedEarly, \* history: a joint closed its app's conn before the app's
                \* own end was acknowledged (a link app's wait: a reset)
    dr,       \* DrainR: R's side drains its app's connection (GOAWAY)
    left,     \* that connection left (Mux.leave closed it)
    ackLost   \* history: it left with R's ENDACK of V's end not yet told

dv == <<dr, left, ackLost>>
vars == <<st, rcvd, acked, told, inRcv, syncing, g2r, r2g, early, heldEver, appClosed, closedEarly, dv>>

Init ==
    /\ st = [d \in Dirs |-> "open"] /\ rcvd = [d \in Dirs |-> FALSE]
    /\ acked = [d \in Dirs |-> FALSE] /\ syncing = [j \in Joints |-> FALSE]
    /\ told = [d \in Dirs |-> FALSE] /\ inRcv = [j \in Joints |-> FALSE]
    /\ g2r = <<>> /\ r2g = <<>> /\ early = FALSE /\ heldEver = FALSE
    /\ appClosed = [j \in Joints |-> FALSE] /\ closedEarly = FALSE
    /\ dr = FALSE /\ left = FALSE /\ ackLost = FALSE

\* The direction joint j's app ends (it enters the session at j).
AppDir(j) == IF j = "G" THEN "up" ELSE "down"

\* Joint j's app is a sequential app in its CloseWriteSync: it reads nothing.
Blocked(j) == j \in SeqApp /\ st[AppDir(j)] # "open" /\ ~told[AppDir(j)]

\* Joint j's frame m onto the session (its own FIFO).
SendFrom(j, m) == IF j = "G" THEN g2r' = Append(g2r, m) /\ UNCHANGED r2g
                             ELSE r2g' = Append(r2g, m) /\ UNCHANGED g2r

\* hold-app-fin: an app half-closes while an exit end onto it waits for its
\* read; its joint holds the FIN until that read.
HoldFin(d) ==
    /\ st[d] = "open" /\ Mutant = "hold-app-fin" /\ st[Other(d)] = "passing"
    /\ st' = [st EXCEPT ![d] = "fheld"]
    /\ UNCHANGED <<rcvd, acked, told, inRcv, syncing, g2r, r2g, early, heldEver, appClosed, closedEarly>>
    /\ UNCHANGED dv

\* An app half-closes: its joint passes the FIN on and syncs.
AppFin(d) ==
    /\ \/ st[d] = "open" /\ ~(Mutant = "hold-app-fin" /\ st[Other(d)] = "passing")
       \/ st[d] = "fheld" /\ st[Other(d)] # "passing"
    /\ st' = [st EXCEPT ![d] = "sent"]
    /\ syncing' = [syncing EXCEPT ![Entry(d)] = TRUE]
    /\ SendFrom(Entry(d), <<"fin", d>>)
    /\ UNCHANGED <<rcvd, acked, told, inRcv, early, heldEver, appClosed, closedEarly>>
    /\ UNCHANGED dv

\* The end passes to the exit app (its kernel takes the FIN) and the exit
\* joint sends the ENDACK (unless the mutant sent it at receipt).
\* HoldTruth is judged here, at the pass onto the app conn (a TCP app's
\* kernel, a QUIC far end's stream): an app that half-closes after it may
\* read the end whenever it likes, as a TCP app may.
Pass(d) ==
    /\ st' = [st EXCEPT ![d] = IF Exit(d) \in QuicApp THEN "passing" ELSE "passed"]
    /\ early' = (early \/ st[Other(d)] = "sent")

\* Joint j's Mux reads the head of its incoming FIFO.
Recv(j) ==
    LET in == IF j = "G" THEN r2g ELSE g2r
        m == Head(in) d == m[2]
    IN /\ in # <<>>
       /\ IF j = "G" THEN r2g' = Tail(r2g) ELSE g2r' = Tail(g2r)
       /\ CASE m[1] = "fin" ->
               \* a FIN: the Mux answers with the receipt at once
               /\ st' = [st EXCEPT ![d] = "at"]
               /\ LET out == IF Mutant = "ack-on-receipt" THEN <<<<"rcv", d>>, <<"eack", d>>>> ELSE <<<<"rcv", d>>>>
                  IN IF j = "G" THEN g2r' = g2r \o out ELSE r2g' = r2g \o out
               /\ UNCHANGED <<rcvd, acked, told, inRcv, syncing, early, heldEver, appClosed, closedEarly>>
            [] m[1] = "rcv" ->
               /\ rcvd' = [rcvd EXCEPT ![d] = TRUE]
               /\ syncing' = IF Mutant = "hold-until-ack" THEN syncing ELSE [syncing EXCEPT ![j] = FALSE]
               \* hold-in-receipt: the held end the receipt releases runs in its callback
               /\ inRcv' = IF Mutant = "hold-in-receipt" /\ st[Other(d)] = "held" THEN [inRcv EXCEPT ![j] = TRUE] ELSE inRcv
               /\ (IF j = "G" THEN UNCHANGED g2r ELSE UNCHANGED r2g)
               /\ UNCHANGED <<st, acked, told, early, heldEver, appClosed, closedEarly>>
            [] m[1] = "eack" ->
               /\ acked' = [acked EXCEPT ![d] = TRUE]
               /\ syncing' = [syncing EXCEPT ![j] = FALSE]
               /\ (IF j = "G" THEN UNCHANGED g2r ELSE UNCHANGED r2g)
               /\ UNCHANGED <<st, rcvd, told, inRcv, early, heldEver, appClosed, closedEarly>>
       /\ UNCHANGED dv

\* Mutant close-at-end: passing d to its app, the exit joint, whose own
\* app's FIN went on (its session ended: both halves), closes the app's
\* conn whole at once.
CloseAtEnd(d) ==
    IF Mutant = "close-at-end" /\ st[Other(d)] # "open"
    THEN /\ appClosed' = [appClosed EXCEPT ![Exit(d)] = TRUE]
         /\ closedEarly' = (closedEarly \/ ~acked[Other(d)])
    ELSE UNCHANGED <<appClosed, closedEarly>>

\* The exit joint's direction ends: held while its own sync runs, else
\* passed on (and acknowledged).
ExitEnd(d) ==
    /\ st[d] = "at"
    /\ IF syncing[Exit(d)] /\ Mutant # "no-hold" /\ ~(Mutant = "sync-no-hold" /\ Exit(d) \in QuicApp)
       THEN /\ st' = [st EXCEPT ![d] = "held"] /\ heldEver' = TRUE
            /\ UNCHANGED <<early, g2r, r2g, appClosed, closedEarly>>
       ELSE /\ Pass(d) /\ UNCHANGED heldEver /\ CloseAtEnd(d)
            /\ IF Mutant = "ack-on-receipt" \/ Exit(d) \in QuicApp THEN UNCHANGED <<g2r, r2g>> ELSE SendFrom(Exit(d), <<"eack", d>>)
    /\ UNCHANGED <<rcvd, acked, told, inRcv, syncing>>
    /\ UNCHANGED dv

\* The held end runs once the joint's sync no longer holds.
Release(d) ==
    /\ st[d] = "held" /\ ~syncing[Exit(d)]
    /\ Pass(d)
    /\ IF Mutant \in {"ack-on-receipt", "held-end-no-ack"} \/ Exit(d) \in QuicApp THEN UNCHANGED <<g2r, r2g>> ELSE SendFrom(Exit(d), <<"eack", d>>)
    /\ CloseAtEnd(d)
    \* onto a conn that acknowledges at once the held end returns here
    /\ inRcv' = IF Exit(d) \in QuicApp THEN inRcv ELSE [inRcv EXCEPT ![Exit(d)] = FALSE]
    /\ UNCHANGED <<rcvd, acked, told, syncing, heldEver>>
    /\ UNCHANGED dv

\* A QuicApp's app reads the end (unless it waits in its CloseWriteSync):
\* its conn sends the ENDACK, and the exit joint's CloseWriteSync onto it
\* returns (a held end in a receipt callback returns with it).
AppRead(d) ==
    /\ st[d] = "passing" /\ ~Blocked(Exit(d))
    /\ st' = [st EXCEPT ![d] = "passed"]
    /\ IF Mutant = "ack-on-receipt" THEN UNCHANGED <<g2r, r2g>> ELSE SendFrom(Exit(d), <<"eack", d>>)
    /\ inRcv' = [inRcv EXCEPT ![Exit(d)] = FALSE]
    /\ UNCHANGED <<rcvd, acked, told, syncing, early, heldEver, appClosed, closedEarly>>
    /\ UNCHANGED dv

\* The entry joint's sync returned: it passes d's ENDACK to its app
\* (ackEnd), unless its receipt callback still runs a held end.
Tell(d) ==
    /\ acked[d] /\ ~told[d] /\ ~inRcv[Entry(d)]
    /\ told' = [told EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<st, rcvd, acked, inRcv, syncing, g2r, r2g, early, heldEver, appClosed, closedEarly>>
    /\ UNCHANGED dv

\* Both of joint j's directions ended (its app's end acknowledged, the
\* other end passed to the app): it closes the app's conn and the session
\* (peerlink joint.finish).
JointDone(j) ==
    /\ ~appClosed[j] /\ told[AppDir(j)] /\ st[Other(AppDir(j))] = "passed"
    /\ appClosed' = [appClosed EXCEPT ![j] = TRUE]
    /\ UNCHANGED <<st, rcvd, acked, told, inRcv, syncing, g2r, r2g, early, heldEver, closedEarly>>
    /\ UNCHANGED dv

\* DrainR: R's side drains its app's connection, at any time.
Drain == DrainR /\ ~dr /\ dr' = TRUE
         /\ UNCHANGED <<st, rcvd, acked, told, inRcv, syncing, g2r, r2g, early, heldEver, appClosed, closedEarly, left, ackLost>>

\* The draining connection closes (Mux.leave): the session ended at R's
\* Mux (V's FIN read; up passed, V's ENDACK of it read: no wait left) and
\* no ENDACK owed to V: R told V's end (Session.owe, AckEnd). A Tell
\* after this never reaches V.
Leave ==
    /\ dr /\ ~left /\ st["down"] \notin {"open", "fheld"} /\ st["up"] = "passed"
    /\ (told["down"] \/ Mutant = "leave-ignores-held-ack")
    /\ left' = TRUE /\ ackLost' = ~told["down"]
    /\ UNCHANGED <<st, rcvd, acked, told, inRcv, syncing, g2r, r2g, early, heldEver, appClosed, closedEarly, dr>>

Next ==
    \/ \E d \in Dirs : AppFin(d) \/ HoldFin(d) \/ ExitEnd(d) \/ Release(d) \/ AppRead(d) \/ Tell(d)
    \/ \E j \in Joints : Recv(j) \/ JointDone(j)
    \/ Drain \/ Leave

\* The joints and the Muxes take their steps; the apps' FINs are theirs.
Fairness ==
    /\ \A d \in Dirs : WF_vars(ExitEnd(d)) /\ WF_vars(Release(d)) /\ WF_vars(AppRead(d)) /\ WF_vars(Tell(d))
    /\ \A j \in Joints : WF_vars(Recv(j)) /\ WF_vars(JointDone(j))
    /\ WF_vars(Leave)

Spec == Init /\ [][Next]_vars /\ Fairness

TypeOK ==
    /\ st \in [Dirs -> {"open", "fheld", "sent", "at", "held", "passing", "passed"}]
    /\ rcvd \in [Dirs -> BOOLEAN] /\ acked \in [Dirs -> BOOLEAN]
    /\ told \in [Dirs -> BOOLEAN] /\ inRcv \in [Joints -> BOOLEAN]
    /\ syncing \in [Joints -> BOOLEAN]
    /\ appClosed \in [Joints -> BOOLEAN] /\ closedEarly \in BOOLEAN
    /\ dr \in BOOLEAN /\ left \in BOOLEAN /\ ackLost \in BOOLEAN

\* An app's reads end (the peer's FIN) only once its own FIN, sent
\* before, is at the next hop's Mux (Join.tla's hold, relay-core finding 2).
HoldTruth == ~early

\* An end is acknowledged only once the exit app's kernel has it.
AckTruth == \A d \in Dirs : acked[d] => st[d] = "passed"

\* Every end sent is acknowledged: no wait-for cycle between the joints
\* (with nothing failing, no idle bound may be needed).
BothEnd == \A d \in Dirs : (st[d] # "open") ~> acked[d]

\* A joint closes its app's conn whole only once the app's own end was
\* acknowledged: a link app's peer reads an earlier whole close as a reset
\* (nfltr-pipe's relayed listener exited 6).
CloseAfterAck == ~closedEarly

\* A drained connection never loses an ENDACK R owes V: V's CloseWriteSync
\* of a delivered end returns nil, never the connection's end (DrainR).
DrainKeepsAck == ~ackLost

\* A draining connection leaves once its session ended (DrainR).
Leaves == (dr /\ st["down"] \notin {"open", "fheld"} /\ st["up"] = "passed" /\ told["down"]) ~> left

\* A joint whose app's FIN and the other end both went closes its conns.
Closed == \A j \in Joints : (st[AppDir(j)] # "open" /\ st[Other(AppDir(j))] # "open") ~> appClosed[j]

\* Safety proxy of BothEnd (seconds, in make spec): every state either
\* finished (each end sent passed on to its app, each joint closed) or
\* has a step; a wait-for cycle is a state with none (hold-in-receipt).
Finished == /\ \A d \in Dirs : st[d] # "open" => told[d]
            /\ \A j \in Joints : st[AppDir(j)] # "open" /\ st[Other(AppDir(j))] # "open" => appClosed[j]
NoStuck == Finished \/ ENABLED Next

\* Witnesses (make spec-mutants: TLC must violate each): an end held,
\* then both acknowledged; both FINs on the wire at once; both joints closed.
WitnessHeldThenDone == ~(heldEver /\ acked["up"] /\ acked["down"])
WitnessCrossing == ~(st["up"] = "sent" /\ st["down"] = "sent")
WitnessClosed == ~(appClosed["G"] /\ appClosed["R"])
\* the drained connection left after R told V's end (HopHoldDrain.cfg)
WitnessLeft == ~(left /\ told["down"])
\* a SeqApp's read waited for its CloseWriteSync (HopHoldSeq.cfg)
WitnessReadAfterTell == ~(\E d \in Dirs : st[d] = "passed" /\ Exit(d) \in SeqApp /\ told[Other(d)] /\ heldEver)
\* a ConcApp's app read a held end while its own CloseWriteSync waited (HopHoldConc.cfg)
WitnessConcRead == ~(\E d \in Dirs : st[d] = "passed" /\ Exit(d) \in ConcApp /\ st[Other(d)] # "open" /\ ~told[Other(d)] /\ heldEver)
=============================================================================
