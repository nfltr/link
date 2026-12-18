// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package peerlink

import (
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// lostOnWrite takes the client's Lost while its write's bytes are already
// on the session: another goroutine's abort between the write and its
// return.
type lostOnWrite struct {
	net.Conn
	j *joint
}

func (c lostOnWrite) Write(p []byte) (int, error) {
	traceJoin(c.j, "Lost", 0)
	return len(p), nil
}

// TestTraceCopyBeforeAConcurrentLost: a write's Copy is logged before a
// Lost taken while the write runs (spec/Join.tla: no Copy after Lost);
// logged once the write returned, it landed after it (a
// rejected join trace in make spec-traces).
func TestTraceCopyBeforeAConcurrentLost(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "join.ndjson")
	j := &joint{tr: &joinTrace{path: path}}
	w := &connWriter{c: lostOnWrite{j: j}, moved: &atomic.Int64{}, tj: j}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	traceMu.Lock()
	f := traceFiles[path]
	delete(traceFiles, path)
	traceMu.Unlock()
	_ = f.Close()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\"ev\":\"Copy\",\"n\":0}\n{\"ev\":\"Lost\",\"n\":0}\n"; string(b) != want {
		t.Fatalf("trace:\n%s\nwant:\n%s", b, want)
	}
}
