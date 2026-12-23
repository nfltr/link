# Fuzzing

Every decoder has a Go fuzz target, seeded from the wire vectors
(`testdata/wire_vectors.json`) and the inputs checked in under
`testdata/fuzz/<Target>/` (and `peerlink/quiclink/testdata/fuzz/`), which
every plain `go test` runs. `make fuzz-short` runs each target for
`FUZZTIME` (default 10 s, part of `make check`); `make fuzz-long` for 30
minutes each (`SHARD=i/n` runs every n-th target from the i-th, so
`SHARD=1/5` ... `SHARD=5/5` split it across five CI jobs); GitHub Actions for 5 minutes each, weekly; `make fuzz-nightly` 3
minutes each in one job, a CI runner's nightly pass (go keeps the corpus
it grows in GOCACHE between runs). A failing target prints its crasher's
input in the log. A crasher is
committed with its fix as a regression input. `fuzz-short` fails when its
list and the repository's `func Fuzz*` differ (`go test -fuzz` passes on a
name that matches nothing).

| target | decoder |
|---|---|
| `FuzzServerHello` | a listener reading a hello (`Server`) |
| `FuzzClientReply` | a dialer reading a reply (`Client`) |
| `FuzzRecv` | `Conn.Recv` on arbitrary frames, a session open |
| `FuzzRecvV2` | `Conn.Recv`: credit, session limits, ping, pong, GOAWAY; on a `FeatureChain` connection too: accept, abort and chain-open, one answer per open |
| `FuzzMuxServeV2` | `Mux.Serve` and its sessions on arbitrary frames, without and with `FeatureChain` |
| `FuzzSendRecvRoundTrip` | what the senders write, `Recv` reads back |
| `FuzzParseWindow` | `ParseWindow`, the window body of a caller's own transport |
| `FuzzParseLiveness` | `ParseLiveness`, liveness specs |
| `FuzzPreamble` (quiclink) | a QUIC session stream's header preamble |
| `FuzzForward` | a `Forward` hop (`FeatureChain`) on arbitrary frames, its Route opening to an echo: no leak of onward sessions |
| `FuzzSessionAPI` | one session's API from several goroutines at once (Read with its deadline toggled, WriteTo, Write), against the bytes the peer sent and the end it chose: each byte once, in order, all of them, one end (192 k inputs in 90 s on the Mac, clean) |
| `FuzzAnswer` (quiclink) | an accepter's answer (accept or refusal) |
| `FuzzReadFrame` (pathswitch) | a direct path's frames (`readFrame`): DATA and token bounds, and what the sender writes reads back the same |
| `FuzzPeerStreams` (quiclink) | a Node, dialled or dialling, whose authenticated peer writes any bytes on its control stream, its session streams and in datagrams (about 100 inputs a second: a QUIC connection each, on a bubble's clock): every call of a session and `Drain` return |
| `FuzzPeer` (pathswitch) | a client's or server's session whose peer writes any bytes on each stream, across moves (`ReadOpen`, `Attach`, `Move`): `Read`, `Write`, `Close` and `Done` return within a minute of the bubble's clock |
| `FuzzPathswitch` (pathswitch) | a session over relay and direct legs under a fault schedule (moves, deaths, cuts at a byte, stalls, slow legs, the fake clock run, stream resets, a carrier lost mid-Move, rebind, network change, Abort, a replayed OPEN, a lost server): each direction whole and in order with both Closes nil, or (where the schedule may end the session) a prefix and an error and both Closes non-nil; never a hang on the bubble's clock; the window never overrun. `make fuzz-pathswitch` (FUZZTIME, default 10m) |

## Runs

Minutes per target and executions (M = million).

| target | 2026-10-14 long run (macOS arm64, 4 workers) | 2026-10-14 CI (ubuntu, 5 min) | total minutes |
|---|---|---|---:|
| FuzzServerHello | 25 min, 120 M | 5 | 30 |
| FuzzClientReply | 25 min, 96 M | 5 | 30 |
| FuzzRecv | 25 min, 148 M | 5 | 30 |
| FuzzRecvV2 | 25 min, 132 M | 5 | 30 |
| FuzzMuxServeV2 | 25 min, 132 M | 5 | 30 |
| FuzzSendRecvRoundTrip | 25 min, 137 M | 5 | 30 |
| FuzzParseWindow | 25 min, 153 M | 5 | 30 |
| FuzzParseLiveness | 25 min, 112 M | 5 | 30 |
| FuzzPreamble | 25 min, 148 M | 5 | 30 |
| **all** | 3.8 h, 1.18 billion | 0.75 h | **4.5 h** |

Crashers: one, in a harness, not the library. `FuzzRecv` dereferenced
its session's credit after the input closed the session (a close frame
forgets a session's credit since wire version 2); found in 2 s, fixed in
the harness, kept as `testdata/fuzz/FuzzRecv/f06a40de4b6d841c`. No crasher
in the library.

v0.10.0 (chaining), 2026-10-16, macOS arm64 (6 workers, a shared host),
before the tag: `FuzzRecvV2` and `FuzzMuxServeV2` (now also on
`FeatureChain` connections), `FuzzForward` and `FuzzAnswer` (new) 5 min
each, no crasher; with `make fuzz-short` runs, 21 min in all. One
crasher while writing them, in the harness: `FuzzRecvV2`'s "no data
before the answer" check counted data for a session the input had
already closed (its credit forgotten, so the data is dropped); found in
1 s, the check fixed, kept as `testdata/fuzz/FuzzRecvV2/3eab7b47994aeb39`.

| target | 2026-10-16 (v0.10.0) | total minutes |
|---|---|---:|
| FuzzRecvV2 | 5 min | 35 |
| FuzzMuxServeV2 | 5 min | 35 |
| FuzzForward | 5 min | 5 |
| FuzzAnswer | 5 min | 5 |

Cumulative: 4.85 h.

Target for v1.0 (README, Maturity): 15 minutes per target without a crasher in
the library, run on the v1.0 commit, and the nightly pass. Add each
run's minutes to the table.
