# AGENTS.md

- Prove a flake fixed with `make stress-race PKGS=<pkg> RUN=<Test> COUNT=50` and `make test-under-load PKGS=<pkg> RUN=<Test> COUNT=50`: both take RUN=TestA,TestB as exact names, and COUNT given on the command line beats LOAD_COUNT (COUNT ?= 20 and RUN ?= TestSim are global, so the target checks their origin); a nested module through ci-run.sh, whose values take no spaces, is PKGS=-C,pathswitch,. in both.
- A test that bounds memory or buffering pins `WindowMax = Window`: the receive window grows under load.
