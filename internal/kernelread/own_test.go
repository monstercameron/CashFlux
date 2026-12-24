// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/txncontext"
)

// TestOwnFigures checks that every figure a household ever made has a name, a title and the formula
// it always had, whichever version stored it.
func TestOwnFigures(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Molecules,
		domain.Molecule{Name: "net_worth", Formula: "net_worth + pocket"},
		domain.Molecule{Name: "month", Formula: "2 + 2"},
		domain.Molecule{Name: "income", Formula: "1"},
		domain.Molecule{Name: "pocket", Formula: "net_worth * 0.1"},
		domain.Molecule{Name: "food_share", Title: "Food share", Formula: "net_worth", Shown: "percent"},
	)
	kerneltest.Seed(t, f, kernel.Formulas,
		artifactFormula("one", " Pocket ", "net_worth - 1"), artifactFormula("two", "50 % rule", "income * 0.5"), artifactFormula("three", "Größe!", "pocket"))
	own := read(t, f, func(r kernel.Reader) ([]kernelread.OwnFigure, error) {
		return kernelread.OwnFigures(r, map[string]figures.About{"income": {Name: "income"}})
	})
	want := []struct{ name, title, formula, replaced, stored, id string }{
		{"figure_50_rule", "50 % rule", "income * 0.5", "", "", "two"},
		{"food_share", "Food share", "net_worth", "", "food_share", ""},
		{"gr_e", "Größe!", "pocket", "", "", "three"},
		{"income_yours", "Income", "1", "", "income", ""},
		{"month_yours", "Month (yours)", "2 + 2", "month", "month", ""},
		{"net_worth_yours", "Net worth (yours)", "net_worth + pocket", "net_worth", "net_worth", ""},
		{"pocket", "Pocket", "net_worth_yours * 0.1", "", "pocket", ""},
		{"pocket_2", "Pocket", "net_worth_yours - 1", "", "", "one"},
	}
	if len(own) != len(want) {
		t.Fatalf("there are %d figures: %+v", len(own), own)
	}
	byName := map[string]kernelread.OwnFigure{}
	for i, w := range want {
		got := own[i]
		byName[got.Name] = got
		if got.Name != w.name || got.Title != w.title || got.Formula != w.formula || got.Replaced != w.replaced || got.Stored != w.stored || got.FormulaID != w.id {
			t.Errorf("got %+v, want %+v", got, w)
		}
		if got.Old != (w.name != "food_share") {
			t.Errorf("%s: from before is %v", got.Name, got.Old)
		}
	}
	builtIn := map[string]figures.About{"savings_rate": {Shown: figures.AsPercent}, "income": {}}
	for formula, percent := range map[string]bool{" food_share ": true, "savings_rate": true, "income": false, "pocket": false, "savings_rate * 2": false} {
		if kernelread.IsPercent(byName, builtIn, formula) != percent {
			t.Errorf("%q is a percentage: %v", formula, !percent)
		}
	}
}

// TestRenamed checks that a tile from before still means the household's own version once that version
// is stored under a name of its own.
func TestRenamed(t *testing.T) {
	stored := []domain.Molecule{{Name: "net_worth_yours", Title: "Mine", Formula: "1", Replaced: "net_worth"}, {Name: "assets_yours", Formula: "2"}, {Name: "month", Formula: "3"}, {Name: "month_yours", Formula: "4"}}
	renamed := kernelread.Renamed(stored)
	if got := kernelread.Follow(renamed, "net_worth + month + assets"); got != "net_worth_yours + month_yours_2 + assets" {
		t.Errorf("got %q with %v", got, renamed)
	}
	if got := kernelread.Follow(nil, "net_worth"); got != "net_worth" {
		t.Errorf("got %q", got)
	}
}

func TestFigureName(t *testing.T) {
	taken := map[string]bool{"rent": true, "rent_2": true}
	for title, want := range map[string]string{"Rent": "rent_3", "": "figure", "!!": "figure", "7 days": "figure_7_days", " A -- b ": "a_b"} {
		if got := kernelread.FigureName(title, func(name string) bool { return taken[name] }); got != want {
			t.Errorf("%q becomes %q, want %q", title, got, want)
		}
	}
}

// TestDamagedFiguresAreAnError checks that a figure that cannot be read is not simply missing.
func TestDamagedFiguresAreAnError(t *testing.T) {
	for _, table := range []string{kernel.Molecules.Table(), kernel.Formulas.Table()} {
		f := kerneltest.New(t)
		f.Unreadable("a record that cannot be read")
		f.Store.Write(t, table, "damaged", 5)
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) ([]kernelread.OwnFigure, error) { return kernelread.OwnFigures(r, nil) }); err == nil {
			t.Errorf("a damaged record in %s says nothing", table)
		}
	}
}

func artifactFormula(id, name, expr string) domain.Formula {
	return domain.Formula{ID: id, Name: name, Expr: expr}
}

// TestConditionsKeepTheOwnVersion checks that a condition from before still means the household's
// own definition of a built-in figure, and that one that cannot be worked out is not taken for zero.
func TestConditionsKeepTheOwnVersion(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "month", Formula: "2 + 2"}, domain.Molecule{Name: "savings_rate", Formula: "1 / 0"})
	data := read(t, f, func(r kernel.Reader) (txncontext.Dataset, error) { return kernelread.Conditions(r, kerneltest.Now) })
	if _, ok := data.Vars["savings_rate"]; ok || data.Vars["month"] != 4 {
		t.Errorf("a condition sees the month %v and a savings rate: %v", data.Vars["month"], ok)
	}
}
