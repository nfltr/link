# Copyright 2026 nfltr
# SPDX-License-Identifier: Apache-2.0

GOVULNCHECK_VERSION := v1.8.0

.PHONY: check test-identity build vet check-fmt test test-race test-linkdebug check-static fuzz-short fuzz-long check-gosec check-semgrep check-govulncheck
check: check-static test-race test-linkdebug fuzz-short
check-static: build vet check-fmt test-identity test-perf check-gosec check-semgrep check-govulncheck

# check-fmt: gofmt (the toolchain's, not one on PATH) changes no tracked Go
# file (vendor/ aside); go vet and the tests accept unformatted code.
check-fmt:
	@out="$$("$$(go env GOROOT)/bin/gofmt" -l $$(git ls-files '*.go' | grep -v '^vendor/'))"; \
	if [ -n "$$out" ]; then echo "gofmt would change:"; echo "$$out"; exit 1; fi

# scripts/check-identity.sh and check-public-text.sh (the pre-push hook's)
# refuse what they should.
test-identity:
	./scripts/check-identity_test.sh
	./scripts/check-public-text_test.sh

# scripts/perf.sh's manifest writer (the profile series' manifest.json).
.PHONY: test-perf
test-perf:
	./scripts/perf_test.sh

# Everything CI runs (make ci, from the workflow): check plus every module of
# its own (the soak module's go.mod goes stale on each link or quiclink bump
# unless it is checked too).
.PHONY: check-all
check-all: ci

build:
	go build ./...

vet:
	go vet ./...

test:
	go test -count=1 ./...

test-race:
	go test -count=1 -race ./...

# check-go-floor: every module's go directive has its reason above it and
# no toolchain line; vet and tests of each module at that Go
# (scripts/check-go-floor.sh; README.md "Go version").
.PHONY: check-go-floor
check-go-floor:
	./scripts/check-go-floor.sh

# sim: the seeded simulator (SIM.md): RUN (TestSim: every scenario;
# TestSimMux, TestSimRelayed, TestSimChainBound, TestSimPaths) from seed SEED for STEPS steps in all, 1000
# per seed; REPEAT tries the same seeds again (every scenario replays its
# interleaving too).
# sim-ci, make ci's share: 1M steps of each scenario from a first seed that
# moves daily, each held to SIM_SECONDS; it prints the seeds covered.
SEED ?= 1
STEPS ?= 1000000
RUN ?= TestSim
REPEAT ?= 1
SIM_SECONDS ?= 0
# PATH_STEPS: TestSimPaths's chunks in all, 40 per seed (pathswitch's module).
PATH_STEPS ?= 40000
.PHONY: sim sim-ci
sim:
	LINKSIM_SEED=$(SEED) LINKSIM_STEPS=$(STEPS) LINKSIM_SECONDS=$(SIM_SECONDS) go test -count=$(REPEAT) -failfast -timeout 30m -v -run '^$(RUN)' . ./peerlink/
	cd pathswitch && LINKSIM_SEED=$(SEED) LINKSIM_STEPS=$(PATH_STEPS) GOWORK=off go test -count=$(REPEAT) -failfast -timeout 30m -run '^$(RUN)' -v . >sim.out; st=$$?; grep -v -e '^=== RUN' -e '^    --- PASS' sim.out; rm -f sim.out; exit $$st
sim-ci:
	@$(MAKE) --no-print-directory sim SEED=$$(( $$(date -u +%s) / 86400 * 1000000 )) STEPS=1000000 SIM_SECONDS=120

# sim-pathloss: TestSimPathLoss (peerlink/quiclink; SIM.md "Datagram
# paths"), PATHLOSS_SEEDS seeds of each cell from SEED, every failing seed
# reported with its replay command.
PATHLOSS_SEEDS ?= 200
.PHONY: sim-pathloss
sim-pathloss:
	cd peerlink/quiclink && LINKSIM_ALL=1 LINKSIM_SEED=$(SEED) LINKSIM_STEPS=$(PATHLOSS_SEEDS) GOWORK=off go test -count=1 -timeout 15m -run '^TestSimPathLoss$$' -v . >sim.out; st=$$?; grep -v -e '^=== ' -e '^        --- PASS' sim.out; rm -f sim.out; exit $$st

# smoke-pathloss: TestPathSwitchUnderLoss, the real-socket smoke of
# TestSimPathLoss (real UDP on the wall clock, so not in make ci): each cell
# PATHLOSS_SMOKE times on a VM.
PATHLOSS_SMOKE ?= 3
.PHONY: smoke-pathloss
smoke-pathloss:
	cd peerlink/quiclink && LINK_REALCLOCK=1 GOWORK=off go test -count=$(PATHLOSS_SMOKE) -timeout 30m -run '^TestPathSwitchUnderLoss$$' -v .

# smoke-pathloss-starved: TestPathSwitchUnderLoss on a starved machine
# (scripts/stall-hunt.sh): STRESS_PROCS copies (default 8), each COUNT runs
# (default 10), at GOMAXPROCS 1 or 2 pinned beside CPU hogs, some with
# small socket buffers; a cell stalled HUNT_STALL (6s) is red with its qlog.
.PHONY: smoke-pathloss-starved
smoke-pathloss-starved:
	./scripts/stall-hunt.sh $(if $(filter command line,$(origin COUNT)),$(COUNT),10) $(or $(STRESS_PROCS),8)

# sim-chainbound-long: 100M steps of TestSimChainBound (the stalled-reader
# bound with growing windows, README.md "Chaining") in 4 seed ranges at
# once, from a first seed that moves daily; each range prints its seeds,
# failures and the run nearest the bound.
.PHONY: sim-chainbound-long
sim-chainbound-long:
	@b=$$(( $$(date -u +%s) / 86400 * 1000000 + 5000 )); cd peerlink && \
	printf '%s\n' 0 1 2 3 | xargs -P 4 -I{} sh -c 'out=$$(LINKSIM_SEED=$$(( '"$$b"' + {} * 25000 )) LINKSIM_STEPS=$(CHAINBOUND_STEPS) go test -count=1 -timeout 110m -run "^TestSimChainBound$$" -v . 2>&1); st=$$?; printf "%s\n" "$$out" | grep -v "^=== RUN"; exit $$st'
CHAINBOUND_STEPS ?= 25000000

# sim-nightly: 10M steps of each scenario, from the seeds after sim-ci's.
# sim-traces: TestSimMux's runs from SEED for TRACE_STEPS steps (1000 a
# run) with -tags linktrace, each connection's trace checked against
# spec/Trace.tla, TLC_JOBS at once. sim-traces-ci, make ci's share: 40 runs
# from a first seed that moves daily; sim-traces-nightly: 1000 runs after
# them.
TRACE_STEPS ?= 20000
# TLC_JOBS: make ci's share of the CPUs (CI_JOB_CPUS), else the job's (scripts/jobcpus.sh).
TLC_JOBS ?= $(or $(CI_JOB_CPUS),$(shell ./scripts/jobcpus.sh))
.PHONY: sim-nightly sim-traces sim-traces-ci sim-traces-nightly
sim-nightly:
	@$(MAKE) --no-print-directory sim SEED=$$(( $$(date -u +%s) / 86400 * 1000000 + 1000 )) STEPS=10000000
sim-traces:
	@d=$$(mktemp -d "$${TMPDIR:-/tmp}/sim-traces.XXXXXX") && LINKTRACE=$$d LINKSIM_SEED=$(SEED) LINKSIM_STEPS=$(TRACE_STEPS) go test -tags linktrace -count=1 -run '^(TestTrace.*|TestSimMux)$$' . && \
	ls "$$d"/*.ndjson | TLC_JVMS=$(TLC_JOBS) xargs -P $(TLC_JOBS) -I{} sh -c \
		'if TLC_WORKERS=1 scripts/spec.sh trace "$$1" >"$$1.out" 2>&1; then echo accepted; else echo "sim-traces: $$(basename "$$1") REJECTED at line $$(grep -A1 "rejected at line" "$$1.out" | tail -1 | tr -dc 0-9)"; fi' _ {} >"$$d/verdicts"; \
	grep REJECTED "$$d/verdicts"; ok=$$(grep -c '^accepted$$' "$$d/verdicts"); bad=$$(grep -c REJECTED "$$d/verdicts"); \
	echo "sim-traces: seeds $(SEED).. ($(TRACE_STEPS) steps): $$ok accepted, $$bad rejected; traces and TLC's output in $$d"; [ "$$bad" = 0 ] && [ "$$ok" -gt 0 ]
	@$(MAKE) --no-print-directory sim-traces-paths SEED=$(SEED)
sim-traces-ci:
	@$(MAKE) --no-print-directory sim-traces SEED=$$(( $$(date -u +%s) / 86400 * 1000000 + 2000 )) TRACE_STEPS=40000
sim-traces-nightly:
	@$(MAKE) --no-print-directory sim-traces SEED=$$(( $$(date -u +%s) / 86400 * 1000000 + 3000 )) TRACE_STEPS=1000000 PATH_TRACE_STEPS=1600

# sim-traces-paths: pathswitch's TestSimPaths from SEED for PATH_TRACE_STEPS
# chunks (40 a seed; 4 seeds, 40 nightly) with -tags linktrace, the share
# path's faults and its clean close (relay-core core/anonshare
# Stripe.Close), each session's trace checked both ways against
# spec/DirectPath.tla (TraceDirectPath.tla), TLC_JOBS at once.
PATH_TRACE_STEPS ?= 160
.PHONY: sim-traces-paths
sim-traces-paths:
	@d=$$(mktemp -d "$${TMPDIR:-/tmp}/sim-ptraces.XXXXXX") && (cd pathswitch && LINKTRACE=$$d LINKSIM_SEED=$(SEED) LINKSIM_STEPS=$(PATH_TRACE_STEPS) GOWORK=off go test -tags linktrace -count=1 -run '^TestSimPaths$$' .) && \
	for f in "$$d"/*.ndjson; do echo "c2a $$f"; echo "a2c $$f"; done | TLC_JVMS=$(TLC_JOBS) xargs -P $(TLC_JOBS) -L 1 sh -c \
		'if TLC_WORKERS=1 scripts/spec.sh dtrace "$$2" "$$1" >"$$2.$$1.out" 2>&1; then echo accepted; else echo "sim-traces-paths: $$(basename "$$2") $$1 REJECTED"; fi' _ >"$$d/verdicts"; \
	grep REJECTED "$$d/verdicts"; ok=$$(grep -c '^accepted$$' "$$d/verdicts"); bad=$$(grep -c REJECTED "$$d/verdicts"); \
	echo "sim-traces-paths: seeds $(SEED).. ($(PATH_TRACE_STEPS) chunks): $$ok directions accepted, $$bad rejected; traces and TLC's output in $$d"; [ "$$bad" = 0 ] && [ "$$ok" -gt 0 ]

# test-under-load: PKGS with -count LOAD_COUNT (5) on a starved machine
# (scripts/test-under-load.sh, the same file in link, relay and relay-core):
# a test that waits a fixed time for what a busy machine does later fails
# here; wait for the event or state instead, with a bound only against a hang.
# A nested module's: PKGS='-C peerlink/quiclink .' (commas for spaces through
# ci-run.sh: PKGS=-C,pathswitch,.). RUN=TestA,TestB (on the
# command line) adds -run '^(TestA|TestB)$' as stress-race does; COUNT (on the
# command line) overrides LOAD_COUNT.
LOAD_COUNT ?= 5
.PHONY: test-under-load
test-under-load:
	@test -n "$(PKGS)" || { echo "test-under-load: PKGS='<packages>' is required" >&2; exit 2; }
	@LOAD_TEST_FLAGS="$(LOAD_TEST_FLAGS)$(if $(filter command line,$(origin RUN)), -run ^($(subst $(comma),|,$(RUN)))$$)" ./scripts/test-under-load.sh $(if $(filter command line,$(origin COUNT)),$(COUNT),$(LOAD_COUNT)) $(subst $(comma), ,$(PKGS))
# data-load (make ci's race job, last; on Linux): when the commits since
# origin/main change a data-path file, the session's, peerlink's,
# pathswitch's and quiclink's tests under test-under-load and pathswitch's
# under -race again (scripts/data-load.sh); else it says why it skipped.
.PHONY: data-load
data-load:
	./scripts/data-load.sh
# stress-race: PKGS (go test arguments: packages, -run) with -race -count
# COUNT (20) (`make stress-race PKGS='-run TestX ./peerlink/'`);
# a nested module's: PKGS='-C peerlink/quiclink -run TestX .'. Through
# ci-run.sh, whose values take no spaces: commas for spaces in PKGS, and
# RUN=TestA,TestB for -run '^(TestA|TestB)$$' (PKGS=-C,pathswitch,. RUN=TestX).
COUNT ?= 20
comma := ,
stressP = $(subst $(comma), ,$(PKGS))
stressC = $(if $(filter -C,$(firstword $(stressP))),$(wordlist 1,2,$(stressP)))
.PHONY: stress-race
stress-race:
	@test -n "$(PKGS)" || { echo "stress-race: PKGS='<packages>' is required" >&2; exit 2; }
	go test $(stressC) -race -count=$(COUNT) $(if $(filter command line,$(origin RUN)),-run '^($(subst $(comma),|,$(RUN)))$$') $(filter-out $(stressC),$(stressP))
# stress-flaky: every quarantined test of scripts/flaky.txt -race -count
# STRESS_COUNT (10) under test-under-load (scripts/stress-flaky.sh); a release
# candidate runs it on the Mac (`taskpolicy -b make stress-flaky`).
.PHONY: stress-flaky
stress-flaky:
	@./scripts/stress-flaky.sh

# Debug mode (-tags linkdebug, README "Debug mode"): its build and tests.
test-linkdebug:
	go vet -tags linkdebug .
	go test -count=1 -race -tags linkdebug -run TestDebug .

# FUZZTIME per target (default 10s); FUZZPARALLEL caps the workers.
# SHARD=i/n runs every n-th target from the i-th (fuzz-long split across
# CI jobs: SHARD=1/5 ... SHARD=5/5, 3 targets each, cover all 15 once);
# scripts/fuzz-short_test.sh checks that selection and its refusals.
fuzz-short:
	./scripts/fuzz-short_test.sh
	SHARD=$(SHARD) ./scripts/fuzz-short.sh

# Every target for FUZZTIME (default 30m) each; record the run in FUZZING.md.
fuzz-long:
	SHARD=$(SHARD) FUZZTIME=$(or $(FUZZTIME),30m) ./scripts/fuzz-short.sh

# fuzz-nightly: a CI runner's nightly pass, every target for FUZZTIME
# (default 3m) in one job; go keeps the corpus it grows in GOCACHE between
# nights, and a crasher's input is printed in the log to commit as a seed.
.PHONY: fuzz-nightly
fuzz-nightly:
	FUZZTIME=$(or $(FUZZTIME),3m) ./scripts/fuzz-short.sh

# pathswitch's FuzzPathswitch (fault schedules over its paths) for
# FUZZTIME (default 10m); its seeds run in check-pathswitch.
.PHONY: fuzz-pathswitch
fuzz-pathswitch:
	cd pathswitch && GOWORK=off go test -run '^$$' -fuzz '^FuzzPathswitch$$' -fuzztime $(or $(FUZZTIME),10m) $(if $(FUZZPARALLEL),-parallel $(FUZZPARALLEL)) .

# Pinned SAST gated by scripts/{gosec,semgrep}-baseline.txt (semgrep needs docker).
check-gosec:
	./scripts/check-gosec.sh

check-semgrep:
	./scripts/check-semgrep.sh

# Needs network (vuln.go.dev). Standard library only: any reachable
# vulnerability is the toolchain's; update Go.
check-govulncheck:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

# The exported API of each module against its latest release (apidiff,
# pinned in the script): the changes must be the ones api/ lists. A change
# on purpose: CHANGELOG.md, then UPDATE=1 make check-api.
.PHONY: check-api test-check-api
# test-check-api: check-api fails, never passes, in a clone without the tags.
test-check-api:
	./scripts/check-api_test.sh

check-api: test-check-api
	./scripts/check-api.sh . '' link
	./scripts/check-api.sh peerlink/quiclink peerlink/quiclink/ quiclink
	./scripts/check-api.sh pathswitch pathswitch/ pathswitch

# pathswitch (a module of its own, v0 until its wire is: pathswitch/WIRE.md):
# build, vet, the suite with -race. Its check-api starts with its first tag.
.PHONY: check-pathswitch
check-pathswitch:
	cd pathswitch && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -count=1 -race ./...

# peerlink over QUIC (peerlink/quiclink, a module of its own: quic-go never
# enters link's dependencies): build, vet, the conformance suite with -race.
# 30 min bounds a hang: on a loaded macOS host QUIC over loopback pays a
# wakeup per datagram and the package takes past go test's default 10 min
# while moving (a stuck case fails on its own progress bound first).
.PHONY: check-quiclink
check-quiclink:
	cd peerlink/quiclink && GOWORK=off go build ./... && GOWORK=off go vet ./... && GOWORK=off go test -count=1 -race -timeout 30m ./...

# linkvet (linkvet/, a module of its own: golang.org/x/tools never enters
# link's dependencies): vet, its analysistest cases with -race, then its
# checks over link's own packages (tests aside: they leave sessions to the
# peer on purpose; peerlinktest writes after CloseWrite on purpose).
.PHONY: check-linkvet
check-linkvet:
	cd linkvet && GOWORK=off go vet ./... && GOWORK=off go test -count=1 -race ./...
	t="$$(mktemp -d)" && (cd linkvet && GOWORK=off go build -o "$$t/linkvet" ./cmd/linkvet) && \
	GOWORK=off "$$t/linkvet" -test=false $$(GOWORK=off go list ./... | grep -v /peerlinktest); s=$$?; rm -rf "$$t"; exit $$s

# bench: the benchmarks nfltr's perf series measures (its
# perf series; keep the two sets the same),
# -benchmem -count BENCH_COUNT (6, for benchstat), into BENCH_OUT (TMPDIR's
# by default).
BENCH_COUNT ?= 6
BENCH_OUT ?= $(or $(TMPDIR:%/=%),/tmp)/link-bench.txt
BENCH_SET := '^BenchmarkThroughput$$/^tr=(tcp|tls)$$/^size=(64|65536)$$/^sessions=8$$/^dir=oneway$$' '^BenchmarkLatency$$/^tr=tcp$$/^held$$'
.PHONY: bench
bench:
	@: >"$(BENCH_OUT)"; for p in $(BENCH_SET); do \
		GOWORK=off go test -run '^$$' -bench "$$p" -benchmem -count $(BENCH_COUNT) -timeout 30m . >>"$(BENCH_OUT)" || { cat "$(BENCH_OUT)"; exit 1; }; \
	done; cat "$(BENCH_OUT)"; echo "bench: $(BENCH_OUT)"

# measure-peerconns (Linux, no root, ~15 min): throughput of 1 and 4
# parallel 1 GiB transfers, relayed (link on one TCP connection, as the
# agent link; on 4; on one QUIC connection) and direct (quiclink on one
# QUIC connection; on 4, Config.Conns) at 50 ms RTT with 0 and 1 % loss
# under netem
# (scripts/measure-peerconns.sh; a measurement, not in make ci).
.PHONY: measure-peerconns
measure-peerconns:
	./scripts/measure-peerconns.sh

# bench-ab-quiclink: quiclink's benchmarks AB_BENCH at AB_OLD against
# AB_NEW (HEAD^ and HEAD: a change of one commit, e.g. a quic-go fork
# bump), 6 runs each, old and new alternating (scripts/perf.sh ab), into
# AB_OUT.
AB_OLD ?= HEAD^
AB_NEW ?= HEAD
AB_BENCH ?= BulkCPU|ConnsCPU|SessionDatagrams
AB_OUT ?= $(or $(TMPDIR:%/=%),/tmp)/quiclink-bench-ab
.PHONY: bench-ab-quiclink
bench-ab-quiclink:
	PERF_PKG=peerlink/quiclink ./scripts/perf.sh ab $(AB_OLD) $(AB_NEW) "$(AB_OUT)" 6 '$(AB_BENCH)'

# bench-ab-pathswitch: the same for pathswitch's benchmarks (AB_PS_BENCH),
# into AB_OUT-pathswitch.
AB_PS_BENCH ?= PathswitchRelayed|PathswitchMoves|Window
.PHONY: bench-ab-pathswitch
bench-ab-pathswitch:
	PERF_PKG=pathswitch ./scripts/perf.sh ab $(AB_OLD) $(AB_NEW) "$(AB_OUT)-pathswitch" 6 '$(AB_PS_BENCH)'

# profile-baseline: the profile baseline of this commit (scripts/perf.sh
# baseline: every benchmark of link, pathswitch and quiclink, -benchmem
# -count 6, then cpu, heap, mutex, block, goroutine and goroutine leak
# profiles of each, and manifest.json) into OUT (TMPDIR's by default). Run
# at every v1+ tag on the Mac; docs/performance.md.
.PHONY: profile-baseline
profile-baseline: OUT = $(or $(TMPDIR:%/=%),/tmp)/link-profile-baseline
profile-baseline:
	./scripts/perf.sh baseline "$(OUT)"

# The soak (soak/, a module of its own; SOAK.md): link over TCP and
# quiclink over UDP, both directions, and a 3-hop chain, under faults whose
# times and kinds come from SEED (unset: a random one, recorded in the
# summary), for HOURS (default 1); EPOCH=n starts at epoch n (replays
# epoch n of SEED first); the JSON summary goes to SOAKOUT.
SEED ?=
HOURS ?= 1
EPOCH ?= 1
SOAKOUT ?= $(CURDIR)/soak/out/soak.json
.PHONY: soak soak-nightly check-soak
soak:
	cd soak && GOWORK=off SOAKSEED=$(SEED) SOAKFIRST=$(EPOCH) SOAKTIME=$(HOURS)h SOAKOUT=$(SOAKOUT) go test -run '^TestSoak$$' -timeout 0 -count=1 -v .

# soak-nightly: a Linux or macOS runner's idle fill (the CI fill list, at idle
# priority, 3 h a job): SOAKPAR soaks of SOAKHOURS at once, each with a
# random seed; each summary is a "soak-result:" line of the log, which
# scripts/soak-record.sh keeps in soak/results/ for check-soak.
SOAKPAR ?= 3
SOAKHOURS ?= 2.5
soak-nightly:
	./scripts/soak-par.sh $(SOAKPAR) $(SOAKHOURS) $(CURDIR)/soak/out/nightly

# The soak module builds and vets, its plans replay from their seeds,
# cmd/linkhop's chains (TCP, TLS, QUIC) hold their in-flight bound, and
# the recorded runs' clean hours are reported (soak/results).
check-soak:
	cd soak && GOWORK=off go vet ./... && GOWORK=off go test -count=1 -run '^(TestPlanReplay|TestDiagnoseSilent)$$' . && GOWORK=off go test -count=1 ./cmd/soakhours ./cmd/linkhop && GOWORK=off go run ./cmd/soakhours results/*.json

CI_WORKFLOW_FILE := .github/workflows/check.yml
# ci: what the GitHub workflow runs on a push (CI_WORKFLOW_FILE), run here.
# GitHub Actions is not a gate; make ci on the operator's Mac is (the build
# box is deleted, 2026-11-25). scripts/ci.sh reads the steps from
# the workflow file itself, so the two cannot drift; a pass on a clean tree
# is stamped and not rerun for the same tree.
# hooks: install the pre-push hook (scripts/pre-push): a push to main or a
# tag needs a green make ci result for that sha (scripts/ci.sh records it)
# or this clone's stamp for its tree; bypass only with
# NFLTR_CI_BYPASS=<reason> (logged to <git-common-dir>/ci-bypass.log).
.PHONY: ci hooks
ci:
	@CI_WORKFLOW=$(CI_WORKFLOW_FILE) ./scripts/ci.sh
hooks:
	@h="$$(git rev-parse --git-path hooks)/pre-push"; \
	if [ -e "$$h" ] && ! grep -q 'scripts/pre-push' "$$h"; then echo "hooks: $$h exists and is not this one; move it away first" >&2; exit 1; fi; \
	printf '#!/bin/sh\n# make hooks: scripts/pre-push of the checkout pushing (else of %s)\ns="$$(git rev-parse --show-toplevel)/scripts/pre-push"\n[ -x "$$s" ] || s=%s/scripts/pre-push\nexec "$$s" "$$@"\n' "$(CURDIR)" "$(CURDIR)" >"$$h" && chmod +x "$$h" && echo "hooks: installed $$h"

# The TLA+ models (spec/README.md): the session protocol on its two
# configurations, the Pool and keepAlive's liveness; spec-mutants: every bug put back is caught; spec-traces:
# tests run with -tags linktrace, each trace checked against the model;
# then every test traced (traces-all; spec/untraced.txt: the ones that cannot be, and why).
# Java and tla2tools.jar: scripts/fetch-tla.sh (cached, sha256-pinned).
.PHONY: spec spec-invariants spec-mutants spec-traces spec-nightly spec-nightly-wide
spec:
	./scripts/spec.sh check

# spec-invariants: spec without the session protocol's liveness properties,
# Refines only on LinkCrash.cfg (CI).
spec-invariants:
	./scripts/spec.sh invariants

# Then the code mutants (spec/code-mutants.txt): each spec action's code
# with one condition changed; the tests must fail with every one in.
spec-mutants: test-cicache test-fetch-tla
	./scripts/spec.sh mutants
	CODE_MUTANTS=1 go test -count=1 -parallel $${CODE_MUTANTS_PARALLEL:-4} -timeout 30m -run '^TestCodeMutants$$' -v . >$${TMPDIR:-/tmp}/code-mutants.out 2>&1; st=$$?; grep -E 'code_mutants_test.go:[0-9]+: (killed|open|unpinned|SURVIVED|BROKEN|code mutants:)|^(ok|FAIL)' $${TMPDIR:-/tmp}/code-mutants.out; exit $$st

# check-spec-map: every frame type, state constant and state field of the
# code has a row in spec/STATEMAP.md naming the spec's action or variable
# (spec_statemap_test.go), and every code mutant still applies.
.PHONY: check-spec-map
check-spec-map:
	go test -count=1 -run '^(TestSpecStateMap|TestCodeMutantsApply|TestSpecWritesMapped|TestSpecTraceEventsMapped)$$' -v .

# test-traces-all: a timed-out check is no verdict (75), a reject red (1),
# the checked pairs the same in two runs; jobcpus.sh's share.
.PHONY: test-traces-all
test-traces-all:
	./scripts/traces-all_test.sh

# spec-traces-ci, make ci's share of spec-traces: every recorder's tests
# run traced (spec.sh traces), and of each checker's distinct traces the
# ones that between them hold every step any of them took and TRACE_SAMPLE
# (2) of the rest are checked, rotated daily (scripts/trace-sample.sh, its
# test first); plus one trace per checker with a line no action maps, which
# must be rejected. spec-trace-mutants:
# the trace mutants of spec/code-mutants.txt (tests pass, the trace check
# rejects).
.PHONY: spec-traces-ci spec-trace-mutants
spec-traces-ci:
	./scripts/trace-sample_test.sh
	t0=$$(date +%s); TRACE_SAMPLE=$${TRACE_SAMPLE:-2} ./scripts/spec.sh traces && echo "spec-traces-ci: $$(($$(date +%s) - t0)) s"
spec-trace-mutants:
	t0=$$(date +%s); TRACE_MUTANTS=1 go test -count=1 -timeout 20m -run '^TestTraceMutants$$' -v . >$${TMPDIR:-/tmp}/trace-mutants.out 2>&1; st=$$?; grep -E 'trace_mutants_test.go:[0-9]+: |^(ok|FAIL)' $${TMPDIR:-/tmp}/trace-mutants.out; echo "spec-trace-mutants: $$(($$(date +%s) - t0)) s"; exit $$st

spec-traces: test-traces-all
	t0=$$(date +%s); ./scripts/spec.sh traces && echo "traces: $$(($$(date +%s) - t0)) s"
	TLC_JOBS=$(TLC_JOBS) ./scripts/spec.sh traces-all

# Early-exit pipes under pipefail (scripts/check-grepq.sh, a copy of
# nfltr's, kept identical): `producer | grep -q` reads SIGPIPE (141) as "not
# found"; the self-test reproduces the race.
.PHONY: check-grepq
check-grepq:
	./scripts/check-grepq.sh self-test
	./scripts/check-grepq.sh
# Spec drift (scripts/check-spec-drift.sh, a copy of nfltr's, kept
# identical; its test is nfltr's scripts/check_spec_drift_test.sh): every
# spec README's code-map entry exists, and the commits since origin/main
# that change a file a code map lists change that spec too or carry
# `Spec-Reviewed: <spec> <reason>`. The pre-push hook checks the pushed range.
.PHONY: check-spec-drift
check-spec-drift:
	./scripts/check-spec-drift.sh maps
	./scripts/check-spec-drift.sh ci

# check-meta: what scripts/pre-push runs on every push of main, a tag or a
# land/* branch, at the pushed commit: spec drift over
# META_RANGE=A..B (empty: only the code maps), so a drift finding is a
# push's, never first the train's.
.PHONY: check-meta
check-meta:
	@./scripts/check-spec-drift.sh maps
	@[ -z "$(META_RANGE)" ] || ./scripts/check-spec-drift.sh "$(META_RANGE)"

# check-fast (under 2 min): the checks that only read the
# source, the pre-push hook's (scripts/pre-push, every branch and tag push)
# and make ci's first job (.github/workflows/check.yml; a red one stops the
# others): gofmt, vet, the build here and for the other OS of the host pair,
# the identity and public-text checks' tests, the source-reading tests
# (internal/publictext and SOURCE_TESTS: docs, names, license headers, the
# spec maps), impact.sh's own test and check-meta (META_RANGE).
# A new test that only reads files belongs in SOURCE_TESTS.
SOURCE_TESTS := ^(TestDocCodeBlocksAreCompiled|TestExportedNamesDocumented|TestDocsNameNoGhosts|TestModuleBoundary|TestSourceFilesCarryLicenseHeader|TestSpecTraceEventsMapped|TestSpecWritesMapped|TestRelayedCloseTraceEventsMapped|TestSpecReadWaitEventsMapped|TestSpecStateMap|TestSpecStateMapRefuses|TestCodeMutantsApply)$$
.PHONY: check-fast build-cross check-source test-impact ci-impact
check-fast: check-fmt vet build build-cross test-identity check-source test-impact check-meta check-clockpar
# check-clockpar: no real clock (time.Sleep, After, NewTicker, NewTimer,
# Tick) in a test without `//realclock: <reason>`, every Test starts with
# t.Parallel() or says `//serial: <reason>`; scripts/clockpar-baseline.txt
# lists today's offenders and may only shrink (internal/clockpar).
.PHONY: check-clockpar
check-clockpar:
	GOWORK=off go test -count=1 ./internal/clockpar
	GOWORK=off go run ./internal/clockpar
build-cross:
	CGO_ENABLED=0 GOOS=$(if $(filter darwin,$(shell go env GOOS)),linux,darwin) go build ./...
check-source:
	go test -count=1 ./internal/publictext/
	go test -count=1 -run '$(SOURCE_TESTS)' .
test-impact:
	./scripts/impact_test.sh

# ci-impact BASE=<ref> (an iteration ticket, never a landing): check-fast,
# go test -race of the packages changed since BASE and the packages that
# import them, then the added or changed tests COUNT (20) times
# (scripts/impact.sh; a go.mod, script, Makefile or testdata change tests
# everything). On a VM: ci-run.sh linux link <sha> ci-impact BASE=<sha>.
ci-impact: check-fast
	@test -n "$(BASE)" || { echo "ci-impact: BASE=<ref> is required, e.g. make ci-impact BASE=origin/main" >&2; exit 2; }
	IMPACT_TEST="go test -count=1 -race" IMPACT_FULL="$(MAKE) test-race" ./scripts/impact.sh run $(BASE)

# spec-nightly: spec, then Link.cfg with its crash (invariants and Refines,
# 45 million states); spec-nightly-wide: the wider Pool and Link
# configurations. Each ran inside a 90 min bound as a nightly job on the
# deleted build box; no nightly runs them now.
spec-nightly: spec
	./scripts/spec.sh nightly

spec-nightly-wide:
	./scripts/spec.sh nightly-wide

# scripts/cicache.sh (the same file in every nfltr repository): the result
# cache of TLC runs and ProVerif models; a hit skips a check whose inputs
# did not change. Its soundness test, ahead of the first check using it.
.PHONY: test-cicache
test-cicache:
	./scripts/cicache_test.sh

# scripts/fetch-tla.sh: concurrent fetchers sharing one cache never see
# another's partial download; a good cache is used with no fetch.
.PHONY: test-fetch-tla
test-fetch-tla:
	./scripts/fetch-tla_test.sh

# test-clock-skew: the tests of every package whose tests name a date or an
# expiry, with time.Now 400 days ahead (scripts/test-clock-skew.sh, the
# same file in every Go repository): a fixture at a fixed date that the
# code checks against the wall clock fails here, not on the day it expires.
.PHONY: test-clock-skew
test-clock-skew:
	./scripts/test-clock-skew.sh

# The expected-red list (scripts/expected-red.txt): its script's own test,
# then each listed test run alone under -race: XFAIL while red; one that
# passes, is past its limit or races fails. make ci skips them elsewhere.
.PHONY: check-expected-red
check-expected-red:
	./scripts/expected-red_test.sh
	./scripts/expected-red.sh check -race -timeout 30m
