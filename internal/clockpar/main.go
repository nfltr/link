// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

// Command clockpar checks the tests of every module here for real clocks
// and serial tests (make check-clockpar):
//
//   - a call of time.Sleep, time.After, time.NewTicker, time.NewTimer or
//     time.Tick in a _test.go file needs `//realclock: <reason>` on its
//     line or in its function's doc comment, the reason starting with
//     real-socket, kernel or quic-go; else the test belongs in a
//     testing/synctest bubble;
//   - a top-level Test function's first statement is t.Parallel(), or its
//     doc comment says `//serial: <reason>`.
//
// The offenders of today are listed in scripts/clockpar-baseline.txt,
// which may only shrink: a new offender fails, and so does a listed one
// that is gone. -list prints every offender in the baseline's format.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const baseline = "scripts/clockpar-baseline.txt"

var clocks = map[string]bool{"Sleep": true, "After": true, "NewTicker": true, "NewTimer": true, "Tick": true}

var reasons = []string{"real-socket", "kernel", "quic-go"}

func main() {
	list := flag.Bool("list", false, "print every offender in the baseline's format")
	flag.Parse()
	found, bad, err := scan(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "clockpar:", err)
		os.Exit(2)
	}
	for _, b := range bad {
		fmt.Fprintln(os.Stderr, "clockpar:", b)
	}
	if *list {
		for _, f := range found {
			fmt.Println(f)
		}
		return
	}
	want, err := readBaseline(baseline)
	if err != nil {
		fmt.Fprintln(os.Stderr, "clockpar:", err)
		os.Exit(2)
	}
	failed := len(bad) > 0
	have := map[string]bool{}
	for _, f := range found {
		have[f] = true
		if !want[f] {
			failed = true
			fmt.Fprintf(os.Stderr, "clockpar: new offender: %s\n", f)
		}
	}
	for w := range want {
		if !have[w] {
			failed = true
			fmt.Fprintf(os.Stderr, "clockpar: %s is listed in %s but no longer offends: delete its line\n", w, baseline)
		}
	}
	if failed {
		fmt.Fprintln(os.Stderr, "clockpar: fix: run the test in a synctest.Test bubble (t.Parallel() first, outside the bubble), or tag a real-socket, kernel or quic-go wait `//realclock: <reason>`; a test that cannot run in parallel says `//serial: <reason>` in its doc comment. The baseline only shrinks.")
		os.Exit(1)
	}
	fmt.Printf("clockpar: ok (%d listed offenders left in %s)\n", len(want), baseline)
}

func readBaseline(path string) (map[string]bool, error) {
	f, err := os.Open(path) // #nosec G304 -- the repository's own scripts/clockpar-baseline.txt
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := map[string]bool{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		if l := strings.TrimSpace(s.Text()); l != "" && !strings.HasPrefix(l, "#") {
			m[l] = true
		}
	}
	return m, s.Err()
}

// scan returns the offenders ("clock FILE FUNC" once per function with an
// untagged clock outside a synctest bubble, "serial FILE FUNC" per Test
// without t.Parallel first), sorted, and the tags whose reason is not
// allowed. A clock is in a bubble when it sits in a func literal passed to
// synctest.Test, or in a function of the same directory's tests whose
// every use is in a bubble.
func scan(root string) (found, bad []string, err error) {
	dirs := map[string][]string{}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); path != root && (n == "testdata" || n == "vendor" || strings.HasPrefix(n, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			dirs[filepath.Dir(path)] = append(dirs[filepath.Dir(path)], path)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	set := map[string]bool{}
	for _, files := range dirs {
		b, err := scanDir(files, set)
		if err != nil {
			return nil, nil, err
		}
		bad = append(bad, b...)
	}
	for k := range set {
		found = append(found, k)
	}
	sort.Strings(found)
	sort.Strings(bad)
	return found, bad, nil
}

// fnInfo is one function of a directory's tests.
type fnInfo struct {
	file, name, key string // key: the name a call uses ("f", or ".M" for a method)
	decl            *ast.FuncDecl
	clocks          bool // an untagged clock outside a bubble
	bubbled         bool
}

type use struct {
	key      string
	caller   int
	inBubble bool
}

func scanDir(files []string, set map[string]bool) (bad []string, err error) {
	var fns []*fnInfo
	var uses []use
	names := map[string]bool{}
	type parsed struct {
		file string
		f    *ast.File
		fset *token.FileSet
	}
	var ps []parsed
	for _, path := range files {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		ps = append(ps, parsed{filepath.ToSlash(path), f, fset})
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
				names[fn.Name.Name] = true
			}
		}
	}
	for _, p := range ps {
		timeName, syncName := importName(p.f, "time"), importName(p.f, "testing/synctest")
		tagged := map[int]string{} // line -> realclock reason
		for _, cg := range p.f.Comments {
			for _, c := range cg.List {
				if r, ok := tag(c.Text, "realclock:"); ok {
					tagged[p.fset.Position(c.Pos()).Line] = r
				}
			}
		}
		for _, line := range sortedLines(tagged) {
			if !allowed(tagged[line]) {
				bad = append(bad, fmt.Sprintf("%s:%d: //realclock reason %q: start it with one of %s", p.file, line, tagged[line], strings.Join(reasons, ", ")))
			}
		}
		for _, decl := range p.f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			info := &fnInfo{file: p.file, name: fn.Name.Name, key: fn.Name.Name, decl: fn}
			if fn.Recv != nil {
				info.name, info.key = recvName(fn.Recv)+"."+fn.Name.Name, "."+fn.Name.Name
			}
			idx := len(fns)
			fns = append(fns, info)
			funcTagged := docTag(fn.Doc, "realclock:")
			var visit func(n ast.Node, inBubble bool)
			visit = func(n ast.Node, inBubble bool) {
				ast.Inspect(n, func(n ast.Node) bool {
					switch n := n.(type) {
					case *ast.CallExpr:
						sel, ok := n.Fun.(*ast.SelectorExpr)
						if !ok {
							return true
						}
						id, ok := sel.X.(*ast.Ident)
						if ok && id.Obj == nil && id.Name == syncName && syncName != "" && sel.Sel.Name == "Test" {
							for _, a := range n.Args {
								if lit, ok := a.(*ast.FuncLit); ok {
									visit(lit.Body, true)
								} else {
									visit(a, inBubble)
								}
							}
							return false
						}
						if ok && id.Obj == nil && id.Name == timeName && timeName != "" && clocks[sel.Sel.Name] {
							if _, ok := tagged[p.fset.Position(n.Pos()).Line]; !ok && !funcTagged && !inBubble {
								info.clocks = true
							}
						} else {
							uses = append(uses, use{"." + sel.Sel.Name, idx, inBubble})
						}
					case *ast.Ident:
						if names[n.Name] && (n.Obj == nil || n.Obj.Kind == ast.Fun) {
							uses = append(uses, use{n.Name, idx, inBubble})
						}
					}
					return true
				})
			}
			visit(fn.Body, false)
			if isTest(fn) && !docTag(fn.Doc, "serial:") && !parallelFirst(fn) {
				set["serial "+p.file+" "+info.name] = true
			}
		}
	}
	// bubbled: used, and only in a bubble or by bubbled functions (the
	// greatest fixed point); a Test, Fuzz, Benchmark or Example is an entry.
	used := map[string]bool{}
	for _, u := range uses {
		used[u.key] = true
	}
	for _, f := range fns {
		f.bubbled = used[f.key] && !entry(f.decl)
	}
	for changed := true; changed; {
		changed = false
		for _, u := range uses {
			if u.inBubble || fns[u.caller].bubbled {
				continue
			}
			for _, f := range fns {
				if f.key == u.key && f.bubbled {
					f.bubbled, changed = false, true
				}
			}
		}
	}
	for _, f := range fns {
		if f.clocks && !f.bubbled {
			set["clock "+f.file+" "+f.name] = true
		}
	}
	return bad, nil
}

func importName(f *ast.File, path string) string {
	for _, im := range f.Imports {
		if p, _ := strconv.Unquote(im.Path.Value); p == path {
			if im.Name != nil {
				return im.Name.Name
			}
			return path[strings.LastIndex(path, "/")+1:]
		}
	}
	return ""
}

func entry(fn *ast.FuncDecl) bool {
	if fn.Recv != nil {
		return false
	}
	for _, p := range []string{"Test", "Fuzz", "Benchmark", "Example"} {
		if strings.HasPrefix(fn.Name.Name, p) {
			return true
		}
	}
	return false
}

// tag: the reason of a `//realclock: reason` (prefix "realclock:"), also
// as gofmt writes it in a doc comment, `// realclock: reason`.
func tag(text, prefix string) (string, bool) {
	text = strings.TrimSpace(strings.TrimPrefix(text, "//"))
	if !strings.HasPrefix(text, prefix) {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(text, prefix)), true
}

func docTag(doc *ast.CommentGroup, prefix string) bool {
	if doc == nil {
		return false
	}
	for _, c := range doc.List {
		if r, ok := tag(c.Text, prefix); ok && r != "" {
			return true
		}
	}
	return false
}

func allowed(reason string) bool {
	for _, r := range reasons {
		if strings.HasPrefix(reason, r) {
			return true
		}
	}
	return false
}

func sortedLines(m map[int]string) []int {
	var l []int
	for k := range m {
		l = append(l, k)
	}
	sort.Ints(l)
	return l
}

func recvName(r *ast.FieldList) string {
	t := r.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return "?"
}

// isTest: a top-level func TestXxx(t *testing.T).
func isTest(fn *ast.FuncDecl) bool {
	n := fn.Name.Name
	if fn.Recv != nil || !strings.HasPrefix(n, "Test") || n == "TestMain" || len(fn.Type.Params.List) != 1 {
		return false
	}
	if len(n) > 4 && strings.ToLower(n[4:5]) == n[4:5] && n[4] != '_' {
		return false // Testable, not a test
	}
	s, ok := fn.Type.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return false
	}
	sel, ok := s.X.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "T"
}

func parallelFirst(fn *ast.FuncDecl) bool {
	p := fn.Type.Params.List[0]
	if len(p.Names) != 1 || len(fn.Body.List) == 0 {
		return false
	}
	es, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Parallel" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == p.Names[0].Name
}
