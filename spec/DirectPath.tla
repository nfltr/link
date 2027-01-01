----------------------------- MODULE DirectPath -----------------------------
(* A session's byte stream moved between paths: relayed and direct (QUIC   *)
(* hole punching), and back, with no byte lost, duplicated or reordered.   *)
(* This spec came before any code.                                         *)
(*                                                                         *)
(* One direction of one session: the sender S hands bytes 0..Total-1 (the  *)
(* end-to-end TLS stream's, opaque here) to the path layer, the receiver R *)
(* delivers them. The other direction is the same model with the decider's *)
(* side swapped, so the decider is chosen at Init: the client (the side    *)
(* that dials) is the one side that opens path streams; it is S on the     *)
(* client-to-agent direction and R on the other.                           *)
(*                                                                         *)
(* Each attach opens a fresh stream (an epoch) on one path: a new link     *)
(* session through the relay, or a new QUIC stream on the direct           *)
(* connection. A stream is FIFO; its data carries no offsets (the first    *)
(* byte S sends on it is byte n of the RESUME(n) R sent on it). R reads    *)
(* only its newest stream; S frees a byte only when R acknowledged it      *)
(* (ACK(n), RESUME(n)), so S keeps at most W bytes R may lack. A path      *)
(* dies by losing every frame in flight on it. The relay may withhold a    *)
(* candidate (no Offer), or offer one whose holder is not the peer (a      *)
(* forged QAD address or candidate): the binding check (the peer's         *)
(* organisation certificate and the session's exporter token, ProVerif     *)
(* relay spec/proverif/e2ee_tcp.pv queries 21-24) refuses it.              *)
(*                                                                         *)
(* A direction's end (gap G1): after its Total bytes S   *)
(* sends END, which takes position Total of the stream: retained, resent   *)
(* from a RESUME and acknowledged like a byte (R's counts include it once  *)
(* it took it). A session's reset (ABORT), by either end, at any time,    *)
(* counted (link's counted reset, WIRE.md section 5; QUIC's               *)
(* RESET_STREAM_AT): the aborter writes no more, sends every byte its      *)
(* application wrote before the reset (resent from a RESUME as before,     *)
(* across any switch), then ABORT(hi), its count of them; R takes the      *)
(* ABORT only holding exactly that count (ResetCounted), so its reads      *)
(* return every byte, then the reset, never a clean end. The aborter       *)
(* answers every stream the session opens with RESUME, the rest of its     *)
(* bytes and the ABORT (the decider aborting opens one when its stream     *)
(* ended) until the peer took it; an ABORT sent on a stream the peer left, *)
(* or lost with a path, is sent again on the next. An end that lost the    *)
(* session (Lose: its process restarted) answers a new stream with ABORT   *)
(* at once, counting what its peer holds: the rest is lost with it.        *)
(*                                                                         *)
(* The session's close: the end that is not the decider     *)
(* (the agent), once its view of the direction is complete (S: the END     *)
(* acknowledged; R: the END taken and its last ACK sent), ends its stream  *)
(* with FIN after its last frame and leaves. The decider, complete, waits  *)
(* for that FIN, which says the peer has everything; then it sends its own *)
(* FIN and leaves. It ends last because it alone can open a stream: until  *)
(* it took the FIN, a stream that ends makes it open another, which an end *)
(* that left answers with its count and FIN. Each end's other direction is *)
(* taken as complete already (the worst case: an end may leave as soon as  *)
(* this direction allows).                                                 *)
(*                                                                         *)
(* The agent's address changes (a NAT rebinding, a new  *)
(* network): its direct connection, a QUIC server's, does not migrate, so  *)
(* the path to the old address dies (Rebind). The client re-punches once   *)
(* at once (RePunch) with a fresh control exchange, so the candidate names *)
(* the agent's new address; a new connection means a new exporter, so the  *)
(* tokens of the streams on it are made for it (TokenFresh). If the new    *)
(* network lets no punch through (blocked), the session stays relayed.     *)
(*                                                                         *)
(* The client's own address changes (a new LAN address, a  *)
(* new network): every flow of its sockets now leaves from a new address   *)
(* or router mapping, so the relayed path (its link to the relay) and the  *)
(* direct one (the QUIC connection from its shared socket, and a punch in  *)
(* flight) both die at once, frames in flight lost (NetChange), and the    *)
(* client does not know yet: it neither falls back nor redials. Its        *)
(* network monitor (Monitor) re-checks at once (ReCheck): it redials the   *)
(* relay and re-punches once from the new address on a fresh exchange     *)
(* (QAD and candidates gathered again); the relayed path takes the bytes   *)
(* until the direct one is back. Without a monitor only the liveness       *)
(* timers notice (Expire), fair only where Timers: with the monitor the    *)
(* configuration leaves them unfair, so the session must heal without any  *)
(* timer firing (mutant "no-recheck" is caught by AllDelivered).           *)
(*                                                                         *)
(* The agent's proof: the token is made with the key of *)
(* the session's TLS, which the agent has only once its handshake ended:   *)
(* once R holds the client's first Proof bytes (decider S), so R takes an  *)
(* OPEN only then (its caller's gate). The client moves only once S's      *)
(* bytes up to Proof are acknowledged: a move before left those bytes to   *)
(* the new stream, which R takes only after them, and the session stalled  *)
(* (mutant "move-before-proof": a session opened after its pair was direct   *)
(* reset at the agent's TLS bound). A path death or a                      *)
(* reset before R holds the proof is the handshake's failure (a TLS error, *)
(* the agent's bound), not this layer's: not modelled.                     *)
(*                                                                         *)
(* The applications (AppSteps): R's application reads    *)
(* the bytes R took (got), waits in a Read when there is none (rBlocked),  *)
(* and may close its end at any time (RClose: net.Conn's Close). A Close   *)
(* wakes a Read waiting at once (CloseWakes); R still takes and            *)
(* acknowledges the peer's bytes after it (dropped), so the peer's         *)
(* direction ends cleanly. A byte R took stays readable after a reset      *)
(* (TakenRead): S freed it on R's ACK, so S's application holds it         *)
(* delivered. An end's process may vanish (Vanish: killed, its host gone): *)
(* it takes no step from then on, and nothing tells its peer (a QUIC path  *)
(* idles out only after 30 s). An end whose application closed and whose  *)
(* peer vanished ends within its close bound (LingerOut: Config.Linger, no *)
(* frame heard for that long, as TCP's user timeout, RFC 5482), never at   *)
(* the detach bound (CloseBounded). The bound abstracts time: it fires     *)
(* only once the peer vanished (a live peer answers within it: the         *)
(* environment's assumption), so a graceful close still delivers          *)
(* everything (AllDelivered with no vanish). A reset of the session after  *)
(* this direction is Clean (for the other direction) is outside this       *)
(* model; the code resets no session complete at its end (Abort is then   *)
(* the clean end) and keeps a direction it took the END of readable.      *)
(*                                                                         *)
(* The exit (Exit): the end that leaves first is done once its last ACK and *)
(* FIN are written, not once they arrived, and its program then exits: its *)
(* connection closes, what was in flight on it is lost, and nothing        *)
(* answers a later stream. So the program exits only once the decider's    *)
(* own FIN came, which says it took both, or the stream died (the decider  *)
(* then may end in an error, never in a false clean end). Mutant           *)
(* "exit-at-fin": it exits once it left (relay client/agent                *)
(* directServer.stop before: its connections closed 1 s after, and the     *)
(* decider's Close failed though the peer held every byte).                *)
(*                                                                         *)
(* The END read: with the applications modelled, R counts    *)
(* the END in its ACK (and RESUME) only once its application read it      *)
(* (Read's io.EOF, AppEOF) or closed its end having read every byte; a    *)
(* Close that dropped bytes (some unread, or arriving after it) never      *)
(* acknowledges the END: R resets the session once it took the END        *)
(* (RCloseReset), so S's Close reads a reset, never a clean end (pipe      *)
(* TestReceiverStopsAfterArrival, docs/reliability.md defect 5).          *)
EXTENDS Integers, Sequences

CONSTANTS
    Total,    \* bytes S writes, then it ends its direction (END)
    W,        \* the resume window S starts with (bytes it keeps until R acknowledges them), and R's ack gate (W \div 2 held)
    MaxW,     \* the most S's window grows to (W: fixed)
    MaxDie,   \* how often each path may die
    MaxPunch, \* candidates the relay may offer (hole punches)
    MaxMoves, \* voluntary moves (relayed to direct, direct to relayed)
    MaxAbort, \* 0 or 1: whether an end may reset the session
    MaxRebind, \* how often the agent's address may change
    MaxNetChange, \* how often the client's own address may change
    Monitor,  \* the client has a network monitor (ReCheck); FALSE: timers only
    Timers,   \* the liveness timers (Expire) are fair: FALSE asks the monitor alone to heal
    Proof,    \* bytes R must hold before it takes an OPEN (decider S): the handshake; 0: none
    AppSteps, \* TRUE: R's application's reads and close are modelled
    MaxVanish, \* 0 or 1: whether an end's process may vanish
    Mutant    \* "none" or a bug put back (spec-mutants); "ack-on-receipt":
              \* R counts the END once it took it, before its application
              \* read it (pathswitch before); "close-took-end":
              \* a Close counts the END whatever it dropped
              \* (a prototype); "ack-end-unsent": R's ACK counts an END it
              \* took on a stream it left, before S sent it again on this
              \* one (pathswitch at: "ACK(2797), sent 2796");
              \* "reset-drops-prefix": the aborter stops its data at once
              \* and sends ABORT(hi) (pathswitch before: the bytes not yet
              \* sent were lost)

Paths == {"relay", "direct"}
Max(a, b) == IF a > b THEN a ELSE b

VARIABLES
    decider, \* "S" or "R": the side that opens streams (the client)
    st,      \* st[e]: epoch e's stream: path, holder ("peer", "rogue"), dead
    d,       \* d[e]: frames S -> R on stream e: open, data(b), end, abort(n)
    k,       \* k[e]: frames R -> S on stream e: resume(n), ack(n), abort
    sEp,     \* S's stream
    sWait,   \* S opened sEp and waits for R's RESUME on it (decider S)
    hi,      \* bytes the application handed S so far
    nxt,     \* the next position S sends on sEp (Total: the END)
    acked,   \* S freed every position below acked (Total + 1: the END too)
    w,       \* S's window now: it keeps at most w bytes R may lack (W up to MaxW)
    rEp,     \* R's stream: the only one it reads
    rcvd,    \* bytes R delivered (out's length)
    rEnds,   \* how often R took an END (its direction's end)
    rAck,    \* the count R last told S on rEp
    out,     \* the bytes R delivered, in order
    rEndHere, \* R took the END on rEp, or the RESUME that opened rEp counted it
    ab,      \* who reset the session: "none", "S" or "R"
    sGone,   \* S knows the session is reset (it reset it, or took the ABORT)
    rGone,   \* R knows
    lost,    \* the end that lost the session (Lose): "none", "S", "R"
    sAbOn,   \* the stream S last sent its ABORT on (0: none)
    rAbAt,   \* the count of the ABORT R took from S (-1: none)
    relayUp, \* the relayed path (the agent links, both ends) is up
    dir,     \* the direct path: [s |-> "none" | "probing" | "up" | "down", h |-> holder]
    dies,    \* dies[p]: how often p died
    punches, moves, sends,
    endSends, \* ENDs S sent (on any stream)
    abSends,  \* ABORTs sent (on any stream)
    sFin, rFin, \* the stream the end last sent its FIN on (0: none)
    sGot, rGot, \* the stream the end (the decider) took the peer's FIN on (0: none)
    sLeft, rLeft, \* the end left the session after its clean end (Close and Done)
    answers,  \* streams an end that left answered (LeftAnswer)
    addr,     \* the agent's address now (1, 2, ...): a candidate of the peer names it
    rebinds,  \* how often it changed
    repunched, \* the client's re-punches after a change
    blocked,  \* the agent's new network lets no punch through
    tok,      \* the connection (its address) the client's direct tokens are made for
    cnet,     \* how often the client's own address changed (NetChange)
    noticed,  \* the client knows of its last change (ReCheck or Expire); TRUE before any
    netpunched, \* the client's re-punches after its own changes (ReCheck)
    checked,  \* the changes the monitor re-checked (ReCheck), whatever noticed first
    lostDir,  \* the last change killed a direct connection or a punch in flight
    got,      \* the bytes R's application read (a prefix of out)
    rBlocked, \* R's application waits in a Read
    rShut,    \* R's application closed its end: "no", "idle", "woke" (a Read was waiting)
    rEOF,     \* R's application read the END (Read's io.EOF)
    vanished, \* the end whose process vanished: "none", "S", "R"
    exited    \* the end that left first exited (Exit): "no", "told" (its stream lived), "cut" (it had died)

runVars == <<decider, st, d, k, sEp, sWait, hi, nxt, acked, w, rEp, rcvd, rEnds, rAck, out, rEndHere,
          ab, sGone, rGone, lost, sAbOn, rAbAt, relayUp, dir, dies, punches, moves, sends, endSends, abSends,
          sFin, rFin, sGot, rGot, sLeft, rLeft, answers, addr, rebinds, repunched, blocked, tok,
          cnet, noticed, netpunched, checked, lostDir,
          got, rBlocked, rShut, rEOF, vanished>>
vars == <<runVars, exited>> \* Exit alone changes exited (Next)
sVars == <<sEp, sWait, hi, nxt, acked, w>>
rVars == <<rEp, rcvd, rEnds, rAck, out, rEndHere>>
endVars == <<ab, sGone, rGone, lost, sAbOn, rAbAt, endSends, abSends>>
netVars == <<cnet, noticed, netpunched, checked, lostDir>>
rbVars == <<addr, rebinds, repunched, blocked, tok, netVars>>
pathVars == <<relayUp, dir, dies, punches, addr, rebinds, repunched, blocked, tok, netVars>>
leaveVars == <<sFin, rFin, sGot, rGot, sLeft, rLeft, answers>>
appVars == <<got, rBlocked, rShut, rEOF, vanished>>
closeVars == <<leaveVars, appVars>>

Init ==
    /\ decider \in {"S", "R"}
    \* a session starts relayed: epoch 1, on the relay, attached at both ends
    /\ st = <<[path |-> "relay", h |-> "peer", dead |-> FALSE, c |-> 0, a |-> 0]>>
    /\ d = <<<<>>>> /\ k = <<<<>>>>
    /\ sEp = 1 /\ sWait = FALSE /\ hi = 0 /\ nxt = 0 /\ acked = 0 /\ w = W
    /\ rEp = 1 /\ rcvd = 0 /\ rEnds = 0 /\ rAck = 0 /\ out = <<>> /\ rEndHere = FALSE
    /\ ab = "none" /\ sGone = FALSE /\ rGone = FALSE /\ lost = "none" /\ sAbOn = 0 /\ rAbAt = -1
    /\ relayUp = TRUE /\ dir = [s |-> "none", h |-> "peer", a |-> 0]
    /\ dies = [p \in Paths |-> 0] /\ punches = 0 /\ moves = 0 /\ sends = 0
    /\ endSends = 0 /\ abSends = 0
    /\ sFin = 0 /\ rFin = 0 /\ sGot = 0 /\ rGot = 0 /\ sLeft = FALSE /\ rLeft = FALSE /\ answers = 0
    /\ addr = 1 /\ rebinds = 0 /\ repunched = 0 /\ tok = 0
    /\ blocked \in IF MaxRebind > 0 \/ MaxNetChange > 0 THEN BOOLEAN ELSE {FALSE}
    /\ cnet = 0 /\ noticed = TRUE /\ netpunched = 0 /\ checked = 0 /\ lostDir = FALSE
    /\ got = 0 /\ rBlocked = FALSE /\ rShut = "no" /\ rEOF = FALSE /\ vanished = "none"
    /\ exited = "no"

\* R's caller holds the session's proof (the other direction, decider R, is
\* complete already)
Proved == decider = "R" \/ rcvd >= Proof
Usable(p) == IF p = "relay" THEN relayUp ELSE dir.s = "up"
Cur == IF decider = "S" THEN sEp ELSE rEp     \* the decider's stream
\* the positions S may send: its bytes, and the END once it wrote them all
Sendable == IF hi = Total THEN Total + 1 ELSE hi
\* R's count: the bytes it delivered, and the END once it took it. Mutant
\* A RESUME carries R's count: an END taken but not yet read is not in it,
\* so S sends the END again, and R drops the one it holds (RecvOn; the mutant "resume-drops-fin" is the design
\* for such an END, and harmless).
\* With the applications modelled the END counts once R's application read
\* it, or closed its end having read every byte.
EndRead == ~AppSteps \/ Mutant = "ack-on-receipt" \/ rEOF \/ (rShut # "no" /\ (got = rcvd \/ Mutant = "close-took-end"))
RPos == rcvd + (IF rEnds > 0 /\ EndRead THEN 1 ELSE 0)
\* An ACK's count: RPos, the END only once R took it on rEp or the RESUME
\* that opened rEp counted it. A RESUME without the END makes S send it
\* again from there (nxt = Total), so until R took that one an ACK of it
\* exceeds what S sent (AckSent).
AckPos == rcvd + (IF rEnds > 0 /\ EndRead /\ (rEndHere \/ Mutant = "ack-end-unsent") THEN 1 ELSE 0)
RResume == RPos
\* the direction ended cleanly: every byte and the END delivered, all freed
Clean == rcvd = Total /\ rEnds > 0 /\ acked = Total + 1
\* the aborter keeps answering with ABORT; an end that took the peer's is done.
\* Mutant "abort-not-resent": the ABORT goes once, on the aborter's stream.
Lingers(x) == ab = x /\ Mutant # "abort-not-resent" /\ vanished # x
SUp == vanished # "S"
RUp == vanished # "R"
SLive == ~sGone /\ ~sLeft /\ SUp
RLive == ~rGone /\ ~rLeft /\ RUp
DeciderActs == IF decider = "S" THEN SLive \/ Lingers("S") ELSE RLive \/ Lingers("R")
\* S reset the session: it sends the bytes its application wrote, then its
\* ABORT (SSendAbort). Mutant "reset-drops-prefix": it sends none of them.
SDrain == ab = "S" /\ lost # "S" /\ SUp /\ ~sLeft /\ Mutant # "reset-drops-prefix"
\* the positions S may send: once reset, only the bytes written before it
SSendable == IF sGone THEN hi ELSE Sendable
Abort == [t |-> "abort"]          \* R's (R -> S carries no count here)
SAbort == [t |-> "abort", n |-> hi] \* S's: its count
\* an end that reset the session answers a new stream with its count, its
\* data and then the ABORT (R: the RESUME and ABORT; its own data is the
\* other direction's); one that lost the session with the ABORT alone
RAnswer == IF lost = "R" THEN <<Abort>> ELSE <<[t |-> "resume", n |-> RResume], Abort>>

\* --- the paths -----------------------------------------------------------
\* The relay offers a candidate (an address from QAD or the peer, carried in
\* the session's end-to-end control messages: the relay can only withhold,
\* or point at another holder through the address).
Offer(h) ==
    /\ dir.s \in {"none", "down"} /\ punches < MaxPunch
    /\ dir' = [s |-> "probing", h |-> h, a |-> IF h = "peer" THEN addr ELSE 0] /\ punches' = punches + 1
    /\ UNCHANGED <<decider, st, d, k, moves, sends, relayUp, dies>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED rbVars
\* An address changed (the agent's or the client's): the new network decides.
Changed == rebinds > 0 \/ cnet > 0
\* The direct QUIC handshake: the peer's organisation certificate (chain,
\* name, CRL) and the session's exporter token, both ways. Mutant "no-bind":
\* whoever answers at the address is taken. A new connection's exporter keys
\* the tokens of the streams on it. Mutant "stale-token": the client keeps
\* its first connection's key after a re-punch. No punch passes the new
\* network when blocked.
Verify ==
    /\ dir.s = "probing" /\ (dir.h = "peer" \/ Mutant = "no-bind")
    /\ ~(blocked /\ Changed)
    /\ dir' = [dir EXCEPT !.s = "up"]
    /\ tok' = IF Mutant = "stale-token" /\ tok # 0 THEN tok ELSE dir.a
    /\ UNCHANGED <<decider, st, d, k, moves, sends, relayUp, dies, punches>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED <<addr, rebinds, repunched, blocked, netVars>>
\* A punch that fails: no answer, or a holder that is not the peer. After a
\* change of the agent's address the new path works unless blocked: a
\* punch of the agent's address now passes (the liveness DirectAgain asks
\* only this).
Refuse ==
    /\ dir.s = "probing"
    /\ ~(Changed /\ ~blocked /\ dir.h = "peer" /\ dir.a = addr)
    /\ dir' = [dir EXCEPT !.s = "down"]
    /\ UNCHANGED <<decider, st, d, k, moves, sends, relayUp, dies, punches>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED rbVars
\* A path dies: every frame in flight on it is lost, its streams end.
Kill(p) ==
    /\ st' = [e \in DOMAIN st |-> IF st[e].path = p THEN [st[e] EXCEPT !.dead = TRUE] ELSE st[e]]
    /\ d' = [e \in DOMAIN d |-> IF st[e].path = p THEN <<>> ELSE d[e]]
    /\ k' = [e \in DOMAIN k |-> IF st[e].path = p THEN <<>> ELSE k[e]]
Die(p) ==
    /\ Usable(p) /\ dies[p] < MaxDie /\ Proved
    /\ Kill(p) /\ dies' = [dies EXCEPT ![p] = @ + 1]
    /\ IF p = "relay" THEN relayUp' = FALSE /\ UNCHANGED dir
       ELSE dir' = [dir EXCEPT !.s = "down"] /\ UNCHANGED relayUp
    /\ UNCHANGED <<decider, punches, moves, sends>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED rbVars
\* The agents redial the relay (a new agent link): new relayed streams work,
\* the old ones stay dead.
Revive ==
    /\ ~relayUp /\ noticed /\ relayUp' = TRUE
    /\ UNCHANGED <<decider, st, d, k, dir, dies, punches, moves, sends>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED rbVars
\* The agent's address changes: the direct connection to the old one (and a
\* punch toward it) dies, every frame on it lost; the relayed path stays
\* (the agent link migrates or redials: Die("relay") is the network's).
Rebind ==
    /\ rebinds < MaxRebind
    /\ addr' = addr + 1 /\ rebinds' = rebinds + 1
    /\ IF dir.s \in {"up", "probing"} /\ dir.a = addr
       THEN Kill("direct") /\ dir' = [dir EXCEPT !.s = "down"]
       ELSE UNCHANGED <<st, d, k, dir>>
    /\ UNCHANGED <<decider, relayUp, dies, punches, repunched, blocked, tok, moves, sends, netVars>>
    /\ UNCHANGED <<sVars, rVars, endVars>> /\ UNCHANGED closeVars
\* The client re-punches once after a change, at once, on a fresh control
\* exchange: the candidate is the agent's address now (QAD on its side).
\* Mutant "repunch-cached": it punches the candidates of its last exchange.
\* Mutant "no-repunch": it does not (the next punch waits for the policy).
RePunch ==
    /\ repunched < rebinds /\ dir.s \in {"none", "down"} /\ Mutant # "no-repunch"
    /\ LET a == IF Mutant = "repunch-cached" THEN dir.a ELSE addr IN
       dir' = [s |-> "probing", h |-> IF a = addr THEN "peer" ELSE "gone", a |-> a]
    /\ repunched' = repunched + 1
    /\ UNCHANGED <<decider, st, d, k, relayUp, dies, punches, addr, rebinds, blocked, tok, moves, sends, netVars>>
    /\ UNCHANGED <<sVars, rVars, endVars>> /\ UNCHANGED closeVars

\* The client's own address changes (after its proof, as a path's death):
\* both paths die at once, every frame on them lost, and a punch in flight
\* with them; the client does not know yet.
NetChange ==
    /\ cnet < MaxNetChange /\ noticed /\ Proved
    /\ cnet' = cnet + 1 /\ noticed' = FALSE
    /\ lostDir' = (dir.s \in {"up", "probing"})
    /\ st' = [e \in DOMAIN st |-> [st[e] EXCEPT !.dead = TRUE]]
    /\ d' = [e \in DOMAIN d |-> <<>>] /\ k' = [e \in DOMAIN k |-> <<>>]
    /\ relayUp' = FALSE
    /\ dir' = IF dir.s \in {"up", "probing"} THEN [dir EXCEPT !.s = "down"] ELSE dir
    /\ UNCHANGED <<decider, dies, punches, moves, sends, netpunched, checked>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED <<addr, rebinds, repunched, blocked, tok>>
\* The monitor's re-check, at once: the client redials the relay (its dead
\* link closed) and, when the change killed its direct connection, punches
\* once more from the new address on a fresh exchange (the agent's address
\* now, the client's QAD and candidates gathered again). Mutant
\* "no-recheck": no monitor reaction (only the timers would notice).
\* Mutant "recheck-relay-only": it redials the relay but punches no more.
ReCheck ==
    /\ Monitor /\ checked < cnet /\ Mutant # "no-recheck"
    /\ checked' = cnet /\ noticed' = TRUE /\ relayUp' = TRUE
    /\ IF lostDir /\ netpunched < cnet /\ dir.s \in {"none", "down"} /\ Mutant # "recheck-relay-only"
       THEN dir' = [s |-> "probing", h |-> "peer", a |-> addr] /\ netpunched' = netpunched + 1
       ELSE UNCHANGED <<dir, netpunched>>
    /\ UNCHANGED <<decider, st, d, k, dies, punches, moves, sends, cnet, lostDir>> /\ UNCHANGED <<sVars, rVars, endVars>>
    /\ UNCHANGED closeVars /\ UNCHANGED <<addr, rebinds, repunched, blocked, tok>>
\* Mutant "recheck-storm": the client punches again on every re-check
\* while no direct path is up, however few changes there were.
ReCheckStorm ==
    /\ Mutant = "recheck-storm" /\ noticed /\ cnet > 0 /\ dir.s \in {"none", "down"}
    /\ dir' = [s |-> "probing", h |-> "peer", a |-> addr] /\ netpunched' = netpunched + 1
    /\ UNCHANGED <<decider, st, d, k, relayUp, dies, punches, moves, sends, cnet, noticed, checked, lostDir>>
    /\ UNCHANGED <<sVars, rVars, endVars>> /\ UNCHANGED closeVars /\ UNCHANGED <<addr, rebinds, repunched, blocked, tok>>
\* Without a monitor (or before it acts) the liveness timers notice: the
\* client then falls back and redials as after any death (Fallback,
\* Revive); its next punch follows the policy (Offer).
Expire ==
    /\ ~noticed /\ noticed' = TRUE
    /\ UNCHANGED <<decider, st, d, k, relayUp, dir, dies, punches, moves, sends, cnet, netpunched, checked, lostDir>>
    /\ UNCHANGED <<sVars, rVars, endVars>> /\ UNCHANGED closeVars /\ UNCHANGED <<addr, rebinds, repunched, blocked, tok>>

\* --- the decider opens a stream ----------------------------------------
\* On p: R opens it with RESUME(its count) and reads only it from now on;
\* S opens it with OPEN and sends nothing on it until R's RESUME, an
\* aborting S too (it sends the rest of its bytes and the ABORT after it).
\* R aborting answers with RESUME then ABORT (RAnswer).
Open(p) ==
    LET e == Len(st) + 1 IN
    /\ st' = Append(st, [path |-> p, h |-> IF p = "direct" THEN dir.h ELSE "peer", dead |-> FALSE,
                         c |-> IF p = "direct" THEN tok ELSE 0, a |-> IF p = "direct" THEN dir.a ELSE 0])
    /\ IF decider = "R"
       THEN /\ d' = Append(d, <<>>)
            /\ k' = Append(k, IF rGone THEN RAnswer ELSE <<[t |-> "resume", n |-> RResume]>>)
            /\ abSends' = abSends + (IF rGone THEN 1 ELSE 0)
            /\ rEp' = e /\ rAck' = RResume /\ rEndHere' = (RResume > rcvd)
            /\ UNCHANGED <<sEp, sWait>>
       ELSE /\ d' = Append(d, <<[t |-> "open"]>>)
            /\ k' = Append(k, <<>>)
            /\ UNCHANGED abSends
            /\ sEp' = e /\ sWait' = TRUE
            /\ UNCHANGED <<rEp, rAck, rEndHere>>
\* Fallback: the decider's stream ended (its path died); it opens one on a
\* path that works. Mutant "keep-dead-path": a dead direct path is kept.
Fallback(p) ==
    /\ st[Cur].dead /\ Usable(p) /\ DeciderActs /\ noticed
    /\ (Mutant = "keep-dead-path" => st[Cur].path # "direct")
    /\ Open(p)
    /\ UNCHANGED <<decider, hi, nxt, acked, w, rcvd, rEnds, out, ab, sGone, rGone, lost, sAbOn, rAbAt, endSends>>
    /\ UNCHANGED <<pathVars, moves, sends>>
    /\ UNCHANGED closeVars
\* A move on a live stream: to the direct path once it is verified, or back
\* (the decider's policy; bounded here; none once the session is reset),
\* once R acknowledged the proof (decider S). Mutant "move-before-proof":
\* right after the client's handshake. The peer may have left cleanly (its
\* Close returned): the decider cannot know until it takes the peer's FIN,
\* and the peer answers the new stream (RLeftAnswer, SLeftAnswer; the share
\* path's move during its close, pathswitch TestSimPaths seed 20633011).
Move(p) ==
    /\ ~st[Cur].dead /\ st[Cur].path # p /\ Usable(p) /\ moves < MaxMoves
    /\ ((decider = "S" /\ Mutant # "move-before-proof") => acked >= Proof)
    /\ IF decider = "S" THEN SLive /\ ~rGone /\ RUp ELSE RLive /\ ~sGone /\ SUp
    /\ Open(p) /\ moves' = moves + 1
    /\ UNCHANGED <<decider, hi, nxt, acked, w, rcvd, rEnds, out, ab, sGone, rGone, lost, sAbOn, rAbAt, endSends>>
    /\ UNCHANGED <<pathVars, sends>>
    /\ UNCHANGED closeVars

\* --- either end resets the session --------------------------------------
\* R's ABORT goes on its stream if it is alive (the peer may have left it,
\* or its path may die: Lingers sends it again). S's goes after the bytes
\* written before it (SSendAbort); mutant "reset-drops-prefix" sends it at
\* once.
AbortBy(x) ==
    /\ MaxAbort > 0 /\ ab = "none" /\ ~Clean /\ ~sLeft /\ ~rLeft /\ Proved /\ vanished # x
    /\ ab' = x
    /\ IF x = "S"
       THEN /\ sGone' = TRUE /\ UNCHANGED <<rGone, k>>
            /\ IF Mutant = "reset-drops-prefix" /\ ~st[sEp].dead
               THEN d' = [d EXCEPT ![sEp] = Append(@, SAbort)] /\ sAbOn' = sEp /\ abSends' = abSends + 1
               ELSE UNCHANGED <<d, sAbOn, abSends>>
       ELSE /\ rGone' = TRUE /\ UNCHANGED <<sGone, d, sAbOn>> /\ abSends' = abSends + 1
            /\ k' = IF st[rEp].dead THEN k ELSE [k EXCEPT ![rEp] = Append(@, Abort)]
    /\ UNCHANGED <<decider, st, lost, rAbAt, endSends, moves, sends>> /\ UNCHANGED <<sVars, rVars, pathVars>>
    /\ UNCHANGED closeVars
\* The end that is not the decider (the server) loses the session: its
\* process restarted, its acceptor refuses the session's streams from now
\* on (pathswitch Refuse). The streams it had end with its process, every
\* frame on them lost (the paths stay usable: new streams reach the new
\* process).
Lose(x) ==
    /\ MaxAbort > 0 /\ ab = "none" /\ ~Clean /\ ~sLeft /\ ~rLeft /\ Proved /\ vanished = "none" /\ decider # x
    /\ ab' = x /\ lost' = x
    /\ IF x = "S" THEN sGone' = TRUE /\ UNCHANGED rGone ELSE rGone' = TRUE /\ UNCHANGED sGone
    /\ st' = [e \in DOMAIN st |-> [st[e] EXCEPT !.dead = TRUE]]
    /\ d' = [e \in DOMAIN d |-> <<>>] /\ k' = [e \in DOMAIN k |-> <<>>]
    /\ UNCHANGED <<decider, sAbOn, rAbAt, endSends, abSends, moves, sends>> /\ UNCHANGED <<sVars, rVars, pathVars>>
    /\ UNCHANGED closeVars

\* --- S --------------------------------------------------------------------
\* The application hands S a byte; S blocks while it keeps w bytes.
Write ==
    /\ SLive /\ hi < Total /\ hi - acked < w /\ hi' = hi + 1
    /\ UNCHANGED <<decider, st, d, k, sEp, sWait, nxt, acked, w, moves, sends>> /\ UNCHANGED <<rVars, endVars, pathVars>>
    /\ UNCHANGED closeVars
\* S sends position nxt on its stream: byte nxt, or the END after the last.
\* Mutant "free-on-send": S frees it at once (it trusts the path's transport
\* ack, not R's). Mutant "send-before-resume": S sends on a stream it opened
\* before R's RESUME. Once S reset the session it sends only the bytes
\* written before (SDrain, SSendable).
Send ==
    /\ SLive \/ SDrain
    /\ nxt < SSendable /\ ~st[sEp].dead /\ (~sWait \/ Mutant = "send-before-resume")
    /\ d' = [d EXCEPT ![sEp] = Append(@, IF nxt = Total THEN [t |-> "end"] ELSE [t |-> "data", b |-> nxt])]
    /\ nxt' = nxt + 1 /\ sends' = sends + 1
    /\ endSends' = endSends + (IF nxt = Total THEN 1 ELSE 0)
    /\ acked' = IF Mutant = "free-on-send" THEN nxt + 1 ELSE acked
    /\ UNCHANGED <<decider, st, k, sEp, sWait, hi, w, ab, sGone, rGone, lost, sAbOn, rAbAt, abSends, moves>> /\ UNCHANGED <<rVars, pathVars>>
    /\ UNCHANGED closeVars
\* Mutant "end-early": S ends its direction once the application closed,
\* before every byte was sent (the END overtakes data).
SendEndEarly ==
    /\ Mutant = "end-early" /\ SLive /\ hi = Total /\ nxt < Total /\ ~st[sEp].dead /\ ~sWait
    /\ d' = [d EXCEPT ![sEp] = Append(@, [t |-> "end"])]
    /\ nxt' = Total + 1 /\ sends' = sends + 1 /\ endSends' = endSends + 1
    /\ UNCHANGED <<decider, st, k, sEp, sWait, hi, acked, w, ab, sGone, rGone, lost, sAbOn, rAbAt, abSends, moves>> /\ UNCHANGED <<rVars, pathVars>>
    /\ UNCHANGED closeVars
\* Mutant "write-stale": S still sends on a stream it left.
SendStale ==
    /\ Mutant = "write-stale"
    /\ \E e \in 1..(sEp - 1) :
        /\ nxt < hi /\ ~st[e].dead
        /\ d' = [d EXCEPT ![e] = Append(@, [t |-> "data", b |-> nxt])]
        /\ nxt' = nxt + 1 /\ sends' = sends + 1
    /\ UNCHANGED <<decider, st, k, sEp, sWait, hi, acked, w, moves>> /\ UNCHANGED <<rVars, endVars, pathVars>>
    /\ UNCHANGED closeVars
\* S takes R's RESUME(n): on the stream it waits on (decider S), or on a
\* newer one R opened (decider R). It sends from n and frees what is below.
\* Mutant "resume-from-acked": S resends from what it freed, not from n.
\* An aborting S takes it too: the rest of its bytes go from n.
Resume ==
    \E e \in DOMAIN k :
        /\ SLive \/ SDrain
        /\ (IF decider = "S" THEN e = sEp /\ sWait ELSE e > sEp)
        /\ k[e] # <<>> /\ Head(k[e]).t = "resume"
        /\ LET n == Head(k[e]).n IN
           /\ nxt' = IF Mutant = "resume-from-acked" THEN acked ELSE n
           /\ acked' = Max(acked, n)
        /\ k' = [k EXCEPT ![e] = Tail(@)] /\ sEp' = e /\ sWait' = FALSE
        /\ w' = IF Mutant = "resume-resets" THEN W ELSE w
        /\ UNCHANGED <<decider, st, d, hi, moves, sends>> /\ UNCHANGED <<rVars, endVars, pathVars>>
        /\ UNCHANGED closeVars
\* The window: S's application waits on it (S keeps w
\* bytes R may lack, more to write). An ACK that frees bytes while S was
\* window-limited doubles w, up to MaxW, when it came fast (a window's
\* bytes acknowledged within a few round trips: the environment's choice
\* here, the code's clock there); R acknowledges only while its reader
\* keeps up (AckGate), so a slow reader's session keeps its window.
\* w never falls: it never goes below what S keeps. Mutants:
\* "grow-past-cap" (no MaxW), "shrink" (a slow ACK halves w),
\* "resume-resets" (a RESUME restarts w at W: below what S keeps).
Limited == hi < Total /\ hi - acked >= w
NewW(fast, n) ==
    CASE n <= acked -> w
      [] fast /\ Limited -> IF Mutant = "grow-past-cap" \/ 2 * w <= MaxW THEN 2 * w ELSE MaxW
      [] ~fast /\ Mutant = "shrink" /\ w > W -> w \div 2
      [] OTHER -> w
\* S takes an ACK on its stream: R holds every position below n.
TakeAck ==
    /\ SLive /\ k[sEp] # <<>> /\ Head(k[sEp]).t = "ack" /\ ~sWait
    /\ acked' = Max(acked, Head(k[sEp]).n) /\ k' = [k EXCEPT ![sEp] = Tail(@)]
    /\ \E fast \in BOOLEAN : w' = NewW(fast, Head(k[sEp]).n)
    /\ UNCHANGED <<decider, st, d, sEp, sWait, hi, nxt, moves, sends>> /\ UNCHANGED <<rVars, endVars, pathVars>>
    /\ UNCHANGED closeVars
\* S takes R's ABORT: on its stream, or (decider R) on a newer one R opened.
STakeAbort ==
    \E e \in DOMAIN k :
        /\ SLive
        /\ (IF decider = "S" THEN e = sEp ELSE e >= sEp)
        /\ k[e] # <<>> /\ Head(k[e]).t = "abort"
        /\ sGone' = TRUE /\ sEp' = e /\ k' = [k EXCEPT ![e] = Tail(@)]
        /\ UNCHANGED <<decider, st, d, sWait, hi, nxt, acked, w, ab, rGone, lost, sAbOn, rAbAt, endSends, abSends, moves, sends>>
        /\ UNCHANGED <<rVars, pathVars>>
        /\ UNCHANGED closeVars
\* S reset the session and sent every byte written before it on its
\* stream: its ABORT, counting them, once per stream (Lingers: again on a
\* newer one). Mutant "abort-not-resent": once only.
SSendAbort ==
    /\ SDrain /\ ~sWait /\ ~st[sEp].dead /\ nxt >= hi /\ sAbOn # sEp
    /\ (Mutant = "abort-not-resent" => sAbOn = 0)
    /\ d' = [d EXCEPT ![sEp] = Append(@, SAbort)] /\ sAbOn' = sEp /\ abSends' = abSends + 1
    /\ UNCHANGED <<decider, st, k, sVars, rVars, ab, sGone, rGone, lost, rAbAt, endSends, moves, sends>>
    /\ UNCHANGED pathVars /\ UNCHANGED closeVars
\* S lost the session and R (the decider) opened a newer stream: S's
\* acceptor refuses it, ABORT counting what R holds (its RESUME's count,
\* pathswitch Refuse: the OPEN's).
SRefuse ==
    \E e \in DOMAIN k :
        /\ lost = "S" /\ SUp /\ decider = "R" /\ e > sEp
        /\ k[e] # <<>> /\ Head(k[e]).t = "resume"
        /\ k' = [k EXCEPT ![e] = Tail(@)] /\ sEp' = e
        /\ d' = IF st[e].dead THEN d ELSE [d EXCEPT ![e] = Append(@, [t |-> "abort", n |-> Head(k[e]).n])]
        /\ abSends' = abSends + 1
        /\ UNCHANGED <<decider, st, sWait, hi, nxt, acked, w, ab, sGone, rGone, lost, sAbOn, rAbAt, endSends, moves, sends>>
        /\ UNCHANGED <<rVars, pathVars>>
        /\ UNCHANGED closeVars

\* --- R --------------------------------------------------------------------
\* R takes the OPEN of a newer stream (decider S): it reads only that one
\* from now on and tells S where to start, then (it reset the session)
\* the ABORT; one that lost the session answers with the ABORT alone.
TakeOpen ==
    \E e \in DOMAIN d :
        /\ RLive \/ Lingers("R")
        /\ Proved
        /\ e > rEp /\ d[e] # <<>> /\ Head(d[e]).t = "open"
        /\ d' = [d EXCEPT ![e] = Tail(@)]
        /\ k' = [k EXCEPT ![e] = @ \o (IF rGone THEN RAnswer ELSE <<[t |-> "resume", n |-> RResume]>>)]
        /\ abSends' = abSends + (IF rGone THEN 1 ELSE 0)
        /\ rEp' = e /\ rAck' = RResume /\ rEndHere' = (RResume > rcvd)
        /\ UNCHANGED <<decider, st, rcvd, rEnds, out, ab, sGone, rGone, lost, sAbOn, rAbAt, endSends, moves, sends>>
        /\ UNCHANGED <<sVars, pathVars>>
        /\ UNCHANGED closeVars
\* R takes the next frame of its stream: the stream has no offsets, so a
\* byte is byte rcvd, an END the end of the direction, an ABORT(n) the
\* reset (R checks n: ResetCounted).
\* Mutant "read-stale": R reads a stream it left too.
RecvOn(e) ==
    /\ RLive /\ d[e] # <<>> /\ Head(d[e]).t \in {"data", "end", "abort"}
    /\ LET f == Head(d[e]) IN
       /\ out' = IF f.t = "data" THEN Append(out, f.b) ELSE out
       /\ rcvd' = rcvd + (IF f.t = "data" THEN 1 ELSE 0)
       /\ rEnds' = rEnds + (IF f.t = "end" /\ rEnds = 0 THEN 1 ELSE 0) \* a resent END R holds: dropped
       /\ rGone' = (f.t = "abort")
       /\ rEndHere' = (rEndHere \/ (f.t = "end" /\ e = rEp))
       /\ rAbAt' = IF f.t = "abort" THEN f.n ELSE rAbAt
    /\ d' = [d EXCEPT ![e] = Tail(@)]
    /\ UNCHANGED <<decider, st, k, rEp, rAck, ab, sGone, lost, sAbOn, endSends, abSends, moves, sends>>
    /\ UNCHANGED <<sVars, pathVars>>
    /\ UNCHANGED closeVars
Recv == RecvOn(rEp)
RecvStale == Mutant = "read-stale" /\ \E e \in 1..(rEp - 1) : RecvOn(e)
\* R acknowledges what it took, on its stream, while its application holds
\* at most W \div 2 bytes unread (AckGate,: pathswitch
\* ackDue, its own Config.Window, not the sender's grown one): a slow
\* reader's ACKs wait, so its sender neither frees nor grows. A Close drops
\* what the application did not read (Held 0). Mutants: "gate-at-cap" (the
\* gate at MaxW \div 2: a slow reader holds more), "close-keeps-held" (a
\* closed end still counts what it dropped: no ACK ever again). Once R
\* took the END it acknowledges at once (S has nothing more to send).
Held == IF rShut # "no" /\ Mutant # "close-keeps-held" THEN 0 ELSE rcvd - got
Gate == IF Mutant = "gate-at-cap" THEN MaxW \div 2 ELSE W \div 2
AckGate == ~AppSteps \/ rEnds > 0 \/ Held <= Gate
Ack ==
    /\ RLive /\ AckPos > rAck /\ ~st[rEp].dead /\ AckGate
    /\ k' = [k EXCEPT ![rEp] = Append(@, [t |-> "ack", n |-> AckPos])] /\ rAck' = AckPos
    /\ UNCHANGED <<decider, st, d, rEp, rcvd, rEnds, out, rEndHere, moves, sends>> /\ UNCHANGED <<sVars, endVars, pathVars>>
    /\ UNCHANGED closeVars

\* --- the close ------------------------------------------
Fin == [t |-> "fin"]
\* the end's view of the direction is complete
SDone == acked = Total + 1
RDone == rEnds > 0 /\ EndRead /\ rAck = RPos
\* An end complete in its view ends its stream with FIN after its last
\* frame and leaves; the decider only once it took the peer's FIN on that
\* stream. Mutant "leave-at-complete": the decider does not wait for it
\* (its last ACK may then be lost with a path, and nobody opens another).
Waits(x) == decider = x /\ Mutant # "leave-at-complete"
SFin ==
    /\ SLive /\ SDone /\ sFin # sEp /\ ~st[sEp].dead /\ (Waits("S") => sGot = sEp)
    /\ d' = [d EXCEPT ![sEp] = Append(@, Fin)] /\ sFin' = sEp /\ sLeft' = TRUE
    /\ UNCHANGED <<decider, st, k, rFin, sGot, rGot, rLeft, moves, sends, answers>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>> /\ UNCHANGED appVars
RFin ==
    /\ RLive /\ RDone /\ rFin # rEp /\ ~st[rEp].dead /\ (Waits("R") => rGot = rEp)
    /\ k' = [k EXCEPT ![rEp] = Append(@, Fin)] /\ rFin' = rEp /\ rLeft' = TRUE
    /\ UNCHANGED <<decider, st, d, sFin, sGot, rGot, sLeft, moves, sends, answers>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>> /\ UNCHANGED appVars
\* The decider, complete, takes the peer's FIN on its stream.
STakeFin ==
    /\ SLive /\ decider = "S" /\ SDone /\ k[sEp] # <<>> /\ Head(k[sEp]).t = "fin"
    /\ k' = [k EXCEPT ![sEp] = Tail(@)] /\ sGot' = sEp
    /\ UNCHANGED <<decider, st, d, sFin, rFin, rGot, sLeft, rLeft, moves, sends, answers>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>> /\ UNCHANGED appVars
RTakeFin ==
    /\ RLive /\ decider = "R" /\ RDone /\ d[rEp] # <<>> /\ Head(d[rEp]).t = "fin"
    /\ d' = [d EXCEPT ![rEp] = Tail(@)] /\ rGot' = rEp
    /\ UNCHANGED <<decider, st, k, sFin, rFin, sGot, sLeft, rLeft, moves, sends, answers>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>> /\ UNCHANGED appVars
\* An end that left answers a newer stream the decider opened with its
\* count (R: the RESUME) and FIN.
RLeftAnswer ==
    \E e \in DOMAIN d :
        /\ rLeft /\ ~rGone /\ RUp /\ exited = "no" /\ e > rEp /\ d[e] # <<>> /\ Head(d[e]).t = "open"
        /\ d' = [d EXCEPT ![e] = Tail(@)]
        /\ k' = [k EXCEPT ![e] = @ \o <<[t |-> "resume", n |-> RResume], Fin>>]
        /\ rEp' = e /\ rFin' = e /\ answers' = answers + 1
        /\ UNCHANGED <<decider, st, rcvd, rEnds, rAck, out, rEndHere, sFin, sGot, rGot, sLeft, rLeft, moves, sends>>
        /\ UNCHANGED <<sVars, endVars, pathVars>> /\ UNCHANGED appVars
SLeftAnswer ==
    \E e \in DOMAIN k :
        /\ sLeft /\ ~sGone /\ SUp /\ exited = "no" /\ e > sEp /\ k[e] # <<>> /\ Head(k[e]).t = "resume"
        /\ k' = [k EXCEPT ![e] = Tail(@)] /\ d' = [d EXCEPT ![e] = Append(@, Fin)]
        /\ sEp' = e /\ sFin' = e /\ answers' = answers + 1
        /\ UNCHANGED <<decider, st, sWait, hi, nxt, acked, w, rFin, sGot, rGot, sLeft, rLeft, moves, sends>>
        /\ UNCHANGED <<rVars, endVars, pathVars>> /\ UNCHANGED appVars

\* The end that left first (never the decider) exits: with the applications
\* modelled (AppSteps), since what exits is one. The decider's FIN is in
\* flight to it on its stream, or the stream died.
Exit ==
    /\ AppSteps /\ exited = "no"
    /\ IF decider = "S"
       THEN /\ rLeft /\ ~rGone /\ RUp
            /\ st[rEp].dead \/ sFin = rEp \/ Mutant = "exit-at-fin"
            /\ exited' = IF st[rEp].dead THEN "cut" ELSE "told"
            /\ k' = [k EXCEPT ![rEp] = <<>>] /\ UNCHANGED d
       ELSE /\ sLeft /\ ~sGone /\ SUp
            /\ st[sEp].dead \/ rFin = sEp \/ Mutant = "exit-at-fin"
            /\ exited' = IF st[sEp].dead THEN "cut" ELSE "told"
            /\ d' = [d EXCEPT ![sEp] = <<>>] /\ UNCHANGED k
    /\ UNCHANGED <<decider, st, moves, sends>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED closeVars

\* --- the applications ---------------------------------
\* R's application reads a byte R took, after a reset too (S freed it on
\* R's ACK). Mutant "reset-drops-taken": a reset drops them (pathswitch's
\* Read before; relay PIPEMATRIX defect 1: the listener's
\* stop reset the session after its clean Close, the dialler lost its tail).
AppRead ==
    /\ AppSteps /\ RUp /\ rShut = "no" /\ got < rcvd
    /\ (Mutant = "reset-drops-taken" => ~rGone)
    /\ got' = got + 1 /\ rBlocked' = FALSE
    /\ UNCHANGED <<decider, st, d, k, moves, sends, rShut, rEOF, vanished>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED leaveVars
\* R's application waits in a Read: nothing taken unread, no END, no reset.
ReadBlock ==
    /\ AppSteps /\ RLive /\ rShut = "no" /\ ~rBlocked /\ got = rcvd /\ rEnds = 0
    /\ rBlocked' = TRUE
    /\ UNCHANGED <<decider, st, d, k, moves, sends, got, rShut, rEOF, vanished>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED leaveVars
\* The Read waiting returns the direction's end (EOF) or the reset.
ReadEnd ==
    /\ rBlocked /\ RUp /\ got = rcvd /\ (rEnds > 0 \/ rGone)
    /\ rBlocked' = FALSE /\ rEOF' = (rEOF \/ rEnds > 0)
    /\ UNCHANGED <<decider, st, d, k, moves, sends, got, rShut, vanished>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED leaveVars
\* R's application reads the END (io.EOF): every byte it took read, the END
\* taken; R's next ACK counts it.
AppEOF ==
    /\ AppSteps /\ RUp /\ rShut = "no" /\ ~rEOF /\ ~rBlocked /\ got = rcvd /\ rEnds > 0
    /\ rEOF' = TRUE
    /\ UNCHANGED <<decider, st, d, k, moves, sends, got, rBlocked, rShut, vanished>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED leaveVars
\* R's application closes its end: a Read waiting returns at once. R goes
\* on taking (and dropping) the peer's bytes. Mutant "close-no-wake": the
\* Read waits on (relay client/agent psConn.Close before:
\* until the peer's end, or 30 s).
RClose ==
    /\ AppSteps /\ RUp /\ rShut = "no"
    /\ rShut' = IF rBlocked THEN "woke" ELSE "idle"
    /\ rBlocked' = (Mutant = "close-no-wake" /\ rBlocked)
    /\ UNCHANGED <<decider, st, d, k, moves, sends, got, rEOF, vanished>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED leaveVars
\* An end's process vanishes (after the handshake: before, it is the
\* handshake's failure): it takes no step from now on.
Vanish(x) ==
    /\ MaxVanish > 0 /\ vanished = "none" /\ Proved
    /\ vanished' = x
    /\ UNCHANGED <<decider, st, d, k, moves, sends, got, rBlocked, rShut, rEOF>> /\ UNCHANGED <<sVars, rVars, endVars, pathVars>>
    /\ UNCHANGED leaveVars
\* An end whose application closed (S: wrote its last byte and closed; R:
\* RClose) hears nothing from its vanished peer for its close bound: it
\* resets the session and is done. Mutant "close-waits-gone-peer": it
\* waits for the peer (until the detach bound, 30 s, not modelled).
LingerOut(x) ==
    /\ MaxVanish > 0 /\ Mutant # "close-waits-gone-peer" /\ vanished \notin {"none", x}
    /\ IF x = "S" THEN SLive /\ hi = Total /\ sGone' = TRUE /\ UNCHANGED rGone
                  ELSE RLive /\ rShut # "no" /\ rGone' = TRUE /\ UNCHANGED sGone
    /\ UNCHANGED <<decider, st, d, k, moves, sends, ab, lost, sAbOn, rAbAt, endSends, abSends>> /\ UNCHANGED <<sVars, rVars, pathVars>>
    /\ UNCHANGED closeVars

\* R's end closed having dropped bytes (unread at its Close, or arriving
\* after it): once it took the END, which it never acknowledges, it resets
\* the session (pathswitch Close: not clean, an ABORT), so S's Close reads
\* a reset at once.
RCloseReset ==
    /\ AppSteps /\ RLive /\ rShut # "no" /\ rEnds > 0 /\ ~EndRead /\ ab = "none" /\ ~sLeft
    /\ ab' = "R" /\ abSends' = abSends + 1 /\ rGone' = TRUE
    /\ k' = IF st[rEp].dead THEN k ELSE [k EXCEPT ![rEp] = Append(@, Abort)]
    /\ UNCHANGED <<sGone, d, lost, sAbOn, rAbAt, decider, st, endSends, moves, sends>> /\ UNCHANGED <<sVars, rVars, pathVars>>
    /\ UNCHANGED closeVars

\* S's Close waits for its direction's acknowledgement with no total bound:
\* it gives up only once nothing of it was acknowledged for Config.Detach
\* (frames heard, pings, are no progress), which a live peer never lets
\* pass (time abstract: the environment's assumption; LingerOut covers a
\* vanished one). Mutant "total-bound": the Close gives up a fixed time
\* after it began, whatever the progress (pathswitch Conn.Close before
\* waitHeard(Detach) with no stall bound): it resets a
\* live, slowly acknowledged tail (CloseKeepsLive; EndAckLeg.tla's
\* total-bound, one leg).
CloseGiveUp ==
    /\ Mutant = "total-bound" /\ SLive /\ hi = Total /\ ~SDone /\ vanished = "none"
    /\ ab = "none" /\ ~rLeft /\ Proved
    /\ ab' = "S" /\ sGone' = TRUE \* its ABORT after its bytes (SSendAbort)
    /\ UNCHANGED <<rGone, d, k, lost, sAbOn, rAbAt, abSends, decider, st, endSends, moves, sends>> /\ UNCHANGED <<sVars, rVars, pathVars>>
    /\ UNCHANGED closeVars

\* The end that cannot open a stream, its stream dead, waits for the
\* decider's next one (pathswitch's detach bound) while that stream's first
\* frame is in flight: its path still delivers, so the wait goes on (time
\* abstract: the detach bound restarts at each progress, Conn.Progress, and
\* fires only once the path delivers nothing; Fallback's fairness then
\* brings the stream). Mutant "handover-total-bound": it gives up a fixed
\* time after its stream died, whatever the progress (pathswitch's detach
\* bound before Progress: the anonymous share's direct-to-relay move at
\* 20 % relay loss, the OPEN behind the relay's backlog past 30 s): a live,
\* slow handover is reset (CloseKeepsLive).
HandoverGiveUp ==
    /\ Mutant = "handover-total-bound" /\ Proved /\ ab = "none" /\ vanished = "none"
    /\ IF decider = "S"
       THEN /\ RLive /\ st[rEp].dead /\ \E e \in DOMAIN d : e > rEp /\ d[e] # <<>>
            /\ ab' = "R" /\ rGone' = TRUE /\ UNCHANGED sGone
       ELSE /\ SLive /\ st[sEp].dead /\ \E e \in DOMAIN k : e > sEp /\ k[e] # <<>>
            /\ ab' = "S" /\ sGone' = TRUE /\ UNCHANGED rGone
    /\ UNCHANGED <<d, k, lost, sAbOn, rAbAt, abSends, decider, st, endSends, moves, sends>> /\ UNCHANGED <<sVars, rVars, pathVars>>
    /\ UNCHANGED closeVars

Running ==
    \/ \E h \in {"peer", "rogue"} : Offer(h)
    \/ Verify \/ Refuse \/ Revive \/ Rebind \/ RePunch
    \/ NetChange \/ ReCheck \/ ReCheckStorm \/ Expire
    \/ \E p \in Paths : Die(p) \/ Fallback(p) \/ Move(p)
    \/ \E x \in {"S", "R"} : AbortBy(x) \/ Lose(x)
    \/ Write \/ Send \/ SendEndEarly \/ SendStale \/ Resume \/ TakeAck \/ STakeAbort \/ SSendAbort \/ SRefuse
    \/ TakeOpen \/ Recv \/ RecvStale \/ Ack
    \/ SFin \/ RFin \/ STakeFin \/ RTakeFin \/ RLeftAnswer \/ SLeftAnswer
    \/ AppRead \/ ReadBlock \/ ReadEnd \/ AppEOF \/ RClose \/ RCloseReset
    \/ \E x \in {"S", "R"} : Vanish(x) \/ LingerOut(x)
    \/ CloseGiveUp
    \/ HandoverGiveUp
Next == (Running /\ UNCHANGED exited) \/ Exit

\* Every step of the ends is taken while enabled; the relay is redialled;
\* a decider whose stream ended falls back. Moves, offers, deaths and
\* resets are free choices (the relay's, the network's, the policy's, the
\* application's).
Fairness ==
    /\ WF_runVars(Write) /\ WF_runVars(Send) /\ WF_runVars(Resume) /\ WF_runVars(TakeAck)
    /\ WF_runVars(STakeAbort) /\ WF_runVars(SSendAbort) /\ WF_runVars(SRefuse)
    /\ WF_runVars(TakeOpen) /\ WF_runVars(Recv) /\ WF_runVars(Ack) /\ WF_runVars(Revive)
    /\ WF_runVars(\E p \in Paths : Fallback(p))
    /\ WF_runVars(SFin) /\ WF_runVars(RFin) /\ WF_runVars(STakeFin) /\ WF_runVars(RTakeFin)
    /\ WF_runVars(RLeftAnswer) /\ WF_runVars(SLeftAnswer)
    \* after a change of the agent's address (none in the configurations
    \* without one): the client's re-punch, its handshake's outcome
    /\ WF_runVars(RePunch) /\ WF_runVars(Changed /\ (Verify \/ Refuse))
    \* after a change of the client's own address: the monitor's re-check;
    \* the timers only where Timers (the monitor configuration asks the
    \* session to heal with no timer firing)
    /\ WF_runVars(ReCheck) /\ (Timers => WF_runVars(Expire))
    \* R's application reads what it took; the close bound fires (a vanish
    \* and a close are free choices)
    /\ WF_runVars(AppRead) /\ WF_runVars(ReadEnd) /\ WF_runVars(AppEOF) /\ WF_runVars(RCloseReset) /\ WF_runVars(\E x \in {"S", "R"} : LingerOut(x))

Spec == Init /\ [][Next]_vars /\ Fairness

\* --- what must hold ------------------------------------------------------
TypeOK ==
    /\ decider \in {"S", "R"} /\ Len(st) = Len(d) /\ Len(st) = Len(k)
    /\ sEp \in DOMAIN st /\ rEp \in DOMAIN st /\ sWait \in BOOLEAN
    /\ 0 <= acked /\ acked <= Sendable /\ hi <= Total /\ nxt <= Sendable
    /\ rcvd = Len(out) /\ rEnds \in Nat /\ rEndHere \in BOOLEAN
    /\ ab \in {"none", "S", "R"} /\ sGone \in BOOLEAN /\ rGone \in BOOLEAN
    /\ lost \in {"none", "S", "R"} /\ sAbOn \in 0..Len(st) /\ rAbAt \in -1..(Total + 1)
    /\ {sFin, rFin, sGot, rGot} \subseteq 0..Len(st) /\ sLeft \in BOOLEAN /\ rLeft \in BOOLEAN /\ answers \in Nat
    /\ addr = rebinds + 1 /\ repunched <= rebinds /\ blocked \in BOOLEAN /\ tok \in 0..addr
    /\ cnet \in 0..MaxNetChange /\ noticed \in BOOLEAN /\ netpunched \in Nat /\ checked \in 0..cnet /\ lostDir \in BOOLEAN
    /\ got \in 0..rcvd /\ rBlocked \in BOOLEAN /\ rShut \in {"no", "idle", "woke"} /\ rEOF \in BOOLEAN /\ vanished \in {"none", "S", "R"}
    /\ exited \in {"no", "told", "cut"}
\* R delivers bytes 0, 1, 2, ... once each, in order: none lost, none
\* twice, none out of place (at a switch or ever).
InOrder == \A i \in 1..Len(out) : out[i] = i - 1
\* A reset is counted: R takes S's ABORT only holding exactly its count
\* (pathswitch take: any other count is the peer's protocol error), the
\* END too if R took it (a refusal counts the OPEN's position), and the
\* count of S's own reset is every byte its application wrote before it:
\* none lost, none past it (link's counted reset; not so for an end that
\* lost the session, whose bytes went with its process). The end semantics
\* are relayed sessions': every byte accepted before a non-abort close
\* reaches the peer before the peer sees the end; a reset comes only from a
\* flagged abort or a failure; both ends terminate.
ResetCounted ==
    rAbAt # -1 => /\ rAbAt - rcvd \in {0, IF rEnds > 0 THEN 1 ELSE 0}
                  /\ (lost = "S" \/ rAbAt = hi)
\* S never frees a position R lacks: a switch can always resend what R misses.
NoLoss == acked <= RPos
\* An ACK S takes never exceeds what S sent on that stream, the END
\* included (pathswitch take: "ACK(n), sent nxt" is the peer's protocol
\* error, a reset). After a RESUME S sends again from its count, so an
\* END R took on a stream it left counts in an ACK only once S sent it
\* again ("ACK(2797), sent 2796", a direct session's END
\* read after the move).
AckSent == (SLive /\ ~sWait /\ k[sEp] # <<>> /\ Head(k[sEp]).t = "ack") => Head(k[sEp]).n <= nxt
\* S keeps at most w bytes per direction of a session; w starts at W and
\* grows to MaxW at most.
BufferBound == hi - acked <= w
WindowBound == W <= w /\ w <= MaxW
\* w never falls (an action property).
WindowMonotone == [][w' >= w]_vars
\* R's application holds at most the gate plus a window unread, plus a
\* window per stream after the first: a RESUME tells S every byte R took
\* (S resends from there and frees below it), the gate or not, so a
\* switch while the reader lags lets S send a window more (
\* the bound before it: 1.5 W, plus W per switch).
HeldBound == Held <= W \div 2 + w * Len(st)
\* A stream goes only to the peer: never to whoever the relay pointed at.
OnlyPeer == \A e \in DOMAIN st : st[e].h = "peer"
\* A direct stream's tokens are made for the connection it runs on (a
\* stale key: the agent refuses every move after a re-punch).
TokenFresh == \A e \in DOMAIN st : st[e].path = "direct" => st[e].c = st[e].a
\* After the agent's (last) address change, the pair is direct again at the
\* new address, if the new network lets a punch through.
DirectAgain == (MaxRebind > 0 /\ ~blocked /\ <>(rebinds = MaxRebind)) =>
               <>(rebinds = MaxRebind /\ dir.s = "up" /\ dir.a = addr)
\* No storm: the client punches again at most once per change of its own
\* address (the code's bound in time: the Go test's).
NetPunchBound == netpunched <= cnet
\* After the client's (last) change killed its direct connection, the pair
\* is direct again, with no timer firing, if the new network lets a punch
\* through (the monitor's re-punch).
NetDirectAgain == (Monitor /\ ~blocked) => ((cnet = MaxNetChange /\ cnet > 0 /\ lostDir) ~> (dir.s = "up"))
\* R ends the direction once, and only after its last byte: an END never
\* overtakes data, and one sent again is never taken twice.
EndAfterData == rEnds > 0 => rcvd = Total
EndOnce == rEnds <= 1
\* Every byte and the END arrive and S frees them all, if paths stop dying
\* (they do here: MaxDie), or the session's reset reached both ends. TLC
\* runs with -deadlock: a stuck state violates this.
AllDelivered == <>(Clean \/ ((sGone \/ sLeft) /\ (rGone \/ rLeft)) \/ vanished # "none" \/ exited = "cut")
\* A reset, across any switch, reaches both ends (or an end that had left).
ResetReaches == (ab # "none") ~> (((sGone \/ sLeft) /\ (rGone \/ rLeft)) \/ vanished # "none" \/ exited = "cut")
\* The decider (the one end that can open a stream) leaves only once the
\* direction is clean: the peer has every byte, the END and its count.
LeaveLast == (IF decider = "S" THEN sLeft ELSE rLeft) => Clean
\* Both ends leave (Close, then Done) after a clean end, across any path
\* switch and death, unless the session was reset: no end waits out a
\* bound while both live.
\* An end that exited after it left (Exit) took nothing from the other's
\* clean end, unless their stream had died ("cut").
CloseEnds == <>((sLeft /\ rLeft) \/ ab # "none" \/ vanished # "none" \/ exited = "cut")
\* Without an application's reset, no session is reset: a Close's bound
\* never resets a live peer's slow tail.
CloseKeepsLive == MaxAbort = 0 => ab = "none"
\* S frees the END only once R's application read it, or closed its end
\* having read every byte (pipe spec/Pipe.tla CleanExit).
EndTruth == (AppSteps /\ acked = Total + 1) => (rEOF \/ (rShut # "no" /\ got = Total))
\* A Close wakes a Read waiting in it at once.
CloseWakes == rShut # "no" => ~rBlocked
\* R's application reads every byte R took, a reset or not, unless it
\* closed its end (or vanished).
TakenRead == AppSteps => <>[](got = rcvd \/ rShut # "no" \/ vanished = "R")
\* An end whose application closed is done within its close bound once
\* its peer vanished: it never waits for the detach bound.
CloseBounded ==
    /\ (hi = Total /\ vanished = "R") ~> (sGone \/ sLeft)
    /\ (rShut # "no" /\ vanished = "S") ~> (rGone \/ rLeft)

\* Witnesses (spec-mutants: TLC must violate each).
\* every byte delivered, the last ones on the direct path
WitnessDirect == ~(rcvd = Total /\ st[rEp].path = "direct")
\* direct, then back on the relay, every byte delivered
WitnessFallback == ~(rcvd = Total /\ st[rEp].path = "relay" /\ \E e \in DOMAIN st : st[e].path = "direct" /\ e < rEp)
\* a byte sent twice (on two streams), delivered once
WitnessResent == ~(rcvd = Total /\ sends > Total + endSends)
\* the relay pointed at another holder (refused)
WitnessRogue == ~(dir.h = "rogue" /\ dir.s = "down")
\* the window full: S keeps W bytes
WitnessFull == hi - acked < W
\* the window grew to its cap, and S kept that much
WitnessGrown == ~(w = MaxW /\ MaxW > W /\ hi - acked = MaxW)
\* R's ACK waited on its reader (the gate closed with bytes to acknowledge)
WitnessGated == ~(AppSteps /\ RLive /\ RPos > rAck /\ ~AckGate)
\* the relay withheld every candidate: all delivered, relayed throughout
WitnessWithheld == ~(rcvd = Total /\ punches = 0 /\ dies["relay"] > 0)
\* the END sent on two streams, taken once, the direction clean
WitnessEndResent == ~(Clean /\ endSends > 1)
\* the reset sent again on a newer stream (across a switch), known to both
WitnessResetAcross == ~(sGone /\ rGone /\ abSends > 1)
\* R took S's reset after every byte, on a stream after the first
WitnessResetPrefix == ~(ab = "S" /\ lost = "none" /\ rAbAt = Total /\ rEp > 1)
\* R took S's reset after every byte, the ABORT sent on two streams (it
\* raced a switch)
WitnessResetRacedSwitch == ~(ab = "S" /\ lost = "none" /\ rAbAt = Total /\ abSends > 1)
\* the reset reached both ends on the direct path
WitnessResetDirect == ~(sGone /\ rGone /\ st[rEp].path = "direct" /\ st[sEp].path = "direct")
\* both ends left, the decider after it opened a stream to the end that
\* had left (that end's FIN lost with a path) and took its answer
WitnessLeftAnswer == ~(sLeft /\ rLeft /\ answers > 0)
\* direct, the agent's address changed, back on the relay, then direct
\* again on the new address, every byte delivered
WitnessRedirect == ~(rcvd = Total /\ rebinds > 0 /\ st[rEp].path = "direct" /\ st[rEp].a = addr
                     /\ \E e \in DOMAIN st : st[e].path = "relay" /\ e > 1)
\* the new network blocks every punch: relayed after the change, clean
WitnessRebindRelayed == ~(Clean /\ blocked /\ rebinds > 0 /\ st[rEp].path = "relay"
                          /\ \E e \in DOMAIN st : st[e].path = "direct")
\* direct, the client's address changed, back on the relay, direct again,
\* every byte delivered
WitnessNetRedirect == ~(rcvd = Total /\ cnet > 0 /\ lostDir /\ st[rEp].path = "direct"
                        /\ \E e \in DOMAIN st : st[e].path = "relay" /\ e > 1)
\* the client's new network blocks every punch: relayed after it, clean
WitnessNetRelayed == ~(Clean /\ blocked /\ cnet > 0 /\ lostDir /\ st[rEp].path = "relay")
\* no monitor: the timers noticed, the direction clean
WitnessNetTimers == ~(Clean /\ cnet > 0 /\ lostDir /\ ~Monitor)
\* R's application closed while a Read waited in it
WitnessCloseWake == rShut # "woke"
\* the peer vanished; the closed end ended by its close bound, no ABORT
WitnessLingerOut == ~(vanished # "none" /\ (sGone \/ rGone) /\ ab = "none")
\* the end that left first exited, both ends clean
WitnessExit == ~(exited = "told" /\ sLeft /\ rLeft)
\* R took the reset and its application read every byte
WitnessResetRead == ~(rGone /\ ab = "S" /\ got = Total)
\* R's application read the END, S's direction clean
WitnessEndRead == ~(AppSteps /\ Clean /\ rEOF)
\* R's end closed with bytes dropped, the END taken: its reset reached S
\* An END R took on a stream it left, S sent again and R acknowledged on the
\* new one.
WitnessEndAckMoved == ~(SLive /\ ~sWait /\ sEp > 1 /\ endSends > 1 /\ k[sEp] # <<>> /\ Head(k[sEp]) = [t |-> "ack", n |-> Total + 1])
WitnessCloseDropReset == ~(ab = "R" /\ rShut # "no" /\ got < Total /\ sGone /\ rEnds > 0)
=============================================================================
