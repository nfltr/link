// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package peerlinktest

import (
	"net"
	"testing"
)

// TestProxyPipesListedOnceTargetAccepts: a connection's pipes are in
// Pipes once the target accepted it, however late the Proxy's accept loop
// runs after its dial returned (TestProxyPipes read none on Linux CI
// right after its target's Accept: the pipes were added after the dial).
// serial: sets the package variable dialed
func TestProxyPipesListedOnceTargetAccepts(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close() //nolint:errcheck
	release := make(chan struct{})
	hold := func() { <-release } // the accept loop, descheduled after its dial
	dialed.Store(&hold)
	defer dialed.Store(nil)
	defer close(release)
	p := NewProxy(t, ln.Addr().String())
	c, err := net.Dial("tcp", p.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close() //nolint:errcheck
	tc, err := ln.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer tc.Close() //nolint:errcheck
	if ps := p.Pipes(); len(ps) != 2 || ps[0].Conn != 1 || ps[1].Conn != 1 {
		t.Fatalf("pipes %+v once the target accepted, want both directions of one connection", ps)
	}
}
