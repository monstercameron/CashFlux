// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// What the household's rules, its habits or a person in the review file under a category for spending is money
// back when it came in, as in the form.
func TestWhatIsFiledUnderSpendingIsMoneyBack(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "gym", Match: "Gym", SetCategoryID: "fun"})
	for i, id := range []string{"a", "b", "c"} { // a person did it three times, so the app does it by itself
		back := spent(id, "Depot", "groceries", day(2+i), -5_00)
		back.Reviewed, back.MoneyBack = true, true
		kerneltest.Seed(t, f, kernel.Transactions, back)
	}
	refs := func(id string) []transactions.Ref {
		return []transactions.Ref{{ID: id, Stamp: form(t, api, id).Stamp}}
	}
	filed := func(what, id, category string, want bool) {
		t.Helper()
		got := record(t, f, kernel.Transactions, id)
		same(t, what, []any{got.CategoryID, got.MoneyBack}, []any{category, want})
	}
	add := func(d transactions.Draft) {
		t.Helper()
		d.AccountID, d.Day, d.Amount, d.ComesIn = "checking", day(10), size(12_00), true
		done(t)(api.Add(t.Context(), d))
	}
	add(transactions.Draft{ID: "rule", Payee: "Gym"})
	filed("by a rule", "rule", "fun", true)
	add(transactions.Draft{ID: "habit", Payee: "Depot"})
	filed("by habit", "habit", "groceries", true)
	add(transactions.Draft{ID: "said", Payee: "Gym", CategoryID: "fun"})
	filed("switched off by a person", "said", "fun", false)

	kerneltest.Seed(t, f, kernel.Transactions, spent("open", "Who knows", "", day(10), -12_00))
	before := f.Store.Dump()
	receipt := done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs("open"), CategoryID: "fun"}))
	filed("in the review", "open", "fun", true)
	done(t)(f.Undo(t.Context(), receipt))
	same(t, "undone", f.Store.Dump(), before)

	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs("said"), CategoryID: "fun"}))
	filed("confirmed where it is", "said", "fun", false)
	done(t)(api.Categorize(t.Context(), transactions.Categorized{Transactions: refs("shoes-back"), CategoryID: "fun"}))
	filed("a linked refund needs no mark", "shoes-back", "fun", false)
}
