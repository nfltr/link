# quiclink

`github.com/nfltr/link/peerlink/quiclink` is a `peerlink.Link` over QUIC
([quic-go](https://github.com/quic-go/quic-go)): one QUIC connection per
peer, each session a bidirectional QUIC stream. It is a module of its own,
so quic-go never enters link's dependencies (link stays standard library
only).

`Example` (mutual TLS; `examplePKI` in [example_test.go](example_test.go) makes a throwaway CA):

```go
func Example() {
	pool, certs := examplePKI("a", "b")
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	b, err := quiclink.New(quiclink.Config{PacketConn: pc, TLS: &tls.Config{
		Certificates: []tls.Certificate{certs["b"]},
		ClientCAs:    pool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
		MinVersion:   tls.VersionTLS13,
	}})
	if err != nil {
		panic(err)
	}
	go b.Serve(func(peer string, header []byte, s peerlink.Session) {
		defer s.Close()
		msg, _ := io.ReadAll(s)
		fmt.Fprintf(s, "%s %s %s", peer, header, msg)
	})

	a, err := quiclink.New(quiclink.Config{
		Dial: func(ctx context.Context, peer string, qc *quic.Config) (*quic.Conn, error) {
			return quic.DialAddr(ctx, pc.LocalAddr().String(), &tls.Config{
				Certificates: []tls.Certificate{certs["a"]},
				RootCAs:      pool,
				ServerName:   peer,
				NextProtos:   []string{quiclink.ALPNEndAck, quiclink.ALPNChain, quiclink.ALPN},
				MinVersion:   tls.VersionTLS13,
			}, qc)
		},
	})
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := a.Open(ctx, "b", []byte("echo"))
	if err != nil {
		panic(err)
	}
	_, _ = io.WriteString(s, "hello")
	_ = s.CloseWrite()
	reply, _ := io.ReadAll(s)
	_ = s.Close()
	fmt.Println(string(reply))

	_ = a.Drain(ctx)
	_ = b.Drain(ctx)
	// Output: a echo hello
}
```

## When to use it

Between peers on the internet: laptops, home servers, CI runners behind
NAT, on lossy or long paths. What QUIC gives there that a multiplexer over
one TCP connection cannot:

- **No head-of-line blocking across sessions.** A packet lost on one
  session delays that session only; over TCP every session waits for the
  retransmission.
- **Connection migration.** A dialler whose address changes (Wi-Fi to
  cellular, a NAT rebinding its port) keeps its connection and sessions;
  over TCP the connection is dead and its sessions lost.
- **One round trip less to connect.** QUIC's handshake carries TLS 1.3
  (1-RTT); TCP + TLS 1.3 take two.

What it costs, and when not to use it:

- **UDP must get through.** Some networks block or throttle UDP (corporate
  firewalls, some hotel and mobile networks). A caller on such paths needs
  a TCP fallback: `peerlink.Node` (link over TLS) behind the same
  `peerlink.Link`, tried when QUIC fails to connect.
- **CPU.** QUIC runs in user space: per byte it costs several times what
  TCP + TLS cost (see the results). It suits the internet hop, where the
  path is the limit; between replicas in one datacenter, link over TCP
  moves more bytes per core.
- **quic-go is nfltr's fork** (`github.com/nfltr/quic-go`, branch
  `nfltr`: upstream plus fixes, each offered upstream). It fixes a slow
  direction after a burst the other way: a side that had only ACKed the
  other's burst left slow start at its initial window (its RTT samples
  rode behind the burst's queue, and HyStart read that as congestion
  though the side was not using its window), then grew one packet per
  round trip (`TestThroughputAfterBurstTheOtherWay`, 100 ms RTT, 20 MB/s
  bottleneck: 0.7 MB/s before, 17-20 MB/s now). It also fixes a panic
  (`numOutStandingFrames negative`) when a stream was aborted after the
  peer's STOP_SENDING, and a congestion window that stayed cut after a
  path reordered a burst of more than 64 packets. It exposes the idle
  timer's start (`ConnectionStats.IdleTimeoutStart`) for the watch below.
  It paces only ack-eliciting packets: a receiver that ACKs every packet
  of a reordering path no longer spends its pacing budget on ACKs and
  holds back its MAX_STREAM_DATA (300 Mbit/s, 260 ms RTT, 30 % of packets
  up to 10 places late: 204 -> 293 Mbit/s).
- **BBR.** A Node's connections use BBR (the fork's
  `Config.CongestionControl`), not quic-go's NewReno: on a long path that
  loses packets at random NewReno's window falls to a few packets and
  grows one per round trip (the Helsinki -> Singapore, 260
  ms, 0.04 % loss: 3-35 Mbit/s; simulated, 300 Mbit/s and 0.05 % loss:
  3 Mbit/s, BBR 190). The window still bounds a lossy long path: a lost
  packet's hole holds its stream for a round trip, so a session wants
  `Config.Window` of twice the path's bandwidth-delay product
  (docs/performance.md "quiclink: BBR"); `Config.MaxWindow` lets it
  grow there from `Window` (docs/performance.md "quiclink: one
  connection on a long fat path").
- **No 0-RTT.** 0-RTT data can be replayed by an attacker; quiclink turns
  it off and every connection pays the 1-RTT handshake.

## Behaviour

- Sessions: a stream whose first bytes are the header's length (2 bytes,
  big endian) and the header (up to 65535 bytes). `CloseWrite` sends FIN;
  `Close` sends FIN and stops reading (the peer's writes fail), and a
  `Write` blocked meanwhile returns `net.ErrClosed` (what it queued is
  sent); `Reset`
  cancels both directions with code 2, so the peer reads an error, never
  `io.EOF` (on an `ALPNChain` connection a `*link.Abort`, below). Read
  and write deadlines.
- Connections per peer (`Config.Conns`, default 1): `Open` puts a
  session on an idle connection this Node dialled to the peer, else dials
  another while it has fewer than `Conns`, else takes the least loaded;
  picks toward one peer are one at a time, so concurrent `Open`s spread.
  quic-go runs one goroutine per connection for every packet on it (the
  connection's loop: packing, AEAD, ACKs), so one bulk transfer over
  several sessions uses a core per connection at both ends only on
  several connections. Each connection keeps its own windows and its
  own handshake (`Dial`, so the caller chooses a socket each or one
  shared `quic.Transport`: connections on one socket are told apart by
  connection ID); `BenchmarkConnsCPU` measures both: 4 sessions on one
  loopback connection 616 MB/s, on 4 connections 851 MB/s from one
  socket and 822 from a socket each (Linux, both ends in one process on
  3 cores, medians of 6), so one socket's read loop does not cap them. `Serve`'s `Connect`
  keeps one connection to each peer it names.
- Peers: a dialled connection's peer is the name `Open` was given; an
  accepted one's is `Config.ServedPeer`, else the verified client
  certificate's Subject CommonName (none: the connection is closed).
- Liveness from a `link.Liveness`: a keep-alive PING `Interval` after the
  last packet received (quic-go: no sooner than 1.5 probe timeouts) and a
  check of its own: a connection that received no packet for that
  keep-alive period + `Timeout/2`, and for `Timeout/2` since quic-go's
  idle timer started (`ConnectionStats.IdleTimeoutStart`, nfltr's quic-go:
  the keep-alive's send, so a keep-alive a short stop delayed moves the
  verdict with it, finding QW2), sampled every
  `Timeout/4`, is closed (`CodeDeadPeer`). A sample more than 1.25
  periods after the one before (the process did not run) does not count
  its gap as silence: the packets waiting in the socket are read first
  (link's `spec/README.md` "Starvation", `TestStarvedProcessKeepsALivePeer`).
  QUIC's idle timeout, which judges by the clock alone, is a backstop of
  4 x (Interval + Timeout); a peer that advertises less gets its own.
  `DeadAfter` = Interval + Timeout (`LivenessFast`: 4.5 s); on a path
  whose PTO is over 2/3 of Interval, 1.5 PTO + Timeout (link's
  `spec/QuicWatch.tla`, finding QW1, `TestSlowPathKeepsALiveIdlePeer`). The check is needed because QUIC's
  idle timer starts only once a packet is sent: a side that cannot send
  when the path goes silent (writes stalled, congestion window full)
  would time out late by as long as it could not send
  (`TestDeadPeerSendStalled`: 5.4 s before, within 4.5 s now).
- Drain: refuses new connections (CONNECTION_REFUSED) and new streams
  (code 1); sends GOAWAY on each connection's control stream, then, once
  its own sessions there ended, 'N' with the count of streams it opened (decimal and ';', bytes an older peer skips)
  there and DONE; a connection closes once one side holds the other's
  DONE, every stream the other opened arrived, and it has no session left
  on it, so nothing either side still reads is in flight
  (`TestDrainKeepsAnUnacceptedSession`: a session opened and closed just
  before the Drain was dropped whole before). A peer that got GOAWAY dials a new
  connection for its next `Open`.
- The reverse direction (peers behind NAT): a Node without `Config.Dial`
  opens its sessions on the connections peers dialled in; a Node listing a
  peer in `Config.Connect` keeps a connection to it up.
- Settings: window per session `Config.Window` (default 1 MiB, link's),
  auto-tuned up to `Config.MaxWindow` (default `Window`: fixed) while the
  reader keeps up, 16 windows per connection, `Config.MaxSessions` streams per connection
  (default 1024, link's). TLS 1.3 only; a listener without NextProtos
  offers ALPN `peerlink-chain-endack` (`ALPNEndAck`), `peerlink-chain`
  (`ALPNChain`), then `peerlink` (`ALPN`).
- End acknowledgements: on a connection that
  negotiated `ALPNEndAck` (chaining included) `CloseWriteSync` returns
  nil only once the far end read every byte and the FIN, through any
  `peerlink.Join` (it holds the end, `HoldEndAck`, and acknowledges it,
  `AckEnd`, once its onward peer did), as link's FeatureEndAck: an error
  once the far end failed or closed before reading the end
  (`link.ErrReset`), the connection ended (`link.ErrConnClosed`), or
  nothing of the session was acknowledged (MAX_STREAM_DATA) for 30 s
  (`link.ErrEndAckIdle`, the session reset). A join's hold ends at the
  next hop's receipt (`CloseWriteSyncReceived`), never at the far end's
  acknowledgement (link's `spec/HopHold.tla`). Against an older peer
  (`AcksEnds()` false) `CloseWriteSync` is `CloseWrite`, best effort as
  before. Link's `spec/EndAckLeg.tla` (Kind quic); `TestEndAck*`.
- Chaining (v0.4.0): on a connection that negotiated `ALPNChain`
  sessions are `peerlink.ChainSession`s (`Answers()` true) and work with
  `peerlink.Forward` and `peerlink.Join` as link's do: an open carries
  its `link.Chain` (hops and trace, 17 bytes before the header
  preamble); the accepter's stream starts with its answer (accept with
  the path's length, or a refusal with code, hops and a message of at
  most 1024 bytes, then FIN); `Abort` resets with its code and hops
  packed in the stream error code (QUIC carries no message), after
  delivering what was written before it where both ends support
  RESET_STREAM_AT (on in a Node's QUIC config). A dialler offering only
  `ALPN`, or a v0.3 listener, gets plain sessions (`Answers()` false).
  `TestChainQUIC*` run paths of 2 to 5 links over QUIC, and over QUIC
  and TCP in turn.
- Datagrams (`Config.Datagrams`, nfltr's datagram services on direct
  paths): QUIC DATAGRAM frames (RFC 9221) of a session, lossy and
  unordered, beside its stream. A frame's payload is the session's tag,
  its QUIC stream id (uvarint), then the caller's bytes; it reaches only
  the peer's session of that stream, while that one has a receiver
  (`OnDatagram`) and has not ended; any other is dropped and counted
  (internally). `SendDatagram` waits while quic-go's send queue
  holds 32 frames, fails toward a peer that offers
  none (QUIC's negotiation: no version flag) and with
  `*quic.DatagramTooLargeError` (the caller's maximum) when the bytes do
  not fit in a packet. `TestSessionDatagrams*`; the rate: `BenchmarkSessionDatagrams` (1200-byte datagrams one way; delivered% the share that arrived).

## Speed knobs

Every QUIC setting that moves a transfer's speed or CPU is a typed field
of `Config` (link 1.0 gate item 8c), none an environment variable or a
constant. Each zero value is the behaviour before the field existed; New
refuses an invalid one, naming the field. No knob changes the wire.

| Field | Zero value | Valid | Reported back |
|---|---|---|---|
| `Conns` | 1 connection per peer | >= 0 | `Stats` |
| `Acks` (`AckPolicy`) | `DefaultAckPolicy` (9, 10, a quarter of the min RTT) | 0 <= AckEliciting < Reordering, MaxAckDelay <= 25 ms | the ACK_FREQUENCY frame |
| `Congestion` | `CongestionBBR` | `CongestionBBR`, `CongestionReno` | `QUICConfig().CongestionControl` |
| `NoPacing` | paced at the controller's rate | any | `QUICConfig().DisablePacing` |
| `MaxPacketSize` | 1452 (an Ethernet MTU less IPv6 and UDP) | 0 or 1200..8952 (above 1452: jumbo, a 9000-byte MTU's); the largest packet sent and read | `QUICConfig().MaxPacketSize`; the peer's: `SendDatagram`'s `*quic.DatagramTooLargeError` |
| `Socket.ReceiveBuffer`, `SendBuffer` | `quic.SocketBufferWanted` (7 MiB) to receive, `quic.SocketSendBufferWanted` (256 KiB; Linux reports 512 KiB, its bookkeeping doubled) to send, asked at least | >= 0; needs `PacketConn` | `Node.SocketBuffers()`: what the host gave, less where `net.core.rmem_max`/`wmem_max` (Linux) or `kern.ipc.maxsockbuf` (macOS) is lower |
| `Socket.NoGSO`, `NoGRO` | GSO and GRO on where Linux 5.0+ has them | any; needs `PacketConn` | the fork's `TestGRODisabled` (one datagram per read) |
| `Socket.NoECN` | ECN on (ECT(0) sent, ECN bits read) on Linux 5.0+, macOS, FreeBSD | any; needs `PacketConn` | the fork's `TestTransportSocketOptions/ecn_off` |

`Socket` applies to the socket the Node owns (`PacketConn`). A shared
`Transport`, or the sockets a `Dial` func uses, are the caller's: set the
same fields on its `quic.Transport` (`ReceiveBufferSize`,
`SendBufferSize`, `DisableGSO`, `DisableGRO`, `DisableECN`, and
`MaxPacketSize` for a jumbo `MaxPacketSize`: Listen and Dial refuse a
Config sending more than its Transport reads; `quic.DialAddr`'s Transport
reads its Config's) and read `quic.SocketBuffers`. The fork's
`QUIC_GO_DISABLE_GSO`, `QUIC_GO_DISABLE_GRO`, `QUIC_GO_DISABLE_ECN` and
`QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING` environment variables are
deleted: those fields replace them, and a host giving less buffer than
asked is no log line but `SocketBuffers`' value, for the program to
report. Above 1452 a Transport's read buffers and a connection's packets
and STREAM frames are jumbo buffers (8952 bytes) of their own pools, so
the zero value's 1452-byte buffers, and their memory per queued packet,
are unchanged; a jumbo Node advertises its `MaxPacketSize` as its
max_udp_payload_size, and path MTU discovery finds what the path carries
(a hop with a smaller MTU drops the probes: the size stays below it).
Guards: `TestSpeedKnobsValidation`, `TestSpeedKnobsReachQUIC`,
`TestSocketBuffersReported`, `TestJumboPackets` (loopback: the datagram
room passes 8000 with both ends at 8952, stays under 1452 against a zero
value, bytes intact); in the fork `TestConfigValidationSpeedKnobs`,
`TestSentPacketHandlerNoPacing`, `TestConnectionMaxPacketSize`,
`TestTransportSocketOptions`, `TestTransportMaxPacketSize`,
`TestGRODisabled`, `TestJumboPackets`, `TestSendStreamJumboFrames`,
`TestParseStreamJumboFrame`.

## Wire

quiclink's wire is QUIC (RFC 9000) with TLS 1.3, plus the bytes below;
every integer is big endian. It is outside link's v1 promise (a module
of its own, v0); vectors are owed before quiclink v1.

- ALPN: `peerlink-chain-endack` (`ALPNEndAck`,: chaining
  and end acknowledgements), `peerlink-chain` (`ALPNChain`, since
  v0.4.0), else `peerlink` (`ALPN`); a listener without `NextProtos`
  offers all three, in that order.
- A session is one bidirectional stream, opened by either end. On an
  `ALPNChain` connection the opener writes the open's chain first:
  hops (1 byte) and trace (16 bytes). Then the preamble: the header's
  length (2 bytes, at most 65535) and the header.
- The answer (`ALPNChain` only): the accepter's stream starts with
  accept, kind 0 (1 byte) and hops (1 byte), or refuse, kind 1 (1 byte),
  hops (1 byte), code (4 bytes), message length (2 bytes) and the
  message (valid UTF-8, at most `link.MaxAbortMsg` bytes), then FIN.
- Stream error codes: 1 refused (draining, not serving, a bad
  preamble), 2 reset, 3 closed (the peer reads no more). On an
  `ALPNChain` connection an abort is `1<<61 | hops<<32 | code` (QUIC
  carries no message).
- Control: each end may open one unidirectional stream and write
  single bytes on it: `G` (GOAWAY: open nothing more on this
  connection), then `D` (DONE: none of its sessions is left here). On
  an `ALPNEndAck` connection also, each followed by a stream id (an RFC
  9000 variable-length integer), about the peer's end of that stream:
  `R` (receipt: this side read its FIN after every byte), `E` (the end
  acknowledged: the far end holds it; a joint sends it once its onward
  peer acknowledged), `A` (never acknowledged: this side failed or closed
  before). A waiting side reads only these, never the stream's
  RESET_STREAM, which may overtake an `E`.
- ACK frequency (since v0.8.0, a hard cut): both ends advertise QUIC's
  `min_ack_delay` transport parameter (draft-ietf-quic-ack-frequency-14,
  1 ms) and, once the handshake is confirmed, send one ACK_FREQUENCY
  (sequence 0) with `Config.Acks` (`DefaultAckPolicy`: Ack-Eliciting
  Threshold 9, Reordering Threshold 10, Requested Max Ack Delay a quarter
  of the min RTT); each end's packet threshold is the Reordering
  Threshold it sent (spec/AckFrequency.tla). Once a spurious loss turns
  an end's packet threshold off (the path reorders past it), it sends
  ACK_FREQUENCY again (sequence 1) with Reordering Threshold 0: its peer
  no longer acknowledges reordering at once (AckFrequencyDeep.cfg). A peer that does not
  advertise `min_ack_delay` (quiclink before v0.8.0) is refused with
  close code 4 (`ErrNoAckFrequency`); later tuning changes the frame's
  values, not the wire.
- Connection close codes: 0 drained, 1 a Drain's deadline passed with
  sessions open, 2 the peer was not named (`ServedPeer`), 3 dead peer
  (nothing arrived for `DeadAfter`), 4 the peer has no ACK frequency.
- Datagrams (RFC 9221, both ends offering `max_datagram_frame_size`): a
  frame's payload is the session's QUIC stream id (uvarint), then the
  caller's bytes.

## Checks

`make check-quiclink` (in link's root): build, vet, and the tests with
`-race`: the peerlink conformance suite in both directions, through
`peerlinktest.UDPProxy` (black hole, cut, throttle, rebind),
`TestMigration` (32 MiB each way across three address changes of the
dialler, both directions) and `TestListenerSettings`.

## Results

Measured with the benchmark harness link carried until 845f85f (`compare/`, since removed) with quiclink beside link (window 1 MiB per
session, mutual TLS 1.3, one connection, liveness `default`). Docker:
each side in an OrbStack Linux container of its own on an arm64 Mac
(cpusets 0-3 and 4-7), tc netem on both sides (one-way delay: the RTT is
twice it), medians of 3 runs, the 1-minute load average 0.6-3.0 (median
1.9). Host: two processes on macOS, load 1.4-3.0 (median 2.9). quic-go
v0.63.0, link v0.7.1.

| | link (TCP) | quiclink (QUIC) |
|---|---|---|
| throughput, no netem, 1 / 8 sessions (Linux) | 2140 / 2590 MB/s | 934 / 961 MB/s |
| CPU per MB, dialler / listener, no netem (Linux) | 370 / 505 µs | 859 / 854 µs |
| throughput, 1 / 8 sessions (macOS loopback) | 2695 / 3081 MB/s | 305 / 318 MB/s |
| CPU per MB (macOS loopback) | 0.57-0.64 ms | 7.5-11.0 ms |
| 8 sessions at 2 ms / 0.1 % | 71.4 MB/s | 22.9 MB/s |
| 8 sessions at 50 ms / 1 % | 0.43 MB/s | 0.68 MB/s |
| 8 sessions at 100 ms / 3 % | 0.082 MB/s | 0.175 MB/s |
| 8 sessions at 150 ms / 5 % | 0.049 MB/s | 0.051 MB/s |
| 1 session at 50 / 100 / 150 ms | 0.37 / 0.074 / 0.090 MB/s | 0.40 / 0.125 / 0.074 MB/s |
| cold connect to first byte, p50 (no netem / 2 / 50 / 100 / 150 ms) | 0.6 / 30 / 418 / 819 / 1220 ms | 0.7 / 19 / 212 / 412 / 615 ms |
| head of line: 8 downloads, 3 s of 5 % loss at 50 ms: longest gap per session, median / max | 1010 / 1280 ms | 170 / 240 ms |
| the same at 20 ms | 1460 / 1720 ms | 110 / 120 ms |
| dialler's address changes mid-download | session lost (`peer silent past the liveness timeout`), bytes again after 4.5 s (`fast`) / 15.0 s (`default`) on a new session | session lives on, longest gap 20-23 ms |
| held session echo, p50 / p99 (macOS loopback) | 21 / 37 µs | 30 / 41 µs |
| fresh session (open + echo + close), p50 | 31 µs | 49 µs |
| heap per idle session, dialler | 0.9 KiB | 2.2 KiB |
| heap per session after 1 MiB echoed, dialler | 10.9 KiB | 3.6 KiB |
| heap per streaming session, dialler | 151 KiB | 98 KiB |
| goroutines per session, dialler / listener (its handler) | 0 / 1 | 0 / 1 |
| stripped linux/amd64 binary, dialler + listener over peerlink | (baseline) | +2.7 MB |

Read with care: netem and iptables drop whole offload batches (GSO on
send, GRO on receive), which hold many TCP segments and several QUIC
packets each, so the same loss rate is not the same loss per byte for the
two; CPU per MB on lossy paths is mostly fixed cost over few bytes and is
left out. What the numbers say: QUIC connects in half the round trips,
keeps every session across an address change, and does not stall every
session behind one loss; on long lossy paths it moves as much or more.
On a short path it moves less (quic-go's recovery at 2 ms) and on a fast
one it costs 2-2.5 times the CPU per byte on Linux and about 15 times on
macOS (no UDP offloads there).

### CPU per MB

`BenchmarkBulkCPU` (`cpu_bench_test.go`): two Nodes in one process on
loopback, 64 KiB writes, 1 and 8 sessions, as fast as they go or held to
20 MB/s; `cpu-ms/MB` is the process's user + system CPU (both ends) per
MB. Run old and new test binaries interleaved (`-test.count 1`, six
rounds) and compare with `benchstat`. macOS, Apple M5, 10 CPUs, load
10.8-18 (other work), medians of 6:

| quic-go | link/TLS, 1 / 8 sessions | quiclink, 1 / 8 sessions | quiclink at 20 MB/s, 1 / 8 |
|---|---|---|---|
| fork 88368f5b | 1.05 / 1.09 ms | 18.8 / 19.6 ms, 231 / 235 MiB/s | 30.8 / 27.9 ms |
| fork 05c187a2 (ACK decimation, inline send on darwin) | 1.06 / 1.11 ms | 11.5 / 13.1 ms, 276 / 270 MiB/s | 24.2 / 18.6 ms |

Where it goes (CPU profile): sendmsg and recvmsg, one per 1452-byte
packet, about half; the Go scheduler waking goroutines across the
packet's handoffs (socket reader, connection loop, send queue, stream
reader) and idle Ps spinning for them, most of the rest; QUIC itself
(packing, AEAD, frames) about 5 %. Raw UDP on the same host costs 5.5 µs
of CPU per packet, sender and receiver (sendmsg_x batches of 32: 4.3):
about 4 ms per MB, already 3.5-4 times link's, so 1452-byte datagrams
without offloads cannot reach 2-3 times. `GOMAXPROCS=2` on the same
binary halves quiclink's CPU per MB (7.0 ms) at the same throughput; it
is the process's choice, not this package's.

On a non-loopback address the unconnected socket costs more: macOS looks
up the route and policy on every send to it (raw UDP to the host's own
LAN address, both ends: 16.6 µs a packet unconnected, 2.9 µs connected).
The fork at 40e0a257 sends a connection's packets on a socket connected
to the peer once it has sent 64 (the fork's README). `GOMAXPROCS=2`,
`QUICLINK_BENCH_HOST` set to the address both ends use, interleaved n=6,
load 27-46, medians:

| quiclink, 1 / 8 sessions | fork 265fe82a | fork 40e0a257 (connected sends) |
|---|---|---|
| 192.168.1.12 (own LAN address) | 15.2 / 14.6 ms, 98 / 102 MiB/s | 3.5 / 3.5 ms, 508 / 530 MiB/s |
| 127.0.0.1 | 7.8 / 7.0 ms, 213 / 243 MiB/s | 4.4 / 4.1 ms, 386 / 431 MiB/s |
| at 20 MB/s, 192.168.1.12 | 30.3 / 19.8 ms | 13.7 / 11.1 ms |

