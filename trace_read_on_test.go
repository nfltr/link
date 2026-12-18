// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestReadTraceWWriteIsWhatWasHanded: WriteTo's WWrite logs the bytes it
// handed the writer (SessionRead.tla WWrite hands the whole tail), not
// what a failing writer took: TestReadWriteToEndFreesTheClaim's trace,
// a WWrite of 0 after a pop of 2, was rejected.
// serial: sets the environment
func TestReadTraceWWriteIsWhatWasHanded(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LINKTRACE_READ", dir)
	// The Muxes are closed and their Serves done before dir goes (the
	// cleanups run last first): a session's last steps, logged as its
	// Mux ends, opened a file in a removed dir (traces-all, 2026-12-06).
	got := make(chan *Session, 1)
	c, sv := v2pair(t, v2cfg, v2cfg)
	dm, lm := NewMux(c), NewMux(sv)
	var wg sync.WaitGroup
	for _, m := range []*Mux{dm, lm} {
		wg.Go(func() { _ = m.Serve(func(_ []byte, s *Session) { got <- s }) })
	}
	t.Cleanup(func() { _, _ = dm.Close(), lm.Close(); wg.Wait() })
	s, err := dm.Open(context.Background(), []byte("h"))
	if err != nil {
		t.Fatal(err)
	}
	p := <-got
	if _, err := p.Write([]byte("ab")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteTo(failWriter{errors.New("boom")}); err == nil {
		t.Fatal("WriteTo to a failing writer: nil")
	}
	fs, _ := filepath.Glob(filepath.Join(dir, "*.ndjson"))
	for _, f := range fs {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"ev":"WWrite","n":0`) {
			t.Fatalf("%s: WWrite of 0 bytes after a pop of 2:\n%s", f, b)
		}
	}
	if len(fs) == 0 {
		t.Fatal("no read trace written")
	}
}
