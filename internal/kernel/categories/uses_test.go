// SPDX-License-Identifier: MIT

package categories

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func filedYears(tb testing.TB, count int) *kerneltest.Fixture {
	tb.Helper()
	f := kerneltest.New(tb, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(tb, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	kerneltest.Seed(tb, f, kernel.Accounts, domain.Account{ID: "a", Name: "Everyday", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"})
	for i := range 40 {
		id := fmt.Sprintf("c%02d", i)
		c := domain.Category{ID: id, Name: fmt.Sprintf("Category %02d", i), Kind: domain.KindExpense}
		if i >= 20 {
			c.ParentID = fmt.Sprintf("c%02d", i-20)
		}
		kerneltest.Seed(tb, f, kernel.Categories, c)
		if i%4 == 0 {
			kerneltest.Seed(tb, f, kernel.Rules, rules.Rule{ID: "r" + id, Match: "shop", SetCategoryID: id, Order: i})
			kerneltest.Seed(tb, f, kernel.Budgets, domain.Budget{ID: "b" + id, Name: "Budget " + id, CategoryID: id, Period: domain.PeriodMonthly, Limit: money.New(10000, "USD")})
		}
	}
	list := make([]domain.Transaction, count)
	for i := range list {
		list[i] = domain.Transaction{ID: fmt.Sprintf("t%05d", i), AccountID: "a", CategoryID: fmt.Sprintf("c%02d", i%38), Date: f.Today().AddDate(0, 0, -i*6/5), Amount: money.New(int64(-100-i), "USD")}
	}
	kerneltest.Seed(tb, f, kernel.Transactions, list...)
	return f
}

// What is kept about who uses a category is what a new look at everything finds: at first and again, after
// a change in each kind of place, after a name that a chart uses now belongs to another category, after undo,
// and for another member.
func TestKeptUsesAreTheFoundOnes(t *testing.T) {
	f := filedYears(t, 200)
	same := func(when string) map[string][]Use {
		t.Helper()
		var want map[string][]Use
		for range 2 {
			got, calls, err := kernel.CheckCachedDeps(t.Context(), f.Kernel, func(r kernel.Reader) (map[string][]Use, error) {
				b, err := load(r, f.Today())
				if err != nil {
					return nil, err
				}
				if want, err = b.readUses(); err != nil {
					return nil, err
				}
				return b.uses()
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(calls) == 0 {
				t.Fatalf("%s: nothing was asked of the cache", when)
			}
			seenUses := false
			for _, call := range calls {
				if call.Name == "categories.uses" {
					seenUses = true
				}
				if len(call.Missing) > 0 {
					t.Errorf("%s: %s reads %v without saying so", when, call.Name, call.Missing)
				}
			}
			if !seenUses {
				t.Fatalf("%s: categories.uses was not checked: %+v", when, calls)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: kept is %v, found %v", when, got, want)
			}
			for id := range got { // What one query does to its answer is nothing to the next one.
				got[id][0].Name = "changed"
				delete(got, id)
			}
		}
		return want
	}
	before := same("at first")
	if len(before) != 10 {
		t.Fatalf("%d categories are used: %v", len(before), before)
	}
	api := service{k: f.Kernel}

	chart := domain.CustomPage{ID: "p", Name: "Mine", Widgets: []domain.PageWidget{{ID: "w", Title: "Chart", Binding: domain.WidgetBinding{Filter: "cat:Category 01"}}}}
	kerneltest.Seed(t, f, kernel.CustomPages, chart)
	if got := same("a chart by name"); len(got["c01"]) != 1 {
		t.Fatalf("the chart is not a use of c01: %v", got)
	}
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "test.rename", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: "c01", Name: "Renamed", Kind: domain.KindExpense}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Categories, domain.Category{ID: "c02", Name: "Category 01", Kind: domain.KindExpense})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := same("the name moved on"); len(got["c01"]) != 0 || len(got["c02"]) != 1 {
		t.Fatalf("the chart is not a use of c02: %v", got)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := same("undone"); len(got["c01"]) != 1 || len(got["c02"]) != 0 {
		t.Fatalf("undo was not noticed: %v", got)
	}
	f.Store.Write(t, "appkv", essentialsKey, `{"essentialCategoryIds":["c03"]}`)
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: money.New(100, "USD"), CurrentAmount: money.New(0, "USD")})
	if got := same("a value and a goal"); len(got["c03"]) != 1 {
		t.Fatalf("the essentials are not a use of c03: %v", got)
	}
	f.Identity.Become(domain.RoleViewer)
	same("for a viewer")

	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	choices, err := api.Choices(t.Context(), Ask{For: PartOf})
	if err != nil {
		t.Fatal(err)
	}
	stamps := map[string]kernel.Stamp{}
	for _, c := range choices {
		stamps[c.ID] = c.Stamp
	}
	seen := 0
	var check func(list []Category)
	check = func(list []Category) {
		for _, c := range list {
			want, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(r, kernel.Categories, c.ID) })
			if err != nil || want == "" || c.Stamp != want || stamps[c.ID] != want {
				t.Errorf("%s: %q and %q, want %q, %v", c.ID, c.Stamp, stamps[c.ID], want, err)
			}
			seen++
			check(c.In)
		}
	}
	if check(page.Spending.Categories); seen != 40 {
		t.Errorf("%d categories on the page", seen)
	}
}

func BenchmarkOpen(b *testing.B) {
	f := filedYears(b, 3000)
	api := service{k: f.Kernel}
	b.Run("page", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := kernel.Query(b.Context(), f.Kernel, func(r kernel.Reader) (Page, error) { return api.Page(b.Context(), View{}) }); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("category", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := api.Category(b.Context(), "c04"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
