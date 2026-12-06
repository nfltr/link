// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// Code mutants (spec/code-mutants.txt, `make spec-mutants`): each puts
// one changed condition into the code a spec action models; the tests it
// names must fail with it in (killed). A survivor is a missing test or a
// gap in the spec. The mutant goes in with `go test -overlay`, so the
// tree is never changed and an interrupted run leaves nothing behind.
// First each mutant's tests run with no mutant in: they must pass (the
// control). CODE_MUTANTS_DISCOVER=1 runs the whole package for each
// mutant instead and lists every test that kills it, to pick its `run`.
// Without CODE_MUTANTS=1 only the cheap part runs: every mutant's `old`
// is in its file exactly once, so a mutant never silently stops applying.

type codeMutant struct {
	name, action, dir, run, file, old, new string
}

func readCodeMutants(t *testing.T) []codeMutant {
	t.Helper()
	b, err := os.ReadFile("spec/code-mutants.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []codeMutant
	var m *codeMutant
	for i, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "mutant":
			out = append(out, codeMutant{})
			m = &out[len(out)-1]
			m.name, m.action, _ = strings.Cut(val, " ")
		case "old", "new": // \n and \t: a newline and a tab
			val = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(val)
			fallthrough
		case "dir", "run", "file":
			if m == nil {
				t.Fatalf("spec/code-mutants.txt:%d: %s before the first mutant", i+1, key)
			}
			*map[string]*string{"dir": &m.dir, "run": &m.run, "file": &m.file, "old": &m.old, "new": &m.new}[key] = val
		default:
			t.Fatalf("spec/code-mutants.txt:%d: unknown key %q", i+1, key)
		}
	}
	names := map[string]bool{}
	for i := range out {
		m := &out[i]
		if m.name == "" || m.action == "" || m.run == "" || m.file == "" || m.old == "" || m.old == m.new {
			t.Fatalf("spec/code-mutants.txt: mutant %q needs an action, run, file, old and a different new", m.name)
		}
		if names[m.name] {
			t.Fatalf("spec/code-mutants.txt: two mutants named %q", m.name)
		}
		names[m.name] = true
		if m.dir == "" {
			m.dir = "."
		}
	}
	return out
}

// mutantSource returns the file with the mutant in; old must be there once.
func mutantSource(t *testing.T, m codeMutant) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(m.dir, m.file)) // #nosec G304 -- a file spec/code-mutants.txt names
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), m.old); n != 1 {
		t.Fatalf("mutant %s: %q is in %s/%s %d times, want once: update spec/code-mutants.txt", m.name, m.old, m.dir, m.file, n)
	}
	return []byte(strings.Replace(string(b), m.old, m.new, 1))
}

func TestCodeMutantsApply(t *testing.T) {
	ms := readCodeMutants(t)
	if len(ms) == 0 {
		t.Fatal("spec/code-mutants.txt has no mutants")
	}
	for _, m := range ms {
		mutantSource(t, m)
		if !specHas(t, strings.Split(m.action, ":")[0], strings.Split(m.action+":", ":")[1]) {
			t.Errorf("mutant %s: %s is no action of that spec", m.name, m.action)
		}
	}
}

func TestCodeMutants(t *testing.T) {
	if os.Getenv("CODE_MUTANTS") == "" {
		t.Skip("CODE_MUTANTS=1 runs each mutant's tests (make spec-mutants)")
	}
	ms := readCodeMutants(t)
	if only := os.Getenv("CODE_MUTANTS_ONLY"); only != "" {
		re := regexp.MustCompile(only)
		ms = slicesFilter(ms, func(m codeMutant) bool { return re.MatchString(m.name) })
	}
	discover := os.Getenv("CODE_MUTANTS_DISCOVER") != ""
	work := t.TempDir()
	// goTest runs the -run pattern's tests in dir, with the overlay ov ("":
	// none); without -failfast in discovery, every test of the package.
	goTest := func(dir, run, ov string, timeout time.Duration) (string, error) {
		args := []string{"test", "-count=1", "-timeout=" + timeout.String()}
		if ov != "" {
			args = append(args, "-overlay="+ov)
		}
		if discover {
			args = append(args, ".")
		} else {
			args = append(args, "-failfast", "-run", run, ".")
		}
		cmd := exec.Command("go", args...) // #nosec G204 -- the checked-in mutant list
		cmd.Dir = dir
		cmd.Env = []string{"GOWORK=off"}
		for _, kv := range os.Environ() { // not CODE_MUTANTS: the child would run every mutant again
			if !strings.HasPrefix(kv, "CODE_MUTANTS") && !strings.HasPrefix(kv, "GOWORK=") {
				cmd.Env = append(cmd.Env, kv)
			}
		}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	// The control: each pattern's tests pass without a mutant, or every
	// kill would be false; a mutant's tests get three times as long, and
	// a minute more, before a hang counts as its kill.
	key := func(m codeMutant) string { // a mutant's tests: its control's key
		if discover {
			return m.dir
		}
		return m.dir + " " + m.run
	}
	base := map[string]time.Duration{}
	for _, m := range ms {
		if _, ok := base[key(m)]; ok {
			continue
		}
		t0 := time.Now()
		if out, err := goTest(m.dir, m.run, "", 10*time.Minute); err != nil {
			t.Fatalf("the tests of mutant %s fail with no mutant in (%s -run %q): fix them first\n%s", m.name, m.dir, m.run, out)
		}
		base[key(m)] = time.Since(t0)
	}
	var survived []string
	results := make([]string, len(ms))
	t.Run("all", func(t *testing.T) {
		for i, m := range ms {
			t.Run(m.name, func(t *testing.T) {
				t.Parallel()
				src := mutantSource(t, m)
				d := filepath.Join(work, m.name)
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
				abs, err := filepath.Abs(filepath.Join(m.dir, m.file))
				if err != nil {
					t.Fatal(err)
				}
				mf := filepath.Join(d, m.file)
				ov := filepath.Join(d, "overlay.json")
				j, _ := json.Marshal(map[string]map[string]string{"Replace": {abs: mf}})
				if err := os.WriteFile(mf, src, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(ov, j, 0o600); err != nil {
					t.Fatal(err)
				}
				limit := 3*base[key(m)] + time.Minute
				out, err := goTest(m.dir, m.run, ov, limit)
				failed := regexp.MustCompile(`(?m)^--- FAIL: (\S+)`).FindAllStringSubmatch(out, -1)
				var by []string
				for _, f := range failed {
					by = append(by, f[1])
				}
				switch {
				case strings.Contains(out, "[build failed]") || strings.Contains(out, "[setup failed]"):
					t.Errorf("mutant %s (%s) does not build:\n%s", m.name, m.action, out)
					results[i] = "BROKEN   " + m.name
				case err == nil:
					results[i] = "SURVIVED " + m.name + " (" + m.action + "): " + m.run
				case strings.Contains(out, "panic: test timed out"):
					results[i] = "killed   " + m.name + " (" + m.action + ") by a hang past " + limit.Round(time.Second).String() + " " + strings.Join(by, " ")
				case len(by) == 0:
					results[i] = "killed   " + m.name + " (" + m.action + ") by a panic"
				default:
					results[i] = "killed   " + m.name + " (" + m.action + ") by " + strings.Join(by, " ")
				}
			})
		}
	})
	killed := 0
	for _, r := range results {
		t.Log(r)
		switch {
		case strings.HasPrefix(r, "killed"):
			killed++
		case strings.HasPrefix(r, "SURVIVED"):
			survived = append(survived, r)
		}
	}
	// The actions no mutant covers yet, of the traced specs.
	covered := map[string]bool{}
	for _, m := range readCodeMutants(t) {
		covered[m.action] = true
	}
	var open []string
	files, _ := filepath.Glob("spec/Trace*.tla")
	for _, f := range files {
		b, _ := os.ReadFile(f) // #nosec G304 -- spec/Trace*.tla
		mod := strings.TrimPrefix(filepath.Base(f), "Trace")
		if mod == ".tla" {
			mod = "Trace.tla"
		}
		evs := map[string]bool{}
		for _, e := range regexp.MustCompile(`ev = "([A-Za-z0-9]+)"`).FindAllStringSubmatch(string(b), -1) {
			evs[e[1]] = true
		}
		for e := range evs {
			if !covered[filepath.Base(f)+":"+e] {
				open = append(open, filepath.Base(f)+":"+e)
			}
		}
	}
	sort.Strings(open)
	t.Logf("code mutants: %d killed, %d survived of %d; traced actions without a mutant: %d %v", killed, len(survived), len(ms), len(open), open)
	if len(survived) > 0 {
		t.Errorf("surviving mutants (add the test that kills each, or extend the spec, TLC first):\n%s", strings.Join(survived, "\n"))
	}
}

func slicesFilter[T any](s []T, keep func(T) bool) []T {
	var out []T
	for _, v := range s {
		if keep(v) {
			out = append(out, v)
		}
	}
	return out
}
