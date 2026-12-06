// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build race

package pathswitch

// raceEnabled: the runtime shuffles its run queue under -race
// (runtime/proc.go randomizeScheduler), so a run's interleaving is not
// the seed's alone there.
const raceEnabled = true
