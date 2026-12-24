// SPDX-License-Identifier: MIT

package i18n

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// finals returns the values that the files of one package give to Command.Final. A value that is
// neither a text nor a constant of the package comes back as an error.
func finals(files []*ast.File) (keys []string, errs []error) {
	constants := make(map[string]string)
	text := func(e ast.Expr) (string, bool) {
		switch e := e.(type) {
		case *ast.BasicLit:
			value, err := strconv.Unquote(e.Value)
			return value, err == nil
		case *ast.Ident:
			value, ok := constants[e.Name]
			return value, ok
		}
		return "", false
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			if spec, ok := n.(*ast.ValueSpec); ok {
				for i, name := range spec.Names {
					if i < len(spec.Values) {
						if value, ok := text(spec.Values[i]); ok {
							constants[name.Name] = value
						}
					}
				}
			}
			return true
		})
	}
	add := func(e ast.Expr) {
		key, ok := text(e)
		if !ok {
			errs = append(errs, fmt.Errorf("Command.Final has to be a text or a constant of its package, so that its words can be checked"))
			return
		}
		keys = append(keys, key)
	}
	for _, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			literal, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			switch of := literal.Type.(type) {
			case *ast.SelectorExpr:
				if of.Sel.Name != "Command" {
					return true
				}
			case *ast.Ident:
				if of.Name != "Command" {
					return true
				}
			default:
				return true
			}
			for _, element := range literal.Elts {
				if pair, ok := element.(*ast.KeyValueExpr); ok {
					if name, ok := pair.Key.(*ast.Ident); ok && name.Name == "Final" {
						add(pair.Value)
					}
				}
			}
			return true
		})
	}
	return keys, errs
}

func TestFindsWhyACommandIsFinal(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "a.go", `package a
const why = "a.final"
var one = kernel.Command{Name: "a", Final: why}
var two = kernel.Command{Name: "a", Final: "b.final"}
var three = kernel.Command{Name: "a", Final: other()}
var four = auditlog.Entry{Final: "c.final"}`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if keys, errs := finals([]*ast.File{file}); fmt.Sprint(keys) != "[a.final b.final]" || len(errs) != 1 {
		t.Errorf("got %v, %v", keys, errs)
	}
}

// withoutUndo are the only reasons a change to the data may have for not being undoable. Every other command
// can be taken back. Adding one is a decision about what a person can lose, not a detail of the code.
var withoutUndo = []string{
	"accounts.problem.debtFinal", // corrects the sign of a debt; the uncorrected copy is kept on the device
	"artifacts.final.restore",    // brings back the contents of a file that were missing or damaged
	"assistant.final.removed",    // deletes a conversation for good, because a person asked for that
}

// A command that cannot be undone is on the list above and says why, and what to do instead. The kernel's
// own reasons have words too.
func TestEveryReasonAgainstAnUndoHasWording(t *testing.T) {
	keys := []string{"kernel.undo.noValues", "kernel.undo.tooOld", "kernel.undo.inUse", "kernel.undo.changedSince", "kernel.undo.onlyNow"}
	packages := make(map[string][]*ast.File)
	err := filepath.WalkDir("../kernel", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		packages[filepath.Dir(path)] = append(packages[filepath.Dir(path)], file)
		return err
	})
	if err != nil || len(packages) == 0 {
		t.Fatalf("%d packages: %v", len(packages), err)
	}
	for dir, files := range packages {
		found, errs := finals(files)
		for _, err := range errs {
			t.Errorf("%s: %v", dir, err)
		}
		for _, key := range found {
			if !slices.Contains(withoutUndo, key) {
				t.Errorf("%s: a command has no undo because of %s, which is not on the list", dir, key)
			}
		}
		keys = append(keys, found...)
	}
	for _, key := range keys {
		if english[key] == "" {
			t.Errorf("%s has no wording", key)
		}
	}
}
