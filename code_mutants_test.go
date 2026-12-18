// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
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
// A mutant with an `open` line is a known survivor (a finding not fixed
// yet): listed, not run (CODE_MUTANTS_OPEN=1 runs it too, and fails once
// it is killed: its open line must go).
// Without CODE_MUTANTS=1 only the cheap part runs: every mutant's `old`
// is in its file exactly once, so a mutant never silently stops applying.

type codeMutant struct {
	name, action, dir, run, file, old, new string
	open                                   string // a known survivor: why (an open finding), reported, not failed
	trace                                  string // a trace mutant: the checker (spec.sh check1) that must reject its run's trace
}

// codeEnv: the traced actions spec/code-mutants.txt declares no code of
// ours takes (its `env` lines), and why; set by readCodeMutants.
var codeEnv map[string]string

func readCodeMutants(t *testing.T) []codeMutant {
	t.Helper()
	b, err := os.ReadFile("spec/code-mutants.txt")
	if err != nil {
		t.Fatal(err)
	}
	ms, env, err := parseCodeMutants(string(b))
	if err != nil {
		t.Fatal(err)
	}
	codeEnv = env
	return ms
}

// parseCodeMutants reads spec/code-mutants.txt's text: its mutants and
// its env lines (action: why).
func parseCodeMutants(text string) ([]codeMutant, map[string]string, error) {
	var out []codeMutant
	env := map[string]string{}
	var m *codeMutant
	for i, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "#") || strings.TrimSpace(line) == "" {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "env": // an action no code of ours takes: the network's, a test harness's
			a, why, _ := strings.Cut(val, " ")
			if len(strings.Fields(why)) < 3 {
				return nil, nil, fmt.Errorf("spec/code-mutants.txt:%d: env %s needs why no code of ours takes it", i+1, a)
			}
			env[a] = why
			m = nil
			continue
		case "mutant":
			out = append(out, codeMutant{})
			m = &out[len(out)-1]
			m.name, m.action, _ = strings.Cut(val, " ")
		case "old", "new": // \n and \t: a newline and a tab
			val = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(val)
			fallthrough
		case "dir", "run", "file", "open", "trace":
			if m == nil {
				return nil, nil, fmt.Errorf("spec/code-mutants.txt:%d: %s outside a mutant: start one with `mutant <name> <Spec.tla>:<Action>`", i+1, key)
			}
			*map[string]*string{"dir": &m.dir, "run": &m.run, "file": &m.file, "old": &m.old, "new": &m.new, "open": &m.open, "trace": &m.trace}[key] = val
		default:
			return nil, nil, fmt.Errorf("spec/code-mutants.txt:%d: unknown key %q (mutant, dir, run, file, old, new, open, trace, env)", i+1, key)
		}
	}
	names := map[string]bool{}
	for i := range out {
		m := &out[i]
		if m.name == "" || m.action == "" || m.run == "" || m.file == "" || m.old == "" || m.old == m.new {
			return nil, nil, fmt.Errorf("spec/code-mutants.txt: mutant %q needs an action, run, file, old and a different new", m.name)
		}
		if names[m.name] {
			return nil, nil, fmt.Errorf("spec/code-mutants.txt: two mutants named %q: rename one", m.name)
		}
		names[m.name] = true
		if m.dir == "" {
			m.dir = "."
		}
		if _, ok := traceCheckers[m.trace]; m.trace != "" && (!ok || m.open != "") {
			return nil, nil, fmt.Errorf("spec/code-mutants.txt: mutant %q: trace %q is no checker of TestTraceMutants (or has an open line)", m.name, m.trace)
		}
	}
	return out, env, nil
}

// TestCodeMutantsRefuses: each refusal of a bad mutant list names its fix.
func TestCodeMutantsRefuses(t *testing.T) {
	t.Parallel()

	ok := "mutant a Trace.tla:Open\nrun .\nfile conn.go\nold x\nnew y\n"
	for _, c := range []struct{ text, want string }{
		{"env Trace.tla:Up harness\n", "needs why no code of ours takes it"},
		{"run .\n", "outside a mutant: start one with"},
		{"mutant a Trace.tla:Open\nwhat x\n", "unknown key \"what\""},
		{"mutant a Trace.tla:Open\nrun .\nfile conn.go\nold x\nnew x\n", "needs an action, run, file, old and a different new"},
		{ok + ok, "two mutants named \"a\": rename one"},
		{ok + "trace nope\n", "is no checker of TestTraceMutants"},
	} {
		if _, _, err := parseCodeMutants(c.text); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want an error with %q", c.text, err, c.want)
		}
	}
	ms, env, err := parseCodeMutants(ok + "env Trace.tla:Up the harness starts it\n")
	if err != nil || len(ms) != 1 || ms[0].dir != "." || env["Trace.tla:Up"] == "" {
		t.Errorf("a good list: %+v, %v, %v", ms, env, err)
	}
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

// serial: sets the package variable codeEnv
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
	for a := range codeEnv {
		if !specHas(t, strings.Split(a, ":")[0], strings.Split(a+":", ":")[1]) {
			t.Errorf("spec/code-mutants.txt: env %s is no action of that spec", a)
		}
	}
	if open := uncovered(t, ms); len(open) > 0 {
		t.Errorf("%d traced spec actions have no code mutant (add one to spec/code-mutants.txt, or an env line naming why no code of ours takes it): %v", len(open), open)
	}
}

// serial: sets the package variable codeEnv
func TestCodeMutants(t *testing.T) {
	if os.Getenv("CODE_MUTANTS") == "" {
		t.Skip("CODE_MUTANTS=1 runs each mutant's tests (make spec-mutants)")
	}
	ms := readCodeMutants(t)
	ms = slices.DeleteFunc(ms, func(m codeMutant) bool { return m.trace != "" }) // TestTraceMutants'
	if only := os.Getenv("CODE_MUTANTS_ONLY"); only != "" {
		re := regexp.MustCompile(only)
		ms = slices.DeleteFunc(ms, func(m codeMutant) bool { return !re.MatchString(m.name) })
	}
	discover := os.Getenv("CODE_MUTANTS_DISCOVER") != ""
	if discover { // the mutants whose tests are not picked yet
		ms = slices.DeleteFunc(ms, func(m codeMutant) bool { return m.run != "." || m.open != "" })
	}
	var known, unpinned []string // the open findings, run only with CODE_MUTANTS_OPEN=1 (each runs its package whole)
	if !discover {               // a mutant whose tests are not picked yet would run its package whole
		for _, m := range ms {
			if m.run == "." && m.open == "" {
				unpinned = append(unpinned, m.name+" ("+m.action+")")
			}
		}
		ms = slices.DeleteFunc(ms, func(m codeMutant) bool { return m.run == "." && m.open == "" })
	}
	if os.Getenv("CODE_MUTANTS_OPEN") == "" {
		for _, m := range ms {
			if m.open != "" {
				known = append(known, m.name+" ("+m.action+"): "+m.open)
			}
		}
		ms = slices.DeleteFunc(ms, func(m codeMutant) bool { return m.open != "" })
	}
	work := t.TempDir()
	// goTest runs the -run pattern's tests in dir, with the overlay ov ("":
	// none); without -failfast in discovery, every test of the package.
	goTest := func(dir, run, ov string, timeout time.Duration) (string, error) {
		count := "-count=1"
		if ov != "" && !discover {
			count = "-count=3" // a race a mutant opens is caught on some runs only
		}
		args := []string{"test", count, "-timeout=" + timeout.String()}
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
	// kill would be false; a mutant's tests (run three times) get nine times as long, and
	// a minute more, before a hang counts as its kill.
	key := func(m codeMutant) string { return m.dir } // a mutant's control: its package's
	runs := map[string][]string{}                     // each package's control runs every pattern of its mutants
	for _, m := range ms {
		if !slices.Contains(runs[m.dir], m.run) {
			runs[m.dir] = append(runs[m.dir], m.run)
		}
	}
	base := map[string]time.Duration{}
	var mu sync.Mutex
	t.Run("control", func(t *testing.T) {
		for _, m := range ms {
			if _, ok := base[key(m)]; ok {
				continue
			}
			base[key(m)] = 0
			t.Run(m.dir, func(t *testing.T) {
				t.Parallel()
				t0 := time.Now()
				run := strings.Join(runs[m.dir], "|")
				if out, err := goTest(m.dir, run, "", 10*time.Minute); err != nil {
					t.Fatalf("the tests of the mutants in %s fail with no mutant in (-run %q): fix them first\n%s", m.dir, run, out)
				}
				mu.Lock()
				base[key(m)] = time.Since(t0)
				mu.Unlock()
			})
		}
	})
	if t.Failed() {
		t.FailNow()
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
				limit := 9*base[key(m)] + time.Minute
				out, err := goTest(m.dir, m.run, ov, limit)
				failed := regexp.MustCompile(`(?m)^--- FAIL: (\S+)`).FindAllStringSubmatch(out, -1)
				var by []string
				for _, f := range failed {
					by = append(by, f[1])
				}
				if _, running, ok := strings.Cut(out, "running tests:\n"); ok { // a hang: the tests still running
					for _, f := range regexp.MustCompile(`(?m)^\t\t((?:Test|Example)\w+)`).FindAllStringSubmatch(running, -1) {
						by = append(by, f[1])
					}
				}
				switch {
				case strings.Contains(out, "[build failed]") || strings.Contains(out, "[setup failed]"):
					t.Errorf("mutant %s (%s) does not build:\n%s", m.name, m.action, out)
					results[i] = "BROKEN   " + m.name
				case err == nil && m.open != "":
					results[i] = "open     " + m.name + " (" + m.action + "): survives, " + m.open
				case err == nil:
					results[i] = "SURVIVED " + m.name + " (" + m.action + "): " + m.run
				case m.open != "":
					t.Errorf("mutant %s is killed now: delete its open line", m.name)
					results[i] = "killed   " + m.name + " (" + m.action + "), still marked open"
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
	killed, open := 0, 0
	for _, r := range results {
		t.Log(r)
		switch {
		case strings.HasPrefix(r, "open"):
			open++
		case strings.HasPrefix(r, "killed"):
			killed++
		case strings.HasPrefix(r, "SURVIVED"):
			survived = append(survived, r)
		}
	}
	for _, k := range known {
		t.Log("open     " + k + " (not run; CODE_MUTANTS_OPEN=1 runs it)")
	}
	for _, k := range unpinned {
		t.Log("unpinned " + k + ": killed in discovery only by a hang; not run until its run names its tests (CODE_MUTANTS_DISCOVER=1)")
	}
	t.Logf("code mutants: %d killed, %d survived, %d known survivors (open findings), %d unpinned, of %d", killed, len(survived), open+len(known), len(unpinned), len(ms)+len(known)+len(unpinned))
	if len(survived) > 0 {
		t.Errorf("surviving mutants (add the test that kills each, or extend the spec, TLC first):\n%s", strings.Join(survived, "\n"))
	}
}

// uncovered returns the actions of spec/Trace*.tla (the ones the code
// logs) that no mutant changes and no env line declares.
func uncovered(t *testing.T, ms []codeMutant) []string {
	t.Helper()
	covered := map[string]bool{}
	for _, m := range ms {
		covered[m.action] = true
	}
	var open []string
	files, err := filepath.Glob("spec/Trace*.tla")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f) // #nosec G304 -- spec/Trace*.tla
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range regexp.MustCompile(`ev = "([A-Za-z0-9]+)"`).FindAllStringSubmatch(string(b), -1) {
			a := filepath.Base(f) + ":" + e[1]
			if !covered[a] && codeEnv[a] == "" && !slices.Contains(open, a) {
				open = append(open, a)
			}
		}
	}
	sort.Strings(open)
	return open
}
