// SPDX-License-Identifier: MIT

package apphost_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestEveryCachedCallerHasDepsCheck walks internal/ and fails if any package outside
// internal/kernel calls kernel.Cached without a *_test.go calling CheckCachedDeps.
func TestEveryCachedCallerHasDepsCheck(t *testing.T) {
	const kernelImport = "github.com/monstercameron/CashFlux/internal/kernel"
	root := filepath.Clean(filepath.Join("..", ".."))
	kernelDir := filepath.Clean(filepath.Join(".."))
	callerPkgs := map[string][]string{}
	checkedPkgs := map[string]bool{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		dir := filepath.Dir(path)
		if filepath.Clean(dir) == kernelDir {
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if strings.Contains(string(src), "CheckCachedDeps(") {
				checkedPkgs[dir] = true
			}
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		aliases := map[string]bool{}
		for _, imp := range file.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil || p != kernelImport {
				continue
			}
			name := "kernel"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			aliases[name] = true
		}
		if len(aliases) == 0 {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Cached" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && aliases[id.Name] {
				callerPkgs[dir] = append(callerPkgs[dir], filepath.Base(path))
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range slices.Sorted(maps.Keys(callerPkgs)) {
		if !checkedPkgs[dir] {
			t.Errorf("package %s calls kernel.Cached (%v) without a *_test.go calling kernel.CheckCachedDeps", dir, callerPkgs[dir])
		}
	}
}
