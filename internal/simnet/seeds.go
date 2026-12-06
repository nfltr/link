// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package simnet

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func env(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v >= 0 {
		return v
	}
	return def
}

// Seeds runs f on seeds from LINKSIM_SEED (default 1), one run of
// LINKSIM_RUN steps (default 1000) each, until LINKSIM_STEPS steps
// (default def, a quarter under -short) or LINKSIM_SECONDS ran, and logs
// the seed range covered. A failing seed fails t with its replay
// command; with LINKSIM_ALL every failing seed is reported.
func Seeds(t *testing.T, def int, f func(seed uint64, steps int) error) {
	t.Helper()
	first, err := strconv.ParseUint(os.Getenv("LINKSIM_SEED"), 10, 64)
	if err != nil {
		first = 1
	}
	total := env("LINKSIM_STEPS", def)
	if testing.Short() && os.Getenv("LINKSIM_STEPS") == "" {
		total = def / 4
	}
	per := env("LINKSIM_RUN", 1000)
	budget := time.Duration(env("LINKSIM_SECONDS", 0)) * time.Second
	start := time.Now()
	seed, done, failed := first, 0, 0
	for done < total && (budget == 0 || time.Since(start) < budget) {
		if err := f(seed, per); err != nil {
			if os.Getenv("LINKSIM_ALL") == "" {
				t.Fatalf("%s seed %d: %v\nreplay: make sim RUN=%s SEED=%d STEPS=%d (REPEAT=n: n tries; TestSimChainBound's interleaving is Go's)", t.Name(), seed, err, t.Name(), seed, per)
			}
			failed++
			t.Errorf("%s seed %d: %.300v", t.Name(), seed, err)
		}
		seed++
		done += per
	}
	t.Logf("%s: seeds %d..%d, %d steps, %d failed, in %v", t.Name(), first, seed-1, done, failed, time.Since(start).Round(time.Millisecond))
}
