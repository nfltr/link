// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

// Command soakhours reports the soak's cumulative clean hours from the
// recorded runs (soak/results/*.json, make check-soak): the hours of the
// passing runs with a seed (every fault drawn from it) on Linux with the
// chain's windows growing (chain_windows "grow"), against
// the 24 h target, and every failed run with the command that replays it.
// It exits 1 only on a file it cannot read as a summary.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type summary struct {
	Seed     uint64   `json:"seed"`
	Duration float64  `json:"duration_s"`
	OS       string   `json:"os"`
	Pass     bool     `json:"pass"`
	Failures []string `json:"failures"`
	Windows  string   `json:"chain_windows"`
}

const target = 24.0

func main() {
	var clean, other, failed float64
	runs := 0
	for _, f := range os.Args[1:] {
		b, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintln(os.Stderr, "soakhours:", err)
			os.Exit(1)
		}
		var s summary
		if err := json.Unmarshal(b, &s); err != nil || s.Duration <= 0 {
			fmt.Fprintf(os.Stderr, "soakhours: %s is not a soak summary (%v): remove it or keep it with scripts/soak-record.sh\n", f, err)
			os.Exit(1)
		}
		h := s.Duration / 3600
		switch {
		case !s.Pass:
			failed += h
			fmt.Printf("soakhours: FAILED %s (seed %d, %.2f h): %s\n", filepath.Base(f), s.Seed, h, strings.Join(s.Failures, "; "))
			if s.Seed != 0 {
				fmt.Printf("soakhours:   replay: make soak SEED=%d HOURS=%.2f\n", s.Seed, h)
			}
		case s.Seed != 0 && strings.HasPrefix(s.OS, "linux/") && s.Windows == "grow":
			clean += h
			runs++
		default:
			other += h // fixed fault points (before seeds), fixed chain windows, or not Linux
		}
	}
	fmt.Printf("soakhours: %.2f h clean on Linux with seeded faults (%d runs) of the %.0f h target", clean, runs, target)
	if clean < target {
		fmt.Printf(", %.2f h to go (make soak-nightly on Linux, then scripts/soak-record.sh <its log>)", target-clean)
	}
	fmt.Printf("; %.2f h other passing runs (fixed fault points, fixed chain windows or macOS), %.2f h failed\n", other, failed)
}
