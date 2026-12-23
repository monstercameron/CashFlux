// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// What opens and closes has one sign on every page, and a choice of a few one look. Both come from
// design/onelook.go, which gives them to the parts of Widgets. A page that draws its own would differ.
func TestPagesDoNotDrawTheirOwnFolds(t *testing.T) {
	files, read := token.NewFileSet(), 0
	err := filepath.WalkDir("pages", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		read++
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if from, name := called(n, true); from == "h" && (name == "Details" || name == "Summary") {
					t.Errorf("%s: h.%s: use kit.Disclosure, or widgets.Panel with Collapsible", files.Position(n.Pos()), name)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.ContainsAny(n.Value, "\u25b2\u25b4\u25b6\u25b8\u25bc\u25be") {
					t.Errorf("%s: kit.Disclosure and widgets.Panel have the sign for what opens", files.Position(n.Pos()))
				}
			}
			return true
		})
		return nil
	})
	if err != nil || read < 100 {
		t.Fatalf("read %d files: %v", read, err)
	}
}
