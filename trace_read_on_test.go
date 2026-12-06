// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

//go:build linktrace

package link

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestReadTraceWWriteIsWhatWasHanded: WriteTo's WWrite logs the bytes it
// handed the writer (SessionRead.tla WWrite hands the whole tail), not
// what a failing writer took: TestReadWriteToEndFreesTheClaim's trace,
// a WWrite of 0 after a pop of 2, was rejected.
func TestReadTraceWWriteIsWhatWasHanded(t *testing.T) {
	dir, err := os.MkdirTemp("", "readtrace") // not t.TempDir: the session's goroutines may still write as it is removed
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("LINKTRACE_READ", dir)
	s, p := openPair(t, v2cfg, v2cfg)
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
