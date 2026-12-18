# AGENTS.md

- Prove a flake fixed with `make stress-race PKGS=<pkg> RUN=<Test> COUNT=50` and `make test-under-load PKGS=<pkg> RUN=<Test> COUNT=50`: both take RUN=TestA,TestB as exact names, and COUNT given on the command line beats LOAD_COUNT (COUNT ?= 20 and RUN ?= TestSim are global, so the target checks their origin); a nested module through ci-run.sh, whose values take no spaces, is PKGS=-C,pathswitch,. in both.
- A test that bounds memory or buffering pins `WindowMax = Window`: the receive window grows under load.
- In a testing/synctest bubble a harness never sleeps or waits on a sync.Mutex while another goroutine waits for the clock (a mutex wait is not durable: the bubble's clock stops and the test hangs on the wall clock); lock with a 1-slot channel instead.
- Before chasing a stall of a real-socket test, read its qlog (`LINK_PATHLOSS_QLOG=1`): both ends silent at the same instant, timers late by as much, is the test process not scheduled (a loaded macOS stops a background process for up to 15 s), not QUIC.
- A test of a QUIC connection the other end dropped must let a short-header packet through: quic-go answers only those with a stateless reset, and a client whose handshake is unconfirmed sends Handshake packets and one keep-alive PING per idle period, not 1-RTT retransmissions.
