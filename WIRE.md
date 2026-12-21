# link wire format, version 2

This is the specification of the bytes `github.com/nfltr/link` puts on a
connection. Version 2 is the only version since v0.5.0. Test vectors for
every message below are in [`testdata/wire_vectors.json`](testdata/wire_vectors.json);
`testdata/v2_session.golden` holds a recorded session, and
`testdata/v2_chain_session.golden` one with `FeatureChain` (section 12). Both files are
written from the code and every release is tested against them byte for
byte (`TestWireVectors`, `TestV2Golden`).

All integers are unsigned and big endian. Sizes are in bytes.

## 1. The connection

link runs over one reliable, ordered byte stream that the caller dials and
secures (TLS, mutual TLS, an SSH channel, a pipe). The stream carries a
**hello** from the side that dialled (the *dialer*), a **reply** from the
side that accepted (the *listener*), then **frames** both ways until either
side closes the stream. Nothing in the wire is encrypted or integrity
protected by link itself: that is the stream's job.

## 2. Hello (dialer to listener)

| offset | size | field | value |
|---:|---:|---|---|
| 0 | 4 | magic | `NFDP` (`4e 46 44 50`) |
| 4 | 1 | version | `2` |
| 5 | 1 | max_version | the highest version the dialer speaks (informational) |
| 6 | 4 | features | feature bits the dialer reads (section 6) |
| 10 | 4 | window | how many bytes of one session the dialer buffers |
| 14 | 4 | max_sessions | how many sessions the listener may have open toward the dialer at once |
| 18 | 4 | interval_ms | liveness interval, milliseconds |
| 22 | 4 | timeout_ms | liveness timeout, milliseconds |
| 26 | 1 | auth_method | 0 none (`MethodNone`), 1 a bearer token the listener issued (`MethodToken`), 2 a name the dialer claims (`MethodName`), 3-127 reserved, 128-255 the application's (section 14) |
| 27 | 2 | auth_len | length of auth, at most 4096 |
| 29 | auth_len | auth | the credential, opaque to link; a larger one travels after the hello (section 14) |

A hello is at most 29 + 4096 = 4125 bytes. The magic lets a listener share
a port with TLS or HTTP/2 (`IsHello`): an HTTP/2 connection starts `PRI `.

The listener refuses (and closes the stream) a hello whose:

- magic is not `NFDP`, or whose version is 0 (malformed);
- auth_len is over 4096;
- window is outside [131072, 2^30] (`MinWindow` = 2 x 64 KiB, `MaxWindow`);
- max_sessions is outside [1, 2^20];
- interval_ms is outside [1000, 15000], or timeout_ms is under interval_ms.

## 3. Reply (listener to dialer)

The first byte is a status:

| status | meaning | rest |
|---:|---|---|
| 0 | bound | version(1) = 2, features(4), window(4), max_sessions(4): 14 bytes in all |
| 1 | refused: the credential was not accepted | nothing; the listener closes the stream |
| 2 | version: the hello's version is not spoken | max_version(1), the highest version the listener speaks; it closes the stream |

A listener that receives a hello of any version but 2 (version 1 among
them) replies `02 02`.

The dialer refuses a bound reply whose version is not 2, whose window is
out of range or whose max_sessions is out of range (the hello's bounds),
and any other status (malformed).

**Versions above 2.** A listener reads only magic and version (5 bytes)
before it decides, so the bytes after the version byte belong to that
version. A dialer that speaks version N > 2 sends a hello of version N.
A listener that speaks N binds it (status 0, its reply in version N's
layout); one that does not replies status 2 with the highest version it
speaks and closes the stream. The dialer then dials a new connection
with the highest version both speak, or fails with `ErrVersion` (in Go,
a `*VersionError` naming the listener's highest). max_version stays
informational: it never changes the version a listener binds. This is
QUIC's version negotiation (RFC 9000 section 6) with the retry on a new
connection; a listener never upgrades a hello's version in its reply.

Once bound, each side has the other's window, max_sessions and features.
Liveness is the dialer's unless the listener configured its own
(section 8).

## 4. Frames

Every frame, both ways:

| size | field |
|---:|---|
| 4 | length: of the body, at least 1 and at most 1 + 255 + 2^20 = 1048832 (`MaxFrame`) |
| 1 | type |
| length | body |

A session id (*sid*) in a body is `sid_len(1) sid(sid_len)`, at most 255
bytes. Any violation of a rule below is a protocol error: the receiver
ends the connection (`ErrFrame`, `ErrCredit` or `ErrFull`).

| type | name | body | rules |
|---:|---|---|---|
| 0 | data | sid, payload | sid_len at most length - 1; the payload may be empty; at most 2^20 per frame (senders split), more is `ErrFrame` whatever the window |
| 1 | message | opaque bytes | never empty; reserved since v0.13.0: link sends none and a receiver drops it (link v0.12 and older sent it for callers that drove a `Conn` themselves) |
| 2 | window | sid, increment(4) | body exactly 5 + sid_len |
| 3 | open | | retired: a protocol error (chain-open replaces it, section 12) |
| 4 | close | sid, code(1), count(8) for code 2 | body exactly 2 + sid_len for code 0 or 1, 10 + sid_len for code 2 (section 5) |
| 5 | ping | 8 opaque bytes | body exactly 8 |
| 6 | pong | the ping's 8 bytes | body exactly 8 |
| 7 | goaway | drain_ms(4), reason | reason at most 1024; body at least 4; reason `0xFF code(1) text` or (link v0.14 and older) UTF-8 text (section 9) |
| 8 | accept | sid, hops(1) | section 12 |
| 9 | abort | sid, kind(1), code(4), hops(1), msg_len(2), msg, count(8) | `FeatureChain` only (section 12) |
| 10 | chain-open | sid, hops(1), trace(16), header | header at most 65536 (section 12) |
| 11 | endack | sid | body exactly 1 + sid_len (section 13) |
| 12-255 | | | unknown: a protocol error |

Data and chain-open frames go to their sessions; window, ping, pong and goaway
frames are applied by the receiver itself. Session ids that begin with
`_` are never picked by link (its ids are uvarints, section 5); a peer's
open of one is taken like any other.

## 5. Sessions

A session is a pair of byte streams identified by its sid.

- **Open.** A side opens a session with a chain-open frame (section 12); its header is the
  opener's bytes (what the session is for). The open starts the session's
  credit on both sides (section 7). An open past the receiver's
  max_sessions (sessions opened by the peer and not yet closed) is a
  protocol error (`ErrFull`). An open of an id whose session the receiver
  still keeps credit for is a protocol error (`ErrFrame`): an id is free
  again only once its credit ended on both sides (a close code 0 or 2, an
  abort, or both half-closes).
  A side counts a session against the peer's max_sessions until its close
  or abort of it is on the wire, so an open never overtakes it.
- **Data.** Data frames carry a session's bytes in order, on credit.
  Data for a session the receiver does not know, or whose credit ended
  there (it sent a close or abort of it), is dropped and not charged (it
  may have crossed a close). No data follows a side's own close of a
  session.
- **Close.** A close frame's code:
  - `0`: the sender neither sends nor reads more of the session; its
    credit ends on both sides.
  - `1` (half-close): the sender sends no more; it still reads. The
    receiver reads to the end, then end of stream. A session both sides
    half-closed has ended.
  - `2` (reset): as 0, and the session failed: the receiver's reads
    return an error, never a clean end of stream. Sent only to a peer
    that announced `FeatureReset`; to another, a reset is sent as code 0.
- **A reset's count** (close code 2 and abort, `FeatureResetAt`). The
  frame ends with `count`: the bytes of the session its sender put in
  data frames before it, in all (QUIC's RESET_STREAM_AT, RFC 9000
  extension draft-ietf-quic-reliable-stream-reset). The receiver's reads
  return exactly those bytes, then the error. Received more than `count`
  is a protocol error (`ErrFrame`), so is data past it. Received exactly
  `count`, the session's credit ends as with code 0. Received fewer (a
  hop's reset sent on ahead of bytes it still passes on, section 12),
  the session has failed at once (its writes fail; it sends no more),
  and its credit lives until the last counted byte arrived: those data
  frames are charged and acknowledged as before. A second reset of it
  may lower `count` (to no less than what arrived), never raise it
  (`ErrFrame`): a hop that cannot pass the rest on sends one (section 12).
  A receiver that gives up early (closes or resets
  the session meanwhile) sends its own close as usual, which ends the
  sender's credit, and it stops.
- **Ids in a Mux.** A `Mux` picks ids as unsigned varints (LEB128,
  `encoding/binary.AppendUvarint`), odd on the dialer and even on the
  listener, so the two sides never pick the same; a `Mux` refuses an open
  it does not take (no accept function, or after GOAWAY) with a reset.
  Another implementation may pick ids its own way, so a `Mux` takes an
  open of either parity, and skips an id of its own the peer took.

## 6. Feature bits

Each side announces, in its hello or reply, the bits it reads; it ignores
bits it does not know, and sends a feature's frames only to a peer that
announced it.

| bit | name | since | meaning |
|---:|---|---|---|
| 0 | `FeatureReset` | v0.3.0 | the side reads close code 2 |
| 1 | `FeatureChain` | v0.10.0 | the side reads accept, abort and chain-open frames, answers every open, and opens with chain-open (section 12) |
| 2 | `FeatureEndAck` | v0.13.0 | the side reads endack frames and acknowledges the peer's half close once its reader took it (section 13) |
| 3 | `FeatureGrow` | v0.14.0 | the side reads a window frame of increment 0 as BLOCKED, may grow its sessions' windows past its hello window, and takes window frames up to `MaxWindow` (section 7) |
| 4 | `FeatureResetAt` | unreleased | close code 2 and abort carry a reset's count, and the side reads them so (section 5) |

Bits 1, 2 and 3 are required: a side refuses a peer whose hello or reply
lacks any of them (a link before v0.14.0) with a handshake error; a
listener closes without a reply. Bit 4 is not: on a connection where
either side lacks it, close code 2 and abort carry no count, and a reset
is read as before it (the receiver's count is what arrived: its reads end
there, and a hop passes the reset on after its copy ends), so a link
released before counted resets still connects. Bits 5-31 are reserved. A connection
where either side lacks bit 0 is byte for byte a connection without it.

## 7. Credit (per-session flow control)

Each side's window is how many bytes of one session it buffers. A sender
may have at most the peer's window of a session's data that the peer has
not yet returned:

- At open, each side's send credit for the session is the peer's window.
- A sender takes credit before it sends data (at most 64 KiB at once,
  `MaxChunk`) and waits while it has none.
- A receiver returns credit with a window frame once bytes left its
  buffer (its application read them), in increments of at least a quarter
  of its window.
- Data past a session's window, or a window frame that would raise the
  sender's credit past the receiver's own window, is a protocol error
  (`ErrCredit`). A window frame for an unknown session is ignored.

A connection's buffered bytes are therefore at most max_sessions x window
per direction. A session whose reader is slow stalls only itself.

A session's window (bit 3, `FeatureGrow`, required: section 6)
starts at the hello's window and may grow (spec/CreditGrow.tla):

- A sender that must wait for credit sends a window frame of increment 0
  for the session (BLOCKED, as RFC 9000's STREAM_DATA_BLOCKED), at most
  once until its next window frame for it. It follows every data frame
  the sender sent.
- A receiver may raise a session's window at any time by returning more
  than its application read; it never lowers one. This implementation
  doubles a window on a BLOCKED read with less than half of the window
  unread and a whole window received since the window last grew, up to
  `Config.WindowMax` (default 16 MiB) and within `Config.WindowBudget`
  (default 64 MiB, the growth past the hello window summed over the
  connection's sessions; a session's end gives its growth back), and
  returns the growth with the session's next window frame. It ignores a
  BLOCKED that earns nothing.
- A window frame is then a protocol error only past `MaxWindow` (2^30)
  of credit; data past the receiver's current window of the session still
  is (`ErrCredit`).

A connection's buffered bytes are then at most max_sessions x window +
the budget per direction.

## 8. Liveness

Liveness comes from the dialer's hello (interval, timeout) unless the
listener configured its own. Each side:

- sends a ping once it received nothing for the interval, and once it
  sent nothing for the interval though it receives (so its peer hears
  from it at least every interval, even when that peer's own ping waits
  behind data this side reads slowly; such a ping leaves the timeout
  below unchanged);
- ends the connection (`ErrDeadPeer`) once nothing arrived for the timeout
  after that ping, so a silent peer is dead within interval + timeout of
  its last frame, whether the connection is idle or busy;
- answers every ping with a pong carrying the ping's 8 bytes, after every
  frame it sent before it read the ping. When several pings wait, it
  answers the latest (one answer per batch).

The 8 bytes are the pinger's own (link sends a monotonic timestamp and
reads back the round trip); a receiver treats them as opaque.

## 9. GOAWAY (drain)

A goaway frame tells the receiver to open no more sessions on the
connection; drain_ms is how long the sender lets the open ones run (0: no
deadline) and the reason is informational. After sending or receiving a
goaway, a side opens nothing more on the connection.

The reason field says why. Since v0.15.0 a sender writes it as `0xFF`,
code(1), then text: UTF-8, at most 256 bytes (`MaxGoAwayText`; a longer
one is cut at a character's start). 0xFF is never a byte of UTF-8, so it
tells this form from the free text link v0.14 and older wrote (and read
past without looking). The codes (`GoAwayReason`):

| code | name | meaning |
|---:|---|---|
| 0 | unknown | no code given |
| 1 | normal | the work is done; nothing is wrong |
| 2 | shutdown | the sender's process is stopping |
| 3 | drain | drained for maintenance or a restart (`Mux.Drain`) |
| 4 | move | the connection moves to a new one |
| 5 | replaced | another connection took this one's place |
| 6 | revoked | the credential behind it was revoked |
| 7 | protocol_error | the receiver broke the protocol |
| 8 | idle | nothing used it for too long |

A receiver reads a code it does not know (9-255), a field without the
mark (an older sender's: its text is kept) and a mark without a code as
unknown, never as an error; it replaces bytes that are not UTF-8 in the
text. An older receiver reads the new field as before (it is within 1024
bytes). Golden bytes, `testdata/wire_vectors.json`: `goaway` (an older
sender's, drain 5000 ms, "restart") is `0000000b 07 00001388
72657374617274`; `goaway-why` (drain 5000 ms, revoked, "credential
revoked") is `00000018 07 00001388 ff 06 63726564...`.

The sender follows its goaway with a ping. Opens that arrive before that
ping's pong crossed the goaway and run like any other session (since
v0.4.2; before, they were refused). An open after the pong breaks the
protocol and is refused with a reset. The sender closes the connection
once its last session ended and the pong arrived, after writing every
frame it buffered, or at its drain deadline: it then aborts the sessions
it carries and answers each open it reads from then until its write side
shuts with an abort refuse (code 2, draining: nothing ran on it).

## 10. Limits

| limit | value | constant |
|---|---:|---|
| hello auth | 4096 | `MaxAuth` |
| window | 131072 to 2^30 | `MinWindow`, `MaxWindow` (default `DefaultWindow` 1 MiB) |
| max_sessions on the wire | 1 to 2^20 | `MaxSessionsWire` (default `DefaultMaxSessions` 1024) |
| liveness interval | 1 s to 15 s | `MinLivenessInterval`, `MaxLivenessInterval` |
| frame body | 1 to 1048832 | `MaxFrame` |
| data per frame | 2^20 | `MaxData` |
| sid | 255 | `MaxSID` |
| open header | 65536 | `MaxHeader` |
| goaway reason | 1024 | `MaxReason` |
| abort message | 1024 | `MaxAbortMsg` |
| chain hops | 255 (a counter, never a list) | the hops field's size (1 byte); `DefaultMaxHops` bounds a path |
| credit taken at once | 65536 | `MaxChunk` |

## 11. Test vectors

[`testdata/wire_vectors.json`](testdata/wire_vectors.json) is an array of
objects:

```json
{"name": "close-half", "kind": "frame",
 "frame": {"type": "close", "sid": "01", "code": 1},
 "hex": "0000000304010101"}
```

- `kind` is `hello`, `reply` or `frame`; `hex` the bytes.
- A valid vector has its fields in `hello`, `reply` or `frame` (byte
  fields in hex): they encode to `hex`, and `hex` decodes to them.
- An invalid vector has `invalid`: the error a decoder refuses `hex` with
  (`ErrFrame`, `ErrCredit`, `ErrFull`, `ErrVersion`, `ErrHandshake`, or
  `error` for any).
- Frame vectors are decoded on a connection where session `01` is open
  with its full credit, the listener's window 262144 and its
  max_sessions 16 (`window` names another window), and every byte of
  `hex` must be consumed. Window
  frames are decoded after the session sent `increment` bytes (at most
  262144). A vector with `"chain": true` is decoded on a
  connection where the decoder opened session `01` (no answer yet); its
  frame fields are `hops`, `trace`, `kind` (`refuse` or `reset`),
  `abort_code` and `msg`. With `"grow": true` the decoder's windows grow
  (a window frame of increment 0 is a BLOCKED, which doubles session
  `01`'s window); `"endack": true` marks an end's acknowledgement (frame
  type `endack`). `unread` and
  `read` are bytes of session `01` the decoder received before the frame
  that its application has not read, and has read. An invalid vector's
  `hex` may hold several frames when the last is what the ones before it
  make invalid (a second accept, a 17th open).

An implementation in another language can run the same vectors.

## 12. Chaining (`FeatureChain`)

On every connection (bit 1 is required: section 6) sessions answer their opens and end
with typed reasons, so that sessions joined end to end (a path
`origin -> hop -> ... -> far end`, each arrow a connection of its own)
report the far end's answer, and why and where a path broke.

- **Chain-open (10)** is the open; open (3) is a protocol error.
  It carries the path's `hops` (the joins the open crossed: 0 from the
  origin) and a 16-byte `trace` the origin chose and every hop carries
  unchanged, before the header (at most 65536). Its session, credit and
  max_sessions rules are open's.
- **Accept (8)**: body exactly 2 + sid_len. The side that received the
  open sends it once, before any data of its own on the session; `hops`
  is the path's length beyond it (0 at the far end). A second accept, an
  accept from the side that opened, or data from the accepter before
  its accept is a protocol error (`ErrFrame`). Accept for an unknown sid
  is ignored.
- **Abort (9)**: body exactly 17 + sid_len + msg_len, the last 8 bytes
  the reset's count (section 5). `kind` 0 is a
  refusal: the accepter's answer instead of an accept (once; after an
  accept it is a protocol error); kind 1 a reset, from either side at
  any time. `code`: 0 unspecified, 1 refused (no accept function, no
  room), 2 draining, 3 hop limit, 4 no route, 5 connection lost, 6
  timeout, 7 drain deadline; 8-1023 reserved; 1024 and up the
  application's. `hops`: the joins the abort crossed, 0 when the sender
  is its origin. `msg` UTF-8, at most 1024. An abort ends the session
  as close code 2 does; for an unknown sid it is ignored.
  A hop that reads a reset (close code 2 or abort) of one side of a join
  whose peer sent no FIN first sends its abort to the other side at once,
  ahead of the bytes it has not passed on yet, with the count of every
  byte that side gets; it then passes those on as that side's credit
  allows. A reader that reads slowly or never learns of the reset at
  once and still reads the whole prefix. A hop whose copy ends before
  the last counted byte (its own side's connection ended with the rest)
  sends a second abort counting the bytes it sent, so the reader's reads
  end after them with the error instead of waiting (QUIC: a later
  RESET_STREAM_AT lowers the reliable size).

Data before the answer is allowed from the opener (no round trip per
hop) and uses its credit; toward a refused session it is discarded.
A side refuses an open it does not take with an abort refuse (code 1, or
2 after a GOAWAY).

## 13. End acknowledgement (`FeatureEndAck`)

On every connection (bit 2 is required: section 6) a half close (close code 1) is
acknowledged once the far end's program took the stream it ends, so a
sender that waits for the acknowledgement knows the far end's program
read every byte and the end, across joins (`spec/RelayedClose.tla`
ReadTruth).

- **Endack (11)**: body exactly 1 + sid_len (sid_len, sid). A far end
  (a side that does not join the session onward) sends it once for a
  session whose peer half-closed it (close code 1), when its reader took
  that close (the read after the last byte: end of stream), or when it
  closes the session (code 0) after reading every byte; never at the
  close's receipt alone, after which its program may still fail (link
  v0.14.0 and earlier sent it at receipt: the waiting side accepts both).
  It sends none for a session it reset or that failed before, nor at a
  close with bytes unread. For an unknown sid it is ignored.
- **Joins.** A side that joins the session to another (section 12's hop)
  sends the endack only once the end it passed on was acknowledged there
  (the onward endack), or, onto a plain TCP conn, once its
  kernel acknowledged the FIN (TCP_INFO: Linux tcpi_bytes_acked covers
  the FIN; macOS state FIN_WAIT_2 or TIME_WAIT); where the kernel cannot
  tell, the hop sends no ENDACK and aborts the session. A join whose onward peer closed
  the session (code 0) before acknowledging the end, or whose onward
  side failed, resets the session instead (code 2, also once both half
  closes passed): the end was never taken there.
- **The waiting side.** A sender's wait for the endack ends with it, or
  with an error: a close code 0 from the peer without the endack before
  it (the peer closed the session before the half close reached it: a far
  end acknowledges what its reader took before it closes, so the end is
  not known delivered, as a TCP close with data unread is an RST), close code
  2, an abort, or the connection's end. It gives up (and resets the session) once nothing of
  the session was acknowledged (no window update) for its idle bound,
  30 s: pings are no progress. A leaving connection (section 9) closes
  only once no endack is awaited, within its drain deadline.

Prior art: SSH's channel close is answered by the peer's close (RFC 4254
section 5.3); here the answer travels hop by hop as Chaining's accept does.


## 14. Reserved for the layers above

link carries what the program above it puts in these fields and never
interprets it; a future link version keeps them as they are:

| what | the application's | link's |
|---|---|---|
| hello auth_method (section 2) | 128-255 | 0-2; 3-127 reserved |
| hello auth | every byte: link passes method and auth to `Authenticator.Verify` unread | its length (at most 4096) |
| open and chain-open header (sections 4, 12) | every byte | its length (at most 65536) |
| session data | every byte | framing and credit |
| abort code (section 12) | 1024 and up (`CodeApp`) | 0-1023 |
| session ids (section 5) | ids that begin with `_`: link never picks one | uvarint ids |

Everything else is link's: feature bits 4-31, frame types 12-255,
close codes 3-255, goaway reason codes 9-255, and versions above 2.
A program that needs more of the wire than this table gives it carries
it inside a session.

**Authentication is opaque.** link checks no credential itself: the
`Authenticator` the program configures does (`Config.Auth`), and the
stream under link protects the hello (section 1). A hello that passes
section 2's checks is bound or refused on its answer alone (status 0
or 1).

**Credentials larger than the hello.** The hello's auth is at most
4096 bytes (`MaxAuth`), so that a listener reads a bounded hello before
it knows who is dialling. A dialer whose `Authenticator` returns more
fails before it writes a byte (`TestClientRefusesAuthPastMaxAuth`). A
larger credential (a capability token, a certificate chain) travels
after the hello: the hello carries a short reference to it or nothing,
and the layer above sends the credential in a session once the
connection is bound (as its header or its first bytes) and checks it
before it serves that session. That exchange is the layer above's
protocol, not link's.
