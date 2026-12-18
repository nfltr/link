// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Trace mutants (spec/code-mutants.txt rows with a `trace` line, `make
// spec-trace-mutants`): one changed condition the tests do not see but
// the model does. With the mutant in, its `run` tests must pass, plainly
// and with -tags linktrace (a mutant a test kills belongs to
// TestCodeMutants), and the trace check must reject at least one trace
// the traced run wrote; with no mutant in, the same run's traces must all
// be accepted (else the reject is no kill). The checks are
// scripts/spec.sh check1's.

// traceChecker: the recorder's directory variable, the files it writes
// for this checker, and the checker's arguments (none: "-").
type traceChecker struct {
	env, glob string
	args      []string
}

var traceCheckers = map[string]traceChecker{
	"trace":   {"LINKTRACE", "*.ndjson", []string{"-"}},
	"live":    {"LINKTRACE", "*.ndjson.live", []string{"d", "l"}},
	"ptrace":  {"LINKTRACE", "pool-*.ndjson", []string{"-"}},
	"jtrace":  {"LINKTRACE", "join-*.ndjson", []string{"-"}},
	"dtrace":  {"LINKTRACE", "*.ndjson", []string{"c2a", "a2c"}},
	"rtrace":  {"LINKTRACE_READ", "*.ndjson", []string{"-"}},
	"wtrace":  {"LINKTRACE_WAIT", "*.ndjson", []string{"-"}},
	"swtrace": {"LINKTRACE_WRITE", "*.ndjson", []string{"-"}},
	"gtrace":  {"LINKTRACE_GROW", "*.ndjson", []string{"-"}},
	"jctrace": {"LINKTRACE_JOIN", "*.ndjson", []string{"-"}},
	"rctrace": {"LINKTRACE_RELAYED", "*.ndjson", []string{"-"}},
	"eatrace": {"LINKTRACE_ENDACK", "*.ndjson", []string{"-"}},
	"hhtrace": {"LINKTRACE_HOPHOLD", "*.ndjson", []string{"-"}},
	"awtrace": {"LINKTRACE_AUTOWIN", "*.ndjson", []string{"-"}},
}

// serial: sets the package variable codeEnv
func TestTraceMutants(t *testing.T) {
	if os.Getenv("TRACE_MUTANTS") == "" {
		t.Skip("TRACE_MUTANTS=1 runs each trace mutant's tests and checks their traces (make spec-trace-mutants)")
	}
	ms := slices.DeleteFunc(readCodeMutants(t), func(m codeMutant) bool { return m.trace == "" })
	if len(ms) == 0 {
		t.Fatal("spec/code-mutants.txt has no trace mutants")
	}
	if only := os.Getenv("CODE_MUTANTS_ONLY"); only != "" {
		re := regexp.MustCompile(only)
		ms = slices.DeleteFunc(ms, func(m codeMutant) bool { return !re.MatchString(m.name) })
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	jobs := runtime.GOMAXPROCS(0) // TLCs at once, one worker each (TRACE_MUTANTS_JOBS)
	if n, err := strconv.Atoi(os.Getenv("TRACE_MUTANTS_JOBS")); err == nil && n > 0 {
		jobs = n
	}
	goTest := func(m codeMutant, ov string, tags bool, env ...string) (string, error) {
		args := []string{"test", "-count=1", "-timeout=10m", "-run", m.run}
		if tags {
			args = append(args, "-tags", "linktrace")
		}
		if ov != "" {
			args = append(args, "-overlay="+ov)
		}
		cmd := exec.Command("go", append(args, ".")...) // #nosec G204 -- the checked-in mutant list
		cmd.Dir = m.dir
		cmd.Env = append(slices.DeleteFunc(os.Environ(), func(kv string) bool {
			return strings.HasPrefix(kv, "TRACE_MUTANTS") || strings.HasPrefix(kv, "LINKTRACE") || strings.HasPrefix(kv, "GOWORK=")
		}), append(env, "GOWORK=off")...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	// traced runs m's tests traced into dir and checks each trace its
	// checker reads: the rejected ones, each with TLC's reason.
	traced := func(t *testing.T, m codeMutant, ov, dir string) (checked int, rejected []string) {
		t.Helper()
		c := traceCheckers[m.trace]
		if out, err := goTest(m, ov, true, c.env+"="+dir); err != nil {
			t.Fatalf("%s's tests fail traced (overlay %q): a test kills it, so it is TestCodeMutants':\n%s", m.name, ov, out)
		}
		fs, _ := filepath.Glob(filepath.Join(dir, c.glob))
		why := regexp.MustCompile(`(?s)(trace rejected at line.{0,200}|unknown event.{0,200}|Error: .{0,200})`)
		var mu sync.Mutex
		var wg sync.WaitGroup
		sem := make(chan struct{}, jobs)
		for _, f := range fs {
			base := filepath.Base(f)
			if m.trace == "trace" && (strings.HasPrefix(base, "pool-") || strings.HasPrefix(base, "join-")) {
				continue
			}
			b, _ := os.ReadFile(f) // #nosec G304 -- the run's own trace
			for _, a := range c.args {
				if m.trace == "live" && !strings.Contains(string(b), `"side":"`+a+`"`) {
					continue
				}
				checked++
				wg.Add(1)
				sem <- struct{}{}
				go func() {
					defer func() { <-sem; wg.Done() }()
					cmd := exec.Command(filepath.Join(root, "scripts/spec.sh"), "check1", m.trace, f, a) // #nosec G204 -- our checker
					cmd.Dir = root
					cmd.Env = append(os.Environ(), "TLC_WORKERS=1", "TLC_JVMS="+strconv.Itoa(jobs))
					out, err := cmd.CombinedOutput()
					if err != nil {
						r := why.FindString(string(out))
						if r == "" {
							r = "TLC did not reach the trace's end"
						}
						mu.Lock()
						rejected = append(rejected, base+" "+a+": "+strings.Join(strings.Fields(r), " "))
						mu.Unlock()
					}
				}()
			}
		}
		wg.Wait()
		sort.Strings(rejected)
		return checked, rejected
	}
	for _, m := range ms {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			d := filepath.Join(work, m.name)
			if err := os.MkdirAll(filepath.Join(d, "control"), 0o700); err != nil {
				t.Fatal(err)
			}
			n, rej := traced(t, m, "", filepath.Join(d, "control"))
			if n == 0 || len(rej) > 0 {
				t.Fatalf("control (no mutant in): %d traces checked, rejected %q: the kill would be false", n, rej)
			}
			abs, err := filepath.Abs(filepath.Join(m.dir, m.file))
			if err != nil {
				t.Fatal(err)
			}
			mf, ov := filepath.Join(d, filepath.Base(m.file)), filepath.Join(d, "overlay.json")
			j, _ := json.Marshal(map[string]map[string]string{"Replace": {abs: mf}})
			if os.WriteFile(mf, mutantSource(t, m), 0o600) != nil || os.WriteFile(ov, j, 0o600) != nil {
				t.Fatal("writing the overlay")
			}
			if out, err := goTest(m, ov, false); err != nil {
				t.Fatalf("%s: its tests fail with it in: a test kills it, so it is TestCodeMutants':\n%s", m.name, out)
			}
			if err := os.MkdirAll(filepath.Join(d, "mutant"), 0o700); err != nil {
				t.Fatal(err)
			}
			n, rej = traced(t, m, ov, filepath.Join(d, "mutant"))
			if len(rej) == 0 {
				t.Errorf("SURVIVED %s (%s): its tests pass and the %s check accepted all %d traces", m.name, m.action, m.trace, n)
				return
			}
			t.Logf("trace-killed %s (%s): tests pass (%s), %s rejected %d of %d traces: %s", m.name, m.action, m.run, m.trace, len(rej), n, rej[0])
		})
	}
}
