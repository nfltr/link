// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestModuleBoundary: the module links the standard library and itself,
// nothing else, so it can be used and moved anywhere.
func TestModuleBoundary(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "./...").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for p := range strings.FieldsSeq(string(out)) {
		if p != "github.com/nfltr/link" && !strings.HasPrefix(p, "github.com/nfltr/link/") {
			t.Errorf("links %s: the module imports the standard library only", p)
		}
	}
}

// TestPathswitchModuleRetired: pathswitch is a package of this module and
// go.mod requires the last github.com/nfltr/link/pathswitch module version
// (v0.1.15, no packages), so a build that also requires an older one
// selects that version and finds the package here alone, not in two
// modules (go mod tidy drops the line: put it back).
func TestPathswitchModuleRetired(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", "{{.Module.Path}}", "./pathswitch").CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "github.com/nfltr/link" {
		t.Errorf("package pathswitch comes from %q (err %v), want module github.com/nfltr/link", out, err)
	}
	out, err = exec.Command("go", "list", "-m", "-f", "{{.Version}}", "github.com/nfltr/link/pathswitch").CombinedOutput()
	if v := strings.TrimSpace(string(out)); err != nil || !strings.HasPrefix(v, "v0.1.15") {
		t.Errorf("go.mod requires github.com/nfltr/link/pathswitch %q (err %v), want its last version v0.1.15 (the line go mod tidy drops; see go.mod)", v, err)
	}
}

func TestSourceFilesCarryLicenseHeader(t *testing.T) {
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		switch filepath.Ext(path) {
		case ".go", ".sh":
		default:
			if filepath.Base(path) != "Makefile" {
				return nil
			}
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := strings.SplitN(string(data), "\n", 5)
		if !strings.Contains(strings.Join(lines[:min(4, len(lines))], "\n"), "SPDX-License-Identifier: Apache-2.0") {
			t.Errorf("%s: no SPDX-License-Identifier: Apache-2.0 header in its first lines", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
