// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestScan: a planted untagged time.Sleep and a Test without t.Parallel
// are offenders; tagged ones, a parallel Test and testdata are not; a
// realclock reason outside the allowed ones is refused.
func TestScan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := `package p

import (
	"testing"
	tm "time"
)

func TestSerial(t *testing.T) { tm.Sleep(1) }

func TestParallel(t *testing.T) {
	t.Parallel()
	<-tm.After(1) //realclock: real-socket smoke
}

// serial: sets a process-wide hook (as gofmt writes a doc comment)
func TestTaggedSerial(t *testing.T) { tm.Sleep(1) //realclock: kernel
}

//realclock: kernel behaviour (SO_LINGER)
func helper() { tm.Sleep(1); tm.NewTimer(1) }

func helper2() { tm.Sleep(1) //realclock: because
}

func Testable() {}
`
	for name, body := range map[string]string{"a_test.go": src, "testdata/b_test.go": src, "c.go": src} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found, bad, err := scan(dir)
	if err != nil {
		t.Fatal(err)
	}
	a := filepath.ToSlash(filepath.Join(dir, "a_test.go"))
	want := []string{"clock " + a + " TestSerial", "serial " + a + " TestSerial"}
	if !reflect.DeepEqual(found, want) {
		t.Errorf("found %q, want %q", found, want)
	}
	if len(bad) != 1 {
		t.Errorf("bad %q, want one (the reason %q)", bad, "because")
	}
}
