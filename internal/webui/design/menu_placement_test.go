// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// TestTrailingMenusUseBottomEnd ensures right-aligned toolbar, pager and drawer overflow menus
// explicitly set Placement: a11y.BottomEnd so popovers never overflow past the viewport's right edge.
func TestTrailingMenusUseBottomEnd(t *testing.T) {
	cases := []struct {
		file string
		fn   string
	}{
		{"pager.go", "pageSize"},
		{"record.go", "recordActions"},
		{filepath.Join("..", "pages", "transactions", "tools.go"), "order"},
		{filepath.Join("..", "pages", "categories", "tools.go"), "order"},
		{filepath.Join("..", "pages", "accounts", "account.go"), "accountBar"},
	}
	fset := token.NewFileSet()
	for _, tc := range cases {
		file, err := parser.ParseFile(fset, tc.file, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.file, err)
		}
		foundFn, foundMenu := false, false
		ast.Inspect(file, func(n ast.Node) bool {
			fd, ok := n.(*ast.FuncDecl)
			if !ok || fd.Name.Name != tc.fn {
				return true
			}
			foundFn = true
			ast.Inspect(fd.Body, func(inner ast.Node) bool {
				lit, ok := inner.(*ast.CompositeLit)
				if !ok {
					return true
				}
				sel, ok := lit.Type.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "MenuOpts" {
					return true
				}
				foundMenu = true
				if !hasBottomEndPlacement(lit) {
					t.Errorf("%s (%s): widgets.MenuOpts missing Placement: a11y.BottomEnd", tc.file, tc.fn)
				}
				return true
			})
			return false
		})
		if !foundFn {
			t.Errorf("%s: function %q not found", tc.file, tc.fn)
		} else if !foundMenu {
			t.Errorf("%s (%s): no widgets.MenuOpts literal found", tc.file, tc.fn)
		}
	}
}

func hasBottomEndPlacement(lit *ast.CompositeLit) bool {
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Placement" {
			continue
		}
		val, ok := kv.Value.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		pkg, ok := val.X.(*ast.Ident)
		if ok && pkg.Name == "a11y" && val.Sel.Name == "BottomEnd" {
			return true
		}
	}
	return false
}
