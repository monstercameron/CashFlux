// SPDX-License-Identifier: MIT

package screenlint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUseEffectAlwaysHasComparableDeps guards against spam-rerender regressions:
//   - Calling UseEffect(fn) with NO dependency argument runs the effect (and its
//     cleanup) on EVERY render of the component.
//   - Passing []any{} as a dep forces reflect.DeepEqual on every render instead of
//     comparing a cheap primitive sentinel.
func TestUseEffectAlwaysHasComparableDeps(t *testing.T) {
	dirs := []string{
		filepath.Join("..", "app"),
		filepath.Join("..", "screens"),
		filepath.Join("..", "ui"),
	}
	fset := token.NewFileSet()
	var violations []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", path, err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "UseEffect" {
					return true
				}
				pos := fset.Position(call.Pos())
				if len(call.Args) < 2 {
					violations = append(violations, pos.String()+": UseEffect called with no dependency arguments (runs on every render)")
					return true
				}
				for _, arg := range call.Args[1:] {
					if cl, ok := arg.(*ast.CompositeLit); ok {
						if _, isArray := cl.Type.(*ast.ArrayType); isArray {
							violations = append(violations, pos.String()+": UseEffect passed slice literal dep; use a comparable primitive key")
						}
					}
				}
				return true
			})
		}
	}
	if len(violations) > 0 {
		t.Fatalf("UseEffect dependency violations:\n%s", strings.Join(violations, "\n"))
	}
}
