// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// lostInFragments finds listeners and mount hooks that stand directly in an h.Fragment. A page that is
// mounted in the browser drops them without a word, and testkit does so too
// (monstercameron/GoWebFrameWerks#241). items are the functions of the package that return an h.Item.
func lostInFragments(file *ast.File, items []string) []ast.Node {
	var lost []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if from, name := called(call, ok); from != "h" || name != "Fragment" {
			return true
		}
		for _, arg := range call.Args {
			child, ok := arg.(*ast.CallExpr)
			from, name := called(child, ok)
			listener := from == "h" && (name == "Shortcut" || name == "Ref" || strings.HasPrefix(name, "On"))
			if listener || from != "h" && slices.Contains(items, name) {
				lost = append(lost, child)
			}
		}
		return true
	})
	return lost
}

// called names the function of a call, and the package or value before it.
func called(call *ast.CallExpr, ok bool) (from, name string) {
	if !ok || call == nil {
		return "", ""
	}
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return "", fun.Name
	case *ast.SelectorExpr:
		if x, ok := fun.X.(*ast.Ident); ok {
			from = x.Name
		}
		return from, fun.Sel.Name
	}
	return "", ""
}

// itemsOf are the functions of a file that return an h.Item, which needs an element to stand in.
func itemsOf(file *ast.File) []string {
	var out []string
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Type.Results == nil || len(f.Type.Results.List) != 1 {
			continue
		}
		if result, ok := f.Type.Results.List[0].Type.(*ast.SelectorExpr); ok && result.Sel.Name == "Item" {
			out = append(out, f.Name.Name)
		}
	}
	return out
}

func TestNoListenerStandsInAFragment(t *testing.T) {
	files := token.NewFileSet()
	packages := map[string][]*ast.File{}
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		packages[filepath.Dir(path)] = append(packages[filepath.Dir(path)], file)
		return err
	})
	if err != nil || len(packages) < 20 {
		t.Fatalf("read %d packages: %v", len(packages), err)
	}
	for _, all := range packages {
		var items []string
		for _, file := range all {
			items = append(items, itemsOf(file)...)
		}
		for _, file := range all {
			for _, lost := range lostInFragments(file, items) {
				t.Errorf("%s: this does nothing directly in an h.Fragment (GoWebFrameWerks#241). Keys of a page go into design.PageOpts.Keys, anything else into an element", files.Position(lost.Pos()))
			}
		}
	}
}

func TestTheFragmentRuleFindsWhatIsLost(t *testing.T) {
	const source = `package page

func keys() h.Item { return h.Shortcut("n", add) }

func Page() h.Node {
	return h.Fragment(
		h.Shortcut("n", add, h.SkipEditable()), // lost
		h.OnDocument("keydown", add),           // lost
		h.OnMount(add),                         // lost
		keys(),                                 // lost
		h.Div(h.Shortcut("n", add), keys(), h.OnMount(add)),
		design.Page(ctx, o),
	)
}
`
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "page.go", source, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var lines []int
	for _, lost := range lostInFragments(file, itemsOf(file)) {
		lines = append(lines, files.Position(lost.Pos()).Line)
	}
	if want := []int{7, 8, 9, 10}; !slices.Equal(lines, want) {
		t.Errorf("found lines %v, want %v", lines, want)
	}
}
