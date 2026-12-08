--------------------------- MODULE TraceEndAckLeg ---------------------------
(* Trace validation of quiclink's end acknowledgement (spec/README.md "One  *)
(* leg's end acknowledgement"): the steps both ends of one *)
(* session on an ALPNEndAck connection recorded (-tags linktrace,          *)
(* LINKTRACE_ENDACK; peerlink/quiclink/trace_on.go) must be steps of       *)
(* EndAckLeg.tla, Kind quic, in order. S is the end of the first SClose  *)
(* or SFin (CloseWrite or Close: the FIN, no wait), without one the peer   *)
(* of the first R line's end; a line about the other direction (S's own   *)
(* 'A' about its peer's end, the peer's 'E' or 'A' read by the peer) is no *)
(* step. The bytes are not logged (S's writes, R's receipt and its app's   *)
(* reads before the end; REnd is Read's io.EOF, REof; REndHeld a joint's   *)
(* AckEnd, its REof with the held 'E') and neither is S's stream reset     *)
(* (quic-go's): TLC takes any of them between two logged steps, with       *)
(* K = 1; SClose's w: "0" when S wrote no byte, else "1". REnd with ack    *)
(* "0" after R's own final word sent nothing: no step. SRet is an          *)
(* observation, no step: what S's wait returned must be the model's ret,   *)
(* or "err" once S's own side ended the session while it waited (SGone:   *)
(* its Close or Reset, no step of the leg). The trace is accepted when TLC *)
(* reaches its end: TraceUnfinished violated. R's lines after S's Cut     *)
(* are no step (LateR).                                                    *)
EXTENDS TraceLog, EndAckLeg, TLC

VARIABLES l, gone
traceVars == <<vars, l, gone>>

E == Log[l]

SEvents == {"SClose", "SFin", "SRecv", "SRet", "SIdle", "Cut", "SGone"}
REvents == {"REnd", "REndHeld", "RFail", "RClose", "RMute"}
First(S) == CHOOSE i \in S : \A j \in S : i <= j
Closes == {i \in 1..Len(Log) : Log[i].ev \in {"SClose", "SFin"}}
RLines == {i \in 1..Len(Log) : Log[i].ev \in REvents}
SBy == IF Closes # {} THEN Log[First(Closes)].by
       ELSE IF RLines # {} THEN (IF Log[First(RLines)].by = "o" THEN "a" ELSE "o")
       ELSE ""
Mine == (E.ev \in SEvents /\ E.by = SBy) \/ (E.ev \in REvents /\ E.by # SBy)
Other == (E.ev \in SEvents /\ E.by # SBy) \/ (E.ev \in REvents /\ E.by = SBy)

Env == SWrite \/ RRecv \/ RRead \/ SReset

\* R's line after the cut S saw: each end learns the connection's end on
\* its own (a partition: its idle timeout), and what R sends then is lost
\* (Cut emptied back): no step (TestChainMiddleHopFaultsMixed, a joint's
\* held 'E' after S's Cut).
LateR == cut /\ E.ev \in REvents

Step ==
    \/ Other /\ UNCHANGED vars
    \/ Mine /\ LateR /\ UNCHANGED vars
    \/ Mine /\ ~LateR /\
       CASE E.ev = "SClose" -> SClose /\ ("w" \in DOMAIN E => ((E.w = "0") = (sw = 0)))
         [] E.ev = "SRet" -> UNCHANGED vars /\ (ret = E.r \/ (gone /\ E.r = "err"))
         [] E.ev = "SGone" -> UNCHANGED vars /\ ret = "wait"
         [] E.ev = "SRecv" -> SRecv /\ Head(back) = E.t
         [] E.ev = "SIdle" -> SIdle
         [] E.ev = "Cut" -> Cut
         [] E.ev = "SFin" -> SClose
         [] E.ev = "REnd" ->
              \/ REof /\ ((E.ack = "1") = (eackSent' /\ ~eackSent))
              \* the end read after R's own final word ('C' 'A' or 'A'):
              \* nothing sent, no step
              \/ E.ack = "0" /\ rfail /\ UNCHANGED vars
         [] E.ev = "REndHeld" -> REof /\ eackSent' /\ ~eackSent
         [] E.ev = "RFail" -> RFail
         [] E.ev = "RClose" -> RClose
         [] E.ev = "RMute" -> RMute
    \/ ~Mine /\ ~Other /\ Print(<<"unknown event", E>>, FALSE)

TraceInit == Init /\ l = 1 /\ gone = FALSE
TraceNext ==
    \/ l <= Len(Log) /\ Step /\ l' = l + 1 /\ gone' = (gone \/ (Mine /\ E.ev = "SGone"))
    \/ Env /\ UNCHANGED <<l, gone>>

\* Violated once every line was taken: the trace is a behaviour of EndAckLeg.
TraceUnfinished == l <= Len(Log)
=============================================================================
