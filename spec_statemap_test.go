// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The state map (spec/STATEMAP.md, `make check-spec-map`): every frame
// type, every constant naming a session's, path's or stream's state and
// every field of the structs that hold that state, in link, pathswitch
// and quiclink, has a row naming the spec module and the action or
// variable that stands for it (each name must be an identifier of that
// module), or `none:` and the one-line reason it is not state (a lock, a
// configuration, a buffer the model abstracts), or `gap:` and what the
// spec lacks (logged on every run, listed in the report). A new frame type, state
// or field without a row fails; so does a row whose code or spec name is
// gone. SPEC_MAP_DUMP=1 logs the rows the code has, for a new table.

// stateConsts: the const groups whose names are frame types, frame kinds
// or states, by directory and name pattern; every constant of those
// files matching a pattern is mapped.
var stateConsts = []struct{ dir, file, pat string }{
	{".", "conn.go", `^(type[A-Z]|close[A-Z]|feature[A-Z])`},
	{".", "credit.go", `^fin[A-Z]`},
	{".", "chain.go", `^abort[A-Z]`},
	{".", "hello.go", `^status[A-Z]`},
	{"pathswitch", "frame.go", `^(f[A-Z]|flag[A-Z])`},
	{"pathswitch", "conn.go", `^ab[A-Z]`},
	{"peerlink/quiclink", "endack.go", `^ctl[A-Z]`},
}

// stateStructs: the structs holding a session's, path's or stream's
// state; each of their fields is mapped.
var stateStructs = map[string][]string{
	".":                 {"Conn", "Credit", "sessionCredit", "Mux", "Session", "ackWait", "joint", "Pool"},
	"pathswitch":        {"Conn", "pstream", "growth"},
	"peerlink":          {"joint", "session"},
	"peerlink/quiclink": {"endState", "conn", "watchState", "Session"},
}

func pkgName(dir string) string {
	if dir == "." {
		return "link"
	}
	return filepath.Base(dir)
}

func codeStates(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{} // "pkg.Name" -> kind
	dirs := map[string]bool{}
	for _, c := range stateConsts {
		dirs[c.dir] = true
	}
	for d := range stateStructs {
		dirs[d] = true
	}
	for dir := range dirs {
		names, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range stateConsts {
				if c.dir != dir || c.file != filepath.Base(name) {
					continue
				}
				re := regexp.MustCompile(c.pat)
				for _, d := range f.Decls {
					g, ok := d.(*ast.GenDecl)
					if !ok || g.Tok != token.CONST {
						continue
					}
					for _, s := range g.Specs {
						for _, n := range s.(*ast.ValueSpec).Names {
							if re.MatchString(n.Name) {
								kind := "state"
								if strings.HasPrefix(n.Name, "type") || regexp.MustCompile(`^f[A-Z]`).MatchString(n.Name) || strings.HasPrefix(n.Name, "ctl") {
									kind = "frame"
								}
								out[pkgName(dir)+"."+n.Name] = kind
							}
						}
					}
				}
			}
			for _, d := range f.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok || g.Tok != token.TYPE {
					continue
				}
				for _, s := range g.Specs {
					ts := s.(*ast.TypeSpec)
					st, ok := ts.Type.(*ast.StructType)
					if !ok || !slices.Contains(stateStructs[dir], ts.Name.Name) {
						continue
					}
					for _, fl := range st.Fields.List {
						for _, n := range fl.Names {
							out[pkgName(dir)+"."+ts.Name.Name+"."+n.Name] = "field"
						}
						if len(fl.Names) == 0 { // embedded
							out[pkgName(dir)+"."+ts.Name.Name+"."+strings.TrimPrefix(exprName(fl.Type), "*")] = "field"
						}
					}
				}
			}
		}
	}
	return out
}

func exprName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return "*" + exprName(x.X)
	case *ast.SelectorExpr:
		return x.Sel.Name
	}
	return fmt.Sprintf("%T", e)
}

type stateRow struct{ kind, spec string }

func readStateMap(t *testing.T) map[string]stateRow {
	t.Helper()
	b, err := os.ReadFile("spec/STATEMAP.md")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]stateRow{}
	for _, line := range strings.Split(string(b), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 5 || !strings.HasPrefix(strings.TrimSpace(cells[1]), "`") {
			continue
		}
		k := strings.Trim(strings.TrimSpace(cells[1]), "`")
		if _, dup := out[k]; dup {
			t.Errorf("spec/STATEMAP.md: %s has two rows", k)
		}
		out[k] = stateRow{strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3])}
	}
	return out
}

var specIdents = map[string]map[string]bool{}

// specHas reports whether name is an identifier of spec/<mod>.
func specHas(t *testing.T, mod, name string) bool {
	t.Helper()
	ids, ok := specIdents[mod]
	if !ok {
		b, err := os.ReadFile("spec/" + mod) // #nosec G304 -- a module the table names
		if err != nil {
			t.Errorf("spec/STATEMAP.md names %s, which does not exist", mod)
			return true
		}
		ids = map[string]bool{}
		for _, w := range regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`).FindAllString(string(b), -1) {
			ids[w] = true
		}
		specIdents[mod] = ids
	}
	return ids[name]
}

func TestSpecStateMap(t *testing.T) {
	code := codeStates(t)
	if len(code) < 100 {
		t.Fatalf("found only %d states in the code: the scan no longer matches it", len(code))
	}
	if os.Getenv("SPEC_MAP_DUMP") != "" {
		var keys []string
		for k := range code {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t.Logf("| `%s` | %s | |", k, code[k])
		}
	}
	rows := readStateMap(t)
	var gaps []string
	ref := regexp.MustCompile("^`([A-Za-z]+\\.tla)`: (.+)$")
	for k, kind := range code {
		r, ok := rows[k]
		switch {
		case !ok:
			t.Errorf("%s (%s) has no row in spec/STATEMAP.md: add `| `%s` | %s | `<Module>.tla`: <action or variable> |`, or `none: <why it is not state>` (make check-spec-map)", k, kind, k, kind)
			continue
		case r.kind != kind:
			t.Errorf("spec/STATEMAP.md: %s is a %s in the code, the row says %s", k, kind, r.kind)
		}
		if why, ok := strings.CutPrefix(r.spec, "gap:"); ok {
			if len(strings.Fields(why)) < 3 {
				t.Errorf("spec/STATEMAP.md: %s: `gap:` needs what the spec lacks", k)
			}
			gaps = append(gaps, k)
			continue
		}
		if why, ok := strings.CutPrefix(r.spec, "none:"); ok {
			if kind == "frame" {
				t.Errorf("spec/STATEMAP.md: frame type %s maps to no spec action: every frame is a step of some spec", k)
			}
			if len(strings.Fields(why)) < 2 {
				t.Errorf("spec/STATEMAP.md: %s: `none:` needs the reason it is not state", k)
			}
			continue
		}
		m := ref.FindStringSubmatch(r.spec)
		if m == nil {
			t.Errorf("spec/STATEMAP.md: %s: %q is neither `<Module>.tla`: <names> nor none: <reason>", k, r.spec)
			continue
		}
		for _, n := range strings.Split(m[2], ",") {
			n = strings.Trim(strings.TrimSpace(n), "`")
			if !specHas(t, m[1], n) {
				t.Errorf("spec/STATEMAP.md: %s maps to %s, which is no identifier of spec/%s", k, n, m[1])
			}
		}
	}
	sort.Strings(gaps)
	t.Logf("%d states mapped; open spec gaps (`gap:` rows): %d %v", len(code), len(gaps), gaps)
	for k := range rows {
		if _, ok := code[k]; !ok {
			t.Errorf("spec/STATEMAP.md has a row for %s, which the code no longer has: delete it", k)
		}
	}
}
