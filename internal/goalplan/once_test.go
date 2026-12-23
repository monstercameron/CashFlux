// SPDX-License-Identifier: MIT

package goalplan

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

// divides says what a function outside of this package divides for, where it also reads the day of a
// goal. None of them is what a goal asks for each month: Least alone works that out.
var divides = map[string]string{
	"budgetview.SavingsAccounts": "how many months an amount a month takes",
	"goalview.healthFromRows":    "what is left in a month, in equal shares",
	"smartengine.g18Feasibility": "what is left in a month, in equal shares",
	"kernel/allocation.goal":     "how much of the target is there, in percent",
	"kernel/goals.expected":      "how much of the time has passed, in percent",
	"screens.goalTrajectoryNode": "where a mark stands in a picture",
	"screens.reportController":   "how long a bar is",
}

// TestOnlyThisPackageWorksOutAPart fails when a function outside of it knows the day of a goal and
// divides, as every second rule for the amount a month did: Goals asked for one amount, and the
// assistant, the insights and the split of a payday for another (#731). A new one has to ask
// goalplan, or goals.MonthlyNeeded for a goal as it is saved.
func TestOnlyThisPackageWorksOutAPart(t *testing.T) {
	root := filepath.Join("..")
	files, used := token.NewFileSet(), map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		folder := filepath.ToSlash(strings.TrimPrefix(filepath.Dir(path), root+string(filepath.Separator)))
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || folder == "goalplan" {
			return nil
		}
		file, err := parser.ParseFile(files, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, declared := range file.Decls {
			f, ok := declared.(*ast.FuncDecl)
			if !ok || !splitsUntilADay(f) {
				continue
			}
			name := folder + "." + f.Name.Name
			if _, ok := divides[name]; ok {
				used[name] = true
				continue
			}
			t.Errorf("%s: %s knows the day of a goal and divides. Ask goalplan for what a goal needs each month", files.Position(f.Pos()), name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range divides {
		if !used[name] {
			t.Errorf("%s does not divide any more: take it off the list", name)
		}
	}
}

// splitsUntilADay reports whether a function reads TargetDate and divides.
func splitsUntilADay(f *ast.FuncDecl) bool {
	day, divided := false, false
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			day = day || n.Sel.Name == "TargetDate"
			divided = divided || slices.Contains([]string{"CeilDiv", "MulDiv", "Quo"}, n.Sel.Name)
		case *ast.BinaryExpr:
			_, fixed := n.Y.(*ast.BasicLit) // no number of months is written down in the code
			divided = divided || n.Op == token.QUO && !fixed
		case *ast.AssignStmt:
			divided = divided || n.Tok == token.QUO_ASSIGN
		}
		return true
	})
	return day && divided
}
