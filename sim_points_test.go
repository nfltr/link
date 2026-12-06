// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

// SimPoints makes every race window a test hook marks call f with the
// window's name (sim_test.go: the simulator holds the goroutine there
// for steps its seed chooses); nil turns them off.
func SimPoints(f func(point string)) {
	if f == nil {
		testHookOpenChecked.Store(nil)
		testHookCloseWriteSent.Store(nil)
		return
	}
	oc := func() { f("OpenChecked") }
	cw := func() { f("CloseWriteSent") }
	testHookOpenChecked.Store(&oc)
	testHookCloseWriteSent.Store(&cw)
}
