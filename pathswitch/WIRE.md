# pathswitch wire format

The bytes `github.com/nfltr/link/pathswitch` puts on each stream (epoch)
of a session. pathswitch is a module of its own and stays v0 (outside
link's v1 promise); test vectors for every frame are in
[`testdata/wire_vectors.json`](testdata/wire_vectors.json)
(`TestWireVectors`). The protocol (who sends what, when) is `doc.go` and
`spec/DirectPath.tla` in link.

## Frames

One type byte, then unsigned varints (LEB128,
`encoding/binary.AppendUvarint`), except OPEN's flags, one byte.

| type | name | body | rules |
|---|---|---|---|
| `D` (0x44) | DATA | len, payload | len 1 to 16384 |
| `K` (0x4b) | ACK | n | the peer holds every position below n |
| `O` (0x4f) | OPEN | epoch, rcvd, flags(1), token_len, token | token at most 256 bytes; no flag is defined: any bit set is a protocol error |
| `R` (0x52) | RESUME | n | the server holds every position below n |
| `E` (0x45) | END | n | the sender's last byte is n-1 (its END is position n) |
| `X` (0x58) | ABORT | n | the session's reset, after the sender's bytes below n (its count of them, link's counted reset: link WIRE.md section 5); a receiver holding any other count (n, or n-1 after the sender's END) has a protocol error |

Any other type, a DATA of 0 or over 16384 bytes, an OPEN with a flag set
or a token over 256 bytes is a protocol error (`ErrProtocol`): the
reader ends the stream. Positions count bytes from the session's start,
and the END as one more.

A sender keeps at most 64 MiB (67108864 bytes) unacknowledged: a DATA that
takes the receiver further past the last count it sent (ACK, OPEN's rcvd,
RESUME) is a protocol error, which bounds what a peer makes the other end
hold on one stream.

The end semantics are relayed sessions': every byte accepted before a
non-abort close reaches the peer before the peer sees the end; a reset
comes only from a flagged abort or a failure; both ends terminate.

## Versions (decision, 2026-11-20)

The wire carries no version field, and none is added in v0. The caller
already names what a stream carries before pathswitch reads it (nf1: the
client's first byte after the open's answer marks a framed session, a
re-attach or a control exchange, relay `client/agent/direct_nf1.go`), so a new pathswitch
wire is a new mark there, chosen before the first OPEN, as link
negotiates its own wire in the hello. Inside the wire the
extension point is OPEN's flags: a reader refuses any bit, so a client
sets a new bit only toward a server whose caller announced it.
(2026-12-22: bit 0, the client's reset, is gone: an aborting client
opens a stream as any other and sends the rest of its bytes and its
counted ABORT on it; no released peer read it, so the wire changed
directly.)
Rejected: a version byte in OPEN. A server that does not speak a version
could only refuse it after the client sent its OPEN, the same round trip
the caller's negotiation already pays, and every frame after OPEN would
still need the caller to agree. pathswitch v1 freezes this table and
these vectors.
