# AGENTS.md

- Prove a flake fixed with `make stress-race PKGS=<pkg> RUN=<Test> COUNT=50` and `make test-under-load PKGS=<pkg> RUN=<Test> COUNT=50`: both take RUN=TestA,TestB as exact names, and COUNT given on the command line beats LOAD_COUNT (COUNT ?= 20 and RUN ?= TestSim are global, so the target checks their origin); a nested module through ci-run.sh, whose values take no spaces, is PKGS=-C,pathswitch,. in both.
- A test that bounds memory or buffering pins `WindowMax = Window`: the receive window grows under load.
- A wire change re-records the goldens and vectors with `LINK_UPDATE_GOLDEN=1 go test -run 'TestV2Golden|TestChainGolden|TestWireVectors' .` in the same commit, and `make check-fast` (TestCodeMutantsApply, TestSpecStateMap) names each stale `spec/code-mutants.txt` and `spec/STATEMAP.md` row: fix those before any VM run.
- An exported API change fails `TestAPIGolden`: record it in CHANGELOG.md, then `LINK_UPDATE_GOLDEN=1 go test -run TestAPIGolden .` and `UPDATE=1 make check-api` (both checks hold the API: the golden the whole of it, check-api the change since the last tag).
