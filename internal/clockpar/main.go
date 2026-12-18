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
	f, err := os.Open(path)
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
// untagged clock, "serial FILE FUNC" per Test without t.Parallel first),
// sorted, and the tags whose reason is not allowed.
func scan(root string) (found, bad []string, err error) {
	set := map[string]bool{}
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
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		file := filepath.ToSlash(path)
		timeName := ""
		for _, im := range f.Imports {
			if p, _ := strconv.Unquote(im.Path.Value); p == "time" {
				timeName = "time"
				if im.Name != nil {
					timeName = im.Name.Name
				}
			}
		}
		tagged := map[int]string{} // line -> realclock reason
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if r, ok := tag(c.Text, "realclock:"); ok {
					tagged[fset.Position(c.Pos()).Line] = r
				}
			}
		}
		for _, line := range sortedLines(tagged) {
			if !allowed(tagged[line]) {
				bad = append(bad, fmt.Sprintf("%s:%d: //realclock reason %q: start it with one of %s", file, line, tagged[line], strings.Join(reasons, ", ")))
			}
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			name := fn.Name.Name
			if fn.Recv != nil {
				name = recvName(fn.Recv) + "." + name
			}
			funcTagged := docTag(fn.Doc, "realclock:")
			if timeName != "" && !funcTagged {
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					call, ok := n.(*ast.CallExpr)
					if !ok {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || !clocks[sel.Sel.Name] {
						return true
					}
					if id, ok := sel.X.(*ast.Ident); ok && id.Name == timeName && id.Obj == nil {
						if _, ok := tagged[fset.Position(call.Pos()).Line]; !ok {
							set["clock "+file+" "+name] = true
						}
					}
					return true
				})
			}
			if isTest(fn) && !docTag(fn.Doc, "serial:") && !parallelFirst(fn) {
				set["serial "+file+" "+name] = true
			}
		}
		return nil
	})
	for k := range set {
		found = append(found, k)
	}
	sort.Strings(found)
	return found, bad, err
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
