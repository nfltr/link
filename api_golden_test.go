// Copyright 2026 nfltr
// SPDX-License-Identifier: Apache-2.0

package link

import (
	"bytes"
	"go/ast"
	"go/build"
	"go/doc"
	"go/parser"
	"go/printer"
	"go/token"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// apiGolden is the exported API of every public package here (the nested
// modules' too): each exported declaration as the default build sees it,
// without comments or bodies.
const apiGolden = "api/exported.txt"

// TestAPIGolden: the exported API equals api/exported.txt, so no change to
// it goes unnoticed. A change on purpose: record it in CHANGELOG.md, then
// LINK_UPDATE_GOLDEN=1 go test -run TestAPIGolden . writes the file.
func TestAPIGolden(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	for _, dir := range []string{".", "peerlink", "peerlink/peerlinktest", "peerlink/quiclink", "pathswitch", "simnet"} {
		fset := token.NewFileSet()
		pkgs, err := parser.ParseDir(fset, dir, func(fi fs.FileInfo) bool {
			ok, err := build.Default.MatchFile(dir, fi.Name())
			return err == nil && ok && !strings.HasSuffix(fi.Name(), "_test.go")
		}, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pkgs {
			d := doc.New(p, dir, 0)
			b.WriteString("package " + dir + "\n")
			decl := func(n ast.Node) {
				if f, ok := n.(*ast.FuncDecl); ok {
					f.Body = nil
				}
				b.WriteString("\n")
				if err := (&printer.Config{Mode: printer.UseSpaces | printer.TabIndent, Tabwidth: 8}).Fprint(&b, fset, n); err != nil {
					t.Fatal(err)
				}
				b.WriteString("\n")
			}
			values := func(vs []*doc.Value) {
				for _, v := range vs {
					decl(v.Decl)
				}
			}
			values(d.Consts)
			values(d.Vars)
			for _, f := range d.Funcs {
				decl(f.Decl)
			}
			for _, ty := range d.Types {
				decl(ty.Decl)
				values(ty.Consts)
				values(ty.Vars)
				for _, f := range ty.Funcs {
					decl(f.Decl)
				}
				for _, m := range ty.Methods {
					decl(m.Decl)
				}
			}
			b.WriteString("\n")
		}
	}
	if os.Getenv("LINK_UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(apiGolden, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(apiGolden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.Bytes(), want) {
		got, wl := strings.Split(b.String(), "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(got) || i < len(wl); i++ {
			g, w := "", ""
			if i < len(got) {
				g = got[i]
			}
			if i < len(wl) {
				w = wl[i]
			}
			if g != w {
				t.Fatalf("the exported API differs from %s, first at line %d:\ngot  %q\nwant %q\nOn purpose? Record it in CHANGELOG.md, then: LINK_UPDATE_GOLDEN=1 go test -run TestAPIGolden .", apiGolden, i+1, g, w)
			}
		}
	}
}
