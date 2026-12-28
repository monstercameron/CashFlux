// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/money"
)

// All the income of $700.00 is planned. A raise that comes from nowhere is not in the plan, so the page says how much more
// the budgets allow: the plan and what was changed once are what can be spent. Money moved between budgets is no more.
func TestThePageSaysWhatWasChangedOnce(t *testing.T) {
	_, api := household(t)
	ok := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ok(api.SetMethod(t.Context(), budgets.ZeroBased))
	ok(api.SetIncome(t.Context(), budgets.Income{Kind: budgets.FixedIncome, Fixed: usd(70000)}))
	check := func(when string, once int64) {
		t.Helper()
		page, err := api.Page(t.Context(), budgets.View{})
		if err != nil {
			t.Fatal(err)
		}
		if page.Unassigned == nil || !page.Unassigned.IsZero() || page.Planned.Amount != usd(70000) || page.Once.Amount != usd(once) || !page.Once.Complete() {
			t.Errorf("%s: planned %v, not planned %v, changed once %v, want %v", when, page.Planned.Amount, page.Unassigned, page.Once, usd(once))
		}
		if all, err := page.Planned.Amount.Add(page.Once.Amount); err != nil || page.Whole == nil || page.Whole.Limit.Amount != all {
			t.Errorf("%s: the budgets allow %v, the plan and the changes come to %v (%v)", when, page.Whole, all, err)
		}
		next, err := api.Page(t.Context(), budgets.View{From: date(time.April, 1), To: date(time.May, 1)})
		if err != nil || !next.Once.Amount.IsZero() {
			t.Errorf("%s: the next month was changed by %v (%v)", when, next.Once, err)
		}
	}
	raise := func(id string, amount money.Money, forGood bool) {
		t.Helper()
		ok(api.Raise(t.Context(), budgets.Raise{ID: id, Stamp: stamps(t, api)[id], Amount: amount, ForGood: forGood}))
	}
	check("before", 0)
	raise("fun-budget", usd(10000), false)
	check("after a raise", 10000)
	ok(api.Cover(t.Context(), budgets.Cover{Moves: []budgets.Move{{ToID: "dining-budget", Stamp: stamps(t, api)["dining-budget"],
		From: map[string]money.Money{"groceries-budget": usd(5000)}}}}))
	check("after a move", 10000)
	ok(api.Release(t.Context(), "fun-budget", stamps(t, api)["fun-budget"], time.Time{}))
	check("after a budget was lowered to what was spent", -10000)
}
