// SPDX-License-Identifier: MIT

package dues_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The stored items do not know that they were cancelled, so whoever asks one whether it is in use or
// when it is due reads it with kernelread.Recurring or from a Book (#574).
var (
	// harmless are files that read the stored items for something else.
	harmless = map[string]string{
		"accounts/form.go":        "whether an account is used",
		"accounts/remove.go":      "deletes those of an account",
		"accounts/service.go":     "links the bills of a debt that is archived to it",
		"accounts/transfer.go":    "links the bill that a transfer pays to its debt",
		"settings/assumed.go":     "the currency of an older amount, also of a cancelled bill, and writes the item back as it is stored",
		"transactions/choices.go": "the names of bills to filter by, also cancelled ones",
		"transactions/details.go": "the name of the bill a transaction pays",
		"transactions/page.go":    "the name of the bill the list is filtered by",
	}
	// open are files that still have to switch. Take a file off when it has, and add none.
	open = []string{"transactions/link.go", "transactions/offer.go"}
)

func TestOnlyTheListReadsStoredItems(t *testing.T) {
	root := filepath.Join("..", "..", "kernel")
	found := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if area, _, _ := strings.Cut(name, "/"); area == "recurring" || area == "apphost" || area == "kerneltest" {
			return nil // recurring owns the items and marks what it reads one by one.
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			// Deltas and writes do not count, only calls that return items.
			call, ok := n.(*ast.CallExpr)
			if !ok || !slices.Contains([]string{"List", "Get", "Require", "load", "into", "removeWhere"}, called(call)) {
				return true
			}
			for _, arg := range call.Args {
				if s, ok := arg.(*ast.SelectorExpr); ok && s.Sel.Name == "Recurring" {
					if pkg, ok := s.X.(*ast.Ident); ok && pkg.Name == "kernel" {
						found[name] = true
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if harmless[name] == "" && !slices.Contains(open, name) {
			t.Errorf("internal/kernel/%s reads kernel.Recurring: cancelled items look as if they were in use. Read them with kernelread.Recurring or kernelread/dues", name)
		}
	}
	for _, name := range open {
		if !found[name] {
			t.Logf("internal/kernel/%s has switched: take it off the list", name)
		}
	}
}

// called names the function of a call without its package.
func called(call *ast.CallExpr) string {
	switch f := call.Fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	}
	return ""
}
