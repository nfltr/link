<p align="center"><img src="docs/logo.svg" width="96" alt="link"></p>

# link

`github.com/nfltr/link` multiplexes many byte-stream sessions, each a
`net.Conn` with its own flow control, over connections you dial and secure
(plain TCP, TLS, mutual TLS). A slow reader stalls only its own session,
a dead peer is noticed within a bound you pick, and the main module
imports only the Go standard library (Apache-2.0).

Over TCP a lost packet still delays every session on that connection,
because TCP delivers in order. [`quiclink`](peerlink/quiclink/README.md)
avoids that: the same interface over QUIC, each session on its own stream.

It is for Go programs that run many streams between two endpoints (proxies,
tunnels, relays, RPC fabrics) and want per-stream backpressure and bounded
dead-peer detection without building them. **Status:** pre-1.0
([Status and compatibility](#status-and-compatibility)). **In the nfltr
stack:** link is the bottom layer. [nfltr/relay](https://github.com/nfltr/relay)
(SDK and protocol) carries its agent data plane on link,
nfltr-relay is the relay that
speaks it, and [nfltr](https://nfltr.xyz) is the product on top; link stands
alone and does not import any of them. **Docs:** this file, [WIRE.md](WIRE.md),
[the contract](docs/spec/link.md) (what link guarantees and how it fails),
[docs/](docs), [CHANGELOG.md](CHANGELOG.md). **Checks:** `make ci`
([Checks](#checks)).

## Quick start

Two peers in one program: `a` dials `b` over plaintext TCP, then each
opens a session to the other on that one connection. It needs Go 1.25 or
later (`go.mod`; quiclink 1.26). Run it with
`go run github.com/nfltr/link/examples/quickstart@latest`, or save it as
`main.go` in a module of your own (`go get github.com/nfltr/link@latest`):

```go
// Command quickstart runs two peers, a and b, in one process: a dials b
// over plaintext TCP, then each opens a session to the other on that one
// connection.
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"github.com/nfltr/link"
	"github.com/nfltr/link/peerlink"
)

func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}

	// b listens. NameAuth: each peer sends its name and is known by it
	// (a trusted network only; see docs/recipes.md for mutual TLS).
	b, err := peerlink.New(peerlink.Config{
		Listener: ln,
		Link:     link.Config{Auth: link.NameAuth("b")},
	})
	if err != nil {
		log.Fatal(err)
	}
	go b.Serve(reply("b"))

	// a dials b, and keeps a connection to it (Connect) so that b can
	// open sessions to a as well.
	a, err := peerlink.New(peerlink.Config{
		Link:    link.Config{Auth: link.NameAuth("a")},
		Connect: []string{"b"},
		Dial: func(ctx context.Context, peer string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", ln.Addr().String()) // peer is "b"
		},
	})
	if err != nil {
		log.Fatal(err)
	}
	go a.Serve(reply("a"))

	// b first: it waits for a's connection, which a.Serve dials (Connect)
	// once it takes sessions. An a.Open before a.Serve ran would dial it
	// first, and b's session on it would be refused ("not serving").
	fmt.Println(ask(b, "a")) // b opens a session to a, on the connection a dialled
	fmt.Println(ask(a, "b")) // a opens one to b

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = a.Drain(ctx)
	_ = b.Drain(ctx)
}

// reply serves each session a peer opens: it reads the request and
// answers it.
func reply(me string) func(peer string, header []byte, s peerlink.Session) {
	return func(peer string, header []byte, s peerlink.Session) {
		defer s.Close()
		req, _ := io.ReadAll(s) // until the opener's CloseWrite
		fmt.Fprintf(s, "%s got %q (%s) from %s", me, req, header, peer)
	}
}

// ask opens a session to peer, sends a request and reads the answer.
func ask(l peerlink.Link, peer string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := l.Open(ctx, peer, []byte("greeting"))
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	if _, err := io.WriteString(s, "hello"); err != nil {
		log.Fatal(err)
	}
	// The peer reads io.EOF after "hello"; this side can still read.
	if err := s.CloseWrite(); err != nil {
		log.Fatal(err)
	}
	answer, err := io.ReadAll(s)
	if err != nil {
		log.Fatal(err)
	}
	return string(answer)
}
```

It prints:

```
a got "hello" (greeting) from b
b got "hello" (greeting) from a
```

In two processes, one runs `b`'s half (`net.Listen`, a Node with
`Listener`, `Serve`) and the other `a`'s (a Node whose `Dial` reaches
`b`'s address, with `Connect: []string{"b"}`, and `Serve`: `b` opens
sessions to `a` only on the connection `Connect` keeps up, and only
`Serve` takes them); either then opens sessions to the other.
[examples/twoproc](examples/twoproc/main.go) does that:

```
go run github.com/nfltr/link/examples/twoproc@latest -role b &   # listens on -addr (127.0.0.1:7000)
go run github.com/nfltr/link/examples/twoproc@latest -role a     # dials it; exits once both sessions ran
kill %1
```

For mutual TLS ([examples/mtls](examples/mtls/main.go)), gRPC or HTTP
over a link, liveness, draining, reconnects and metrics, see the
[recipes](docs/recipes.md).

## Chaining

Since v0.10.0 sessions join end to end: a path `origin -> hop -> ... ->
far end`, each arrow a connection of its own (its own TLS, liveness and
credit). `link.Forward(route, cfg)` is an accept function that makes a
`Mux` (or `Pool`) a hop: your `Route` opens the next leg (on any `Mux`,
`Pool` or peer you choose), Forward passes the far end's answer back and
splices the two sessions, holding no goroutine while
they are idle. Where both ends of a connection announce `FeatureChain`
(every v0.10.0 side does; WIRE.md section 12), each open is answered:
`Session.Answered` returns nil only once the far end accepted
(`Accept`, or its first write), or the `*link.Abort` of a refusal
(`Refuse(code, msg)`) or reset (`AbortWith(&link.Abort{Code: code, Msg: msg})`): its `Code` (link's
below `CodeApp`, yours from it), its `Msg`, and `Hops`, which hop it came
from (0: your peer). A dead hop reaches the origin as `CodeConnLost` from
the hop before it; a draining hop refuses new opens (`CodeDraining`)
while what it joined finishes, and cuts the rest at its deadline
(`CodeDrainDeadline`); a routing loop stops at `ForwardConfig.MaxHops`
(`CodeHopLimit`). A peer that does not announce
`FeatureChain`, `FeatureEndAck` and `FeatureGrow` (a link before v0.14.0) is
refused at the handshake (`ErrHandshake`).

```go
// ExampleForward joins two links end to end: the origin opens through a
// forwarding hop to a far end, which answers each open; the origin reads
// the answer (accepted, with the path's length, or a typed refusal
// saying which hop and why) before it trusts the session.
func ExampleForward() {
	o, h1 := bind(link.NoAuth) // origin -> hop
	h2, f := bind(link.NoAuth) // hop -> far end

	// The far end: an echo, or a refusal with the application's code.
	go link.NewMux(f).Serve(func(header []byte, s *link.Session) {
		if string(header) != "echo" {
			_ = s.Refuse(link.CodeApp+1, "no such service")
			return
		}
		_ = s.Accept()
		_, _ = io.Copy(s, s)
		_ = s.CloseWrite()
	})

	// The hop: every session goes on to the far end (the Route decides
	// where; Forward answers, joins and holds no goroutine while idle).
	onward := link.NewMux(h2)
	go onward.Serve(nil)
	go link.NewMux(h1).Serve(link.Forward(func(ctx context.Context, in *link.Session) (*link.Session, error) {
		return onward.Open(ctx, in.Header())
	}, link.ForwardConfig{}))

	// The origin.
	m := link.NewMux(o)
	go m.Serve(nil)
	defer m.Close()
	s, _ := m.Open(context.Background(), []byte("echo"))
	_, _ = io.WriteString(s, "hello") // before the answer: no round trip per hop
	_ = s.CloseWrite()
	if err := s.Answered(context.Background()); err != nil {
		panic(err)
	}
	reply, _ := io.ReadAll(s)
	fmt.Printf("%s, %d hop(s) beyond the peer\n", reply, s.PathLen())

	r, _ := m.Open(context.Background(), []byte("ftp"))
	var a *link.Abort
	if errors.As(r.Answered(context.Background()), &a) {
		fmt.Printf("refused %d hop(s) beyond the peer: code %d, %s\n", a.Hops, a.Code-link.CodeApp, a.Msg)
	}
	// Output:
	// hello, 1 hop(s) beyond the peer
	// refused 1 hop(s) beyond the peer: code 1, no such service
}
```

Over any `peerlink.Link` (a `Node`, quiclink, a mix):
`node.Serve(peerlink.Forward(route, cfg))` for a hop, `peerlink.Join(a,
b)` to splice any two conns (a session and the TCP connection to its
target at the far end, or a client's local connection), and the
`peerlink.ChainSession` interface for the answers (quiclink
negotiates them with ALPN `peerlink-chain-endack`). Every hop's `Observer`
gets `Hop` events (opened, answered with its latency, ended with bytes
each way) carrying the origin's trace id.

Bytes in flight per session and direction, for a far reader that reads
nothing, are bounded by the links' windows as they may grow plus one
256 KiB write batch per hop: 7.5 MiB over three links at the defaults
(`Window` 1 MiB, `WindowMax` 16 MiB), so a stuck far reader stalls only
its own session. From the far end back, with c what a link's reader took
(0 at the far reader): its window W doubles (up to `WindowMax`) only while
c > S - w/2 (S the sizes it has had, summed; w the current one: a whole
window received since it last grew, less than half unread); it then holds
at most w unread, and the hop before it took at most c + w + 256 KiB. At the
defaults the far link stays at 1 MiB, the middle one reaches at most
2 MiB, the first at most 4 MiB: 7 MiB + 2 x 256 KiB (`internal/chainbound`
computes it for any links, `Window` and `WindowMax`). With fixed windows
(`WindowMax` = `Window`) it is links x W + hops x 256 KiB (3.5 MiB). Up to
v0.14.5 this said 3.5 MiB at the defaults, which window growth (v0.14.0)
broke (CHANGELOG). Guards: `TestChainBoundDefaults`, `TestSimChainBound`,
`TestChainStalledFarReader`, the soak's chain-3hop. Hops are transports: a hop sees the header, the bytes
and the answers and can forge them; encrypt end to end inside the
session (TLS with a pinned certificate) where that matters
([SECURITY.md](SECURITY.md)). The design is
[docs/design/chaining.md](docs/design/chaining.md).

Measured (Apple M5, TCP loopback, in process):

| Forward hops | links | MB/s, 1 session | MB/s, 32 sessions | 64 B echo round trip, µs | Open -> Answered, µs |
|---:|---:|---:|---:|---:|---:|
| 0 | 1 | 1,812 | 1,922 | 55 | 27 |
| 1 | 2 | 2,433 | 1,708 | 205 | 55 |
| 2 | 3 | 1,256 | 2,434 | 321 | 112 |
| 4 | 5 | 1,725 | 1,173 | 505 | 220 |

Medians of three runs (`go test -run '^$' -bench BenchmarkChain -benchmem -count 3`;
8 MiB per session; a shared host, load average 14-26 on 10 CPUs, so the
spread between runs is wide). A joined session at rest held
0 goroutines and about 7.0 KiB of heap for its three
sessions and joint (origin, one Forward hop, far end; `TestChainIdleCost`
logs both for 200 sessions and fails above one goroutine per 20). In-flight bytes for a stalled far reader stay within the
links' windows as grown plus 256 KiB per hop (`TestChainStalledFarReader`).

## Performance

One connection, in process, Apple M5 (10 CPUs), v0.10.9 against v0.10.8,
medians of 8 alternating runs on a shared machine
([docs/performance.md](docs/performance.md) has every cell, the method
and each optimization):

| message | sessions | TCP MB/s | TLS 1.3 MB/s | allocations per message |
|---:|---:|---:|---:|---|
| 64 B | 1 | 23 -> 32 | 21 -> 28 | 2 -> 0 |
| 64 B | 8 | 56 -> 335 | 160 -> 295 | 2 -> 0 |
| 1 KiB | 8 | 676 -> 1,180 | 694 -> 884 | 2 -> 0 |
| 4 KiB | 1 | 1,465 -> 1,946 | 993 -> 1,402 | 1 -> 0 |
| 64 KiB | 8 | 7,557 -> 7,953 | 2,951 -> 3,003 | 1 -> 0 |
| 1 MiB | 1 | 8,834 -> 9,701 | 2,940 -> 2,915 | 20 -> 0 |

The 64 KiB and 1 MiB rows differ within the noise of a shared machine.
A 64-byte echo on a held session takes 20 µs (p50) either way. Per
message: one data frame (up to 64 KiB), at most one write of the
connection (fewer when sessions share a write), and the receiver reads
the connection about once per burst of small frames (v0.10.8: three
reads per frame). An idle session holds no goroutine, and an idle
connection no pooled buffer. `TestSteadyStateAllocs` and
`TestFramesAndReadsPerMessage` fail if an allocation, a frame or a read
comes back onto that path; `scripts/perf.sh ab OLD NEW OUT` compares two
refs.

## Liveness and deadlines

**Liveness is per link.** A connection pings once nothing arrived for its
`Interval` (or nothing was sent for it: a side that only receives still
pings, so its peer hears from it) and is dead once nothing arrived for `Interval + Timeout`
(`link.ErrDeadPeer`), so an idle connection costs a few bytes whatever
its session count: an idle link carried 156 bytes in 20 s with one
session open on it and 208 with 500 (measured below). Set a preset on the
dialer ([choosing one](docs/recipes.md#choosing-a-liveness-preset)); a
listener with none of its own adopts the dialer's. On a chain each link
keeps its own: when a link in the middle dies, the hops beside it notice
within that link's bound and abort both ways with `CodeConnLost`, so both
ends read a `*link.Abort`, never a clean EOF, within that bound plus one
trip along the chain (`Example_deadMiddleHop`). A hop's drain does the
same at its deadline with `CodeDrainDeadline`.

**Deadlines are each side's own; link carries none from hop to hop.**
`Answered(ctx)` (or `Pool.Open(ctx, ...)`, `Node.Open(ctx, ...)`) bounds
the open across every hop. `SetReadDeadline` and `SetWriteDeadline` are
local, as on a `net.Conn`. A side that gives up calls `Abort` (or
`Close`), which reaches the far end through every hop as a typed
`*link.Abort`. A `Forward` hop sets no read deadline and no idle limit; a
write deadline set on a spliced session aborts both sides with
`CodeTimeout`, and `ForwardConfig.AnswerTimeout` refuses an open whose
onward answer is late (`CodeTimeout`, with the hop). Where the far end
needs the caller's budget, send it in the header, as gRPC sends
`grpc-timeout` in band:

```go
// Example_deadlines: link carries no deadline value from hop to hop.
// The origin bounds the open across every hop with Answered's context,
// sets its own read deadline (local, as on a net.Conn), sends its budget
// in the header where the far end needs it, and propagates its giving up
// with Abort, which reaches the far end through the hop as a typed
// *link.Abort.
func Example_deadlines() {
	gaveUp := make(chan error, 1)
	m := chain3(func(header []byte, s *link.Session) {
		budget, _ := time.ParseDuration(string(header)) // the origin's budget, if the far end needs it
		_ = s.Accept()
		_ = s.SetReadDeadline(time.Now().Add(budget)) // the far end's own deadline
		_, err := io.Copy(io.Discard, s)              // works, never answers
		gaveUp <- err
	}, nil, link.Liveness{})
	defer m.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := m.Open(ctx, []byte("5s"))
	if err != nil {
		panic(err)
	}
	if err := s.Answered(ctx); err != nil { // the open, across every hop, within ctx
		panic(err)
	}
	stop := context.AfterFunc(ctx, func() { _ = s.AbortWith(&link.Abort{Code: link.CodeApp + 1, Msg: "caller gave up"}) })
	defer stop()

	_ = s.SetReadDeadline(time.Now().Add(200 * time.Millisecond)) // this side only
	_, err = s.Read(make([]byte, 1))
	fmt.Println("origin read:", errors.Is(err, os.ErrDeadlineExceeded))
	cancel() // give up: Abort, both ways along the chain

	var a *link.Abort
	if errors.As(<-gaveUp, &a) {
		fmt.Printf("far end: code %d, %d join(s) away: %s\n", a.Code-link.CodeApp, a.Hops, a.Msg)
	}
	// Output:
	// origin read: true
	// far end: code 1, 2 join(s) away: caller gave up
}
```

link adds no deadline field of its own: the application's protocol
already carries one where it needs it (gRPC, HTTP), a wall-clock deadline
would need hops to agree on time or subtract their own delay, and the
case that matters, a side giving up, already reaches every hop as an
abort.

What per-link liveness cannot see: a process that is stuck while its
connection still answers pings (only a deadline finds it); a plain TCP
connection beyond the chain, such as the one a far end dials to its
target, which has TCP keepalive only; and a reader that stopped reading,
which flow control bounds instead (it stalls its own session only).
Measured with `LivenessDefault` (dead after 15 s) on every link of
origin -> hop -> hop -> far end, the middle link black-holed (both TCP
connections kept, every byte dropped): the origin read `CodeConnLost`
after 14.0 s and the far end after 15.0 s, each from the hop beside the
dead link (`Hops` 0); [docs/design/chaining.md](docs/design/chaining.md)
says how.

## Which API

| you want | use |
|---|---|
| sessions between named peers over TCP or TLS: **start here** | `peerlink.Node` ([peerlink](peerlink/README.md)) |
| the same over QUIC (UDP), surviving address changes | `quiclink.Node` ([peerlink/quiclink](peerlink/quiclink/README.md), a module of its own) |
| gRPC or HTTP served over a link | `peerlink.Listener` ([recipes](docs/recipes.md#grpc-over-a-link)) |
| code that works with any of these, and tests that check them | the `peerlink.Link` interface; `peerlinktest.Run` (the conformance suite) |
| advanced: your own connection management | `link.Pool` (connections to one peer), `link.Mux` (sessions on one connection), `link.Client`/`link.Server` (the handshake) |
| advanced: your own receive loop or transport | `link.Conn` (frames), `link.Credit` (per-session flow control) |

Constructors check their configuration and name the field to fix
(`peerlink.New`, `link.NewPool`, `link.Config.Validate`); a zero
`link.Config` is valid for a dialer, and a listener needs `Auth`. Each package's documentation (`go doc`, or
[pkg.go.dev](https://pkg.go.dev/github.com/nfltr/link)) has an Example for
each common use.

## What a session guarantees

What your code may rely on, for the sessions of one connection between two
link peers (`Mux`, and so `Pool`, `Node` and `peerlink.Link`, which carry
sessions on such connections). `spec/LinkSession.tla` states each line as
a formula, and TLC checks that the protocol as the code implements it
(`spec/Link.tla`) never breaks one ([spec/README.md](spec/README.md),
"The session interface").

| guarantee | what it means for you |
|---|---|
| ordered | a Read returns the peer's bytes in the order it wrote them, none lost, repeated or skipped while the session lives |
| credited | the bytes the peer wrote that your reader has not taken are at most your window (`Config.Window`): a slow reader holds back its own session's writer and no other session |
| half close | after `CloseWrite` nothing more of yours is sent; the peer reads `io.EOF` only after every byte you wrote before it, and you keep reading the peer's bytes |
| typed ends | a reader learns how the peer's side ended: `io.EOF` (its `CloseWrite` or `Close`), `ErrReset` or `*Abort` (its `Reset` or `Abort`), `link.ErrConnClosed` (the connection ended: a dead peer, the network, the peer's process). A reset never reads as `io.EOF`, nor a lost connection |
| GOAWAY | once either side sent GOAWAY, `Open` returns `ErrGoAway` (the open is refused, never half done); sessions already open finish |
| ids | a session id is never reused on its connection: a late frame never reaches a newer session |
| dead peer | a silent peer is reported (`ErrDeadPeer`) within Interval + Timeout + twice the lateness of the process's timers after its last frame; a peer that answers within Timeout never is (`spec/Liveness.tla`, "Liveness and deadlines") |
| no protocol error | two link peers never end their connection with `ErrFrame` or `ErrCredit` |

Not guaranteed: that the peer's application read your bytes when the
session ended at your side. `CloseWrite` on both sides ends the session
once the peer's FIN arrived, while your last bytes and your FIN may still
be on their way; if the connection dies then, the peer reads
`ErrConnClosed` and your side saw a clean end, as with TCP's close. If
you need to know, wait for an answer from the peer's application (a
reply, or the window updates `OnGrant` reports as its reader takes your
bytes).

## Errors

Test errors with `errors.Is` (or `errors.As` for `*link.VersionError`);
the messages name what to change.

| error | where you see it | what it means | what to change |
|---|---|---|---|
| `link.ErrHandshake` (wraps the network's error) | `Open` (dialing), `Client`, `Server` | the hello or its reply did not arrive whole: the other end closed or timed out, is not link, speaks TLS where this end does not, or TLS refused a certificate | TLS on both ends or neither; the address of a link listener; the certificates (the CA each end trusts, the names, expiry), as the message says |
| `link.ErrRefused` | `Open` (dialing), `Client` | the listener's Authenticator refused the dialer's credential | the dialer's `Config.Auth`: what the listener accepts (`CertAuth`'s certificate, the token) |
| `link.ErrAuth` (wraps `Verify`'s error) | `Server` | this listener refused a dialer | the reason it wraps; the dialer's credential or this `Config.Auth` |
| `link.ErrVersion`, `*link.VersionError` | `Client`, `Server` | the peer speaks another wire version | upgrade the older end (every release since v0.5.0 speaks version 2) |
| `link.ErrDeadPeer` (a `net.Error` with `Timeout()` true) | session reads, `Mux.Serve`, `Observer.ConnDown` | nothing arrived for the liveness bound: the peer or the path died | nothing, if it did; else a preset with a longer bound for a path that goes silent (`LivenessNAT`, `LivenessMobile`) |
| `link.ErrGoAway` | `Mux.Open`, `Pool.Open` | the connection is going away (a drain) | open on another connection (`Pool` and `Node` do) |
| `link.ErrFull` | `Open` | the peer's most sessions at once are open | close sessions sooner, raise the peer's `Config.MaxSessions`, or allow more connections (`Pool.Max`) |
| `peerlink.ErrDraining` | `Node.Open` | this Node is draining | nothing: it is shutting down |
| `peerlink.ErrPeerUnreachable` (and the context's error) | `Node.Open` without `Dial` | no connection from that peer before the context ended | the peer's name (the error lists the connected ones); that peer's `Connect` and `Dial`; a longer context |
| `link.ErrReset` | session reads | the peer reset the session | the peer's reason |
| `*link.Abort` (`errors.As`), `link.ErrOpenRefused`, `link.ErrReset` | `Session.Answered`, session reads (`FeatureChain`) | the far end (or the hop `Hops` says) refused the open or reset the session, with a `Code` and a `Msg` | what the code says: `CodeDraining` open elsewhere, `CodeHopLimit` a routing loop, `CodeConnLost` a hop's connection died, `CodeApp`+ the application's own |
| `link.ErrConnClosed` (wraps why: `ErrDeadPeer`, the network's error) | session reads; writes return `io.ErrClosedPipe` wrapping it | the connection closed under the session | open a new session (`Pool` and `Node` redial) |
| `link.ErrEndAckIdle` | `Session.CloseWriteSync` | the far end acknowledged nothing of the session for 30 s: it is mute or stuck (the session is reset) | the far end's reader; a peer that holds an end (`HoldEndAck`) must call `AckEnd` |
| `link.ErrDrainDeadline` | session reads, on the side that drained | `Mux.Drain`'s context ended with the session still open | a longer drain context, or end the session first |
| `link.ErrFrame`, `link.ErrCredit` | `Mux.Serve` | the peer broke the wire protocol | a peer that is not link, or a bug: please report it |
| a message naming a field | `peerlink.New`, `link.NewPool`, `Validate`, `Client`, `Server` | a configuration that cannot work | the field it names, as it says |
| `io.EOF` | session reads | the peer ended its writes on purpose (`CloseWrite`, `Close`) | nothing: the normal end |
| `os.ErrDeadlineExceeded` | session reads | the read deadline passed | nothing, or a later deadline |

quiclink adds its own codes (`quiclink.Code*`, in the QUIC errors its
sessions read).

## Finding misuse: linkvet and debug mode

[linkvet](linkvet/README.md) (`github.com/nfltr/link/linkvet`, a module
of its own) is a `go vet` tool: a session some path leaves open (one
`Open` returns, or the one an accept handler is given), a read loop with
no deadline and no cancel path, a write after `CloseWrite`, an `Open`
given `context.Background()`, and five checks for gRPC clients (apps
behind the connect sidecar):

```
go install github.com/nfltr/link/linkvet/cmd/linkvet@latest
go vet -vettool=$(command -v linkvet) ./...
```

Debug mode is a build tag, `linkdebug`; a build without it carries
nothing of it (no field in a `Session`, no call: the hooks sit behind a
constant the compiler drops; `TestDebugOffAddsNothing`, and
`BenchmarkLatency`/`BenchmarkThroughput` against v0.10.11: the same ns/op
within noise, 0 allocs/op both). With it (`go test -tags linkdebug ./...`,
or `go build -tags linkdebug`), link reports on stderr:

| report | means |
|---|---|
| `session 3 (header "x") opened and garbage-collected, never closed`, with the stack that opened it | this side never called `Close`, `CloseWrite`, `Reset` or `AbortWith` (a session `peerlink.Join` or `Forward` took counts as closed) |
| `concurrent Reads on session ...` (or `Writes`), with both stacks | two goroutines in `Read`/`WriteTo` (or `Write`) of one session at once. Two `Read`s (or writes) are safe: each byte goes to one reader, or out once, but their bytes interleave. A `WriteTo` (or a join) beside a `Read` is not: it takes the session's bytes for itself (the `Session` doc), and the two can hand the same bytes out twice |
| `session ... and open 30s with no Read or Write`, with the stack that opened it | with `LINKDEBUG_IDLE=30s` (any duration): a session open that long with no IO, once each; the leak a collector cannot see, since the Mux holds every session until it ends |

Each Read and Write records a stack in this mode: for tests and
debugging, not production.

We run both on ourselves: nfltr/relay, the relay server and nfltr have a
`make check-linkvet`, a CI step (fails on a finding outside tests that
their allow-list does not list with a reason, and on a stale entry), and
nfltr/relay and the relay server run their tests with `-tags linkdebug`
(`make test-linkdebug`, in `make check`), failing on any report.

## Packages

| package | what |
|---|---|
| `link` | `Client`/`Server` (the hello, an `Authenticator`'s credential, `Config`, `Observer`), `Conn` (frames, write coalescing, OPEN/CLOSE, ping liveness, GOAWAY), `Credit` (per-session flow control, also over a caller's own transport), `Mux` and `Session` (sessions as `net.Conn`s), `Pool` (several connections per peer, growth, backoff, make-before-break drain), `Liveness` and its presets |
| `link/peerlink` | a transport-neutral API for sessions between peers (`Link`: `Open`, `Serve`, `Drain`), its contract, `Node` (an implementation over `Pool` and `Mux`) and `Listener` ([peerlink/README.md](peerlink/README.md)) |
| `link/peerlink/peerlinktest` | the contract's conformance suite (`Run`) and the fault-injecting `Proxy` (TCP) and `UDPProxy`, for any implementation |
| `link/examples/quickstart` | the quick start above |
| `link/linkvet` | `go vet` checks for code using link, and for gRPC clients (a module of its own, `make check-linkvet`; [linkvet/README.md](linkvet/README.md)) |

`peerlink/quiclink` (a module of its own,
`make check-quiclink`) implements `peerlink.Link` over QUIC streams and passes the
suite in both directions; its connections survive the dialler's address
changing ([peerlink/quiclink/README.md](peerlink/quiclink/README.md)).

Wire format version 2 is specified in [WIRE.md](WIRE.md), with test
vectors for every message (`testdata/wire_vectors.json`);
`testdata/v2_session.golden` holds a recorded session (and
`testdata/v2_chain_session.golden` one with `FeatureChain`). Every release is
tested against them, byte for byte.

## Checks

`make check`: build, vet, tests with `-race` (the Examples, and
`TestDocCodeBlocksAreCompiled`: every Go block in the Markdown here is a
verbatim excerpt of a Go file, so a doc cannot rot), `fuzz-short` (every
decoder, `FUZZTIME` each, default 10s), gosec, semgrep (docker),
govulncheck. `make check-api`: the exported API against the latest
release, with [apidiff](https://pkg.go.dev/golang.org/x/exp/cmd/apidiff);
the changes must be the ones listed in `api/` (an API change is never
an accident); `TestAPIGolden` (in every `go test`): the exported
declarations of every public package equal `api/exported.txt`. `make check-quiclink`: the QUIC
implementation's module; `make check-soak`: the soak module builds
and vets; `make check-linkvet`: linkvet's tests, then its checks over
link's own packages; `make test-linkdebug` (in `check`): debug mode's
tests. `make ci` (alias `check-all`) runs every one of them: the steps
`.github/workflows/check.yml` runs on a push, read from that file
(`scripts/ci.sh`). CI is `make ci`, not GitHub Actions: the maintainer runs it on their
machine before each push to main or a tag (`scripts/ci.sh` records each
clean-tree run's result), and `make hooks` installs a pre-push hook that
checks each pushed commit's author and refuses a push to main or a tag
whose commit has no green `make ci` result (bypass
`NFLTR_CI_BYPASS=<reason>`, logged). The
workflow still runs on GitHub as an extra signal, and every fuzz target
for 5 minutes weekly. `make fuzz-long FUZZTIME=30m`
is the long fuzz run ([FUZZING.md](FUZZING.md)).

A TLC run whose inputs did not change is not checked again:
`scripts/cicache.sh` keys each by the sha256 of what it reads (config,
models, jars, arguments) and replays a stored pass (`CICACHE=off`
disables it, `CICACHE_VERIFY=1` reruns every hit and fails on a different
verdict; `make test-cicache` is its soundness test).

## Status and compatibility

The latest release is the newest `vX.Y.Z` tag
([tags](https://github.com/nfltr/link/tags)); [CHANGELOG.md](CHANGELOG.md)
lists the changes. link is pre-1.0 and follows [semantic versioning](https://semver.org)
as Go modules do for v0:

- **The wire** is the stronger promise: version 2 ([WIRE.md](WIRE.md)) is
  held byte for byte by its test vectors and golden recording. A change
  to it is a new wire version, negotiated in the hello, and announced in
  the changelog; feature bits add optional frames without one.
- **The Go API** may change in a minor release (v0.x.0), with the change
  and its migration in the changelog; a patch release (v0.x.y) never
  removes or changes an exported name. Removals are announced a minor
  release ahead where possible.
- **Behaviour** that the docs state (bounds, errors to test with
  `errors.Is`, the peerlink contract) changes only in a minor release,
  except to fix a bug, which the changelog flags.
- `peerlink/quiclink` and `pathswitch` are modules of their own,
  versioned on their own (`<dir>/vX.Y.Z`). They stay v0: quiclink until
  its transport's module is v1 (its API exposes quic-go's types),
  pathswitch until its wire is (`pathswitch/WIRE.md`).
- **Interfaces** that link calls (`Observer`) may gain methods in minor
  releases; implementations embed `NopObserver`, which the compiler
  requires. Interfaces that callers call (`peerlink.Link`,
  `peerlink.Session`, `Authenticator`) never change: new capabilities
  arrive as optional interfaces.
- `peerlinktest` may add checks in minor releases.
- **Go version**: each module's `go` directive is its floor, the lowest
  Go that builds it and passes its tests, with no `toolchain` line: link
  and pathswitch 1.25 (`sync.WaitGroup.Go`, `testing/synctest`),
  quiclink, linkvet and soak 1.26 (their golang.org/x and quic-go
  dependencies). The reason sits above each directive; CI runs every
  module at its floor and at the newest Go
  (`scripts/check-go-floor.sh`), and a directive raised without a reason
  fails it.

v1.0.0 will freeze the API once the maturity criteria below hold: from
then on the Go API follows the Go 1 compatibility rules, and a breaking
change is a `/v2` module.

## Maturity

Evidence that link works, provable from this repository alone:

| criterion | evidence | status |
|---|---|---|
| wire specified, with test vectors | WIRE.md, `testdata/wire_vectors.json` (`TestWireVectors`), `testdata/v2_session.golden` | met |
| every decoder fuzzed, corpus checked in; 15 minutes per target without a crasher on the v1.0 commit; a short fuzz pass of every target each night | FUZZING.md (hours per target, crashers), `testdata/fuzz/`, `make fuzz-nightly` | open: the 15-minute per target run is done on the v1.0 commit (4.85 h cumulative so far, no crasher in the library) |
| security review of the hello and the Authenticator contract | SECURITY.md (threat model, review record) | met (2026-10-14) |
| standard library only | `TestModuleBoundary` | met |
| CI green on every change, with history | `make ci` before each push to main or a tag (the pre-push hook, [Checks](#checks)); GitHub Actions (`check`) as an extra signal | since 2026-10-14 |
| cumulative soak hours under faults, with leak and integrity checks; 24 h again once the wire freezes | SOAK.md (`make soak`), summaries in `soak/results/` (`make check-soak`) | 2.89 h in SOAK.md's table (macOS, Linux CI; chain-3hop since v0.10.0), clean; `make check-soak` counts 24.39 h of clean seeded runs (macOS); the 24 h run is redone at the wire freeze |
| benchmarks published in the repository | [docs/performance.md](docs/performance.md), `peerlink/quiclink/README.md` | met |
| API reviewed for v1.0 | the checklist below; `make check-api` (apidiff against the latest release, in CI); `TestAPIGolden` (`api/exported.txt`, the whole exported API); `TestExportedNamesDocumented` | open (v0.9.0: the review applied; the peerlink contract changed in v0.9.0) |

v1.0 API checklist: every exported name documented with an example
where it is not obvious; errors to test with `errors.Is` listed per call;
no exported name that exists only for one caller; option structs instead
of positional growth; the peerlink contract unchanged for two minor
releases; deprecated names removed. Use in production by its first
user (an HTTP and TCP relay) is supporting evidence, not a criterion.

## License

Apache License 2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE).
