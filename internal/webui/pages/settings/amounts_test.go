// SPDX-License-Identifier: MIT

package settings

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// Every amount that follows the main currency has words of its own in the list of what will change.
func TestEveryAmountHasWords(t *testing.T) {
	const start = "web.settings.amount."
	want := map[string]bool{}
	for _, name := range []string{"mainmoney.go", "records.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), "../../../mainmoney/"+name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			value, ok := n.(*ast.ValueSpec)
			if !ok || len(value.Values) != 1 {
				return true
			}
			if kind, ok := value.Type.(*ast.Ident); ok && kind.Name == "Kind" {
				text, err := strconv.Unquote(value.Values[0].(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				want[start+text] = true
			}
			return true
		})
	}
	if len(want) < 25 {
		t.Fatalf("found only %d kinds", len(want))
	}
	for key := range want {
		if currencyCopy.Messages[key] == "" {
			t.Errorf("%s has no words", key)
		}
	}
	for key := range currencyCopy.Messages {
		if strings.HasPrefix(key, start) && !want[key] {
			t.Errorf("nothing uses %s", key)
		}
	}
}
