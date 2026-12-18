# AGENTS.md

- Prove a flake fixed with `make stress-race PKGS=<pkg> RUN=<Test> COUNT=50` and `make test-under-load PKGS=<pkg> RUN=<Test> COUNT=50`: both take RUN=TestA,TestB as exact names, and COUNT given on the command line beats LOAD_COUNT (COUNT ?= 20 and RUN ?= TestSim are global, so the target checks their origin); a nested module through ci-run.sh, whose values take no spaces, is PKGS=-C,pathswitch,. in both.
- A test that bounds memory or buffering pins `WindowMax = Window`: the receive window grows under load.
- A wire vector change in vectors_test.go regenerates testdata/wire_vectors.json with `LINK_UPDATE_GOLDEN=1 go test -run TestWireVectors .`; check each new vector kills a planted encoder or decoder mutant (`go test -overlay`): a vector that decodes through an applied frame with no visible effect (a pong, an unknown sid) passes whatever the decoder does.
- A per-type body limit (data payload, open header, reason) needs its own check in `Conn.recv`: the `MaxFrame` length check alone lets a data frame with an empty sid carry 255 bytes over `MaxData`. A vector that needs more credit than 262144 sets `window`.
