# link's contract with the layer above

What `github.com/nfltr/link` promises to a program that uses it, what it
leaves to that program, and how it fails. The bytes are specified in
[WIRE.md](../../WIRE.md) (section numbers below are WIRE.md's); this page
adds nothing to the wire. Code is cited as file and identifier.

## What link guarantees

**One connection, many sessions.** Over one reliable, ordered byte stream
the caller dials and secures, link runs a handshake and then carries
sessions: pairs of byte streams, each in order, each a `net.Conn`
(section 1; `handshake.go` `Client`, `Server`; `mux.go` `Mux`,
`Session`). It imports only the Go standard library
(`repo_test.go` `TestModuleBoundary`) and works with nothing else
around it (`boundary_test.go` `TestEndToEndOverAFakeHop`).

**Framing.** Every frame is a 4-byte length, a type and a body of 1 to
1048832 bytes; each type's body has the fixed shape of section 4, and
anything else ends the connection as a protocol error before the frame
reaches a session (`conn.go` `Conn.recv`). A sender splits data into
frames of at most 2^20 bytes (`MaxData`); a receiver refuses a larger
one with `ErrFrame` however large its window (vectors `data-max`,
`data-past-max`).

**The hello.** The dialer's hello carries its version, feature bits,
window, max_sessions, liveness and one credential: auth_method (1 byte)
and auth (at most 4096 bytes, `MaxAuth`), both passed unread to the
listener's `Authenticator.Verify` (sections 2, 14; `handshake.go`
`readHelloV2`, `Server`). The listener checks the bounds of section 2
before it asks the `Authenticator`, then binds (status 0) or refuses
(status 1). A version it does not speak is answered with the highest it
does (status 2, `VersionError`).

**Feature negotiation.** Each side announces the bits it reads; a feature
is on for a connection only where both announced it, and a connection
where either side lacks a bit is byte for byte one without it (section 6;
`conn.go` `Conn.chain`, `Conn.endAcks`, `credit.grows`). Unknown bits are
ignored, never refused (vectors `hello-unknown-features`,
`reply-bound-upper-bounds`).

**Flow control.** Each session has its own credit: a sender never has
more than the peer's window of a session unacknowledged, so a slow reader
stalls only its own session, and a connection buffers at most
max_sessions x window (plus `Config.WindowBudget` with `FeatureGrow`) per
direction (section 7; `credit.go` `Credit`).

**Chaining** (`FeatureChain`, section 12). Every open is answered: an
accept that carries the path's length beyond the peer, or a typed abort
(code, where it came from, message). A session opened through hops
(`join.go` `Forward`) reports the far end's answer. Each chain-open
carries a hop counter (one byte, saturating at 255, `join.go` `inc`) and
a 16-byte trace the origin picked; a hop refuses an open that already
crossed `ForwardConfig.MaxHops` joins (default `DefaultMaxHops`, 8) with
`CodeHopLimit`, so a routing loop ends.

**End acknowledgement** (`FeatureEndAck`, section 13).
`Session.CloseWriteSync` returns nil only once the far end's program read
every byte and the end, across hops; it is the one delivery proof link
gives.

**Liveness and drain.** A silent peer is declared dead within interval +
timeout of its last frame, idle or busy (section 8; `liveness.go`). A
GOAWAY lets the open sessions finish within a deadline while no new ones
start (section 9; `goaway.go`, `Mux.Drain`).

**Limits** (section 10), each refused as a protocol error past its edge
and accepted at it (`testdata/wire_vectors.json`, `vectors_test.go`
`TestWireVectors`): hello auth 4096; window 131072 to 2^30; max_sessions
1 to 2^20; liveness interval 1 s to 15 s; frame body 1 to 1048832; data
per frame 2^20; sid 255; open header 65536; goaway reason 1024; abort
message 1024; hops 255.

## What link does not do

- **No security of its own.** No encryption or integrity: that is the
  stream's (TLS, mutual TLS, SSH). No credential check of its own: the
  program's `Authenticator` decides (section 14).
- **No credentials past 4096 bytes in the hello.** A larger one travels in
  a session once bound, under the layer above's protocol (section 14).
- **No reconnection, routing or naming.** A `Conn` lives and dies with its
  stream; `Pool` and `peerlink` redial, and a `Forward` route picks the
  next hop.
- **No delivery promise from `Write`.** A nil `Write` means the bytes were
  taken for sending, not received; only `CloseWriteSync` proves receipt.
- **No order across sessions,** and no retransmission across connections:
  bytes in flight on a connection that ends are lost with it.
- **No meaning for the application's fields:** auth_method 128-255, auth,
  open headers, session data, abort codes from 1024, ids that begin with
  `_` (section 14).

## Failure model

| what fails | what ends | what the program sees |
|---|---|---|
| the peer breaks a wire rule (framing, credit, max_sessions) | the connection and every session on it | `Mux.Serve`: `ErrFrame`, `ErrCredit`, `ErrFull`; sessions: `ErrConnClosed` wrapping it |
| nothing arrives for interval + timeout | the connection | `ErrDeadPeer` (sessions: `ErrConnClosed` wrapping it) |
| the stream breaks or is closed | the connection | the network's error, or io.EOF on a clean close |
| the peer resets or aborts a session | that session only | `ErrReset`, or an `*Abort` with its code and hops |
| the far end refuses an open | that session only | `Session.Answered`: an `*Abort` (`ErrOpenRefused`) |
| a hello is malformed or out of bounds | the handshake: the listener closes the stream without a reply | `Server`: `ErrFrame` (within `ErrHandshake` when the first bytes are no hello); `Client`: `ErrHandshake` |
| a reply is malformed or out of bounds | the handshake | `Client`: `ErrFrame` |
| the credential is refused | the handshake | `Client`: `ErrRefused`; `Server`: `ErrAuth` |
| no common version | the handshake | `ErrVersion` (a `*VersionError` naming the listener's highest) |
| a drain's deadline passes | the sessions still open | `ErrDrainDeadline` |
| the far end acknowledges nothing for 30 s during `CloseWriteSync` | that session (reset) | `ErrEndAckIdle` |

A protocol error always ends the whole connection, never one session:
after a frame link cannot read, it cannot know where the next one starts.
The full list of errors, by the call that returns them, is in the
package documentation (`doc.go`, "Errors").
