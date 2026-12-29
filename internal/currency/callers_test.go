// SPDX-License-Identifier: MIT

package currency_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/monstercameron/CashFlux/"

// openHousehold are the functions that go by the household that the app has open. A calculation must not
// use them: it may work on another one, for a file, a comparison or a copy.
var openHousehold = []string{"Decimals", "MinorFromMajor", "MinorFromMajorChecked", "MajorFromMinor", "Show", "Shown"}

// onlyShown are the functions of calculating packages that write an amount for a screen of the open
// household and do nothing else with it.
var onlyShown = []string{
	"internal/budgetview.FormatMoney",
	"internal/budgetview.PresentAnnualScenario",
	"internal/budgetview.PresentTrackRow",
	"internal/budgetview/recurring.formatMoney",
}

// onlyTests helps the tests of the kernel and is in no app. It reads refusals the way a page shows them, so it
// needs the words and their amounts. What the app has of the kernel may not use it: then it counts again.
const onlyTests = "internal/kernel/kerneltest"

// TestCalculationsTakeTheUnitsOfTheirHousehold holds all that the kernel, the saving and the exchange
// between devices are made of to the units of the household they are given.
func TestCalculationsTakeTheUnitsOfTheirHousehold(t *testing.T) {
	code := readCode(t)
	roots := []string{"internal/kernelread", "internal/syncengine", "internal/saved", "internal/keep", "internal/device", "internal/appstate"}
	for dir := range code {
		if dir != onlyTests && (dir == "internal/kernel" || strings.HasPrefix(dir, "internal/kernel/")) {
			roots = append(roots, dir)
		}
	}
	used := map[string]bool{}
	for _, dir := range slices.Sorted(maps.Keys(needed(code, roots))) {
		if dir == "internal/currency" {
			continue
		}
		for _, call := range uses(code[dir], openHousehold...) {
			where := dir + "." + call.in
			if used[where] = true; !slices.Contains(onlyShown, where) {
				t.Errorf("%s: %s calls currency.%s, which goes by the household that is open. Take the currency.Units of the household it works on.", call.at, where, call.name)
			}
		}
	}
	for _, name := range onlyShown {
		if !used[name] {
			t.Errorf("%s does not use the units of the open household any more: take it off the list", name)
		}
	}
}

// TestEveryTableOfRatesHasTheUnits: a table without them counts every currency in its own decimals and
// gives a wrong amount for a household from before.
func TestEveryTableOfRatesHasTheUnits(t *testing.T) {
	for _, files := range readCode(t) {
		for _, file := range files {
			ast.Inspect(file.tree, func(n ast.Node) bool {
				made, ok := n.(*ast.CompositeLit)
				if !ok || !isCurrency(made.Type, "Rates") {
					return true
				}
				given := map[string]bool{}
				for _, element := range made.Elts {
					if pair, ok := element.(*ast.KeyValueExpr); ok {
						if key, ok := pair.Key.(*ast.Ident); ok {
							given[key.Name] = true
						}
					}
				}
				if given["Rates"] && !given["TwoDecimals"] {
					t.Errorf("%s: a table of rates without TwoDecimals. Settings.RatesIn makes a complete one.", file.at(made.Pos()))
				}
				return true
			})
		}
	}
}

type source struct {
	tree *ast.File
	set  *token.FileSet
}

func (s source) at(pos token.Pos) string { return s.set.Position(pos).String() }

// readCode returns what ships, by folder.
func readCode(t *testing.T) map[string][]source {
	t.Helper()
	code, out := os.DirFS(filepath.Join("..", "..")), map[string][]source{}
	err := fs.WalkDir(code, ".", func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir():
			outside := path.Dir(name) == "." && name != "." && name != "internal" && name != "cmd"
			if outside || entry.Name() == "testdata" {
				return fs.SkipDir
			}
			return nil
		case path.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go"):
			return nil
		}
		text, err := fs.ReadFile(code, name)
		if err != nil {
			return err
		}
		set := token.NewFileSet()
		tree, err := parser.ParseFile(set, name, text, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		out[path.Dir(name)] = append(out[path.Dir(name)], source{tree, set})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out["internal/kernel"]) == 0 {
		t.Fatal("the code of the kernel was not found")
	}
	return out
}

// needed returns the folders of this module that the packages of roots are made of.
func needed(code map[string][]source, roots []string) map[string]bool {
	seen := map[string]bool{}
	for len(roots) > 0 {
		dir := roots[0]
		if roots = roots[1:]; seen[dir] {
			continue
		}
		seen[dir] = true
		for _, file := range code[dir] {
			for _, spec := range file.tree.Imports {
				if name, err := strconv.Unquote(spec.Path.Value); err == nil && strings.HasPrefix(name, module) {
					roots = append(roots, strings.TrimPrefix(name, module))
				}
			}
		}
	}
	return seen
}

type use struct{ in, name, at string }

// uses returns where the files name one of these functions of the package currency.
func uses(files []source, names ...string) []use {
	var out []use
	for _, file := range files {
		for _, decl := range file.tree.Decls {
			in := "a variable"
			if f, ok := decl.(*ast.FuncDecl); ok {
				in = f.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				for _, name := range names {
					if expr, ok := n.(ast.Expr); ok && isCurrency(expr, name) {
						out = append(out, use{in, name, file.at(n.Pos())})
					}
				}
				return true
			})
		}
	}
	return out
}

func isCurrency(expr ast.Expr, name string) bool {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != name {
		return false
	}
	from, ok := selector.X.(*ast.Ident)
	return ok && from.Name == "currency"
}
