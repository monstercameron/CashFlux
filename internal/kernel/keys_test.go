// SPDX-License-Identifier: MIT

package kernel

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// keyName finds the names of constants and functions that give the name of a stored value.
var keyName = regexp.MustCompile(`^key[A-Z]|Key$`)

// Every named value that an area reads or writes is on a list of recorded.go, as every part of a
// record is. The names are found in the code: in constants and functions called ...Key or key..., in
// the areas and in the packages they take one from.
func TestEveryNamedValueIsOnAList(t *testing.T) {
	const module = "github.com/monstercameron/CashFlux/"
	root := filepath.Join("..", "..")
	found := make(map[string]string) // the name and where it stands
	others := make(map[string]map[string]bool)
	for _, dir := range []string{"internal/kernel", "internal/kernelread"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			storedNames(file, path, found, func(string) bool { return true })
			imports := make(map[string]string)
			for _, spec := range file.Imports {
				if at, err := strconv.Unquote(spec.Path.Value); err == nil && strings.HasPrefix(at, module) {
					imports[at[strings.LastIndex(at, "/")+1:]] = strings.TrimPrefix(at, module)
				}
			}
			ast.Inspect(file, func(n ast.Node) bool {
				selector, ok := n.(*ast.SelectorExpr)
				if !ok || !keyName.MatchString(selector.Sel.Name) {
					return true
				}
				if pkg, ok := selector.X.(*ast.Ident); ok && imports[pkg.Name] != "" {
					dir := imports[pkg.Name]
					if others[dir] == nil {
						others[dir] = make(map[string]bool)
					}
					others[dir][selector.Sel.Name] = true
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for dir, names := range others {
		files, err := filepath.Glob(filepath.Join(root, dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range files {
			if strings.HasSuffix(path, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			storedNames(file, path, found, func(name string) bool { return names[name] })
		}
	}
	for name, path := range found {
		if !recordedOf(Values.table, name).known {
			t.Errorf("%s stores %q, and recordedValues in internal/kernel/recorded.go does not say whether the history records it: allKept, allView, or a list of parts when it can hold a secret", path, name)
		}
	}
	if len(found) < 30 {
		t.Errorf("found only %d names", len(found))
	}
}

// storedNames adds the texts that constants and functions with a fitting name begin with.
func storedNames(file *ast.File, path string, found map[string]string, wanted func(name string) bool) {
	fits := func(name string) bool {
		return keyName.MatchString(name) && !strings.HasPrefix(name, "Problem") && !strings.HasPrefix(name, "problem") && wanted(name)
	}
	add := func(expr ast.Expr) {
		ast.Inspect(expr, func(n ast.Node) bool {
			if literal, ok := n.(*ast.BasicLit); ok && literal.Kind == token.STRING {
				if text, err := strconv.Unquote(literal.Value); err == nil && strings.ContainsAny(text, ":.") && !strings.HasPrefix(text, ".") && !strings.ContainsAny(text, " %/") {
					found[text] = path
				}
				return false
			}
			return true
		})
	}
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if value, ok := spec.(*ast.ValueSpec); ok && decl.Tok == token.CONST {
					for i, name := range value.Names {
						if fits(name.Name) && i < len(value.Values) {
							add(value.Values[i])
						}
					}
				}
			}
		case *ast.FuncDecl:
			if fits(decl.Name.Name) && decl.Body != nil {
				ast.Inspect(decl.Body, func(n ast.Node) bool {
					if back, ok := n.(*ast.ReturnStmt); ok && len(back.Results) > 0 {
						add(first(back.Results[0]))
					}
					return true
				})
			}
		}
	}
}

// first returns the left end of a sum of texts.
func first(expr ast.Expr) ast.Expr {
	for {
		sum, ok := expr.(*ast.BinaryExpr)
		if !ok {
			return expr
		}
		expr = sum.X
	}
}
