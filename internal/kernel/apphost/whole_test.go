// SPDX-License-Identifier: MIT

package apphost_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// wholeHouseholds are the commands that may keep reactions out. A command that somebody can fill in, or
// the assistant or a workflow can start with contents of its own, never belongs here.
var wholeHouseholds = []string{"setup.loadSample", "setup.startOwn"}

func TestOnlyWholeHouseholdsKeepReactionsOut(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	found := make(map[string]bool)
	check := func(path string, commands bool) error {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				if !maybeCommand(n) {
					return true
				}
				var name string
				whole := false
				for _, element := range n.Elts {
					field, ok := element.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					switch key, _ := field.Key.(*ast.Ident); {
					case key == nil:
					case key.Name == "Whole":
						whole = true
					case key.Name == "Name":
						if literal, ok := field.Value.(*ast.BasicLit); ok {
							name, _ = strconv.Unquote(literal.Value)
						}
					}
				}
				if whole && !slices.Contains(wholeHouseholds, name) {
					t.Errorf("%s: the command %q keeps reactions out and is not on the list", path, name)
				}
				found[name] = found[name] || whole
			case *ast.AssignStmt:
				if !commands {
					return true // a field of the same name in something else
				}
				for _, to := range n.Lhs {
					if field, ok := to.(*ast.SelectorExpr); ok && field.Sel.Name == "Whole" {
						t.Errorf("%s: Whole is set outside the command itself, where nobody sees for which one", path)
					}
				}
			}
			return true
		})
		return nil
	}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		text, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(text, []byte("Whole")) || filepath.Dir(path) == filepath.Join(root, "internal", "kernel") {
			return err
		}
		return check(path, bytes.Contains(text, []byte("kernel.Command")))
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range wholeHouseholds {
		if !found[name] {
			t.Errorf("no command %q keeps reactions out: take it off the list", name)
		}
	}
}

// maybeCommand tells whether a literal can be a kernel command: it names that type, or it names none,
// as inside a list, where the reader of one file cannot know. Another type may have a Whole of its own.
func maybeCommand(literal *ast.CompositeLit) bool {
	switch named := literal.Type.(type) {
	case nil:
		return true
	case *ast.SelectorExpr:
		return named.Sel.Name == "Command"
	case *ast.Ident:
		return named.Name == "Command"
	}
	return false
}
