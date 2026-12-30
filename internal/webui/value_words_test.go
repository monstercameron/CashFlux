// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// neverAsked are keys without words, by why the page never asks for them: it has another sentence for the
// value, or the kernel never answers with it at that place. A * stands for any part.
var neverAsked = map[string][]string{
	"the page says something else for it": {
		"web.activity.state.possible", "web.activity.state.undone", "web.activity.blocked.unavailable", "web.activity.blocked.unavailable.unnamed", "web.activity.blocked.rule.unnamed",
		"web.artifacts.is.here", "web.budgets.every.monthly", "web.budgets.picture.current", "web.debt.act.chosen", "web.debt.act.damaged", "web.debt.act.leftOut", "web.debt.act.mortgage",
		"web.debt.answer.minimums", "web.debt.answer.needsDetails", "web.debt.answer.needsMinimum", "web.debt.answer.needsRate", "web.debt.answer.nonePlanned", "web.documents.read.sums",
		"web.goals.row.money", "web.goals.row.once", "web.goals.row.open", "web.goals.open.money", "web.goals.open.once", "web.investments.answer.noHoldings", "web.investments.answer.noRates", "web.investments.answer.noneCounted", "web.reports.know.dearest", "web.reports.know.event",
		"web.reports.only.days", "web.reports.tax.leftOut.retirement", "web.settings.restore.done.transactions", "web.setup.all.currency", "web.setup.accounts.known",
		"web.setup.spend.unknown", "web.studio.counts.figure", "web.studio.step.former.help", "web.studio.in.amount", "web.studio.in.month", "web.studio.in.number", "web.studio.in.percent", "web.studio.in.yesNo", "web.transactions.note.uneven",
	},
	"it is the value of another question": {
		"web.allocate.points.debt", "web.allocate.points.goal", "web.allocate.points.interest", "web.budgets.group.look", "web.budgets.group.track", "web.budgets.next.part.saving", "web.budgets.next.part.saving.switch", "web.dashboard.view.rate",
		"web.duplicates.line.billPaid", "web.duplicates.line.debt", "web.duplicates.line.note", "web.duplicates.line.receipts", "web.duplicates.line.tag",
		"web.duplicates.line.value", "web.reports.file.deductions.has", "web.reports.file.sales.has", "web.reports.line.none", "web.settings.export.look",
		"web.transactions.is.back.correction", "web.transactions.is.back.moved",
	},
	"each case of the answer about Transactions has one of the two": {
		"web.transactions.answer.account", "web.transactions.answer.back", "web.transactions.answer.back-only", "web.transactions.answer.both", "web.transactions.answer.found", "web.transactions.answer.found-*",
		"web.transactions.answer.in", "web.transactions.answer.in-back", "web.transactions.answer.in-only", "web.transactions.answer.moved", "web.transactions.answer.nothing", "web.transactions.answer.out", "web.transactions.answer.uncounted",
		"web.transactions.back", "web.transactions.back-only", "web.transactions.both", "web.transactions.in", "web.transactions.in-back", "web.transactions.in-only", "web.transactions.nothing", "web.transactions.out", "web.transactions.uncounted",
	},
	"these links are made elsewhere, so none is offered": {
		"web.transactions.link.event", "web.transactions.link.goal", "web.transactions.link.holding", "web.transactions.link.order", "web.transactions.link.shared",
	},
	"only a record with a page of its own has a link": {
		"web.activity.go.field", "web.activity.go.figure", "web.activity.go.merchant", "web.activity.go.other", "web.activity.go.page",
		"web.activity.go.setting", "web.activity.go.tile", "web.activity.go.workflow",
	},
	"an undo has words of its own, and is not undone but put back": {
		"web.activity.did.added", "web.activity.did.changed", "web.activity.did.removed", "web.activity.undid.*", "web.activity.putBack.*", "web.activity.undo.*.undid", "web.activity.undo.*.putBack",
	},
	"only what is far from the usual amount is listed":        {"web.assistant.changed.same", "web.assistant.usual.same", "web.assistant.usual.says.same"},
	"the state of a file is asked for only when it is known":  {"web.artifacts.is.unknown"},
	"the health of budgets has no amount that is missing":     {"web.health.budgets.short"},
	"a balance is in one currency":                            {"web.household.adds.mixed"},
	"a reason goes the same way as the change":                {"web.networth.*.borrowed.up", "web.networth.*.paid.down", "web.networth.*.noRates", "web.networth.*.noneCounted", "web.networth.*.same", "web.networth.*.started", "web.networth.*.rounding.*"},
	"what rests or has ended has no total":                    {"web.recurring.month.cancelled", "web.recurring.month.paused"},
	"the currency is a field of the first account":            {"web.setup.currency.ask", "web.setup.currency.known", "web.setup.currency.more", "web.setup.next.currency"},
	"accounts are listed by side":                             {"web.setup.side.all"},
	"what has a value is no debt":                             {"web.accounts.change.more.debt", "web.accounts.change.less.debt", "web.accounts.change.more.favor", "web.accounts.change.less.favor"},
	"a correction of nothing is not told":                     {"web.accounts.flow.corrected.same"},
	"a monthly sum of corrections has no single side of zero": {"web.accounts.flow.corrected.more.favor", "web.accounts.flow.corrected.less.favor"},
}

// A form of a bill showed "web.recurring.every.every-4-weeks": the page put the key together from a value
// that nobody had written words for. So wherever a page adds a value of a type with named values to a key,
// or gives such values to a function that does, every one of them has words.
func TestEveryValueHasWords(t *testing.T) {
	english := written(t)
	has := func(key string) bool {
		_, message := english.Messages[key]
		_, plural := english.Plurals[key]
		return message || plural
	}
	seen, used := map[string]bool{}, map[string]bool{}
	known := func(key string) (found bool) {
		for _, patterns := range neverAsked {
			for _, pattern := range patterns {
				if ok, _ := path.Match(pattern, key); ok {
					found, used[pattern] = true, true
				}
			}
		}
		return found
	}
	for _, page := range checkedPages(t) {
		for _, file := range page.files {
			ast.Inspect(file, func(n ast.Node) bool {
				expr, ok := n.(ast.Expr)
				if !ok {
					return true
				}
				for _, key := range keysOf(page.info, expr) {
					if !seen[key] && !has(key) && !known(key) {
						t.Errorf("%s asks for %s, which has no words", page.fset.Position(expr.Pos()), key)
					}
					seen[key] = true
				}
				_, sum := expr.(*ast.BinaryExpr)
				return !sum // its parts are no keys
			})
		}
	}
	for _, patterns := range neverAsked {
		for _, pattern := range patterns {
			if !used[pattern] {
				t.Errorf("no page could ask for %s any more: take it off the list", pattern)
			}
		}
	}
	if len(seen) < 500 {
		t.Errorf("only %d keys were found, so the test looks in the wrong place", len(seen))
	}
}

// keysOf returns the keys an expression can ask for, when it puts them together from named values:
// "web.kind." + string(kind) + ".help", or options("web.kind.", First, Second).
func keysOf(info *types.Info, expr ast.Expr) []string {
	parts := summands(expr)
	if call, ok := expr.(*ast.CallExpr); ok && len(call.Args) > 1 {
		if prefix := texts(info, call.Args[0]); len(prefix) == 1 && strings.HasSuffix(prefix[0], ".") {
			parts = call.Args[:1]
			var out []string
			for _, arg := range call.Args[1:] {
				if info.Types[arg].Value != nil && strings.HasPrefix(prefix[0], "web.") {
					out = append(out, joined(prefix, texts(info, arg))...)
				}
			}
			return out
		}
	}
	if len(parts) < 2 {
		return nil
	}
	if first := texts(info, parts[0]); len(first) != 1 || !strings.HasPrefix(first[0], "web.") {
		return nil
	}
	out := []string{""}
	for _, part := range parts {
		out = joined(out, texts(info, part))
	}
	return out
}

func joined(before, after []string) []string {
	var out []string
	for _, a := range before {
		for _, b := range after {
			out = append(out, a+b)
		}
	}
	return out
}

// summands returns a, b and c of a + b + c.
func summands(e ast.Expr) []ast.Expr {
	if sum, ok := e.(*ast.BinaryExpr); ok && sum.Op == token.ADD {
		return append(summands(sum.X), sum.Y)
	}
	return []ast.Expr{e}
}

// texts returns what an expression can be: itself when it is constant, or the values of its type.
func texts(info *types.Info, e ast.Expr) []string {
	if value := info.Types[e].Value; value == nil {
		return valuesOf(info, e)
	} else if value.Kind() == constant.String && constant.StringVal(value) != "" {
		return []string{constant.StringVal(value)}
	}
	return nil
}

// valuesOf returns the named values of the type that is turned into a string, without the empty one.
func valuesOf(info *types.Info, e ast.Expr) []string {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !info.Types[call.Fun].IsType() {
		return nil
	}
	named, ok := types.Unalias(info.TypeOf(call.Args[0])).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return nil
	}
	var out []string
	scope := named.Obj().Pkg().Scope()
	for _, name := range scope.Names() {
		if c, ok := scope.Lookup(name).(*types.Const); ok && types.Identical(c.Type(), named) && c.Val().Kind() == constant.String {
			if value := constant.StringVal(c.Val()); value != "" {
				out = append(out, value)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

type checkedPage struct {
	fset  *token.FileSet
	files []*ast.File
	info  *types.Info
}

// checkedPages returns the packages of the pages with the type of every expression.
func checkedPages(t *testing.T) []checkedPage {
	t.Helper()
	command := exec.CommandContext(t.Context(), "go", "list", "-export", "-deps", "-json=ImportPath,Dir,Export,GoFiles,DepOnly", "./...")
	command.Env = append(os.Environ(), "GOFLAGS=-p=2")
	command.Stderr = os.Stderr
	listed, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	type pkg struct {
		ImportPath, Dir, Export string
		GoFiles                 []string
		DepOnly                 bool
	}
	exports, pages := map[string]string{}, []pkg(nil)
	for in := json.NewDecoder(bytes.NewReader(listed)); ; {
		var p pkg
		if err := in.Decode(&p); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if exports[p.ImportPath] = p.Export; !p.DepOnly {
			pages = append(pages, p)
		}
	}
	fset := token.NewFileSet()
	from := importer.ForCompiler(fset, "gc", func(of string) (io.ReadCloser, error) { return os.Open(exports[of]) })
	var out []checkedPage
	for _, p := range pages {
		found := checkedPage{fset: fset, info: &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}}}
		for _, name := range p.GoFiles {
			file, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			found.files = append(found.files, file)
		}
		if _, err := (&types.Config{Importer: from}).Check(p.ImportPath, fset, found.files, found.info); err != nil {
			t.Fatal(err)
		}
		out = append(out, found)
	}
	return out
}
