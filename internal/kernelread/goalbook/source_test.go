// SPDX-License-Identifier: MIT

package goalbook_test

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Why code outside goalbook may name the stored goals. What a goal holds, and everything worked out from
// it, is no reason.
const (
	theName  = "looks only at names, links, currencies and whether there is a goal, which no day changes"
	theStamp = "looks only at the stamp of what is stored"
	theDelta = "looks only at which goals the command touched; goalbook has saved them by then"
	theWhole = "copies or counts whole households before anybody looks at a goal"
	theTable = "hands the collection to code that names it, and changes goals through goalbook"
)

// allowed has every file that names kernel.Goals other than for the name of its table.
var allowed = map[string]string{
	"internal/kernel/accounts/keeping.go": theName, "internal/kernel/allocation/rules.go": theName, "internal/kernel/assistant/ask.go": theName,
	"internal/kernel/budgets/choices.go": theName, "internal/kernel/budgets/forms.go": theName, "internal/kernel/budgets/why.go": theName,
	"internal/kernel/duplicates/books.go": theName, "internal/kernel/categories/kinds.go": theName, "internal/kernel/goals/debts.go": theName, "internal/kernel/help/service.go": theName,
	"internal/kernel/recurring/detail.go": theName, "internal/kernel/search/service.go": theName, "internal/kernel/tasks/hooks.go": theName,
	"internal/kernel/tasks/rows.go": theName, "internal/kernel/tasks/sections.go": theName, "internal/kernel/tasks/view.go": theName,
	"internal/kernel/transactions/details.go": theName, "internal/kernelread/fileuse/fileuse.go": theName,
	"internal/kernelread/neededrates/neededrates.go": theName, "internal/kernelread/calls.go": theName,
	"internal/kernel/goals/proposal.go": theStamp, "internal/kernel/goals/detail.go": theStamp, "internal/kernel/assistant/proposal.go": theStamp,
	"internal/kernel/goals/life.go": theDelta, "internal/kernel/workflows/hooks.go": theDelta,
	"internal/kernel/apphost/sample.go": theWhole, "internal/kernel/setup/facts.go": theWhole, "internal/kernel/setup/sample.go": theWhole,
	"internal/kernel/accounts/parting.go": theTable, "internal/kernel/categories/places.go": theTable, "internal/kernel/settings/fields.go": theTable,
}

// TestOnlyGoalbookTouchesGoals finds code that reads or writes stored goals by itself. Those can be behind:
// a purchase that was entered ahead takes from its goal on its day, whether something is saved then or not.
// Read with goalbook.All, Get or Require, and write with goalbook.Put, Create or Delete.
func TestOnlyGoalbookTouchesGoals(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	found := map[string]bool{}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			name, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			name = filepath.ToSlash(name)
			if strings.HasPrefix(name, "internal/kernelread/goalbook/") {
				return nil
			}
			source, err := os.ReadFile(path)
			if err != nil || !bytes.Contains(source, []byte("kernel.Goals")) {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, use := range rawGoals(file) {
				found[name] = true
				if allowed[name] == "" {
					t.Errorf("%s: %s uses kernel.Goals; go through goalbook", name, use)
				}
				if use.writes {
					t.Errorf("%s: %s writes kernel.Goals; go through goalbook", name, use)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for name := range allowed {
		if !found[name] {
			t.Errorf("%s does not use kernel.Goals any more; take it off the list", name)
		}
	}
}

type use struct {
	in     string
	writes bool
}

func (u use) String() string { return u.in }

// rawGoals returns where a file names kernel.Goals other than for the name of its table.
func rawGoals(file *ast.File) []use {
	var out []use
	for _, decl := range file.Decls {
		in := "a declaration"
		if f, ok := decl.(*ast.FuncDecl); ok {
			in = f.Name.Name
		}
		tables := map[ast.Expr]bool{}
		writes := map[ast.Expr]bool{}
		ast.Inspect(decl, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				if named, ok := n.Fun.(*ast.SelectorExpr); ok {
					if named.Sel.Name == "Table" {
						tables[named.X] = true
					}
					if from, ok := named.X.(*ast.Ident); ok && from.Name == "kernel" && slices.Contains([]string{"Put", "Create", "Delete"}, named.Sel.Name) {
						for _, arg := range n.Args {
							writes[arg] = true
						}
					}
				}
			case *ast.SelectorExpr:
				if from, ok := n.X.(*ast.Ident); ok && from.Name == "kernel" && n.Sel.Name == "Goals" && !tables[n] {
					out = append(out, use{in, writes[n]})
				}
			}
			return true
		})
	}
	return out
}
