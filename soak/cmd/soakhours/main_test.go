// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A seeded, growing-window pass counts on Linux and on macOS, and each
// counted run's line names its platform; fixed windows, other OSes and a
// run of one config alone (SOAKONLY, a replay) do not count.
func TestCountsLinuxAndDarwin(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	files := []string{
		write("l.json", `{"seed":1,"duration_s":7200,"os":"linux/amd64","pass":true,"chain_windows":"grow"}`),
		write("d.json", `{"seed":2,"duration_s":3600,"os":"darwin/arm64","pass":true,"chain_windows":"grow"}`),
		write("f.json", `{"seed":3,"duration_s":3600,"os":"darwin/arm64","pass":true}`),
		write("w.json", `{"seed":4,"duration_s":3600,"os":"windows/amd64","pass":true,"chain_windows":"grow"}`),
		write("o.json", `{"seed":5,"duration_s":3600,"os":"darwin/arm64","pass":true,"chain_windows":"grow","only":"link-forward"}`),
	}
	var out strings.Builder
	if err := report(&out, files); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"clean l.json (seed 1, 2.00 h, linux/amd64)",
		"clean d.json (seed 2, 1.00 h, darwin/arm64)",
		"3.00 h clean on Linux and macOS with seeded faults (2 runs)",
		"3.00 h other passing runs",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}
