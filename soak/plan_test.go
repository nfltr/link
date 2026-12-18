// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package soak

import (
	"fmt"
	mrand "math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

// fault is one fault of an epoch's plan: at a fraction of the epoch, its
// kind, how long it lasts (stall, delay, throttle) and its argument (delay
// in ms, throttle in bytes/s, reset: bytes written before the reset).
type fault struct {
	At   float64
	Kind string
	For  time.Duration
	Arg  int64
}

func (f fault) String() string {
	s := fmt.Sprintf("%.3f %s", f.At, f.Kind)
	if f.For > 0 {
		s += " " + f.For.Round(time.Millisecond).String()
	}
	if f.Arg > 0 {
		s += fmt.Sprintf(" %d", f.Arg)
	}
	return s
}

// planString is a plan as the summary records it.
func planString(e int, p []fault) string {
	s := make([]string, len(p))
	for i, f := range p {
		s[i] = f.String()
	}
	return fmt.Sprintf("e%d: %s", e, strings.Join(s, "; "))
}

// epochRand is the source of everything random in epoch e of config i
// under seed: its plan and its workers' sizes. The same seed, epoch and
// config give the same plan (exact replay of the faults; the sockets'
// interleaving is the host's).
func epochRand(seed uint64, e, i int, stream uint64) *mrand.Rand {
	return mrand.New(mrand.NewPCG(seed, uint64(e)<<16|uint64(i)<<8|stream))
}

// pairKinds are the faults a pair's plan draws from: cut (TCP: every
// connection reset; UDP: the flows go silent), fin (TCP: both writing
// halves closed) or move (UDP: every flow rebound to a new port, QUIC
// connection migration), reset (one session reset mid-write: the others
// must not notice), stall (the path holds its bytes, UDP drops them, up to
// twice the dead-peer bound), delay (1-100 ms each way) and throttle
// (128 KiB/s to 4 MiB/s).
func pairKinds(quic bool) []string {
	if quic {
		return []string{"cut", "move", "reset", "stall", "delay", "throttle"}
	}
	return []string{"cut", "fin", "reset", "stall", "delay", "throttle"}
}

// plan draws a pair's epoch: 2 to 6 faults at points in [0.05, 0.7) of
// it, then its end at [0.75, 0.9): blackhole (idle probes, then the path
// silent for good: the dead-peer bound is measured) or goaway (B drains
// while the workers still open).
func plan(r *mrand.Rand, quic bool, deadAfter time.Duration) []fault {
	kinds := pairKinds(quic)
	var p []fault
	for range 2 + r.IntN(5) {
		f := fault{At: 0.05 + 0.65*r.Float64(), Kind: kinds[r.IntN(len(kinds))]}
		switch f.Kind {
		case "stall":
			f.For = 100*time.Millisecond + time.Duration(r.Int64N(int64(2*deadAfter)))
		case "delay":
			f.For = 2*time.Second + time.Duration(r.Int64N(int64(18*time.Second)))
			f.Arg = 1 + r.Int64N(100)
		case "throttle":
			f.For = 2*time.Second + time.Duration(r.Int64N(int64(18*time.Second)))
			f.Arg = 128<<10 + r.Int64N(4<<20-128<<10)
		case "reset":
			f.Arg = r.Int64N(1 << 20)
		}
		p = append(p, f)
	}
	slices.SortFunc(p, func(a, b fault) int {
		switch {
		case a.At < b.At:
			return -1
		case a.At > b.At:
			return 1
		}
		return 0
	})
	end := fault{At: 0.75 + 0.15*r.Float64(), Kind: "blackhole"}
	if r.IntN(2) == 0 {
		end.Kind = "goaway"
	}
	return append(p, end)
}

// chainPlan draws the chain's epoch: the middle link cut, fined or
// stalled at [0.1, 0.4), a stalled far reader's in-flight bytes measured
// at [0.45, 0.6), then at [0.65, 0.8) hop 2 killed, drained or its link
// black-holed.
func chainPlan(r *mrand.Rand, deadAfter time.Duration) []fault {
	mid := fault{At: 0.1 + 0.3*r.Float64(), Kind: []string{"cut", "fin", "stall"}[r.IntN(3)]}
	if mid.Kind == "stall" {
		mid.For = 100*time.Millisecond + time.Duration(r.Int64N(int64(2*deadAfter)))
	}
	return []fault{
		mid,
		{At: 0.45 + 0.15*r.Float64(), Kind: "inflight"},
		{At: 0.65 + 0.15*r.Float64(), Kind: []string{"kill", "drain", "blackhole"}[r.IntN(3)]},
	}
}

// TestPlanReplay: a seed gives the same plans again (replay), another
// epoch or config a different one; over many seeds every kind of fault
// and end comes up, each inside its window of the epoch.
func TestPlanReplay(t *testing.T) {
	t.Parallel()

	const dead = 4500 * time.Millisecond
	a := planString(3, plan(epochRand(42, 3, 1, 0), false, dead))
	if b := planString(3, plan(epochRand(42, 3, 1, 0), false, dead)); a != b {
		t.Fatalf("seed 42 epoch 3 planned %q, then %q", a, b)
	}
	if b := planString(3, plan(epochRand(42, 4, 1, 0), false, dead)); a[3:] == b[3:] {
		t.Fatalf("epochs 3 and 4 of seed 42 planned the same: %q", a)
	}
	seen := map[string]bool{}
	for seed := range uint64(2000) {
		for _, quic := range []bool{false, true} {
			p := plan(epochRand(seed, 1, 0, 0), quic, dead)
			for k, f := range p {
				seen[f.Kind] = true
				last := k == len(p)-1
				if last != (f.Kind == "blackhole" || f.Kind == "goaway") || f.At < 0.05 || f.At >= 0.9 || (k > 0 && f.At < p[k-1].At) {
					t.Fatalf("seed %d: %s", seed, planString(1, p))
				}
				if f.Kind == "stall" && f.For > 2*dead+100*time.Millisecond {
					t.Fatalf("seed %d: a stall over twice the dead-peer bound: %v", seed, f)
				}
			}
		}
		for _, f := range chainPlan(epochRand(seed, 1, 4, 0), dead) {
			seen["chain-"+f.Kind] = true
		}
	}
	for _, k := range []string{"cut", "fin", "move", "reset", "stall", "delay", "throttle", "blackhole", "goaway",
		"chain-cut", "chain-fin", "chain-stall", "chain-inflight", "chain-kill", "chain-drain", "chain-blackhole"} {
		if !seen[k] {
			t.Errorf("no plan of 2000 seeds had %s", k)
		}
	}
}
