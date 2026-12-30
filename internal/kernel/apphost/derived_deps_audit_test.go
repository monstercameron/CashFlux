// SPDX-License-Identifier: MIT

package apphost_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestEveryCachedCallerHasDepsCheck walks internal/ and fails if any package outside
// internal/kernel calls kernel.Cached without a *_test.go that calls kernel.CheckCachedDeps
// and names every kept answer the package caches.
func TestEveryCachedCallerHasDepsCheck(t *testing.T) {
	t.Parallel()
	const kernelImport = "github.com/monstercameron/CashFlux/internal/kernel"
	root := filepath.Clean(filepath.Join("..", ".."))
	kernelDir := filepath.Clean(filepath.Join(".."))
	pkgFiles := map[string][]string{}
	testFiles := map[string][]string{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		dir := filepath.Dir(path)
		if filepath.Clean(dir) == kernelDir {
			return nil
		}
		if strings.HasSuffix(path, "_test.go") {
			testFiles[dir] = append(testFiles[dir], path)
			return nil
		}
		pkgFiles[dir] = append(pkgFiles[dir], path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, dir := range slices.Sorted(maps.Keys(pkgFiles)) {
		cachedNames := findCachedNames(t, pkgFiles[dir], kernelImport)
		if len(cachedNames) == 0 {
			continue
		}
		checkedNames := findCheckedCacheNames(t, testFiles[dir])
		for _, name := range slices.Sorted(maps.Keys(cachedNames)) {
			if !checkedNames[name] {
				t.Errorf("package %s caches %q (%v) without a *_test.go calling kernel.CheckCachedDeps and naming %q",
					dir, name, cachedNames[name], name)
			}
		}
	}
}

func findCachedNames(t *testing.T, files []string, kernelImport string) map[string][]string {
	t.Helper()
	fset := token.NewFileSet()
	consts := map[string]string{}
	parsed := make([]*ast.File, 0, len(files))
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
		collectStringConsts(file, consts)
	}
	out := map[string][]string{}
	for i, file := range parsed {
		aliases := kernelAliases(file, kernelImport)
		if len(aliases) == 0 {
			continue
		}
		base := filepath.Base(files[i])
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Cached" {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || !aliases[id.Name] {
				return true
			}
			if len(call.Args) < 2 {
				t.Errorf("%s: kernel.Cached call missing name argument", files[i])
				return true
			}
			name, ok := resolveStringExpr(call.Args[1], consts)
			if !ok || name == "" {
				t.Errorf("%s: kernel.Cached name argument must be a string literal or constant", files[i])
				return true
			}
			out[name] = append(out[name], base)
			return true
		})
	}
	return out
}

func findCheckedCacheNames(t *testing.T, files []string) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	consts := map[string]string{}
	parsed := make([]*ast.File, 0, len(files))
	for _, path := range files {
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, file)
		collectStringConsts(file, consts)
	}
	checked := map[string]bool{}
	for _, file := range parsed {
		hasCheck := false
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "CheckCachedDeps" {
				hasCheck = true
				return false
			}
			return true
		})
		if !hasCheck {
			continue
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					if s, err := strconv.Unquote(x.Value); err == nil && s != "" {
						checked[s] = true
					}
				}
			case *ast.Ident:
				if s, ok := consts[x.Name]; ok && s != "" {
					checked[s] = true
				}
			}
			return true
		})
	}
	return checked
}

func kernelAliases(file *ast.File, kernelImport string) map[string]bool {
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
	return aliases
}

func collectStringConsts(file *ast.File, out map[string]string) {
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range vs.Names {
				if i < len(vs.Values) {
					if s, ok := resolveStringExpr(vs.Values[i], out); ok {
						out[name.Name] = s
					}
				}
			}
		}
	}
}

func resolveStringExpr(expr ast.Expr, consts map[string]string) (string, bool) {
	switch x := expr.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.Ident:
		s, ok := consts[x.Name]
		return s, ok
	default:
		return "", false
	}
}
